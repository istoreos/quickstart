#!/usr/bin/env python3
"""Observe the original production restore and exact root/sibling outcomes."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--request', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    accepted = json.loads((args.request / 'review.json').read_text())
    assert accepted['restoreApplyPosts'] == 1 and accepted['status'] == 'accepted-response-discarded-original-task-and-boot-readback-required'
    root = accepted['root']
    report = {'status': 'observing-original-task-only', 'taskId': accepted['expectedTaskId'], 'checks': [], 'restoreApplyPosts': 0, 'rebootRequests': 0}
    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()
    try:
        deadline = time.monotonic() + 300
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if boot != accepted['beforeBootId']:
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('new boot not observed; never replay restore')
            time.sleep(2)
        report['bootId'] = boot
        check('new actual kernel boot on same dedicated VM source', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-RESTORE-V2-20261201', 'QS-M4-RESTORE-V2-ROO'])
        m.create(boot)
        deadline = time.monotonic() + 180
        while True:
            try:
                found = m.api('task-by-key/?key=' + accepted['key'])
                if found['state'] == 'found' and found['task']['state'] not in ['queued', 'running', 'awaiting-reboot']:
                    break
            except Exception as exc:
                report['lastLookupErrorType'] = type(exc).__name__
            if time.monotonic() >= deadline:
                raise TimeoutError('original restore task still unconfirmed; no replay')
            time.sleep(2)
        task = found['task']
        report['taskState'], report['taskError'], report['steps'], report['response'] = task['state'], task.get('error'), task['steps'], task.get('response')
        save()
        check('lost acceptance resolved to original signed restore task', task['id'] == accepted['expectedTaskId'] and task['plan']['request']['action'] == 'recovery-restore' and task['plan']['request']['parameters']['draft']['pointId'] == accepted['pointId'])
        check('original task succeeds only after actual root and automatic cleanup', task['state'] == 'succeeded' and task['response']['restoreState'] == 'verified' and task['response']['cleanupState'] == 'done')
        observation = task['response']['observation']
        check('actual observation retains original LV VG and EXT4 UUID', observation['bootId'] == boot and observation['lvUuid'] == root['volume']['uuid'] and observation['vgUuid'] == root['pool']['vgUUID'] and observation['fsUuid'] == root['volume']['fsUUID'] and observation['root']['upper'] == '/ext_overlay/upper')
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
        report['intent'] = intent
        check('external intent binds same original task with complete readback and boot', intent['taskId'] == task['id'] and intent['pointId'] == accepted['pointId'] and intent['snapshotUuid'] == accepted['snapshotUuid'] and intent['phase'] == 'done' and intent['writeBootId'] == boot and intent['observedBootId'] == boot and intent['writtenBytes'] == intent['changedBytes'] and intent['verifiedBytes'] == int(root['volume']['reservationBytes']))
        current = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('original root association observes new actual boot', current['taskId'] == root['taskId'] and current['volume'] == root['volume'] and current['pool'] == root['pool'] and current['observedBootId'] == boot and current['phase'] == 'active')
        check('selected C restores version A content and file attributes', m.remote('cat /root/qs-f3-v2-version').strip() == 'version-a' and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-version /root/qs-f3-v2-anchor /mnt/f3-v2-independent/f3-independent').splitlines() == ['640:0:0'] * 3)
        records = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        old = accepted['pointRecordsBefore']['records']
        check('old used A and available B history remain byte-equivalent', records['records'][:len(old)] == old)
        selected = records['records'][-1]
        check('only new C consumed and used history retained', len(records['records']) == len(old) + 1 and selected['point']['id'] == accepted['pointId'] and selected['snapshotUuid'] == accepted['snapshotUuid'] and selected['point']['state'] == 'used' and selected['deletion'] == {'taskId': task['id'], 'state': 'done', 'restoreTaskId': task['id']} and selected['restoration'] == {'taskId': task['id'], 'state': 'done'})
        after = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        def identities(doc):
            return {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in doc['report'] for v in group['lv']}
        expected = identities(accepted['nativeMetadataBefore'])
        del expected[accepted['snapshotUuid']]
        check('only selected C physically removed original B UUID thin ID and origin retained', identities(after) == expected)
        report['nativeMetadata'] = after
        paths = [line.split('  ', 1)[1] for line in accepted['proofBefore'].splitlines()]
        report['proofAfter'] = m.remote('sha256sum ' + ' '.join(paths))
        check('enable prior restore cleanup histories anchor independent data immutable ROM retained', report['proofAfter'] == accepted['proofBefore'])
        status = m.api('sandbox/')
        check('current actual original root running after complete restoration', status['state'] == 'running' and status['current']['uuid'] == root['volume']['fsUUID'] and status['bootId'] == boot)
        # Explicitly prove a known completed request is idempotent across the
        # real reboot. This is not an unknown-acceptance retry.
        payload = json.loads(Path('/tmp/qs-f3g-restore-c-private-request.json').read_text())
        report['knownCompletedIdempotencyPosts'] = 1
        save()
        duplicate = m.api('sandbox/points/apply/', payload)
        check('known completed key returns same task without another reboot', duplicate['id'] == task['id'] and duplicate['state'] == 'succeeded' and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot and json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == records)
        report['status'] = 'passed-production-root-restore-and-automatic-cleanup'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-task-and-point', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'taskId': report['taskId'], 'bootId': report.get('bootId')}))


if __name__ == '__main__':
    main()
