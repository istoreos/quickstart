#!/usr/bin/env python3
"""Observe the original partial reset and one later ordinary boot; never mount it."""
import argparse
import gzip
import hashlib
import importlib.util
import json
import re
import shutil
import subprocess
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--phase', choices=['observe', 'reboot-request', 'later-observe'], required=True)
    p.add_argument('--previous', type=Path)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    request = json.loads(a.request.read_text())
    assert request['resetApplyCount'] == 1 and request['testFirmwareOnly'] is True
    data = json.loads(Path(request['dataEvidence']).read_text())
    assert data['partialFiles']['count'] == 4096 and data['lab'] == 'partial'
    root = data['root']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '24972'
    prior = json.loads(a.previous.read_text()) if a.previous else None
    r = {'status': 'observing-original-partial-reset', 'phase': a.phase, 'checks': [], 'taskId': request['expectedTaskId'], 'resetApplyCount': 0, 'rebootRequests': 0, 'rootMountsByVerifier': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def load(name):
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/' + name))

    def controls():
        paths = ['root-maintenance.json', 'root-points.json', 'system-volumes.json', 'tasks/' + root['taskId'] + '.json', 'tasks/' + request['expectedTaskId'] + '.json', 'qs-reset-partial-writing.json', 'qs-reset-partial-kill.txt']
        return m.remote('sha256sum ' + ' '.join('/overlay/upper/etc/quickstart/storage/' + v for v in paths))

    def native_root():
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid,lv_kernel_major,lv_kernel_minor'))
        lv = next(v for g in metadata['report'] for v in g['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        assert lv['vg_uuid'] == root['pool']['vgUUID'] and lv['lv_name'] == root['volume']['name'] and int(lv['lv_size']) == int(root['volume']['reservationBytes'])
        number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
        assert re.fullmatch('[0-9]+:[0-9]+', number)
        names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
        assert len(names) == 1
        mounts = m.remote('cat /proc/self/mountinfo')
        assert not any(l.split()[2] == number or l.split()[4] in ['/ext_overlay', '/tmp/extroot/overlay'] for l in mounts.splitlines()), 'partial root must never be mounted by verification'
        (a.out / 'mountinfo.txt').write_text(mounts)
        return '/dev/' + names[0], metadata, mounts

    def raw_sha(dev):
        result = subprocess.run(m.SSH + ['sha256sum ' + dev], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, check=True, timeout=180)
        value = result.stdout.split()[0]
        assert re.fullmatch('[a-f0-9]{64}', value)
        return value

    try:
        if a.phase == 'reboot-request':
            assert prior and prior['status'] == 'passed-real-partial-unlink-isolation'
            boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
            check('same already verified partial-result boot', boot == prior['bootId'])
            dev, _, _ = native_root()
            check('unmounted partial root bytes remain stable before ordinary reboot', raw_sha(dev) == prior['rootReadonlyCopySHA256'] and controls() == prior['controlProof'])
            r['beforeBootId'], r['rootReadonlyCopySHA256'], r['controlProof'] = boot, prior['rootReadonlyCopySHA256'], prior['controlProof']
            r['status'], r['rebootRequests'] = 'ordinary-reboot-request-recorded-observe-only', 1
            save()
            try:
                m.remote('reboot')
            except RuntimeError as exc:
                r['transport'] = str(exc)
                save()
            print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rebootRequests': 1}))
            return
        if a.phase == 'later-observe':
            assert prior and prior['rebootRequests'] == 1 and prior['status'] == 'ordinary-reboot-request-recorded-observe-only'
            before = prior['beforeBootId']
        else:
            before = data['bootId']
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != before:
                    break
            except RuntimeError:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('actual new boot not observed; do not retry reset/reboot')
            time.sleep(2)
        r['bootId'] = boot
        check('new boot on the exact dedicated partial-test VM', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   '])
        m.create(boot)
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == request['expectedTaskId']
            task = found['task']
            if task['state'] in ['failed', 'succeeded', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original partial task not reconciled')
            time.sleep(1)
        intent, writing = [load(v) for v in ['root-maintenance.json', 'qs-reset-partial-writing.json']]
        killed = m.remote('cat /overlay/upper/etc/quickstart/storage/qs-reset-partial-kill.txt').splitlines()
        r['intent'], r['writingEvidence'], r['killEvidence'], r['steps'], r['response'] = intent, writing, killed, task['steps'], task.get('response')
        save()
        check('original task fails with durable writing retained, never prepared', task['state'] == 'failed' and intent['phase'] == 'failed' and intent['reset']['phase'] == 'writing' and intent['reset'] == writing['reset'] and writing['phase'] == 'armed' and writing['taskId'] == task['id'] and intent['reset']['progress']['objects'] >= 4096 and intent['reset']['progress']['removedObjects'] == 0)
        dm_uuid = 'LVM-' + (root['pool']['vgUUID'] + root['volume']['uuid']).replace('-', '')
        check('partial injection proof binds original task root and two distinct sampled leaves', len(killed) == 7 and killed[0] == intent['reset']['bootId'] and killed[1] == task['id'] and killed[2] == dm_uuid and int(killed[4]) == intent['reset']['progress']['objects'] and re.fullmatch('f[0-9]{6}', killed[5]) and re.fullmatch('f[0-9]{6}', killed[6]) and killed[5] != killed[6])
        check('original RootStore remains completely unchanged', json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root)
        status = m.api('sandbox/')
        r['sandbox'] = status
        check('actual base fallback pauses all sandbox modifications', status['readState'] == 'fresh' and status['state'] == 'unknown' and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['maintenance']['taskId'] == task['id'] and status['maintenance']['taskState'] == 'failed' and bool(status['enableReason']) and bool(status['resumeReason']) and bool(status['resetReason']))
        check('original points registry and enable history remain unchanged', load('root-points.json') == data['pointRecords'] and load('system-volumes.json') == data['registry'] and m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == data['controlProof'].splitlines()[2].split()[0])
        dev, metadata, mounts = native_root()
        identities = lambda doc: {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for g in doc['report'] for v in g['lv'] if v['vg_uuid'] == root['pool']['vgUUID']}
        check('all LV UUIDs thin IDs snapshot origins and root filesystem UUID held', identities(metadata) == identities(data['nativeMetadata']) and 'UUID="' + root['volume']['fsUUID'] + '"' in m.remote('block info ' + dev))
        for i, (v, name, payload) in enumerate([(data['peer'], 'f4c-peer', b'f4c-peer-preserved'), (data['newVolume'], 'f4c-new-peer', b'f4c-new-peer-preserved')]):
            lv = next(vv for g in metadata['report'] for vv in g['lv'] if vv['lv_uuid'] == v['uuid'])
            paths = [l.split()[4] for l in mounts.splitlines() if l.split()[2] == lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']]
            check('independent mount and file ' + str(i) + ' retained', paths == [v['mountPoint']] and m.remote('sha256sum ' + v['mountPoint'] + '/' + name).split()[0] == hashlib.sha256(payload).hexdigest() and m.remote('stat -c %i:%h:%a:%u:%g ' + v['mountPoint'] + '/' + name).strip() == data['independentFileStats'][i])
        if a.phase == 'observe':
            private = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-partial-readonly-r' + str(a.attempt) + '-20261202')
            private.mkdir(mode=0o700, exist_ok=False)
            archive, copy = private / 'root.ext4.gz', private / 'root.ext4'
            with archive.open('xb') as f:
                archive.chmod(0o600)
                subprocess.run(m.SSH + ['gzip -c ' + dev], stdout=f, stderr=subprocess.PIPE, check=True, timeout=240)
            with gzip.open(archive, 'rb') as src, copy.open('xb') as dst:
                copy.chmod(0o600)
                shutil.copyfileobj(src, dst, 1024*1024)
            assert copy.stat().st_size == int(root['volume']['reservationBytes'])
            archive.chmod(0o400)
            copy.chmod(0o400)
            with copy.open('rb') as f:
                r['rootReadonlyCopySHA256'] = hashlib.file_digest(f, 'sha256').hexdigest()
            r['rootReadonlyCopyBytes'] = copy.stat().st_size
            # debugfs defaults to read-only. Check an actual missing and an
            # actual surviving leaf, not the journal's initial removed=0.
            missing = subprocess.run(['debugfs', '-R', 'stat /upper/root/qs-reset-partial-files/' + killed[5], str(copy)], capture_output=True, text=True, check=False)
            retained = subprocess.check_output(['debugfs', '-R', 'cat /upper/root/qs-reset-partial-files/' + killed[6], str(copy)], stderr=subprocess.PIPE)
            r['deletedLeafReadback'] = missing.stderr.strip()
            check('read-only copy proves durable actual partial deletion', 'File not found' in missing.stderr and retained == b'qs-partial-delete-sentinel')
            marker = subprocess.check_output(['debugfs', '-R', 'cat /.quickstart-root.json', str(copy)], stderr=subprocess.PIPE)
            check('original root marker preserved outside upper/work', hashlib.sha256(marker).hexdigest() == data['controlProof'].splitlines()[-1].split()[0])
            check('native test wrapper reports interruption in original kernel log', 'QS-RESET-PARTIAL:' in m.remote('dmesg'))
        else:
            r['rootReadonlyCopySHA256'] = raw_sha(dev)
            check('later boot neither mounts nor modifies partial root bytes', r['rootReadonlyCopySHA256'] == prior['rootReadonlyCopySHA256'])
            check('terminal task intent points registry and proof bytes never replayed', controls() == prior['controlProof'])
        r['controlProof'] = controls()
        r['status'] = 'passed-real-partial-unlink-isolation' if a.phase == 'observe' else 'passed-later-base-boot-without-partial-root-replay'
        save()
    except BaseException as exc:
        r['status'], r['error'] = 'stopped-preserve-original-partial-reset-and-volume', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rootMountsByVerifier': 0, 'resetApplyCount': 0, 'rebootRequests': r['rebootRequests']}))


if __name__ == '__main__':
    main()
