#!/usr/bin/env python3
"""One explicit cleanup on the fixed restored v2 VM; never restore/reboot."""
import argparse
import hashlib
import importlib.util
import json
import time
import urllib.request
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--continue-from', type=Path)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    base = Path('docs/product/storage-production-20261130/M4/points')
    prepared = json.loads((base / 'restore-v2-points-r2/review.json').read_text())
    original = json.loads((base / 'restore-v2-native-outcome-r2/review.json').read_text())
    root = prepared['root']
    point_a, point_b = prepared['pointA']['id'], prepared['pointB']['id']
    boot = '5efdaab6-f8b8-4164-86fb-cf98aca3edf5'
    restore_id = '64658be88a2347247cd76b98a7bdd3735829ef1bd095c9134d2416e168b8dd38'
    key = 'f3f-explicit-cleanup-v2-20261201-r1'
    report = {'status': 'running', 'checks': [], 'key': key, 'restoreTaskId': restore_id, 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def journal():
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))

    def intent():
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))

    def proof():
        paths = ['/overlay/upper/etc/quickstart/sandbox/root.json', '/overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json', '/overlay/upper/etc/quickstart/storage/tasks/' + restore_id + '.json', '/root/qs-f3-v2-anchor', '/root/qs-f3-v2-version', '/mnt/f3-v2-independent/f3-independent', '/rom/usr/share/quickstart/root-sandbox.json', '/rom/usr/libexec/quickstart-storage-guard']
        return m.remote('sha256sum ' + ' '.join(paths))

    def expect_rejected(path, payload, prefix):
        try:
            m.api(path, payload)
        except RuntimeError as exc:
            assert prefix in str(exc), str(exc)
            return
        raise AssertionError('request unexpectedly accepted: ' + path)

    def preview():
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api('sandbox/points/plans/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'cleanup', 'pointId': point_a})
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)

    try:
        check('fixed disposable VM and original restored boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-RESTORE-V2-20261201', 'QS-M4-RESTORE-V2-ROO', boot])
        if args.continue_from:
            prior = json.loads((args.continue_from / 'review.json').read_text())
            assert prior['status'] == 'failed-original-task-observation-only'
            assert prior['taskState'] == 'succeeded' and prior['cleanupApplyPosts'] == 1
            assert prior['error'] == 'explicit cleanup succeeded with no reboot stage'
            report['proofBefore'] = prior['proofBefore']
            report['priorCleanupApplyPosts'] = prior['cleanupApplyPosts']
            before = prepared['pointRecords']
            before_intent = dict(original['intent'])
            before_intent['observedBootId'] = boot
            found = m.api('task-by-key/?key=' + key)
            check('continue only original already successful cleanup task', found['state'] == 'found' and found['task']['id'] == prior['taskId'] and found['task']['state'] == 'succeeded')
            task = found['task']
        else:
            before = journal()
            before_intent = intent()
            check('startup observes retained selected point without replay', before_intent['phase'] == 'cleanup-pending' and before_intent['taskId'] == restore_id and len(before['records']) == 2 and all(p.get('deletion') is None for p in before['records']))
            check('existing cleanup key not accepted', m.api('task-by-key/?key=' + key)['state'] == 'not-found')
            report['proofBefore'] = proof()
            expect_rejected('sandbox/points/plans/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create'}, 'ROOT_RESTORE_PENDING')
            check('other root modifications blocked before cleanup', True)
            ready = preview()
            check('cleanup plan binds original restore source snapshot base and current boot', ready['confirmation'] == '确认清理' and ready['point']['id'] == point_a and ready['point']['state'] == 'used' and ready['plan']['request']['action'] == 'recovery-cleanup' and ready['plan']['request']['parameters']['rootRestoreTaskId'] == restore_id and ready['plan']['request']['parameters']['rootBootId'] == boot and ready['plan']['request']['parameters']['rootSnapshotUuid'] == before_intent['snapshotUuid'] and ready['plan']['request']['parameters']['rootBase'] == before_intent['base'])
            payload = {'plan': ready['plan'], 'idempotencyKey': key, 'confirmation': ready['confirmation'], 'acknowledged': True}
            expect_rejected('sandbox/points/apply/', {**payload, 'confirmation': '确认恢复'}, 'CONFIRMATION_REQUIRED')
            expect_rejected('recovery/apply/', {**payload, 'idempotencyKey': key + '-generic'}, 'RECOVERY')
            check('cancel wrong confirmation and generic endpoint write nothing', before == journal() and m.api('task-by-key/?key=' + key)['state'] == 'not-found' and report['proofBefore'] == proof())
            # Exactly one effectful apply. Loss/timeout stops here for original-key
            # observation; this runner never retries an uncertain submission.
            report['cleanupApplyPosts'] = 1
            report['status'] = 'acceptance-unknown-original-key-only'
            save()
            session = json.loads(m.SESSION.read_text())
            request = urllib.request.Request('http://127.0.0.1:24380/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/', data=json.dumps(payload, ensure_ascii=False).encode(), headers={'Cookie': 'sysauth_http=' + session['sid'], 'Content-Type': 'application/json'})
            with urllib.request.urlopen(request, timeout=180):
                pass
            report['applyResponseBodyDiscarded'] = True
            found = m.api('task-by-key/?key=' + key)
            check('unknown acceptance resolves only original cleanup key', found['state'] == 'found' and found['task']['plan']['request']['action'] == 'recovery-cleanup')
            task = found['task']
            report['taskId'] = task['id']
            deadline = time.monotonic() + 180
            while task['state'] in ['queued', 'running'] and time.monotonic() < deadline:
                time.sleep(1)
                task = m.api('task/?id=' + task['id'])
        report['taskId'] = task['id']
        report['taskState'], report['steps'], report['response'] = task['state'], task['steps'], task.get('response')
        save()
        check('explicit cleanup succeeded with no reboot stage', task['state'] == 'succeeded' and task['response']['cleanupState'] == 'done' and all(s['state'] == 'succeeded' for s in task['steps']) and sum(s.get('commandsSucceeded', 0) for s in task['steps']) == 1)
        if not args.continue_from:
            replay = m.api('sandbox/points/apply/', payload)
            report['cleanupApplyPosts'] += 1
            check('completed idempotency lookup returns same task', replay['id'] == task['id'])
        deadline = time.monotonic() + 90
        while intent()['phase'] != 'done' and time.monotonic() < deadline:
            time.sleep(1)
        final_intent = intent()
        check('background owner completes intent after child task terminal', final_intent['phase'] == 'done' and {k: v for k, v in final_intent.items() if k not in ['phase', 'updatedAt']} == {k: v for k, v in before_intent.items() if k not in ['phase', 'updatedAt']})
        after = journal()
        records = {p['point']['id']: p for p in after['records']}
        old_records = {p['point']['id']: p for p in before['records']}
        selected = records[point_a]
        check('selected history retained as used with exact cleanup lineage', len(records) == 2 and selected['point']['state'] == 'used' and selected['restoration'] == {'taskId': restore_id, 'state': 'done'} and selected['deletion'] == {'taskId': task['id'], 'state': 'done', 'restoreTaskId': restore_id} and selected['taskKey'] == old_records[point_a]['taskKey'] and selected['snapshotUuid'] == old_records[point_a]['snapshotUuid'])
        check('sibling point registration unchanged', records[point_b] == old_records[point_b])
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        def identities(doc):
            return {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in doc['report'] for v in group['lv']}
        expected = identities(original['nativeMetadata'])
        del expected[before_intent['snapshotUuid']]
        check('only exact selected snapshot physically absent all sibling origins retained', identities(metadata) == expected)
        report['nativeMetadata'] = metadata
        report['proofAfter'] = proof()
        check('root UUID files original failed history enable history and immutable ROM retained', report['proofAfter'] == report['proofBefore'])
        check('same real boot and restored data independent data attributes', m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot and m.remote('cat /root/qs-f3-v2-version').strip() == 'version-a' and m.remote('sha256sum /mnt/f3-v2-independent/f3-independent').split()[0] == prepared['peerFileSHA256'] and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent').splitlines() == ['640:0:0'] * 3)
        status = m.api('sandbox/')
        check('sandbox modifying pause released after cleanup only', status['state'] == 'running' and status['current']['uuid'] == root['volume']['fsUUID'] and 'ROOT_RESTORE_PENDING' not in status.get('reason', ''))
        report['status'] = 'passed-explicit-cleanup-without-restore-or-reboot'
        save()
    except BaseException as exc:
        report['status'] = 'failed-original-task-observation-only'
        report['error'] = str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'taskId': report.get('taskId'), 'cleanupApplyPosts': report['cleanupApplyPosts']}))


if __name__ == '__main__':
    main()
