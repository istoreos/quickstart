#!/usr/bin/env python3
"""Remove only the completed dedicated fixture, then verify one backend restart."""
import argparse
import hashlib
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    base = Path('docs/product/storage-production-20261130/M4/points')
    a = json.loads((base / 'cleanup-readonly-fault-prepare-r3/review.json').read_text())
    o = json.loads((base / 'cleanup-readonly-fault-outcome-r2/review.json').read_text())
    done = json.loads((base / 'cleanup-ui-live-r1/review.json').read_text())
    report = {'status': 'checking-owned-fixture', 'checks': [], 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0, 'backendRestarts': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')

    try:
        assert done['status'] == 'passed-production-phone-cleanup-unknown-acceptance-no-restore-or-reboot'
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-RESTORE-V2-20261201', o['bootId']]
        config = '/overlay/upper/etc/quickstart/storage/f3g-cleanup-blocker-fixture'
        init = '/etc/init.d/qs-f3g-cleanup-blocker'
        expected = '\n'.join([a['beforeBootId'], a['expectedTaskId'], a['point']['point']['id'], a['point']['snapshotUuid']]) + '\n'
        assert m.remote('cat ' + config) == expected
        assert m.remote('stat -c %a:%u ' + config).strip() == '600:0'
        assert m.remote('sha256sum ' + init).split()[0] == a['fixtureSHA256'] == hashlib.sha256(Path('scripts/ops/storage-sandbox-cleanup-blocker-fixture.sh').read_bytes()).hexdigest()
        assert m.remote('cat /tmp/qs-f3g-cleanup-blocker.ready').splitlines() == [o['bootId'], a['expectedTaskId'], a['point']['point']['id']]
        links = []
        for name in ['S91', 'K09']:
            link = '/etc/rc.d/' + name + 'qs-f3g-cleanup-blocker'
            target = m.remote('if test -L ' + link + '; then readlink ' + link + '; elif test ! -e ' + link + '; then echo absent; else exit 1; fi').strip()
            assert target == '../init.d/qs-f3g-cleanup-blocker' or name == 'K09' and target == 'absent'
            if target != 'absent':
                links.append(link)
        report['checks'].append('exact owned source hash config ready receipt and optional stop link')
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))['phase'] == 'done'
        m.remote('test ! -e /dev/qs-f3g-cleanup-blocker-device && test ! -e /tmp/qs-f3g-cleanup-blocker && test ! -e /tmp/qs-f3g-cleanup-blocker-lvm && rm ' + ' '.join(links + [init, config, '/tmp/qs-f3g-cleanup-blocker.ready']))
        report['checks'].append('only owned fixture removed; no residual mount or node')
        paths = '/overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/tasks/' + a['expectedTaskId'] + '.json /overlay/upper/etc/quickstart/storage/tasks/' + done['cleanupTaskId'] + '.json /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard'
        report['proofBefore'] = m.remote('sha256sum ' + paths)
        report['backendPIDBefore'] = m.remote('pidof quickstart').strip()
        report['backendRestarts'] = 1
        report['status'] = 'backend-restart-requested-observation-only'
        save()
        m.remote('/etc/init.d/quickstart restart')
        report['backendPIDAfter'] = m.remote('pidof quickstart').strip()
        assert report['backendPIDBefore'] != report['backendPIDAfter']
        deadline = time.monotonic() + 90
        while True:
            try:
                status = m.api('sandbox/')
                task = m.api('task/?id=' + done['cleanupTaskId'])
                failed = m.api('task/?id=' + a['expectedTaskId'])
                if task['state'] == 'succeeded' and failed['state'] == 'failed' and status['state'] == 'running':
                    break
            except Exception:
                pass
            assert time.monotonic() < deadline, 'backend unavailable; never repeat restart'
            time.sleep(1)
        report['proofAfter'] = m.remote('sha256sum ' + paths)
        assert report['proofBefore'] == report['proofAfter']
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == o['bootId']
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))['phase'] == 'done'
        report['checks'] += ['backend PID changed with same actual boot', 'failed restore succeeded cleanup and done intent preserved', 'root histories files independent data and ROM hashes unchanged']
        report['bootId'], report['status'] = o['bootId'], 'passed-owned-fixture-release-and-backend-restart'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-original-state-observation-only', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'backendRestarts': report['backendRestarts']}))


if __name__ == '__main__':
    main()
