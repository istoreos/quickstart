#!/usr/bin/env python3
"""Prepare two real points, >RAM differences and independent data in the new VM."""
import argparse
import hashlib
import importlib.util
import json
import subprocess
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--enabled', type=Path, default=Path('docs/product/storage-production-20261130/M4/points/interrupt-enable-outcome-r1/review.json'))
    parser.add_argument('--fixture', type=Path, default=Path('docs/product/storage-production-20261130/M4/points/interrupt-raw-prepare-r1/fixture.json'))
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    enabled = json.loads(args.enabled.read_text())
    fixture = json.loads(args.fixture.read_text())
    assert enabled['status'] == 'passed-actual-v2-root-enable'
    boot, root = enabled['bootId'], enabled['root']
    assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT', boot]
    m.create(boot)
    report = {'status': 'preparing-new-owned-files-and-points', 'bootId': boot, 'root': root, 'tasks': [], 'checks': [], 'restoreApplyPosts': 0, 'bulkBytes': 1152 * 1024 * 1024}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def long_read_or_owned_fixture(command):
        result = subprocess.run(m.SSH + [command], stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=240)
        assert result.returncode == 0, 'owned fixture command failed: ' + result.stderr.decode()[:300]
        return result.stdout.decode()

    def action(path, apply_path, draft, key):
        if args.attempt != 1:
            key = key.removesuffix('-r1') + '-r' + str(args.attempt)
        check('unused key ' + key, m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        receipt = {'key': key, 'state': 'preflight', 'applyCount': 0}
        report['tasks'].append(receipt)
        save()
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api(path, draft)
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        receipt['state'], receipt['applyCount'] = 'acceptance-unknown-original-key-only', 1
        save()
        task = m.api(apply_path, {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'idempotencyKey': key, 'acknowledged': True})
        receipt['id'] = task['id']
        save()
        deadline = time.monotonic() + 180
        while task['state'] in ['queued', 'running'] and time.monotonic() < deadline:
            time.sleep(1)
            task = m.api('task/?id=' + task['id'])
        receipt['state'], receipt['steps'] = task['state'], task['steps']
        save()
        assert task['state'] == 'succeeded', task.get('error')
        return task

    try:
        status = m.api('sandbox/')
        check('actual new original LV root with enough space', status['state'] == 'running' and status['current']['lvUuid'] == root['volume']['uuid'] and status['current']['uuid'] == root['volume']['fsUUID'] and int(status['current']['capacity']['availableBytes']) > report['bulkBytes'] + 128 * 1024 * 1024)
        check('no existing points or restore intent', m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-points.json && test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent').strip() == 'absent')
        peer = action('lvm/plans/', 'layout/apply/', {'operations': [{'kind': 'initialize-system-volume', 'resourceId': fixture['otherResourceId'], 'initialization': 'mount', 'mountPoint': '/mnt/f3h-independent', 'autoMount': True}]}, 'f3h-peer-initialize-20261201-r1')
        report['peerTaskId'] = peer['id']
        m.remote('test ! -e /mnt/f3h-independent/f3h-independent && test ! -e /root/qs-f3h-version && test ! -e /root/qs-f3h-bulk && printf %s independent-f3h-preserved > /mnt/f3h-independent/f3h-independent && chmod 640 /mnt/f3h-independent/f3h-independent && printf %s version-a > /root/qs-f3h-version && chmod 640 /root/qs-f3h-version')
        report['phase'] = 'writing-new-owned-random-file-before-point-a'
        save()
        long_read_or_owned_fixture('dd if=/dev/urandom of=/root/qs-f3h-bulk bs=1048576 count=1152 conv=fsync && chmod 640 /root/qs-f3h-bulk')
        report['bulkASHA256'] = long_read_or_owned_fixture('sha256sum /root/qs-f3h-bulk').split()[0]
        for label in ['a', 'b']:
            if label == 'b':
                report['phase'] = 'changing-only-owned-file-before-point-b'
                save()
                long_read_or_owned_fixture('dd if=/dev/zero of=/root/qs-f3h-bulk bs=1048576 count=1152 conv=notrunc,fsync && printf %s version-b > /root/qs-f3h-version && sync')
            task = action('sandbox/points/plans/', 'sandbox/points/apply/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'F3h 中断验证 ' + label.upper()}, 'f3h-point-' + label + '-20261201-r1')
            report['point' + label.upper()] = task['response']['point']
            check('point ' + label + ' filesystem-consistent', task['response']['point']['consistency'] == 'filesystem')
        m.remote('printf %s before-interrupt > /root/qs-f3h-version && sync')
        records = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        report['pointRecords'] = records
        check('two points have their own immutable runtime proof', len(records['records']) == 2 and all(p['point']['state'] == 'available' and p['runtime']['protocol'] == 'quickstart-root-runtime-v1' and p['runtime']['backendSHA256'] == 'e7e00f222bd509de5f85cb693f548db9ba58e77c17656df55c9c7985430c990d' for p in records['records']))
        report['bulkBeforeSHA256'] = long_read_or_owned_fixture('sha256sum /root/qs-f3h-bulk').split()[0]
        check('original and changed 1152 MiB file hashes differ', report['bulkBeforeSHA256'] != report['bulkASHA256'] and m.remote('stat -c %s:%a:%u:%g /root/qs-f3h-bulk').strip() == str(report['bulkBytes']) + ':640:0:0')
        report['proofBefore'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /root/qs-f3-v2-anchor /mnt/f3h-independent/f3h-independent /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')
        check('original enable task unchanged and independent data preserved', m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == enabled['originalEnableTaskSHA256'] and m.remote('sha256sum /mnt/f3h-independent/f3h-independent').split()[0] == hashlib.sha256(b'independent-f3h-preserved').hexdigest())
        report['nativeMetadata'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        report['status'] = 'passed-two-qualified-points-large-difference-and-peer'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-owned-files-and-original-tasks', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'tasks': len(report['tasks']), 'bulkBytes': report['bulkBytes']}))


if __name__ == '__main__':
    main()
