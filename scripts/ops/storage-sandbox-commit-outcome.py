#!/usr/bin/env python3
"""Observe one original commit task and actual boot; never apply or repair."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import subprocess
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--request', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    request = json.loads(args.request.read_text())
    assert request['action'] == 'commit' and request['applyCount'] == 1
    data = json.loads(Path(request['dataEvidence']).read_text())
    assert data['status'] == 'passed-commit-running-data'
    root = request['root']
    assert root == data['root'] and request['beforeBootId'] == data['bootId']
    assert request['expectedTaskId'] == hashlib.sha256(json.dumps(request['key'], separators=(',', ':')).encode()).hexdigest()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    args.out.mkdir(exist_ok=False)
    report = {'status': 'observing-original-commit-only', 'checks': [], 'taskId': request['expectedTaskId'], 'applyCount': 0, 'rebootRequests': 0, 'independentData': []}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def read(path):
        return json.loads(m.remote('cat ' + shlex.quote(path)))

    def identities(metadata):
        return {v['lv_uuid']: {k: v[k] for k in ['origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in metadata['report'] for v in group['lv']}

    try:
        until = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != request['beforeBootId']:
                    break
            except Exception:
                pass
            if time.monotonic() >= until:
                raise TimeoutError('new boot not observed; preserve original task without replay')
            time.sleep(2)
        report['bootId'] = boot
        check('new dedicated kernel boot and exact original target', m.remote('cat /sys/class/dmi/id/product_serial\ncat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   '])
        m.create(boot)
        until = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == request['expectedTaskId']
            task = found['task']
            if task['state'] in ['succeeded', 'failed', 'interrupted']:
                break
            if time.monotonic() >= until:
                raise TimeoutError('original commit not reconciled; no resubmission')
            time.sleep(1)
        intent = read('/overlay/upper/etc/quickstart/storage/root-maintenance.json')
        report.update(taskState=task['state'], response=task.get('response'), steps=task['steps'], intent=intent)
        save()
        commit = intent['commit']
        progress, cleanup = commit.get('progress', {}), commit.get('cleanup', {})
        result_base = progress.get('resultBase', {})
        check('one original task completes only after verified base and complete cleanup', task['state'] == 'succeeded' and intent['phase'] == 'done' and commit['phase'] == 'prepared' and commit['bootId'] == boot and commit['binding'] == request['commitBinding'] and progress['objects'] > 0 and progress['verifiedObjects'] == progress['objects'] and cleanup['removedObjects'] == cleanup['objects'])
        check('actual new base differs from original and belongs to same firmware and UUID', re.fullmatch('[a-f0-9]{64}', result_base['digest']) and result_base['digest'] != request['commitBinding']['base']['digest'] and result_base['firmwareId'] == root['firmwareId'] and result_base['baseUuid'] == root['baseUuid'])
        check('original task result binds actual boot same root filesystem and new base', task['response'] == {'action': 'commit', 'bootId': boot, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID'], 'state': 'running', 'baseDigest': result_base['digest']})
        actual = read('/overlay/upper/etc/quickstart/sandbox/root.json')
        check('stable original root owner LV UUID FS UUID and firmware', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['phase'] == 'active' and actual['observedBootId'] == boot)
        report['root'] = actual
        mounts = m.remote('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts)
        roots = [line.split() for line in mounts.splitlines() if line.split()[4] == '/']
        backing = [line.split() for line in mounts.splitlines() if line.split()[4] == '/ext_overlay']
        check('actual root uses original complete writable LV upper and work', len(roots) == 1 and 'upperdir=/ext_overlay/upper' in roots[0][-1].split(',') and 'workdir=/ext_overlay/work' in roots[0][-1].split(',') and len(backing) == 1 and backing[0][3] == '/' and backing[0][backing[0].index('-') + 1] == 'ext4' and 'rw' in backing[0][5].split(','))
        check('original upper and work top inodes mode and ownership preserved', m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work') == data['directoryProof'])
        marker = read('/ext_overlay/.quickstart-root.json')
        check('original volume marker retained and partial-operation fence absent', marker['lvUuid'] == root['volume']['uuid'] and marker['vgUuid'] == root['pool']['vgUUID'] and marker['fsUuid'] == root['volume']['fsUUID'] and m.remote('test ! -e /ext_overlay/.quickstart-root-commit.json && echo absent').strip() == 'absent')
        generation = read('/overlay/upper/etc/quickstart/storage/root-base-generation.json')
        report['generation'] = generation
        check('independent committed base generation names original maintenance and root tasks', generation['version'] == 1 and generation['kind'] == 'commit' and generation['taskId'] == request['expectedTaskId'] and generation['rootTaskId'] == root['taskId'] and generation['firmwareId'] == root['firmwareId'] and generation['baseUuid'] == root['baseUuid'] and re.fullmatch('[a-f0-9]{64}', generation['treeSHA256']))
        until = time.monotonic() + 60
        while True:
            sampled = subprocess.run(m.SSH + ['/rom/usr/libexec/quickstart-storage-guard root-sandbox-base-proof'], capture_output=True, text=True, timeout=65)
            if sampled.returncode == 0:
                break
            if 'STORAGE_BUSY:' not in sampled.stderr or time.monotonic() >= until:
                raise RuntimeError('immutable base read-only proof rejected: ' + sampled.stderr[:400])
            time.sleep(1)
        actual_basis = json.loads(sampled.stdout)
        report['actualBaseProof'] = actual_basis
        check('immutable read-only sampler independently confirms the actual new base', actual_basis == result_base)
        expected_hash = hashlib.sha256(b'f4c-running-change').hexdigest()
        for view in ['', '/overlay/upper']:
            check(('current' if not view else 'actual base') + ' file and hardlink content preserved', all(x.split()[0] == expected_hash for x in m.remote('sha256sum ' + view + '/root/qs-f4c-root-change ' + view + '/root/qs-f4c-root-link').splitlines()))
            stats = m.remote('stat -c %i:%h:%a:%u:%g ' + view + '/root/qs-f4c-root-change ' + view + '/root/qs-f4c-root-link').splitlines()
            check(('current' if not view else 'actual base') + ' hardlink graph mode and owner retained', len(stats) == 2 and stats[0] == stats[1] and stats[0].endswith(':2:640:0:0'))
        check('whiteout retains deleted lower file semantics', m.remote('test ! -e /root/qs-f4c-whiteout && test -c /overlay/upper/root/qs-f4c-whiteout && stat -c %t:%T /overlay/upper/root/qs-f4c-whiteout').strip() == '0:0')
        check('peer symlink copied without following and old base anchor retained', m.remote('readlink /root/qs-f4c-peer-link').strip() == '/mnt/f4c-new/f4c-new-peer' and m.remote('sha256sum /root/qs-f4c-base-anchor').split()[0] == hashlib.sha256(b'f4c-base-preserved').hexdigest())
        check('original point records including old base and runtime proofs unchanged', read('/overlay/upper/etc/quickstart/storage/root-points.json') == data['pointRecords'])
        controls = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard /ext_overlay/.quickstart-root.json')
        report['controlProof'] = controls
        check('registry original enable task ROM and marker bytes unchanged', controls == data['controlProof'])
        archive_proof = json.loads(Path('docs/product/storage-production-20261130/M4/maintenance-commit/d3-system-fixture-extra1-proof.json').read_text())
        archive_state = m.remote('''set -eu
set -o pipefail
test -d /overlay/.qs-lab-preserved-docker && test ! -L /overlay/.qs-lab-preserved-docker
stat -c %i /overlay/.qs-lab-preserved-docker
cd /overlay/.qs-lab-preserved-docker
tar -cf - . | sha256sum | cut -d ' ' -f 1
find . -xdev -exec stat -c '%i:%h:%f:%u:%g:%s:%Y:%n' {} + | sha256sum | cut -d ' ' -f 1
getfattr -R -h -d -m '.*' . 2>/dev/null | sha256sum | cut -d ' ' -f 1
''').splitlines()
        check('lab-only Docker archive outside upper retains original inode files and attributes', archive_state == [archive_proof[k] for k in ['dockerInode', 'dockerTarSHA256', 'dockerStatSHA256', 'dockerAttrsSHA256']])
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
        report['nativeMetadata'] = metadata
        check('all native LV UUIDs sizes thin IDs and snapshot origins unchanged', identities(metadata) == identities(data['nativeMetadata']))
        check('current and actual base fstab both match the confirmed current configuration', all(x.split()[0] == data['fstabSHA256'] for x in m.remote('sha256sum /etc/config/fstab /overlay/upper/etc/config/fstab').splitlines()) and data['fstabSHA256'] != data['baseFstabSHA256'])
        for index, (volume, name, content) in enumerate([(data['peer'], 'f4c-peer', b'f4c-peer-preserved'), (data['newVolume'], 'f4c-new-peer', b'f4c-new-peer-preserved')]):
            lv = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == volume['uuid'])
            number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
            actual_mounts = [line.split()[4] for line in mounts.splitlines() if line.split()[2] == number]
            check('independent mount ' + str(index) + ' actual original volume and configured directory', actual_mounts == [volume['mountPoint']])
            names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
            assert len(names) == 1
            check('independent filesystem ' + str(index) + ' original UUID and data preserved', 'UUID="' + volume['fsUUID'] + '"' in m.remote('block info /dev/' + names[0]) and m.remote('sha256sum ' + shlex.quote(volume['mountPoint'] + '/' + name)).split()[0] == hashlib.sha256(content).hexdigest() and m.remote('stat -c %i:%h:%a:%u:%g ' + shlex.quote(volume['mountPoint'] + '/' + name)).strip() == data['independentFileStats'][index])
            report['independentData'].append({'volumeId': volume['id'], 'lvUuid': volume['uuid'], 'fsUuid': volume['fsUUID'], 'actualMounts': actual_mounts, 'fileSHA256': hashlib.sha256(content).hexdigest()})
        status = m.api('sandbox/')
        check('fresh production status confirms same original root and done commit', status['readState'] == 'fresh' and status['state'] == 'running' and status['association']['taskId'] == root['taskId'] and status['maintenance']['taskId'] == request['expectedTaskId'] and status['maintenance']['phase'] == 'done' and status['maintenance']['commitPhase'] == 'prepared' and status['maintenance']['baseVerified'] is True)
        until = time.monotonic() + 90
        while True:
            points = m.api('sandbox/points/')
            if points['readState'] == 'fresh' and len(points['points']) == 2 and all(p['state'] == 'unknown' and p['reason'].startswith('ROOT_RECOVERY_BASE_CHANGED:') for p in points['points']):
                break
            if time.monotonic() >= until:
                raise TimeoutError('old points must remain visible but incompatible with new base')
            time.sleep(2)
        check('old point IDs retained and cannot restore across the new base', {p['id'] for p in points['points']} == {r['point']['id'] for r in data['pointRecords']['records']})
        report['points'] = points
        report['originalCommitTaskSHA256'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + request['expectedTaskId'] + '.json').split()[0]
        report['status'] = 'passed-native-commit-data-config-and-original-history'
        save()
    except BaseException as exc:
        report.update(status='failed-preserve-original-commit-root-points-and-partial-facts', error=str(exc))
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'applyCount': 0, 'bootId': boot}))


if __name__ == '__main__':
    main()
