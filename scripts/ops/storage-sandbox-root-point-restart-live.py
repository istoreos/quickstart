#!/usr/bin/env python3
"""Kill only the owning backend of one fixed signed root point; never replay create."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--monitor', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', choices=('r1', 'r2', 'r3'), default='r1')
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'createApplyPosts': 0}
    key = 'm4f-root-signed-loss-20261201-' + args.attempt
    journal = '/overlay/upper/etc/quickstart/storage/root-points.json'
    watcher = None

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    def known_busy_retry(path, payload):
        until = time.monotonic() + 70
        while True:
            try:
                return helper.api(path, payload)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(2)

    def task_evidence(task):
        return {k: task[k] for k in ('id', 'state', 'error', 'steps', 'response') if k in task}

    try:
        check('fixed owned guest and same boot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'c314b144-f2e3-4fcf-ac96-df266564d191')
        helper.create('c314b144-f2e3-4fcf-ac96-df266564d191')
        before = json.loads(helper.remote('cat ' + journal))
        report['journalBefore'] = before
        expected_before = 5 + int(args.attempt[1:])
        check('all retained points before restart gate', len(before['records']) == expected_before)
        for previous in range(1, int(args.attempt[1:])):
            old = helper.api('task-by-key/?key=m4f-root-signed-loss-20261201-r' + str(previous))
            check('previous missed injection ended normally; never replay it', old['state'] == 'found' and old['task']['state'] == 'succeeded')
        check('original loss key not previously accepted', helper.api('task-by-key/?key=' + key)['state'] == 'not-found')
        report['proofBefore'] = proof()
        root = json.loads(helper.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        preview = known_busy_retry('sandbox/points/plans/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': '重启对账前'})
        target = '/tmp/qs-m4f-snapshot-20261130/lab-backend-loss-' + args.attempt
        helper.remote('test ! -e ' + target + ' && test ! -L ' + target)
        ssh = ['-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes']
        subprocess.run(['scp', '-O', *ssh, '-P', '24072', str(args.monitor), 'root@127.0.0.1:' + target], check=True)
        report['monitorSHA256'] = hashlib.sha256(args.monitor.read_bytes()).hexdigest()
        check('native monitor hash verified', helper.remote('sha256sum ' + target).split()[0] == report['monitorSHA256'])
        helper.remote('chmod 755 ' + target)
        mode = 'watch-root-backend-loss-owned-cow-m4' if args.attempt == 'r1' else 'watch-root-backend-loss-' + args.attempt + '-owned-cow-m4'
        watcher = subprocess.Popen(['ssh', *ssh, '-p', '24072', 'root@127.0.0.1', target + ' ' + mode], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        payload = {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True}
        report['createApplyPosts'] = 1
        save()
        accepted = helper.api('sandbox/points/apply/', payload)
        report['originalTask'] = task_evidence(accepted)
        save()
        output, diagnostic = watcher.communicate(timeout=200)
        report['monitorExitCode'] = watcher.returncode
        report['monitor'] = monitor = json.loads(output)
        save()
        check('only exact owning backend killed after durable intent and descriptor proof', watcher.returncode == 0 and monitor['backendKilled'] and monitor['taskId'] == accepted['id'] and monitor['guardLockCanonicalInodeMatched'] and monitor['guardPV'] == '/dev/nvme0n1' and monitor['guardGroup'] == monitor['guardPid'])
        check('sealed independent guard survives backend death', monitor['guardSurvivedBackend'])
        until = time.monotonic() + 180
        while time.monotonic() < until:
            try:
                current = helper.api('task-by-key/?key=' + key)
                if current['state'] == 'found' and current['task']['state'] == 'interrupted':
                    break
            except Exception as exc:
                report['lastQueryErrorType'] = type(exc).__name__
            time.sleep(3)
        else:
            raise RuntimeError('original task not reconciled as interrupted; create not replayed')
        report['interruptedTask'] = task_evidence(current['task'])
        check('restarted backend observes same original task without claiming success', current['task']['id'] == accepted['id'] and current['task']['state'] == 'interrupted' and not current['task'].get('response'))
        orphan = json.loads(helper.remote('cat ' + journal))
        report['journalAfterRestart'] = orphan
        record = next(r for r in orphan['records'] if r['point']['id'] == monitor['pointId'])
        check('startup releases exact orphan freeze without upgrading consistency', len(orphan['records']) == expected_before + 1 and orphan['records'][:expected_before] == before['records'] and record['freezeState'] == 'recovered' and record['point']['consistency'] == 'unknown' and record['point']['state'] == 'preparing')
        acknowledged = known_busy_retry('task/reconcile/', {'id': accepted['id'], 'acknowledge': True})
        check('explicit interruption acknowledgement never replays original work', acknowledged['id'] == accepted['id'] and acknowledged['state'] == 'failed' and report['createApplyPosts'] == 1)
        review = known_busy_retry('sandbox/points/plans/', {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'inspect', 'pointId': record['point']['id']})
        inspected = helper.api('sandbox/points/apply/', {'plan': review['plan'], 'idempotencyKey': 'm4f-root-signed-loss-inspect-20261201-' + args.attempt, 'confirmation': review['confirmation'], 'acknowledged': True})
        until = time.monotonic() + 180
        while inspected['state'] in ('queued', 'running') and time.monotonic() < until:
            time.sleep(3)
            inspected = helper.api('task/?id=' + inspected['id'])
        report['inspectTask'] = task_evidence(inspected)
        check('new signed inspection completes without another creation request', inspected['state'] == 'succeeded' and report['createApplyPosts'] == 1)
        final = json.loads(helper.remote('cat ' + journal))
        report['journalFinal'] = final
        point = next(r for r in final['records'] if r['point']['id'] == record['point']['id'])
        check('only exact existing snapshot adopted as unverified', len(final['records']) == expected_before + 1 and final['records'][:expected_before] == before['records'] and point['point']['state'] == 'unverified' and point['point']['consistency'] == 'unknown' and bool(point['snapshotUuid']))
        report['proofAfter'] = proof()
        status = helper.api('sandbox/')
        check('same actual root, boot and both original data files retained', report['proofAfter'] == report['proofBefore'] and status['state'] == 'running' and status['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        # Do not kill/relaunch the native monitor or backend on an unknown
        # result. Its own bounded context ends observation without another kill.
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
