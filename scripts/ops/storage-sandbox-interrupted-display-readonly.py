#!/usr/bin/env python3
"""Observe the existing R3 interrupted task across a display-only deployment."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--phase', choices=['before', 'after'], required=True)
    args = parser.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    evidence = Path('docs/product/storage-production-20261130/M4/points')
    accepted = json.loads((evidence / 'root-interrupt-http-r3/review.json').read_text())
    outcome = json.loads((evidence / 'root-interrupt-readonly-extra1/verified/outcome.json').read_text())
    root, task_id, boot = accepted['root'], accepted['expectedTaskId'], outcome['bootId']
    target = args.out / (args.phase + '-deployment-readonly.json')
    assert not target.exists(), 'preserve evidence; never overwrite or redeploy implicitly'
    report = {'status': 'checking', 'checks': [], 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0, 'partialRootMountRequests': 0}

    def save():
        target.write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    try:
        check('same dedicated VM source and original fallback boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT', boot])
        report['task'] = m.api('task-by-key/?key=' + accepted['key'])['task']
        # The raw task file digest below proves full immutability. Do not copy
        # even expired plan capabilities into a durable review artifact.
        report['task']['plan'].pop('signature', None)
        check('same failed original task retains interrupted/not-started result', report['task']['id'] == task_id and report['task']['state'] == 'failed' and report['task']['response'] == outcome['response'])
        report['statusView'] = m.api('sandbox/')
        status = report['statusView']
        check('actual base and interrupted original association remain protected', status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['restoration']['taskId'] == task_id and status['restoration']['phase'] == 'interrupted' and status['enableReason'].startswith('ROOT_RESTORE_PENDING:') and status['resumeReason'].startswith('ROOT_RESTORE_PENDING:'))
        report['proof'] = m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /root/qs-f3-v2-anchor /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js')
        metadata = json.loads(m.remote('lvs --reportformat json -o lv_uuid,lv_kernel_major,lv_kernel_minor ' + root['pool']['vgName']))
        origin = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        number = origin['lv_kernel_major'] + ':' + origin['lv_kernel_minor']
        check('partial origin not mounted at any path', not any(line.split()[2] == number for line in m.remote('cat /proc/self/mountinfo').splitlines()))
        report['backendSHA256'] = m.remote('sha256sum /usr/sbin/quickstart').split()[0]
        report['points'] = m.api('sandbox/points/')
        if args.phase == 'after':
            before = json.loads((args.out / 'before-deployment-readonly.json').read_text())
            check('deployment changed only candidate bytes, not original task or protected state', report['proof'] == before['proof'] and report['task'] == before['task'] and report['backendSHA256'] != before['backendSHA256'])
            expected = {p['point']['id'] for p in outcome['pointRecords']['records']}
            deadline = time.monotonic() + 90
            while report['points'].get('readState') != 'fresh' and time.monotonic() < deadline:
                time.sleep(1)
                report['points'] = m.api('sandbox/points/')
            points = report['points']
            check('fresh journal projection shows all original point identities without old display cache', points['readState'] == 'fresh' and not points['partial'] and {p['id'] for p in points['points']} == expected)
            check('all retained points remain unknown with original names and no recovery authority', all(p['state'] == 'unknown' and p['reason'].startswith('ROOT_RESTORE_PENDING:') and p['name'] == next(r['point']['name'] for r in outcome['pointRecords']['records'] if r['point']['id'] == p['id']) for p in points['points']))
            check('all display source mutations remain blocked', len(points['sources']) == 1 and bool(points['sources'][0]['reason']) and all(points['sources'][0]['blockedActions'].get(a) for a in ['create', 'delete', 'restore', 'cleanup', 'clone', 'inspect', 'backup']))
            for kind in ['enable', 'resume']:
                try:
                    m.api('sandbox/plans/', {'kind': kind, 'resourceId': 'lv:' + root['volume']['uuid']})
                except RuntimeError as exc:
                    check(kind + ' preflight still refuses interrupted partial root', 'ROOT_RESTORE_PENDING' in str(exc))
                else:
                    raise AssertionError(kind + ' unexpectedly eligible')
        report['status'] = 'passed-' + args.phase + '-display-deployment-readonly'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-task-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'restoreApplyPosts': 0, 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
