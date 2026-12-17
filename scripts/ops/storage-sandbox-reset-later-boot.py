#!/usr/bin/env python3
"""One ordinary test reboot after a verified config-protected reset.

request writes one owned sentinel and records the request before reboot;
observe is read-only and can only query the original reset history.
"""
import argparse
import hashlib
import importlib.util
import json
import re
import shlex
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--commit', action='store_true', help='observe a completed commit certificate and its new base, never reset')
    p.add_argument('--phase', choices=['request', 'observe'], required=True)
    p.add_argument('--reset-request', type=Path, required=True)
    p.add_argument('--reset-outcome', type=Path, required=True)
    p.add_argument('--reboot-request', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    request, outcome = [json.loads(v.read_text()) for v in [a.reset_request, a.reset_outcome]]
    assert outcome['status'] == ('passed-native-commit-data-config-and-original-history' if a.commit else 'passed-native-reset-data-and-config') and (a.commit or outcome['configurationPreserved'])
    data = json.loads(Path(request['dataEvidence']).read_text())
    assert data['lab'] == ('commit' if a.commit else 'config') and data['mountScene'] == ('different' if a.commit else 'same') and request['applyCount'] == 1
    sentinel = '/root/qs-f4d-after-commit' if a.commit else '/root/qs-f4c-after-reset'
    payload = b'f4d-later-boot-preserved' if a.commit else b'f4c-later-boot-preserved'
    root = request['root']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    r = {'status': 'running-ordinary-boot-' + a.phase, 'phase': a.phase, 'checks': [], 'storageApplyCount': 0, 'rebootRequests': 0, 'originalResetTask': request['expectedTaskId'], 'resetBootId': outcome['bootId'], 'action': 'commit' if a.commit else 'reset'}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(boot):
        return m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == (['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot] if a.commit else ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot])

    def controls():
        paths = ['/overlay/upper/etc/quickstart/storage/root-maintenance.json', '/overlay/upper/etc/quickstart/storage/root-points.json', '/overlay/upper/etc/quickstart/storage/system-volumes.json', '/overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json', '/overlay/upper/etc/quickstart/storage/tasks/' + request['expectedTaskId'] + '.json', '/etc/config/fstab', '/rom/usr/share/quickstart/root-sandbox.json', '/rom/usr/libexec/quickstart-storage-guard', '/ext_overlay/.quickstart-root.json']
        if a.commit:
            paths.append('/overlay/upper/etc/quickstart/storage/root-base-generation.json')
        return m.remote('sha256sum ' + ' '.join(shlex.quote(v) for v in paths))

    def points():
        deadline = time.monotonic() + 120
        while True:
            value = m.api('sandbox/points/')
            if value['readState'] == 'fresh' and {v['id'] for v in value['points']} == {data['pointA']['id'], data['pointB']['id']} and all(v['consistency'] == 'filesystem' and (v['state'] == 'unknown' and v['reason'].startswith('ROOT_RECOVERY_BASE_CHANGED:') if a.commit else v['state'] == 'available') for v in value['points']):
                return value
            if time.monotonic() >= deadline:
                raise AssertionError('two retained physical points not qualified in the actual current root')
            time.sleep(2)

    try:
        if a.phase == 'request':
            boot = outcome['bootId']
            check('exact owned root at verified reset boot', fence(boot))
            m.create(boot)
            task = m.api('task-by-key/?key=' + request['key'])
            check('one original successful reset result', task['state'] == 'found' and task['task']['id'] == request['expectedTaskId'] and task['task']['state'] == 'succeeded' and task['task']['response'] == outcome['response'])
            r['points'] = points()
            check('original physical points retain their qualified compatibility state', True)
            r['controlProof'] = controls()
            m.remote('set -eu\ntest ! -e ' + sentinel + '\nprintf %s ' + payload.decode() + ' > ' + sentinel + '\nchmod 640 ' + sentinel + '\nsync')
            r['sentinelStat'] = m.remote('stat -c %i:%h:%a:%u:%g ' + sentinel).strip()
            r['rebootRequests'], r['status'] = 1, 'ordinary-reboot-request-recorded-observe-only'
            save()
            try:
                m.remote('reboot')
            except RuntimeError as exc:
                # The one request may have closed SSH. Never send another.
                r['transport'] = str(exc)
                save()
        else:
            assert a.reboot_request
            prior = json.loads(a.reboot_request.read_text())
            assert prior['rebootRequests'] == 1 and prior['originalResetTask'] == request['expectedTaskId'] and prior['resetBootId'] == outcome['bootId']
            deadline = time.monotonic() + 180
            while True:
                try:
                    boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                    if re.fullmatch('[a-f0-9-]{36}', boot) and boot != outcome['bootId']:
                        break
                except RuntimeError:
                    pass
                if time.monotonic() >= deadline:
                    raise TimeoutError('ordinary new boot not observed; no reboot replay')
                time.sleep(2)
            r['bootId'] = boot
            check('one new ordinary boot in the exact owned VM', fence(boot))
            m.create(boot)
            status = m.api('sandbox/')
            actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
            check('same LV filesystem and original owner at actual current boot', status['readState'] == 'fresh' and status['state'] == 'running' and status['current']['kind'] == 'managed-lv' and status['current']['uuid'] == root['volume']['fsUUID'] and status['current']['lvUuid'] == root['volume']['uuid'] and all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['phase'] == 'active' and actual['observedBootId'] == boot)
            r['sandbox'] = status
            task = m.api('task-by-key/?key=' + request['key'])
            check('historical reset remains the same successful original result', task['state'] == 'found' and task['task']['id'] == request['expectedTaskId'] and task['task']['state'] == 'succeeded' and task['task']['response'] == outcome['response'])
            check('sentinel proves upper was not reset again', m.remote('sha256sum ' + sentinel).split()[0] == hashlib.sha256(payload).hexdigest() and m.remote('stat -c %i:%h:%a:%u:%g ' + sentinel).strip() == prior['sentinelStat'])
            mounts = m.remote('cat /proc/self/mountinfo')
            (a.out / 'mountinfo.txt').write_text(mounts)
            metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
            identities = lambda doc: {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for g in doc['report'] for v in g['lv']}
            check('all LV and physical point identities retained', identities(metadata) == identities(outcome['nativeMetadata']))
            for index, volume in enumerate([data['peer'], data['newVolume']]):
                lv = next(v for g in metadata['report'] for v in g['lv'] if v['lv_uuid'] == volume['uuid'])
                number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
                assert re.fullmatch('[0-9]+:[0-9]+', number)
                paths = [l.split()[4] for l in mounts.splitlines() if l.split()[2] == number]
                check('independent target ' + str(index) + ' mounts automatically', paths == [volume['mountPoint']])
                names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
                assert len(names) == 1
                path = paths[0] + ('/f4c-peer' if index == 0 else '/f4c-new-peer')
                check('independent data ' + str(index) + ' and filesystem UUID retained', 'UUID="' + volume['fsUUID'] + '"' in m.remote('block info /dev/' + names[0]) and m.remote('sha256sum ' + shlex.quote(path)).split()[0] == outcome['independentData'][index]['fileSHA256'] and m.remote('stat -c %i:%h:%a:%u:%g ' + shlex.quote(path)).strip() == data['independentFileStats'][index])
            r['points'] = points()
            check('original physical points retain their qualified compatibility state at later boot', True)
            r['controlProof'] = controls()
            check('config control points ROM marker and both task histories byte-stable', r['controlProof'] == prior['controlProof'])
            if a.commit:
                check('no ordinary boot base rewrite of the new upper sentinel', m.remote('test ! -e /overlay/upper' + sentinel + ' && echo absent').strip() == 'absent')
            r['status'] = 'passed-ordinary-boot-without-commit-replay' if a.commit else 'passed-ordinary-boot-without-reset-replay'
            save()
    except BaseException as exc:
        r['status'], r['error'] = 'stopped-preserve-original-boot-and-task', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rebootRequests': r['rebootRequests'], 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
