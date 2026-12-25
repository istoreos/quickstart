#!/usr/bin/env python3
"""Read only the original reset/new boot, keeping data/config acceptance separate."""
import argparse
import hashlib
import importlib.util
import json
import re
import shlex
import subprocess
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--lab', choices=['reset', 'config'], default='reset')
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    request = json.loads(a.request.read_text())
    assert request['applyCount'] == 1
    data = json.loads(Path(request['dataEvidence']).read_text())
    root = request['root']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    r = {'status': 'observing-original-reset-only', 'checks': [], 'taskId': request['expectedTaskId'], 'applyCount': 0, 'rebootRequests': 0, 'independentData': [], 'configurationPreserved': None}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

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
                raise TimeoutError('actual new boot not observed; only query original key')
            time.sleep(2)
        r['bootId'] = boot
        check('new dedicated boot and exact target', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == (['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   '] if a.lab == 'config' else ['QS-M4-RESET-20261201', 'QS-M4-RESET-ROOT    ']))
        m.create(boot)
        until = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == request['expectedTaskId']
            task = found['task']
            if task['state'] in ['failed', 'succeeded', 'interrupted']:
                break
            if time.monotonic() >= until:
                raise TimeoutError('original task not reconciled; never resubmit')
            time.sleep(1)
        r['taskState'], r['response'], r['steps'] = task['state'], task.get('response'), task['steps']
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-maintenance.json'))
        r['intent'] = intent
        save()
        check('one original task verifies prepared same-LV same-FS new boot', task['state'] == 'succeeded' and task['response'] == {'action': 'reset', 'bootId': boot, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID'], 'state': 'running'} and intent['phase'] == 'done' and intent['reset']['phase'] == 'prepared' and intent['reset']['bootId'] == boot and intent['reset']['binding'] == request['resetBinding'] and intent['reset']['progress']['objects'] == intent['reset']['progress']['removedObjects'])
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        r['root'] = actual
        check('stable original root owner pool volume UUID marker and firmware', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['phase'] == 'active' and actual['observedBootId'] == boot)
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        roots = [line.split() for line in mounts.splitlines() if line.split()[4] == '/']
        check('actual managed root uses original external upper and work', len(roots) == 1 and 'upperdir=/ext_overlay/upper' in roots[0][-1].split(',') and 'workdir=/ext_overlay/work' in roots[0][-1].split(','))
        check('base content reappears including deleted lower file', m.remote('sha256sum /root/qs-f4c-root-change /root/qs-f4c-whiteout /root/qs-f4c-base-anchor').splitlines() == [hashlib.sha256(v).hexdigest() + '  ' + path for v, path in [(b'f4c-base-value', '/root/qs-f4c-root-change'), (b'f4c-whiteout-base', '/root/qs-f4c-whiteout'), (b'f4c-base-preserved', '/root/qs-f4c-base-anchor')]])
        check('upper-only hardlink and peer symlink removed without following them', m.remote('test ! -e /root/qs-f4c-root-link && test ! -L /root/qs-f4c-peer-link && echo absent').strip() == 'absent')
        check('upper and work directories retain inode mode and ownership', m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work') == data['directoryProof'])
        check('point records and original freeze base runtime proofs unchanged', json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords'])
        r['controlProof'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard /ext_overlay/.quickstart-root.json')
        check('original journals enable history ROM and marker bytes unchanged', r['controlProof'] == data['controlProof'])
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
        r['nativeMetadata'] = metadata
        check('all original LV UUIDs sizes thin IDs and snapshot origins preserved', identities(metadata) == identities(data['nativeMetadata']))
        r['fstabSHA256'] = m.remote('sha256sum /etc/config/fstab').split()[0]
        r['baseFstabSHA256'] = m.remote('sha256sum /overlay/upper/etc/config/fstab').split()[0]
        r['configurationPreserved'] = r['fstabSHA256'] == data['fstabSHA256']
        r['configurationReturnedToBase'] = r['fstabSHA256'] == data['baseFstabSHA256']
        save()
        # Never remount/reconstruct a disappeared independent mount here. A
        # missing mount is inspected from a read-only copy of its precise LV.
        for index, (volume, name, content) in enumerate([(data['peer'], 'f4c-peer', b'f4c-peer-preserved'), (data['newVolume'], 'f4c-new-peer', b'f4c-new-peer-preserved')]):
            lv = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == volume['uuid'])
            assert lv['lv_name'] == volume['name']
            number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
            paths = [line.split()[4] for line in mounts.splitlines() if line.split()[2] == number]
            dev = '/dev/' + root['pool']['vgName'] + '/' + volume['name']
            assert re.fullmatch('/dev/qs_[a-f0-9]+/[a-zA-Z0-9_]+', dev)
            names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
            assert len(names) == 1
            kernel_dev = '/dev/' + names[0]
            # OpenWrt block info filters literal kernel names; an LVM alias
            # can return empty even when it resolves to the correct block node.
            native_ids = m.remote('stat -Lc %t:%T ' + shlex.quote(dev) + ' ' + shlex.quote(kernel_dev)).splitlines()
            assert len(native_ids) == 2 and native_ids[0] == native_ids[1]
            check('independent filesystem ' + str(index) + ' UUID retained', 'UUID="' + volume['fsUUID'] + '"' in m.remote('block info ' + shlex.quote(kernel_dev)))
            item = {'volumeId': volume['id'], 'lvUuid': volume['uuid'], 'fsUuid': volume['fsUUID'], 'configuredTargetBefore': volume['mountPoint'], 'actualMounts': paths}
            if paths:
                assert len(paths) == 1 and paths[0] in ['/mnt/f4c-before', '/mnt/f4c-after', '/mnt/f4c-new']
                path = paths[0] + '/' + name
                item['fileSHA256'] = m.remote('sha256sum ' + shlex.quote(path)).split()[0]
                item['fileStat'] = m.remote('stat -c %i:%h:%a:%u:%g ' + shlex.quote(path)).strip()
                check('independent file ' + str(index) + ' content inode links and permissions preserved', item['fileSHA256'] == hashlib.sha256(content).hexdigest() and item['fileStat'] == data['independentFileStats'][index])
            else:
                copy_dir = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-reset-independent-readonly-20261201')
                copy_dir.mkdir(mode=0o700, exist_ok=True)
                copy = copy_dir / (volume['id'] + '.ext4')
                with copy.open('xb') as f:
                    subprocess.run(m.SSH + ['dd if=' + shlex.quote(kernel_dev) + ' bs=1048576'], stdout=f, stderr=subprocess.PIPE, check=True, timeout=90)
                assert copy.stat().st_size == int(volume['reservationBytes'])
                copy.chmod(0o400)
                raw = subprocess.check_output(['debugfs', '-R', 'cat /' + name, str(copy)], stderr=subprocess.PIPE)
                stat = subprocess.check_output(['debugfs', '-R', 'stat /' + name, str(copy)], stderr=subprocess.PIPE, text=True)
                item['readonlyCopySHA256'] = hashlib.sha256(copy.read_bytes()).hexdigest()
                item['fileSHA256'] = hashlib.sha256(raw).hexdigest()
                item['debugfsStat'] = stat
                inode, links, mode, uid, gid = data['independentFileStats'][index].split(':')
                check('unmounted independent file ' + str(index) + ' read-only copy proves unchanged bytes inode links and permissions', raw == content and re.search(r'Inode:\s*' + inode + r'\b', stat) and re.search(r'Mode:\s*0' + mode + r'\b', stat) and re.search(r'User:\s*' + uid + r'\s+Group:\s*' + gid + r'\b', stat) and re.search(r'Links:\s*' + links + r'\b', stat))
            r['independentData'].append(item)
            save()
        if a.lab == 'config':
            check('mount configuration and both automatic targets preserved', r['configurationPreserved'] and r['configurationReturnedToBase'] and all(v['actualMounts'] == [v['configuredTargetBefore']] for v in r['independentData']))
        r['status'] = 'passed-native-reset-and-data-config-decision-required' if not r['configurationPreserved'] else 'passed-native-reset-data-and-config'
        save()
    except BaseException as exc:
        r['status'], r['error'] = 'stopped-preserve-original-reset-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'taskId': r['taskId'], 'configurationPreserved': r['configurationPreserved'], 'applyCount': 0}))


if __name__ == '__main__':
    main()
