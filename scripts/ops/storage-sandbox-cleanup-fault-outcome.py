#!/usr/bin/env python3
"""Observe the original E2 restore only; keep its readonly cleanup blocker."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--prepared', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    accepted = json.loads(args.prepared.read_text())
    assert accepted['status'] == 'accepted-awaiting-real-root-and-readonly-cleanup-blocker' and accepted['restoreApplyPosts'] == 1
    selected, root = accepted['point'], accepted['root']
    report = {'status': 'observing-original-task-only', 'checks': [], 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    try:
        deadline = time.monotonic() + 360
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if boot != accepted['beforeBootId']:
                    m.create(boot)
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('new boot unavailable; preserve original task, never replay')
            time.sleep(2)
        report['bootId'] = boot
        check('same dedicated source with actual new boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-RESTORE-V2-20261201', 'QS-M4-RESTORE-V2-ROO'])
        deadline = time.monotonic() + 180
        while True:
            try:
                found = m.api('task-by-key/?key=' + accepted['key'])
                task = found['task']
                if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('original task not terminal; observation only')
            time.sleep(2)
        report['taskId'], report['taskState'], report['response'] = task['id'], task['state'], task.get('response')
        check('original restore failed only after actual root verified', task['id'] == accepted['expectedTaskId'] and task['state'] == 'failed' and task['response']['restoreState'] == 'verified' and task['response']['cleanupState'] != 'done')
        observation = task['response']['observation']
        check('same actual root LV and filesystem UUID', observation['bootId'] == boot and observation['lvUuid'] == root['volume']['uuid'] and observation['fsUuid'] == root['volume']['fsUUID'])
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
        report['intent'] = intent
        check('copied full readback retained with cleanup pending', intent['phase'] == 'cleanup-pending' and intent['taskId'] == task['id'] and intent['pointId'] == selected['point']['id'] and intent['snapshotUuid'] == selected['snapshotUuid'] and intent['observedBootId'] == boot and intent['writeBootId'] == boot and intent['verifiedBytes'] == int(root['volume']['reservationBytes']))
        check('only owned readonly consumer binds exact boot task and point', m.remote('cat /tmp/qs-f3g-cleanup-blocker.ready').splitlines() == [boot, task['id'], selected['point']['id']])
        mount = m.remote('grep " /tmp/qs-f3g-cleanup-blocker " /proc/self/mountinfo')
        report['blockerMount'] = mount
        check('selected snapshot mounted readonly with no journal replay', ' ro,' in mount and '/dev/qs-f3g-cleanup-blocker-device' in mount)
        records = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        report['pointRecords'] = records
        check('all older histories including unqualified E remain unchanged', records['records'][:-1] == accepted['pointRecordsBefore']['records'])
        last = records['records'][-1]
        check('selected snapshot remains bound to original restoration', last['point']['id'] == selected['point']['id'] and last['snapshotUuid'] == selected['snapshotUuid'] and last['runtime'] == selected['runtime'] and last['restoration'] == {'taskId': task['id'], 'state': 'cleanup-pending'})
        paths = [line.split('  ', 1)[1] for line in accepted['proofBefore'].splitlines()]
        report['proofBefore'] = accepted['proofBefore']
        report['proofAfter'] = m.remote('sha256sum ' + ' '.join(paths))
        check('original enable files and independent data retained', report['proofBefore'] == report['proofAfter'] and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent').splitlines() == ['640:0:0'] * 3)
        report['nativeMetadata'] = json.loads(m.remote('lvs --reportformat json -o lv_name,lv_uuid,origin_uuid,thin_id,lv_attr ' + root['pool']['vgName']))
        check('selected and all retained sibling origins physically preserved', all(any(lv['lv_uuid'] == record['snapshotUuid'] and lv['origin_uuid'] == root['volume']['uuid'] for group in report['nativeMetadata']['report'] for lv in group['lv']) for record in records['records'] if record['point']['state'] != 'used'))
        task_sha = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + task['id'] + '.json')
        for _ in range(3):
            status = m.api('sandbox/')
            m.api('sandbox/points/')
        check('repeated status reads preserve failed task and pending intent', m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + task['id'] + '.json') == task_sha and json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json')) == intent and status['restoration']['phase'] == 'cleanup-pending')
        report['status'] = 'passed-real-restore-verified-cleanup-blocked'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-task-and-readonly-consumer', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'bootId': report['bootId']}))


if __name__ == '__main__':
    main()
