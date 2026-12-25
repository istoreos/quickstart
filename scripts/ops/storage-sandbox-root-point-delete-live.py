#!/usr/bin/env python3
"""Delete only a newly-created point on the fixed disposable root COW."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import time
import urllib.request

BOOT = 'bc9395fd-18f2-4b83-8a4b-f853efda90ea'
JOURNAL = '/overlay/upper/etc/quickstart/storage/root-points.json'
BASE_FILE = '/overlay/upper/qs-m4f-delete-base-fence-r1'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--backend-loss', action='store_true')
    p.add_argument('--monitor', type=Path)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    mode = 'loss' if args.backend_loss else 'normal'
    create_key = 'm4f-root-delete-' + mode + '-source-20261201-r1'
    delete_key = 'm4f-root-delete-' + mode + '-20261201-r1'
    report = {'status': 'running', 'mode': mode, 'checks': [], 'tasks': [], 'deleteApplyPosts': 0}
    base_written = False

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def journal():
        return json.loads(helper.remote('cat ' + JOURNAL))

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/tasks/880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    def preview(action, point=None):
        draft = {'owner': 'system', 'sourceId': source, 'action': action}
        if point:
            draft['pointId'] = point
        until = time.monotonic() + 90
        while True:
            try:
                return helper.api('sandbox/points/plans/', draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(2)

    def payload(review, key):
        return {'plan': review['plan'], 'idempotencyKey': key, 'confirmation': review['confirmation'], 'acknowledged': True}

    def evidence(task):
        return {k: task[k] for k in ('id', 'state', 'steps', 'response', 'error') if k in task}

    def wait(task):
        until = time.monotonic() + 240
        while task['state'] in ('queued', 'running') and time.monotonic() < until:
            time.sleep(3)
            task = helper.api('task/?id=' + task['id'])
        report['tasks'].append(evidence(task))
        save()
        check('signed task completed ' + task['id'][:8], task['state'] == 'succeeded')
        return task

    try:
        check('fixed disposable guest and actual boot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT)
        helper.create(BOOT)
        before = journal()
        report['journalBefore'] = before
        report['proofBefore'] = proof()
        expected = 9 if args.backend_loss else 8
        check('all earlier evidence points retained before gate', len(before['records']) == expected)
        root = json.loads(helper.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('exact original root LV and EXT4 UUID', root['volume']['uuid'] == '1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3' and root['volume']['fsUUID'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        source = root['volume']['id']
        for key in (create_key, delete_key):
            check('new key never accepted ' + key, helper.api('task-by-key/?key=' + key)['state'] == 'not-found')
        created_task = wait(helper.api('sandbox/points/apply/', payload(preview('create'), create_key)))
        after_create = journal()
        report['journalAfterCreate'] = after_create
        check('only new dedicated point created', len(after_create['records']) == expected + 1 and after_create['records'][:expected] == before['records'])
        record = after_create['records'][-1]
        point_id = record['point']['id']
        check('new source point has original creation binding and known consistency', record['taskKey'] == 'qs-point-' + created_task['id'] and record['point']['state'] == 'available' and record['point']['consistency'] == 'filesystem' and record['snapshotUuid'] != root['volume']['uuid'])
        ready = preview('delete', point_id)
        rejected = payload(ready, delete_key)
        rejected['acknowledged'] = False
        try:
            helper.api('sandbox/points/apply/', rejected)
        except RuntimeError as exc:
            check('missing final confirmation refuses before acceptance', 'RECOVERY_CONFIRMATION_REQUIRED' in str(exc))
        else:
            raise AssertionError('delete accepted without confirmation')
        check('cancelled confirmation and preflight wrote nothing', journal() == after_create and helper.api('task-by-key/?key=' + delete_key)['state'] == 'not-found')
        watcher = None
        if args.backend_loss:
            assert args.monitor
            target = '/tmp/qs-m4f-delete-r1/lab-backend-loss'
            helper.remote('mkdir -m 700 /tmp/qs-m4f-delete-r1 && test ! -e ' + target)
            ssh = ['-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes']
            subprocess.run(['scp', '-O', *ssh, '-P', '24072', str(args.monitor), 'root@127.0.0.1:' + target], check=True)
            report['monitorSHA256'] = hashlib.sha256(args.monitor.read_bytes()).hexdigest()
            check('exact native diagnostic verified', helper.remote('sha256sum ' + target).split()[0] == report['monitorSHA256'])
            helper.remote('chmod 755 ' + target)
            watcher = subprocess.Popen(['ssh', *ssh, '-p', '24072', 'root@127.0.0.1', target + ' watch-root-delete-backend-loss-r1-owned-cow-m4'], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        else:
            # Change only this new owned base file. It is outside root-point
            # coverage and removed by exact path/content proof below.
            helper.remote('test ! -e ' + BASE_FILE + ' && test ! -L ' + BASE_FILE + " && (set -C; printf %s qs-m4f-delete-base-fence-r1 > " + BASE_FILE + ')')
            base_written = True
            ready = preview('delete', point_id)
            check('known base change still permits exact point deletion', ready['point']['state'] == 'unknown' and ready['point']['reason'].startswith('ROOT_RECOVERY_BASE_CHANGED:'))
        request_payload = payload(ready, delete_key)
        report['deleteApplyPosts'] = 1
        save()
        if watcher:
            accepted = helper.api('sandbox/points/apply/', request_payload)
            output, diagnostic = watcher.communicate(timeout=200)
            report['monitorExitCode'] = watcher.returncode
            report['monitor'] = monitor = json.loads(output)
            save()
            check('exact owning backend killed and sealed guard survives', watcher.returncode == 0 and monitor['backendKilled'] and monitor['taskId'] == accepted['id'] and monitor['pointId'] == point_id and monitor['guardLockCanonicalInodeMatched'] and monitor['guardSurvivedBackend'])
            until = time.monotonic() + 180
            while time.monotonic() < until:
                try:
                    found = helper.api('task-by-key/?key=' + delete_key)
                    if found['state'] == 'found' and found['task']['state'] == 'interrupted':
                        break
                except Exception as exc:
                    report['lastQueryErrorType'] = type(exc).__name__
                time.sleep(3)
            else:
                raise RuntimeError('original deletion not reconciled; never replay it')
            report['interruptedTask'] = evidence(found['task'])
            orphan = journal()
            report['journalAfterRestart'] = orphan
            pending = orphan['records'][-1]
            check('orphan deletion is unknown without changing original point consistency', pending['deletion']['taskId'] == accepted['id'] and pending['deletion']['state'] == 'unknown' and pending['freezeState'] == 'recovered' and pending['point']['consistency'] == 'filesystem' and pending['taskKey'] == record['taskKey'])
            deadline = time.monotonic() + 120
            while True:
                try:
                    ack = helper.api('task/reconcile/', {'id': accepted['id'], 'acknowledge': True})
                    break
                except RuntimeError as exc:
                    if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                        raise
                    time.sleep(2)
            check('explicit acknowledgement preserves interrupted history without replay', ack['state'] == 'failed' and ack['id'] == accepted['id'])
            inspect_key = 'm4f-root-delete-loss-inspect-20261201-r1'
            check('new inspection key unused', helper.api('task-by-key/?key=' + inspect_key)['state'] == 'not-found')
            wait(helper.api('sandbox/points/apply/', payload(preview('inspect', point_id), inspect_key)))
        else:
            session = json.loads(Path('/tmp/qs-storage-m4f-private-session.json').read_text())
            request = urllib.request.Request('http://127.0.0.1:24080/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/', data=json.dumps(request_payload, ensure_ascii=False).encode(), headers={'Cookie': 'sysauth_http=' + session['sid'], 'Content-Type': 'application/json'})
            with urllib.request.urlopen(request, timeout=180):
                pass
            report['applyResponseBodyDiscarded'] = True
            found = helper.api('task-by-key/?key=' + delete_key)
            check('lost delete response resolved only by original key', found['state'] == 'found' and found['task']['plan']['request']['action'] == 'recovery-delete')
            task = wait(found['task'])
            duplicate = helper.api('sandbox/points/apply/', request_payload)
            report['deleteApplyPosts'] += 1
            check('completed idempotency replay returns same task', duplicate['id'] == task['id'])
        final = journal()
        report['journalFinal'] = final
        deleted = final['records'][-1]
        check('only dedicated point deleted and immutable history retained', final['records'][:expected] == before['records'] and len(final['records']) == expected + 1 and deleted['point']['state'] == 'deleted' and deleted['deletion']['state'] == 'done' and deleted['taskKey'] == record['taskKey'] and deleted['snapshotUuid'] == record['snapshotUuid'] and deleted['point']['consistency'] == 'filesystem')
        inventory = helper.api('inventory/?refresh=1')
        check('actual snapshot gone while root LV remains', not any(r.get('identity', {}).get('uuid') == record['snapshotUuid'] for r in inventory['resources']) and any(r.get('identity', {}).get('uuid') == root['volume']['uuid'] for r in inventory['resources']))
        if base_written:
            helper.remote('test "$(cat ' + BASE_FILE + ')" = qs-m4f-delete-base-fence-r1 && test ! -L ' + BASE_FILE + ' && rm ' + BASE_FILE)
            base_written = False
        report['proofAfter'] = proof()
        check('root control, original enable task and both files retained', report['proofAfter'] == report['proofBefore'])
        status = helper.api('sandbox/')
        check('same real root running; restore and maintenance remain closed', status['state'] == 'running' and status['current']['uuid'] == root['volume']['fsUUID'] and bool(status['pointReason']) and bool(status['maintenanceReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        # No storage apply retry or point cleanup on a failed/unknown gate.
        if base_written:
            try:
                helper.remote('test "$(cat ' + BASE_FILE + ')" = qs-m4f-delete-base-fence-r1 && test ! -L ' + BASE_FILE + ' && rm ' + BASE_FILE)
                report['ownedBaseFileRemoved'] = True
            except Exception as exc:
                report['baseCleanupErrorType'] = type(exc).__name__
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'tasks': len(report['tasks'])}))


if __name__ == '__main__':
    main()
