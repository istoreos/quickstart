#!/usr/bin/env python3
"""Read-only original-task and unmounted-root evidence after an arm race."""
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
    p.add_argument('--vm-report', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    request = json.loads(a.request.read_text())
    data = json.loads(Path(request['dataEvidence']).read_text())
    root = data['root']
    assert request['resetApplyCount'] == 1
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '24872'
    r = {'status': 'observing-one-after-arm-task', 'checks': [], 'taskId': request['expectedTaskId'], 'resetApplyCount': 0, 'rebootRequests': 0, 'partialRootMounts': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def load(name):
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/' + name))

    try:
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != data['bootId']:
                    break
            except RuntimeError:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('actual new boot not observed; no reset/reboot retry')
            time.sleep(2)
        r['bootId'] = boot
        check('exact new dedicated VM boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   '])
        m.create(boot)
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == request['expectedTaskId']
            task = found['task']
            if task['state'] in ['failed', 'succeeded', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original task not reconciled')
            time.sleep(1)
        r['taskState'], r['response'], r['steps'] = task['state'], task.get('response'), task['steps']
        intent, proof, armed = [load(v) for v in ['root-maintenance.json', 'qs-after-arm-proof.json', 'qs-after-arm-intent.json']]
        r['intent'], r['injectionProof'], r['armedEvidence'] = intent, proof, armed
        save()
        check('injection occurred after the exact original task armed in the old boot', armed['taskId'] == task['id'] and armed['phase'] == 'armed' and armed['reset']['phase'] == 'requested' and proof['taskId'] == task['id'] and proof['bootId'] == data['bootId'] and proof['rootTaskId'] == root['taskId'] and proof['lvUuid'] == root['volume']['uuid'] and proof['fsUuid'] == root['volume']['fsUUID'] and proof['beforeSHA256'] == data['fstabSHA256'] and proof['beforeSHA256'] != proof['afterSHA256'])
        check('native owner rejects before writing or unlink and original task fails', task['state'] == 'failed' and intent['phase'] == 'failed' and intent['reset']['phase'] == 'rejected' and intent['reset']['bootId'] == boot and intent['reset'].get('progress') is None and task['response'] == {'action': 'reset', 'bootId': boot, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID'], 'state': 'failed'})
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        # A rejected reset deliberately retains the entire original RootStore.
        # The new boot belongs to the maintenance result/current observation;
        # inventing a new enable outcome would rewrite the original ownership.
        check('original root owner LV filesystem and base remain reserved', actual == root)
        status = m.api('sandbox/')
        r['sandbox'] = status
        check('actual base fallback exposes only the original maintenance task', status['readState'] == 'fresh' and status['state'] == 'unknown' and status['bootId'] == boot and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['maintenance']['taskId'] == task['id'] and status['maintenance']['taskState'] == 'failed' and bool(status['enableReason']) and bool(status['resumeReason']) and bool(status['resetReason']))
        check('point records registry and original enable bytes retained', load('root-points.json') == data['pointRecords'] and load('system-volumes.json') == data['registry'] and m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == data['controlProof'].splitlines()[2].split()[0])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid,lv_kernel_major,lv_kernel_minor'))
        identities = lambda doc: {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for g in doc['report'] for v in g['lv'] if v['vg_uuid'] == root['pool']['vgUUID']}
        check('all root pool LV UUIDs thin IDs and snapshot origins held', identities(metadata) == identities(data['nativeMetadata']))
        lv = next(v for g in metadata['report'] for v in g['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
        assert re.fullmatch('[0-9]+:[0-9]+', number)
        check('root is unmounted at every path including Stage and ext_overlay', not any(l.split()[2] == number or l.split()[4] in ['/ext_overlay', '/tmp/extroot/overlay'] for l in mounts.splitlines()))
        names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
        assert len(names) == 1
        dev = '/dev/' + names[0]
        check('unmounted original root filesystem UUID held', 'UUID="' + root['volume']['fsUUID'] + '"' in m.remote('block info ' + dev))
        for i, (v, name, content) in enumerate([(data['peer'], 'f4c-peer', b'f4c-peer-preserved'), (data['newVolume'], 'f4c-new-peer', b'f4c-new-peer-preserved')]):
            native = next(vv for g in metadata['report'] for vv in g['lv'] if vv['lv_uuid'] == v['uuid'])
            peer_number = native['lv_kernel_major'] + ':' + native['lv_kernel_minor']
            paths = [l.split()[4] for l in mounts.splitlines() if l.split()[2] == peer_number]
            check('independent mount and file ' + str(i) + ' held', paths == [v['mountPoint']] and m.remote('sha256sum ' + v['mountPoint'] + '/' + name).split()[0] == hashlib.sha256(content).hexdigest() and m.remote('stat -c %i:%h:%a:%u:%g ' + v['mountPoint'] + '/' + name).strip() == data['independentFileStats'][i])
        # Preserve the complete original volume as a private read-only copy.
        # No mount, fsck, journal replay or debugfs write option is used.
        private = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-after-arm-readonly-r1-20261202')
        private.mkdir(mode=0o700, exist_ok=False)
        archive, copy = private / 'root.ext4.gz', private / 'root.ext4'
        with archive.open('xb') as f:
            archive.chmod(0o600)
            subprocess.run(m.SSH + ['gzip -c ' + dev], stdout=f, stderr=subprocess.PIPE, check=True, timeout=240)
        with gzip.open(archive, 'rb') as src, copy.open('xb') as dst:
            copy.chmod(0o600)
            shutil.copyfileobj(src, dst, 1024 * 1024)
        assert copy.stat().st_size == int(root['volume']['reservationBytes'])
        archive.chmod(0o400)
        copy.chmod(0o400)
        with copy.open('rb') as f:
            r['rootReadonlyCopySHA256'] = hashlib.file_digest(f, 'sha256').hexdigest()
        r['rootReadonlyCopyBytes'] = copy.stat().st_size

        def debug(command):
            return subprocess.check_output(['debugfs', '-R', command, str(copy)], stderr=subprocess.PIPE)

        check('original current root files held in unmounted read-only copy', debug('cat /upper/root/qs-f4c-root-change') == b'f4c-running-change' and debug('cat /upper/root/qs-f4c-root-link') == b'f4c-running-change')
        link_stats = [debug('stat /upper/root/' + name).decode() for name in ['qs-f4c-root-change', 'qs-f4c-root-link']]
        check('original root hardlinks and peer symlink held', len({re.search(r'Inode:\s*(\d+)', v).group(1) for v in link_stats}) == 1 and all(re.search(r'Links:\s*2\b', v) for v in link_stats) and '/mnt/f4c-new/f4c-new-peer' in debug('stat /upper/root/qs-f4c-peer-link').decode())
        check('changed config retained only in the original root and marker unchanged', hashlib.sha256(debug('cat /upper/etc/config/fstab')).hexdigest() == proof['afterSHA256'] and hashlib.sha256(debug('cat /.quickstart-root.json')).hexdigest() == data['controlProof'].splitlines()[-1].split()[0] and m.remote('sha256sum /etc/config/fstab').split()[0] == data['baseFstabSHA256'])
        vm = json.loads(a.vm_report.read_text())
        assert vm['sshPort'] == 24872 and vm['webPort'] == 24880
        code = "import sys,pathlib,json; p=pathlib.Path(sys.argv[2]); assert p.name=='m4-config-v4-r3-20261201'; assert pathlib.Path('/proc/'+sys.argv[1]+'/exe').resolve().name=='qemu-system-x86_64'; s=(p/'serial-private.log').read_text(errors='replace'); s=s[s.rfind('Linux version'):]; print(json.dumps([l for l in s.splitlines() if 'ROOT_RESET_MOUNT_CONFIG_CHANGED:' in l]))"
        r['serialConfigRejection'] = json.loads(subprocess.check_output(['sudo', '-n', 'python3', '-c', code, str(vm['pid']), vm['labPath']], text=True))
        # mount_root's inlog writes to /dev/kmsg; console loglevel can omit
        # these messages from serial. Read the original current kernel log.
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot
        errors = [line for line in m.remote('dmesg').splitlines() if 'ROOT_RESET_MOUNT_CONFIG_CHANGED:' in line]
        r['nativeConfigRejection'] = {'source': 'original-current-kernel-log', 'bootId': boot, 'messages': errors}
        check('new immutable boot reports the actual configuration difference gate', bool(errors))
        r['status'] = 'passed-native-after-arm-config-rejection-without-unlink'
        save()
    except BaseException as exc:
        r['status'], r['error'] = 'stopped-preserve-after-arm-original-task-and-volume', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'resetApplyCount': 0, 'partialRootMounts': 0}))


if __name__ == '__main__':
    main()
