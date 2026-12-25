#!/usr/bin/env python3
"""Kill only the fixed COW's owner worker after its sealed guard is proven."""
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
    p.add_argument('--lab', type=Path, required=True)
    p.add_argument('--guard', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', choices=('r1', 'r2', 'r3', 'r4'), default='r1')
    args = p.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    assert helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130'
    boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
    helper.create(boot)
    assert helper.api('sandbox/')['state'] == 'running'
    journal = '/overlay/upper/etc/quickstart/storage/root-points.json'
    before = json.loads(helper.remote('cat ' + journal))
    expected_before = 3 if args.attempt == 'r4' else int(args.attempt[1:])
    assert len(before['records']) == expected_before and all(r['point']['state'] == 'available' for r in before['records'])
    directory = '/tmp/qs-m4f-snapshot-20261130'
    lab_name = 'lab-loss' if args.attempt == 'r1' else 'lab-loss-' + args.attempt
    helper.remote('test ! -e ' + directory + '/' + lab_name + ' && test ! -L ' + directory + '/' + lab_name + ' && test ! -e ' + directory + '/result-loss-' + args.attempt + '.json')
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'boot': boot, 'checks': [], 'events': [], 'artifacts': {}}
    started = time.monotonic()

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proc(pid):
        raw = helper.remote('if test -r /proc/' + str(pid) + '/stat; then cat /proc/' + str(pid) + '/stat; fi').strip()
        if not raw:
            return None
        fields = raw.rsplit(')', 1)[1].split()
        return {'state': fields[0], 'parent': int(fields[1]), 'group': int(fields[2]), 'startTicks': fields[19]}

    def lost_record(state):
        return next((r for r in state['records'] if r['taskKey'] == 'qs-m4f-root-point-parent-loss-' + args.attempt), None)

    try:
        for path, name in ((args.lab, lab_name), (args.guard, 'guard')):
            subprocess.run(['scp', '-O', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24072', str(path), 'root@127.0.0.1:' + directory + '/' + name], check=True)
            report['artifacts'][name] = hashlib.sha256(path.read_bytes()).hexdigest()
            assert helper.remote('sha256sum ' + directory + '/' + name).split()[0] == report['artifacts'][name]
        helper.remote('chmod 755 ' + directory + '/' + lab_name + ' ' + directory + '/guard')
        if args.attempt != 'r1':
            result = subprocess.run(['ssh', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1', directory + '/' + lab_name + ' start-root-point-parent-loss-' + args.attempt + '-owned-cow-m4'], capture_output=True, text=True, timeout=195)
            launch = json.loads(result.stdout)
            report['nativeMonitor'] = launch
            report['nativeMonitorExitCode'] = result.returncode
            save()
            if result.returncode != 0 or launch.get('ownerKilled') is not True:
                outcome = helper.remote('if test -r ' + directory + '/result-loss-' + args.attempt + '.json; then cat ' + directory + '/result-loss-' + args.attempt + '.json; fi').strip()
                if outcome:
                    report['workerOutcome'] = json.loads(outcome)
                    save()
                raise RuntimeError('native monitor did not inject owner loss: ' + str(launch.get('error', 'owner kill not confirmed')))
            worker, guard = launch['workerPid'], launch['guardPid']
            guard_proof = {'startTicks': launch['guardStartTicks'], 'parent': launch['guardParent'], 'group': launch['guardGroup']}
            state = json.loads(helper.remote('cat ' + journal))
            record = lost_record(state)
            report['pointId'] = record['point']['id']
            report['guard'] = {'pid': guard, **guard_proof}
            check('native monitor verifies exact child group and pinned descriptors before kill', guard_proof['parent'] == worker and guard_proof['group'] == guard and launch['guardLock'].endswith('/tasks/writer.lock') and launch['guardPV'] == '/dev/nvme0n1')
            check('external intent retained after native monitor kills only owner', record['point']['state'] == 'preparing' and record['freezeState'] == 'held' and not record['snapshotUuid'])
        else:
            launch = json.loads(helper.remote(directory + '/lab-loss start-root-point-parent-loss-owned-cow-m4'))
        assert launch['status'] == 'passed'
        worker = launch['workerPid']
        assert isinstance(worker, int) and worker > 1
        worker_proof = proc(worker) if args.attempt == 'r1' else None
        report['worker'] = {'pid': worker, **(worker_proof or {})}
        if args.attempt == 'r1':
            guard = None
        for _ in range(800 if args.attempt == 'r1' else 0):
            state = json.loads(helper.remote('cat ' + journal))
            record = lost_record(state)
            children = helper.remote('for qs_child_file in /proc/' + str(worker) + '/task/*/children; do test ! -r "$qs_child_file" || cat "$qs_child_file"; done')
            for child in set(int(p) for p in children.split() if p.isdigit()):
                target = helper.remote('readlink /proc/' + str(child) + '/exe 2>/dev/null || true').strip()
                if 'memfd:quickstart-root-snapshot-guard' in target:
                    guard = child
                    break
            if guard is not None:
                break
            if proc(worker) is None:
                raise RuntimeError('worker exited before sealed guard was captured; no kill or resubmission')
            time.sleep(0.02)
        assert guard is not None, 'sealed guard not captured; worker left to its own deadline'
        if args.attempt == 'r1':
            guard_proof = proc(guard)
            check('exact child guard has its own process group', guard_proof['parent'] == worker and guard_proof['group'] == guard)
            check('external intent precedes guard and remains bound to original root', record is not None and record['point']['state'] == 'preparing' and record['freezeState'] == 'held' and record['volume']['uuid'] == '1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3')
            report['pointId'] = record['point']['id']
            report['guard'] = {'pid': guard, **guard_proof}
            fd3 = helper.remote('readlink /proc/' + str(guard) + '/fd/3').strip()
            fd4 = helper.remote('readlink /proc/' + str(guard) + '/fd/4').strip()
            check('guard retains external host lock and original PV descriptor', fd3.endswith('/tasks/writer.lock') and fd4 == '/dev/nvme0n1')
            assert proc(worker)['startTicks'] == worker_proof['startTicks']
            save()
            helper.remote('kill -KILL ' + str(worker))
        alive_guard = proc(guard)
        native_survival = args.attempt != 'r1' and launch.get('guardSurvivedOwner') is True
        check('sealed guard survives killed owner worker', native_survival or alive_guard is not None and alive_guard['startTicks'] == guard_proof['startTicks'] and alive_guard['state'] != 'Z')
        report['events'].append({'event': 'owner-killed', 'seconds': round(time.monotonic() - started, 3)})
        for _ in range(100):
            current = proc(guard)
            if current is None or current['state'] == 'Z' or current['startTicks'] != guard_proof['startTicks']:
                break
            time.sleep(1)
        else:
            raise RuntimeError('guard has not ended within bounded observation; no retry')
        after = json.loads(helper.remote('cat ' + journal))
        unknown = lost_record(after)
        check('lost worker cannot publish available consistency', unknown['point']['state'] == 'preparing' and unknown['point']['consistency'] == 'unknown' and unknown['freezeState'] == 'held' and not unknown['snapshotUuid'])
        assert helper.api('sandbox/')['state'] == 'running'
        # Only inspect the existing point. This command never calls create.
        operation = 'inspect-root-point-parent-loss-owned-cow-m4' if args.attempt == 'r1' else 'inspect-root-point-parent-loss-' + args.attempt + '-owned-cow-m4'
        result = subprocess.run(['ssh', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1', directory + '/' + lab_name + ' ' + operation], capture_output=True, text=True, timeout=195)
        report['inspection'] = inspection = json.loads(result.stdout)
        check('owner inspection reacquires same host lock and confirms release', result.returncode == 0 and inspection['status'] == 'passed')
        final = json.loads(helper.remote('cat ' + journal))
        recovered = lost_record(final)
        report['journalAfter'] = final
        check('unknown consistency remains unverified after exact snapshot adoption', recovered['point']['state'] == 'unverified' and recovered['point']['consistency'] == 'unknown' and recovered['freezeState'] == 'recovered' and bool(recovered['snapshotUuid']))
        check('all earlier completed points and bindings remain byte equivalent', final['records'][:expected_before] == before['records'] and len(final['records']) == expected_before + 1)
        check('live root sentinel and file mode preserved', helper.remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1' and helper.remote('stat -c "%a:%u:%g" /root/qs-m4e-resume-preserved').strip() == '640:0:0')
        status = helper.api('sandbox/')
        check('same actual root and boot retained with public actions closed', status['state'] == 'running' and status['bootId'] == boot and status['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4' and bool(status['pointReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        report['seconds'] = round(time.monotonic() - started, 3)
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'seconds': report['seconds']}))


if __name__ == '__main__':
    main()
