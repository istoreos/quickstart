#!/usr/bin/env python3
"""Owned maintenance VM fixtures, with each real API operation submitted once."""
import argparse
import hashlib
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--fixture', type=Path, required=True)
    parser.add_argument('--phase', choices=['base', 'running'], required=True)
    parser.add_argument('--enabled', type=Path)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    fixture = json.loads(args.fixture.read_text())
    assert fixture['status'] == 'passed'
    enabled = json.loads(args.enabled.read_text()) if args.enabled else None
    assert args.phase == 'base' or enabled and enabled['status'] == 'passed-actual-v2-root-enable'
    boot = fixture['boot'] if args.phase == 'base' else enabled['bootId']
    report = {'status': 'preparing-owned-maintenance-fixture', 'phase': args.phase, 'bootId': boot, 'tasks': [], 'checks': [], 'maintenanceApplyPosts': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', boot]

    def action(path, apply_path, draft, key):
        fence()
        assert m.api('task-by-key/?key=' + key)['state'] == 'not-found', 'query existing task; never replay fixture'
        receipt = {'key': key, 'applyCount': 0, 'state': 'preflight'}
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
        fence()
        receipt['applyCount'], receipt['state'] = 1, 'acceptance-unknown-query-original-key-only'
        save()
        task = m.api(apply_path, {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': key})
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
        fence()
        m.create(boot)
        if args.phase == 'base':
            check('no association or maintenance before first enable', m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent')
            peer = action('lvm/plans/', 'layout/apply/', {'operations': [{'kind': 'initialize-system-volume', 'resourceId': fixture['otherResourceId'], 'initialization': 'mount', 'mountPoint': '/mnt/f4a-independent', 'autoMount': True}]}, 'f4a-peer-initialize-20261201-r1')
            report['peerTaskId'] = peer['id']
            fence()
            m.remote('test ! -e /mnt/f4a-independent/f4a-peer && test ! -e /root/qs-f4a-root-data && printf %s f4a-independent-preserved > /mnt/f4a-independent/f4a-peer && chmod 640 /mnt/f4a-independent/f4a-peer && printf %s f4a-base-copy > /root/qs-f4a-root-data && chmod 640 /root/qs-f4a-root-data && sync')
            check('independent data initialized before either root view', m.remote('sha256sum /mnt/f4a-independent/f4a-peer').split()[0] == hashlib.sha256(b'f4a-independent-preserved').hexdigest())
            report['baseFileSHA256'] = m.remote('sha256sum /root/qs-f4a-root-data').split()[0]
            report['fstabSHA256'] = m.remote('sha256sum /etc/config/fstab').split()[0]
            report['registry'] = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json'))
            check('peer UUID mount target enabled in base configuration', '/mnt/f4a-independent' in m.remote('cat /etc/config/fstab'))
        else:
            root = enabled['root']
            check('actual original managed root', m.api('sandbox/')['current']['lvUuid'] == root['volume']['uuid'])
            check('base file and independent data copied and preserved', m.remote('sha256sum /root/qs-f4a-root-data').split()[0] == hashlib.sha256(b'f4a-base-copy').hexdigest() and m.remote('sha256sum /mnt/f4a-independent/f4a-peer').split()[0] == hashlib.sha256(b'f4a-independent-preserved').hexdigest())
            check('no existing point or maintenance intent', m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-points.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent')
            fence()
            m.remote('test ! -e /root/qs-f4a-root-link && printf %s f4a-point-a > /root/qs-f4a-root-data && ln /root/qs-f4a-root-data /root/qs-f4a-root-link && sync')
            for label in ['A', 'B']:
                if label == 'B':
                    fence()
                    m.remote('printf %s f4a-point-b > /root/qs-f4a-root-data && sync')
                task = action('sandbox/points/plans/', 'sandbox/points/apply/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'F4a 维护前 ' + label}, 'f4a-point-' + label.lower() + '-20261201-r1')
                report['point' + label] = task['response']['point']
                check('point ' + label + ' consistency', task['response']['point']['consistency'] == 'filesystem')
            fence()
            m.remote('printf %s f4a-running-preserved > /root/qs-f4a-root-data && sync')
            report['root'] = root
            report['pointRecords'] = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
            check('two distinct retained points', len(report['pointRecords']['records']) == 2 and len({r['point']['id'] for r in report['pointRecords']['records']}) == 2)
            report['nativeMetadata'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
            report['fileProof'] = m.remote('sha256sum /root/qs-f4a-root-data /root/qs-f4a-root-link /mnt/f4a-independent/f4a-peer; stat -c %i:%h:%a:%u:%g /ext_overlay/upper/root/qs-f4a-root-data /ext_overlay/upper/root/qs-f4a-root-link')
            report['controlProof'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')
            check('original enable history not rewritten', m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == enabled['originalEnableTaskSHA256'])
        report['status'] = 'passed-maintenance-' + args.phase + '-data-fixture'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-resource-and-task', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'tasks': len(report['tasks'])}))


if __name__ == '__main__':
    main()
