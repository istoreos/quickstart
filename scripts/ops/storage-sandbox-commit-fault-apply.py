#!/usr/bin/env python3
"""Arm test-only instrumentation, then one real signed commit in a new fault VM."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--mode', choices=['base', 'clear'], required=True)
    parser.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    parser.add_argument('--private-helper', type=Path, required=True)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--sentinels', type=Path, required=True)
    parser.add_argument('--candidate', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    data, sentinels, candidate = [json.loads(p.read_text()) for p in [args.data, args.sentinels, args.candidate]]
    assert data['status'] == 'passed-commit-running-data' and data['fixtureTag'] == args.mode + '-fault'
    assert sentinels['status'] == 'passed-test-only-commit-fault-running-sentinels' and sentinels['mode'] == args.mode and sentinels['coreData'] == str(args.data)
    root, boot = data['root'], data['bootId']
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    ssh, http = (26072, 26080) if args.mode == 'base' else (26172, 26180)
    assert m.SSH[m.SSH.index('-p') + 1] == str(ssh) and 'http://127.0.0.1:' + str(http) + '/' in args.private_helper.read_text()
    args.out.mkdir(exist_ok=False)
    key = 'f4d-commit-fault-' + args.mode + '-20261202-r' + str(args.round)
    expected = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
    report = {'status': 'read-only-preflight', 'mode': args.mode, 'action': 'commit', 'root': root, 'beforeBootId': boot, 'key': key, 'expectedTaskId': expected, 'dataEvidence': str(args.data), 'sentinelEvidence': str(args.sentinels), 'applyCount': 0, 'fixtureArmedCount': 0, 'checks': []}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /sys/class/block/nvme0n1/device/serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot]
        assert m.remote('grep -Fq qs_interrupt_commit_fixture /rom/usr/sbin/mount_root && echo test-firmware').strip() == 'test-firmware'

    def controls():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab\ntest ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo maintenance-absent')

    try:
        fence()
        m.create(boot)
        status = m.api('sandbox/')
        check('fresh original managed root and candidate commit capability', status['readState'] == 'fresh' and status['state'] == 'running' and status['association']['taskId'] == root['taskId'] and status['current']['lvUuid'] == root['volume']['uuid'] and status['commitReason'] == '')
        check('original root and two point records untouched', json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root and json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords'])
        before = controls()
        until = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/maintenance/plans/', {'action': 'commit', 'resourceId': 'lv:' + root['volume']['uuid']})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY:' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(1)
        params = preview['plan']['request']['parameters']
        check('signed scope binds original root exact new boot boundary and only maintenance target', preview['action'] == 'commit' and preview['confirmation'] == '回写基础系统并重启' and params['action'] == 'commit' and params['root'] == root and params['beforeBootId'] == boot and 'allowFormat' not in params and 'operations' not in params and preview['plan']['request']['targets'] == [{'id': 'lv:' + root['volume']['uuid'], 'mode': 'maintain'}])
        binding = params['commit']
        check('actual base runtime and complete current fstab qualified before effect', binding['base']['firmwareId'] == root['firmwareId'] and binding['base']['baseUuid'] == root['baseUuid'] and binding['runtime']['backendSHA256'] == candidate['backendSHA256'] and binding['runtime']['guardSHA256'] == candidate['guardSHA256'] and binding['runtime']['webSHA256'] == candidate['indexSHA256'] and binding['currentFstabSHA256'] == data['fstabSHA256'])
        check('review causes zero root control or task changes', controls() == before and m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        mounts = m.remote('cat /proc/self/mountinfo')
        backing = [v.split() for v in mounts.splitlines() if v.split()[4] == '/ext_overlay']
        assert len(backing) == 1 and re.fullmatch('[0-9]+:[0-9]+', backing[0][2])
        dm = m.remote('cat /sys/dev/block/' + backing[0][2] + '/dm/uuid').strip()
        check('exact original LV kernel identity for child interruption fence', dm == 'LVM-' + root['pool']['vgUUID'].replace('-', '') + root['volume']['uuid'].replace('-', '') and re.fullmatch('LVM-[A-Za-z0-9]{64}', dm))
        report['commitBinding'], report['rootDmUuid'] = binding, dm
        private = Path('/tmp/qs-f4d-commit-fault-' + args.mode + '-r' + str(args.round) + '-plan-private.json')
        fd = os.open(private, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, 'w') as stream:
            json.dump(preview, stream, ensure_ascii=False)
            stream.flush()
            os.fsync(stream.fileno())
        fence()
        payload = ' '.join(shlex.quote(v) for v in [boot, expected, dm, args.mode])
        m.remote('set -eu\numask 077\nset -C\nprintf \'%s\\n\' ' + payload + ' > /overlay/upper/etc/quickstart/storage/qs-commit-fault-fixture\nsync')
        report['fixtureArmedCount'] = 1
        check('test setup does not alter business control or acceptance', controls() == before and m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        report['applyCount'], report['status'] = 1, 'acceptance-unknown-query-original-key-only'
        save()
        task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        assert task['id'] == expected
        report.update(status='accepted-awaiting-new-boot-and-actual-interruption-proof', acceptedState=task['state'])
        save()
    except BaseException as exc:
        report.update(status='stopped-preserve-original-key-root-and-points', error=str(exc))
        save()
        raise
    print(json.dumps({'status': report['status'], 'applyCount': 1, 'taskId': expected, 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
