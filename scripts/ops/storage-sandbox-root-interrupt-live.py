#!/usr/bin/env python3
"""Submit one real production restore in the explicitly owned interruption VM."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--prepared', type=Path, default=Path('docs/product/storage-production-20261130/M4/points/interrupt-points-r1/review.json'))
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    prepared = json.loads(args.prepared.read_text())
    assert prepared['status'] == 'passed-two-qualified-points-large-difference-and-peer'
    boot, root = prepared['bootId'], prepared['root']
    selected = next(p for p in prepared['pointRecords']['records'] if p['point']['id'] == prepared['pointA']['id'])
    key = 'f3h-copy-interrupt-20261201-r' + str(args.attempt)
    task_id = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
    report = {'status': 'preflight-one-new-restore', 'beforeBootId': boot, 'key': key, 'expectedTaskId': task_id, 'pointId': selected['point']['id'], 'snapshotUuid': selected['snapshotUuid'], 'checks': [], 'restoreApplyPosts': 0, 'rebootRequests': 0, 'root': root}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    try:
        check('fixed dedicated actual root boot and complete serial', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT', boot])
        status = m.api('sandbox/')
        check('original running root and task retained', status['state'] == 'running' and status['current']['lvUuid'] == root['volume']['uuid'] and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'])
        check('new restore key unaccepted', m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        current = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        check('both qualified points unchanged before restore', current == prepared['pointRecords'] and selected['runtime']['protocol'] == 'quickstart-root-runtime-v1')
        memory_kib = int(m.remote("awk '/^MemTotal:/ { print $2 }' /proc/meminfo").strip())
        check('bulk difference exceeds entire physical memory plus safety margin', memory_kib <= 524288 and prepared['bulkBytes'] > memory_kib * 1024 + 128 * 1024 * 1024)
        fixture = '/overlay/upper/etc/quickstart/storage/f3h-interrupt-fixture'
        contents = '\n'.join([boot, task_id, selected['point']['id'], 'LVM-' + (root['pool']['vgUUID'] + root['volume']['uuid']).replace('-', '')]) + '\n'
        m.remote('test ! -e ' + fixture + ' && test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && (umask 077; set -C; printf %s ' + shlex.quote(contents) + ' > ' + fixture + ')')
        check('only owned external fixture binds exact boot task point and kernel root UUID', m.remote('cat ' + fixture) == contents and m.remote('stat -c %a:%u ' + fixture).strip() == '600:0')
        report['pointRecordsBefore'] = current
        report['proofBefore'] = prepared['proofBefore']
        report['nativeMetadataBefore'] = prepared['nativeMetadata']
        report['memoryKiB'] = memory_kib
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/points/plans/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'restore', 'pointId': selected['point']['id']})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        parameters = preview['plan']['request']['parameters']
        check('signed production restore binds only original A and base', preview['plan']['request']['action'] == 'recovery-restore' and parameters['rootSnapshotUuid'] == selected['snapshotUuid'] and parameters['rootBase'] == selected['root']['base'] and parameters['rootBootId'] == boot and parameters['draft']['pointId'] == selected['point']['id'])
        payload = {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True}
        private = Path('/tmp/qs-f3h-interrupt-private-request.json' if args.attempt == 1 else '/tmp/qs-f3h-interrupt-r' + str(args.attempt) + '-private-request.json')
        with private.open('x') as handle:
            private.chmod(0o600)
            json.dump(payload, handle, ensure_ascii=False)
        report['restoreApplyPosts'], report['status'] = 1, 'acceptance-unknown-original-task-only'
        save()
        accepted = m.api('sandbox/points/apply/', payload)
        check('one production restore accepted', accepted['id'] == task_id)
        report['status'] = 'accepted-awaiting-real-interruption-and-base-fallback'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-key-point-and-volume', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'taskId': task_id, 'restoreApplyPosts': report['restoreApplyPosts']}))


if __name__ == '__main__':
    main()
