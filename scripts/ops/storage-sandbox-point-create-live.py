#!/usr/bin/env python3
"""One native root-point create on the fixed owned M4f COW; no automatic retry."""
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
    p.add_argument('--guard', type=Path, required=True)
    p.add_argument('--lab', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--resume-runner', action='store_true', help='Reuse only the verified no-worker/no-journal failed launcher directory')
    p.add_argument('--after-pool-resume', action='store_true', help='Fixed normal-create regression after four retained root points')
    args = p.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    assert helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130'
    assert helper.remote('cat /sys/class/block/nvme0n1/device/serial').strip() == 'QS-M4E-ROOT-20261130'
    boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
    helper.create(boot)
    before = helper.api('sandbox/')
    assert before['state'] == 'running' and before['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4'
    tasks = sorted(t['id'] for t in helper.api('tasks/'))
    directory = '/tmp/qs-m4f-snapshot-20261130'
    journal = '/overlay/upper/etc/quickstart/storage/root-points.json'
    prior = None
    lab_name, operation, result_name = 'lab', 'start-root-point-owned-cow-m4', 'result-r2.json'
    if args.after_pool_resume:
        assert not args.resume_runner
        prior = json.loads(helper.remote('cat ' + journal))
        assert len(prior['records']) == 4 and sum(r['point']['state'] == 'available' for r in prior['records']) == 3
        assert not any(r['taskKey'] == 'qs-m4f-root-point-after-pool-r1' for r in prior['records'])
        lab_name, operation, result_name = 'lab-pool-r1', 'start-root-point-after-pool-owned-cow-m4', 'result-pool-r1.json'
        helper.remote('test ! -e ' + directory + '/' + lab_name + ' && test ! -e ' + directory + '/' + result_name)
    elif args.resume_runner:
        assert helper.remote('cat ' + directory + '/error.log').strip() == 'ash: nohup: not found'
        assert helper.remote('stat -c "%u:%a" ' + directory).strip() == '0:700'
        helper.remote('test ! -s ' + directory + '/result.json && test ! -e ' + journal + ' && test ! -e ' + directory + '/result-r2.json')
    else:
        helper.remote('test ! -e ' + directory + ' && test ! -L ' + directory + ' && test ! -e ' + journal + ' && test ! -L ' + journal + ' && mkdir -m 700 ' + directory)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'boot': boot, 'productionPlanAcceptance': False, 'checks': [], 'phases': [], 'artifacts': {}}
    for local, name in ((args.guard, 'guard'), (args.lab, lab_name)):
        subprocess.run(['scp', '-O', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24072', str(local), 'root@127.0.0.1:' + directory + '/' + name], check=True)
        digest = hashlib.sha256(local.read_bytes()).hexdigest()
        assert helper.remote('sha256sum ' + directory + '/' + name).split()[0] == digest
        report['artifacts'][name] = digest
    helper.remote('chmod 755 ' + directory + '/guard ' + directory + '/' + lab_name)
    start = time.monotonic()

    def check(name, good):
        assert good, name
        report['checks'].append(name)

    try:
        # Both worker outputs live on tmpfs; the independently sealed guard
        # retains its own deadline and the inherited host/PV descriptors.
        launch = json.loads(helper.remote(directory + '/' + lab_name + ' ' + operation))
        assert launch['status'] == 'passed' and isinstance(launch['workerPid'], int)
        report['workerPid'] = launch['workerPid']
        last = None
        while time.monotonic() - start < 195:
            raw = helper.remote('if test -f ' + journal + '; then cat ' + journal + '; else printf null; fi')
            if raw.strip() != 'null':
                state = json.loads(raw)
                records = state['records']
                frame = [(r['point']['id'], r['point']['state'], r.get('freezeState'), r['snapshotUuid']) for r in records]
                if frame != last:
                    report['phases'].append({'seconds': round(time.monotonic() - start, 3), 'records': frame})
                    last = frame
                report['journal'] = state
            result = helper.remote('if test -f ' + directory + '/' + result_name + '; then cat ' + directory + '/' + result_name + '; fi')
            if result.strip():
                outcome = json.loads(result)
                report['outcome'] = outcome
                break
            time.sleep(2)
        else:
            raise RuntimeError('native result unknown; retained journal, no resubmission')
        check('native owner create completed once', outcome['status'] == 'passed' and outcome['productionPlanAcceptance'] is False)
        records = report['journal']['records']
        check('one durable new root point with original owner binding', len(records) == (5 if prior else 1) and records[-1]['point']['id'] == outcome['acceptedPointId'] and records[-1]['volume']['uuid'] == '1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3')
        if prior:
            check('all earlier completed and unknown point evidence retained', records[:-1] == prior['records'])
        record = records[-1]
        check('freeze released and filesystem consistency confirmed', record['freezeState'] == 'released' and record['point']['state'] == 'available' and record['point']['consistency'] == 'filesystem' and bool(record['snapshotUuid']))
        check('root scope excludes independent data', record['point']['scope'] == 'root_overlay' and record['root']['base']['digest'] and record['root']['taskId'] == before['association']['taskId'])
        after = helper.api('sandbox/')
        check('actual root, boot and filesystem UUID unchanged', after['state'] == 'running' and after['bootId'] == boot and after['current']['uuid'] == before['current']['uuid'])
        check('original root sentinel and mode preserved', helper.remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1' and helper.remote('stat -c "%a:%u:%g" /root/qs-m4e-resume-preserved').strip() == '640:0:0')
        check('signed production task history unchanged', sorted(t['id'] for t in helper.api('tasks/')) == tasks)
        check('point control remains on physical base', helper.remote('stat -c "%d:%i" ' + journal).strip() == helper.remote('stat -c "%d:%i" /etc/quickstart/storage/root-points.json').strip() and helper.remote('stat -c "%a:%u:%g" ' + journal).strip() == '600:0:0')
        check('public recovery actions remain closed pending later gates', bool(after['pointReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        report['seconds'] = round(time.monotonic() - start, 3)
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'seconds': report['seconds']}))


if __name__ == '__main__':
    main()
