#!/usr/bin/env python3
"""One owning backend restart; observe completed maintenance without replay."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--outcome', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    data, outcome = json.loads(args.data.read_text()), json.loads(args.outcome.read_text())
    assert outcome['status'] == 'passed-real-maintenance-reenter-original-root-retained'
    root, boot, task_id = data['root'], outcome['bootId'], outcome['taskId']
    report = {'status': 'readonly-preflight', 'checks': [], 'backendRestarts': 0, 'applyCount': 0, 'rebootRequests': 0, 'bootId': boot, 'taskId': task_id}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def proof():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json /etc/config/fstab /root/qs-f4a-root-data /root/qs-f4a-root-link /mnt/f4a-independent/f4a-peer /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard; stat -c %i:%h:%a:%u:%g /ext_overlay/upper/root/qs-f4a-root-data /ext_overlay/upper/root/qs-f4a-root-link')

    def backend_pid():
        service = json.loads(m.remote('ubus call service list \'{"name":"quickstart"}\''))
        instance = service['quickstart']['instances']['instance1']
        assert instance['running'] and instance['command'] == ['/usr/sbin/quickstart', 'serve', '--unix', '/var/run/quickstart/local.sock']
        pid = str(instance['pid'])
        assert pid.isdigit() and m.remote('tr "\\000" " " < /proc/' + pid + '/cmdline').strip() == '/usr/sbin/quickstart serve --unix /var/run/quickstart/local.sock'
        return pid

    try:
        check('dedicated current source and observed root boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', boot])
        before = m.api('task/?id=' + task_id)
        check('only completed original reenter is observed', before['state'] == 'succeeded' and before['response'] == outcome['response'])
        report['proofBefore'], report['backendPIDBefore'] = proof(), backend_pid()
        report['backendRestarts'], report['status'] = 1, 'one-backend-restart-requested-no-replay'
        save()
        m.remote('/etc/init.d/quickstart restart')
        deadline = time.monotonic() + 90
        while True:
            try:
                pid, status = backend_pid(), m.api('sandbox/')
                if status['readState'] == 'fresh':
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('original readiness unknown; do not resend restart')
            time.sleep(1)
        report['backendPIDAfter'] = pid
        check('only exact owning backend PID changed; kernel unchanged', pid != report['backendPIDBefore'] and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot)
        check('same maintenance task and original response retained', m.api('task/?id=' + task_id) == before)
        check('actual managed root and stable original association remain', status['state'] == 'running' and status['current']['kind'] == 'managed-lv' and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'] and status['maintenance']['taskId'] == task_id and status['maintenance']['phase'] == 'done')
        m.api('sandbox/points/')
        report['proofAfter'] = proof()
        check('root point history files hard links control config ROM and original tasks unchanged', report['proofAfter'] == report['proofBefore'])
        report['status'] = 'passed-maintenance-backend-restart-no-replay'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-original-state-observation-only', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'backendRestarts': report['backendRestarts'], 'applyCount': 0, 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
