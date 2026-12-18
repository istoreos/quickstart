#!/usr/bin/env python3
"""One new qualified point E and one restore; selected snapshot mounts readonly at boot."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import subprocess
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--round', type=int, choices=[1, 2, 3], default=1)
    parser.add_argument('--previous', type=Path)
    parser.add_argument('--completed-outcome', type=Path)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    boot = 'f932dad9-2afb-47d2-97db-28c032ff7bde'
    if args.completed_outcome:
        assert args.round == 3 and args.previous is not None
        completed = json.loads(args.completed_outcome.read_text())
        assert completed['taskState'] == 'succeeded' and completed['response']['restoreState'] == 'verified' and completed['response']['cleanupState'] == 'done'
        boot = completed['bootId']
    create_key = 'f3g-ui-cleanup-e-create-20261201-r' + str(args.round)
    key = 'f3g-ui-cleanup-e-restore-20261201-r' + str(args.round)
    task_id = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
    init = '/etc/init.d/qs-f3g-cleanup-blocker'
    fixture = '/overlay/upper/etc/quickstart/storage/f3g-cleanup-blocker-fixture'
    report = {'status': 'preparing-owned-readonly-consumer', 'beforeBootId': boot, 'key': key, 'expectedTaskId': task_id, 'createApplyPosts': 0, 'restoreApplyPosts': 0, 'checks': []}
    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()
    def preview(draft):
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api('sandbox/points/plans/', draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
    try:
        check('fixed dedicated actual root boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-RESTORE-V2-20261201', 'QS-M4-RESTORE-V2-ROO', boot])
        check('tested qualification backend installed', m.remote('sha256sum /usr/sbin/quickstart').split()[0] == 'e7e00f222bd509de5f85cb693f548db9ba58e77c17656df55c9c7985430c990d')
        for unused in [create_key, key]:
            check('key unused ' + unused, m.api('task-by-key/?key=' + unused)['state'] == 'not-found')
        root = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        before = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        report['root'], report['pointRecordsBefore'] = root, before
        check('original histories and real root preserved', len(before['records']) == 3 + args.round and root['volume']['uuid'] == 'syuK1e-E38R-fQkE-FldB-7P34-5vYv-p5A9O2' and m.remote('cat /root/qs-f3-v2-version').strip() == 'version-a')
        m.remote('/etc/init.d/quickstart enabled')
        script = Path('scripts/ops/storage-sandbox-cleanup-blocker-fixture.sh')
        report['fixtureSHA256'] = hashlib.sha256(script.read_bytes()).hexdigest()
        if args.round == 1:
            check('first round has no predecessor', args.previous is None)
            m.remote('test ! -e ' + init + ' && test ! -e ' + fixture)
            subprocess.run(['scp', '-o', 'BatchMode=yes', '-o', 'HostKeyAlias=[127.0.0.1]:24072', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24372', str(script), 'root@127.0.0.1:' + init], check=True, stdout=subprocess.DEVNULL)
            m.remote('chmod 755 ' + init + ' && ' + init + ' enable')
        else:
            assert args.previous is not None, 'continuation requires saved predecessor'
            previous = json.loads(args.previous.read_text())
            check('predecessor point history retained', previous['createApplyPosts'] == 1 and previous['point']['point']['id'] in [r['point']['id'] for r in before['records']])
            if args.completed_outcome:
                actual = m.api('task-by-key/?key=' + previous['key'])['task']
                intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
                check('previous restore already verified and fully cleaned; never replay', previous['restoreApplyPosts'] == 1 and actual['id'] == previous['expectedTaskId'] == completed['taskId'] and actual['state'] == 'succeeded' and actual['response'] == completed['response'] and intent['taskId'] == actual['id'] and intent['phase'] == 'done' and before['records'][:-1] == previous['pointRecordsBefore']['records'] and before['records'][-1]['point']['state'] == 'used')
                old_contents = '\n'.join([previous['beforeBootId'], actual['id'], previous['point']['point']['id'], previous['point']['snapshotUuid']]) + '\n'
                check('only owned previous fixture is replaced', m.remote('cat ' + fixture) == old_contents and m.remote('stat -c %a:%u ' + fixture).strip() == '600:0' and m.remote('sha256sum ' + init).split()[0] == previous['fixtureSHA256'])
                m.remote('rm ' + fixture + ' && test ! -e /tmp/qs-f3g-cleanup-blocker && test ! -e /tmp/qs-f3g-cleanup-blocker-device && test ! -e /dev/qs-f3g-cleanup-blocker-device')
                subprocess.run(['scp', '-o', 'BatchMode=yes', '-o', 'HostKeyAlias=[127.0.0.1]:24072', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24372', str(script), 'root@127.0.0.1:' + init], check=True, stdout=subprocess.DEVNULL)
                m.remote('chmod 755 ' + init)
            else:
                check('predecessor submitted no restore and fixture unchanged', previous['restoreApplyPosts'] == 0 and previous['fixtureSHA256'] == report['fixtureSHA256'])
                m.remote('test ! -e ' + fixture)
        check('only owned fixture installed before normal backend startup', m.remote('sha256sum ' + init).split()[0] == report['fixtureSHA256'] and m.remote('readlink /etc/rc.d/S91qs-f3g-cleanup-blocker').strip() == '../init.d/qs-f3g-cleanup-blocker')
        created = preview({'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'F3g 清理续作 E' + str(args.round)})
        report['createApplyPosts'] = 1
        save()
        task = m.api('sandbox/points/apply/', {'plan': created['plan'], 'idempotencyKey': create_key, 'confirmation': created['confirmation'], 'acknowledged': True})
        report['createTaskId'] = task['id']
        deadline = time.monotonic() + 180
        while task['state'] in ['queued', 'running'] and time.monotonic() < deadline:
            time.sleep(1)
            task = m.api('task/?id=' + task['id'])
        check('new E created with native filesystem consistency', task['state'] == 'succeeded' and task['response']['point']['consistency'] == 'filesystem')
        record = next(p for p in json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))['records'] if p['point']['id'] == task['response']['point']['id'])
        report['point'] = record
        check('new point has creation-time current-runtime qualification', record.get('runtime', {}).get('protocol') == 'quickstart-root-runtime-v1' and record['runtime']['backendSHA256'] == 'e7e00f222bd509de5f85cb693f548db9ba58e77c17656df55c9c7985430c990d')
        contents = '\n'.join([boot, task_id, record['point']['id'], record['snapshotUuid']]) + '\n'
        m.remote('(umask 077; set -C; printf %s ' + shlex.quote(contents) + ' > ' + fixture + ')')
        report['proofBefore'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent')
        restore = preview({'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'restore', 'pointId': record['point']['id']})
        payload = {'plan': restore['plan'], 'idempotencyKey': key, 'confirmation': restore['confirmation'], 'acknowledged': True}
        private = Path('/tmp/qs-f3g-cleanup-e-r' + str(args.round) + '-private-request.json')
        with private.open('x') as handle:
            private.chmod(0o600)
            json.dump(payload, handle, ensure_ascii=False)
        report['restoreApplyPosts'] = 1
        report['status'] = 'acceptance-unknown-original-task-only'
        save()
        accepted = m.api('sandbox/points/apply/', payload)
        check('one restore accepted for E only', accepted['id'] == task_id and accepted['plan']['request']['parameters']['draft']['pointId'] == record['point']['id'])
        report['status'] = 'accepted-awaiting-real-root-and-readonly-cleanup-blocker'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-point-and-task', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'pointId': report.get('point', {}).get('point', {}).get('id'), 'restoreApplyPosts': report['restoreApplyPosts']}))


if __name__ == '__main__':
    main()
