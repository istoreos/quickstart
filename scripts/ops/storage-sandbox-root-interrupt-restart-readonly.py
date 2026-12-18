#!/usr/bin/env python3
"""One authorized backend restart; never reboot or mutate interrupted root tasks."""
import argparse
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
    accepted = json.loads((base / 'root-interrupt-http-r3/review.json').read_text())
    observed = json.loads((base / 'root-interrupt-readonly-extra1/verified/outcome.json').read_text())
    assert observed['status'] == 'passed-real-partial-root-copy-and-base-fallback-no-replay'
    task_id, root, boot = accepted['expectedTaskId'], accepted['root'], observed['bootId']
    report = {'status': 'checking-original-state-before-one-backend-restart', 'checks': [], 'taskId': task_id, 'bootId': boot, 'backendRestarts': 0, 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def proof():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /root/qs-f3-v2-anchor /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')

    def backend_pid():
        service = json.loads(m.remote('ubus call service list \'{"name":"quickstart"}\''))
        instance = service['quickstart']['instances']['instance1']
        assert instance['running'] and instance['command'] == ['/usr/sbin/quickstart', 'serve', '--unix', '/var/run/quickstart/local.sock']
        pid = str(instance['pid'])
        assert pid.isdigit()
        command = m.remote('tr "\\000" " " < /proc/' + pid + '/cmdline').strip()
        assert command == '/usr/sbin/quickstart serve --unix /var/run/quickstart/local.sock'
        return pid

    try:
        check('same actual base fallback boot and dedicated source', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT', boot])
        before = m.api('task-by-key/?key=' + accepted['key'])['task']
        check('original task already failed interrupted without cleanup', before['id'] == task_id and before['state'] == 'failed' and before['response'] == observed['response'])
        report['proofBefore'] = proof()
        report['backendPIDBefore'] = backend_pid()
        check('one exact procd backend serve instance before restart', report['backendPIDBefore'].isdigit())
        report['backendRestarts'], report['status'] = 1, 'backend-restart-requested-once-observation-only'
        save()
        m.remote('/etc/init.d/quickstart restart')
        deadline = time.monotonic() + 90
        while True:
            try:
                report['backendPIDAfter'] = backend_pid()
                status = m.api('sandbox/')
                after = m.api('task-by-key/?key=' + accepted['key'])['task']
                if status['readState'] == 'fresh' and report['backendPIDAfter'].isdigit():
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('backend readiness unknown; never resend restart')
            time.sleep(1)
        check('backend PID changed without another kernel boot', report['backendPIDAfter'] != report['backendPIDBefore'] and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot)
        check('same failed original task and immutable response retained', after == before)
        check('interrupted association remains protected in actual base system', status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['restoration']['taskId'] == task_id and status['restoration']['phase'] == 'interrupted' and status['resumeReason'].startswith('ROOT_RESTORE_PENDING:') and status['enableReason'].startswith('ROOT_RESTORE_PENDING:'))
        m.api('sandbox/points/')
        report['proofAfter'] = proof()
        check('control points registry original tasks fstab anchor and ROM hashes unchanged', report['proofAfter'] == report['proofBefore'])
        metadata = json.loads(m.remote('lvs --reportformat json -o lv_uuid,lv_kernel_major,lv_kernel_minor ' + root['pool']['vgName']))
        origin = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        numbers = origin['lv_kernel_major'] + ':' + origin['lv_kernel_minor']
        mounts = m.remote('cat /proc/self/mountinfo').splitlines()
        check('partial root and temporary diagnostic views remain unmounted', not any(line.split()[2] == numbers or line.split()[4] in ['/ext_overlay', '/tmp/qs-f3h-peer-readonly-extra1', '/tmp/qs-f3h-point-readonly-extra1'] for line in mounts))
        report['status'] = 'passed-backend-restart-preserves-interrupted-root-no-replay'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-original-state-observation-only', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'backendRestarts': report['backendRestarts'], 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
