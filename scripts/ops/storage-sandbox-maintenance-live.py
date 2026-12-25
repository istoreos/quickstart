#!/usr/bin/env python3
"""Submit one production exit/reenter on the owned healthy maintenance root."""
import argparse
import hashlib
import importlib.util
import json
import re
import shlex
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--action', choices=['exit', 'reenter'], required=True)
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    parser.add_argument('--key-prefix', default='f4a-native')
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    assert re.fullmatch(r'[a-z0-9][a-z0-9-]{3,47}', args.key_prefix), 'safe dedicated maintenance key prefix required'
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    data = json.loads(args.data.read_text())
    assert data['status'] in ['passed-maintenance-running-data-fixture', 'passed-maintenance-stopped-delete-data-baseline']
    if data['status'] == 'passed-maintenance-stopped-delete-data-baseline':
        deletion = json.loads(Path(data['nativeDeleteEvidence']).read_text())
        assert deletion['status'] == 'passed-real-stopped-point-delete-original-root-and-other-point-retained'
        assert data['pointRecords'] == deletion['pointRecords']
    root = data['root']
    boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
    report = {'status': 'preflight-only', 'action': args.action, 'beforeBootId': boot, 'root': root, 'checks': [], 'applyCount': 0, 'dataEvidence': str(args.data)}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', boot]

    def controls():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab; if test -e /overlay/upper/etc/quickstart/storage/root-maintenance.json; then sha256sum /overlay/upper/etc/quickstart/storage/root-maintenance.json; else echo maintenance-absent; fi')

    try:
        fence()
        m.create(boot)
        expected_state = 'running' if args.action == 'exit' else 'stopped'
        deadline = time.monotonic() + 60
        while True:
            status = m.api('sandbox/')
            if status['readState'] == 'fresh' and status['state'] == expected_state and status[args.action + 'Reason'] == '':
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('current source or action readiness not verified; no apply')
            time.sleep(1)
        check('current state and original association qualified', status['association']['taskId'] == root['taskId'] and status['association']['resourceId'] == 'lv:' + root['volume']['uuid'])
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('original root task pool LV filesystem and initial boot retained', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']))
        check('point journal remains exactly the original records', json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords'])
        report['proofBefore'] = controls()
        report['nativeMetadataBefore'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + shlex.quote(root['pool']['vgName'])))
        draft = {'action': args.action, 'resourceId': 'lv:' + root['volume']['uuid']}
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/maintenance/plans/', draft)
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        p = preview['plan']['request']['parameters']
        check('signed maintenance plan retains exact root and current boot', p['action'] == args.action and p['root'] == actual and p['beforeBootId'] == boot and p['pointHistoryDigest'] == m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json').split()[0] and preview['plan']['request']['targets'] == [{'id': draft['resourceId'], 'mode': 'maintain'}])
        check('review and cancel before final confirmation write no controls or task', controls() == report['proofBefore'])
        key = args.key_prefix + '-' + args.action + '-20261201-r' + str(args.attempt)
        check('original key has no prior acceptance', m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        expected = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
        report['key'], report['expectedTaskId'] = key, expected
        private = Path('/tmp/qs-' + args.key_prefix + '-' + args.action + '-r' + str(args.attempt) + '-plan-private.json')
        assert not private.exists()
        private.write_text(json.dumps(preview, ensure_ascii=False))
        private.chmod(0o600)
        fence()
        report['applyCount'], report['status'] = 1, 'acceptance-unknown-original-key-only'
        save()
        task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        assert task['id'] == expected
        # Deliberately discard the response as a caller losing its receipt.
        # The outcome command must rediscover only this key; it never applies.
        report['status'], report['responseDiscarded'] = 'response-discarded-query-original-key-only', True
        save()
    except BaseException as exc:
        report['error'] = str(exc)
        report['status'] = 'stopped-preserve-original-root-and-task'
        save()
        raise
    print(json.dumps({'status': report['status'], 'action': args.action, 'taskId': expected, 'applyCount': report['applyCount'], 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
