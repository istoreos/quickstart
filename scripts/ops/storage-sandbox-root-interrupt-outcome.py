#!/usr/bin/env python3
"""Observe real partial copy and base fallback; never mount or resume the root LV."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--request', type=Path, default=Path('docs/product/storage-production-20261130/M4/points/root-interrupt-http-r1/review.json'))
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    accepted = json.loads(args.request.read_text())
    assert accepted['status'] == 'accepted-awaiting-real-interruption-and-base-fallback' and accepted['restoreApplyPosts'] == 1
    root, task_id = accepted['root'], accepted['expectedTaskId']
    report = {'status': 'observing-original-task-only', 'checks': [], 'taskId': task_id, 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0, 'rootMountRequests': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def identities(doc):
        return {lv['lv_uuid']: {k: lv[k] for k in ['lv_name', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in doc['report'] for lv in group['lv']}

    try:
        deadline = time.monotonic() + 420
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if boot != accepted['beforeBootId']:
                    m.create(boot)
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('new boot unavailable; preserve original task, no replay')
            time.sleep(2)
        report['bootId'] = boot
        check('same dedicated machine and exact target in new boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT'])
        proof = m.remote('cat /overlay/upper/etc/quickstart/storage/f3h-interrupt-kill.txt').splitlines()
        writing = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/f3h-interrupt-writing.json'))
        report['injectionProof'], report['durableWriting'] = proof, writing
        check('unchanged production guard stopped in durable writing for original A only', len(proof) == 7 and proof[:4] == [boot, task_id, accepted['pointId'], 'LVM-' + (root['pool']['vgUUID'] + root['volume']['uuid']).replace('-', '')] and writing['phase'] == 'writing' and writing['taskId'] == task_id and writing['pointId'] == accepted['pointId'] and writing['snapshotUuid'] == accepted['snapshotUuid'] and writing['writeBootId'] == boot and writing['verifiedBytes'] == 0)
        written_sectors, changed, memory_kib = map(int, proof[4:])
        check('actual writes plus all possible buffered RAM still cannot complete planned differences', written_sectors >= 8192 and changed == writing['changedBytes'] and changed >= 1207959552 and 0 < memory_kib <= 524288 and written_sectors * 512 + memory_kib * 1024 + 8388608 < changed)
        deadline = time.monotonic() + 180
        while True:
            found = m.api('task-by-key/?key=' + accepted['key'])
            task = found.get('task', {})
            if task.get('state') not in ['queued', 'running', 'awaiting-reboot', None]:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original task not reconciled; observation only')
            time.sleep(2)
        report['taskState'], report['response'], report['taskError'] = task['state'], task.get('response'), task.get('error')
        check('original production task fails as interrupted with cleanup not started', task['id'] == task_id and task['state'] == 'failed' and task['response']['restoreState'] == 'interrupted' and task['response']['cleanupState'] == 'not-started')
        status = m.api('sandbox/')
        report['sandbox'] = status
        check('actual base system running with original volume and restore association retained', status['readState'] == 'fresh' and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['association']['taskId'] == root['taskId'] and status['association']['volumeId'] == root['volume']['id'] and status['restoration']['taskId'] == task_id and status['restoration']['phase'] == 'interrupted')
        mounts = m.remote('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts)
        check('partial root never mounted as extroot or legacy overlay', not any(line.split()[4] == '/ext_overlay' for line in mounts.splitlines()) and any(line.split()[4] == '/' and 'upperdir=/overlay/upper,' in line for line in mounts.splitlines()))
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
        report['intent'] = intent
        check('external interruption preserves exact original write intent without replay', intent['phase'] == 'interrupted' and {k: v for k, v in intent.items() if k not in ['phase', 'updatedAt']} == {k: v for k, v in writing.items() if k not in ['phase', 'updatedAt']})
        records = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        report['pointRecords'] = records
        check('both original point records and runtime proofs unchanged; no cleanup intent', records == accepted['pointRecordsBefore'] and all('deletion' not in p and 'restoration' not in p for p in records['records']))
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        report['nativeMetadata'] = metadata
        check('original LV and every snapshot UUID origin and thin ID retained', identities(metadata) == identities(accepted['nativeMetadataBefore']) and all(any(lv['lv_uuid'] == point['snapshotUuid'] and lv['lv_attr'].startswith('Vr') for group in metadata['report'] for lv in group['lv']) for point in records['records']))
        paths = [line.split('  ', 1)[1] for line in accepted['proofBefore'].splitlines()]
        report['proofBefore'] = accepted['proofBefore']
        report['proofAfter'] = m.remote('sha256sum ' + ' '.join(paths))
        check('original enable history base anchor independent file and ROM preserved', report['proofBefore'] == report['proofAfter'])
        for kind in ['enable', 'resume']:
            try:
                m.api('sandbox/plans/', {'kind': kind, 'resourceId': 'lv:' + root['volume']['uuid']})
            except RuntimeError as exc:
                check(kind + ' cannot bypass interrupted original restore', 'ROOT_RESTORE_PENDING' in str(exc))
            else:
                raise AssertionError(kind + ' unexpectedly eligible')
        point_bytes = m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')
        intent_bytes = m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json')
        task_sha = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json')
        for _ in range(3):
            m.api('sandbox/')
            m.api('sandbox/points/')
            m.api('task-by-key/?key=' + accepted['key'])
        check('repeated original-task/status reads never rewrite points intent or failed task', m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json') == point_bytes and m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json') == intent_bytes and m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json') == task_sha)
        report['status'] = 'passed-real-partial-root-copy-and-base-fallback-no-replay'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-partial-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'bootId': report['bootId'], 'restoreApplyPosts': 0}))


if __name__ == '__main__':
    main()
