#!/usr/bin/env python3
"""Start the bounded owned-VM observer, then submit one existing reset flow."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import subprocess
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--candidate', type=Path, required=True)
    p.add_argument('--watcher', type=Path, required=True)
    p.add_argument('--resume-observer', type=Path, help='reuse the verified upload after a recorded zero-apply launcher refusal')
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    data = json.loads(a.data.read_text())
    assert data['status'] == 'passed-reset-running-data' and data['lab'] == 'config' and data['mountScene'] == 'same'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    # This gate has its own new VM/port and never targets the passed one.
    assert m.SSH[m.SSH.index('-p') + 1] == '24872'
    root, boot = data['root'], data['bootId']
    assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot]
    assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root
    m.create(boot)
    key = 'f4c-config-root-reset-20261201-r3'
    task_id = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
    assert m.api('task-by-key/?key=' + key)['state'] == 'not-found'
    r = {'status': 'preparing-single-after-arm-injection', 'beforeBootId': boot, 'expectedTaskId': task_id, 'key': key, 'watcherSHA256': hashlib.sha256(a.watcher.read_bytes()).hexdigest(), 'root': root, 'dataEvidence': str(a.data), 'resetApplyCount': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    save()
    try:
        assert m.remote('test ! -e /tmp/qs-reset-after-arm-watch.pid && test ! -e /overlay/upper/etc/quickstart/storage/qs-after-arm-ready.json && test ! -e /overlay/upper/etc/quickstart/storage/qs-after-arm-proof.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'
        if a.resume_observer:
            previous = json.loads(a.resume_observer.read_text())
            assert previous['resetApplyCount'] == 0 and previous['error'] == 'observer not ready; no reset submission' and previous['beforeBootId'] == boot and previous['expectedTaskId'] == task_id and previous['root'] == root
            assert m.remote('sha256sum /tmp/qs-reset-after-arm-watch').split()[0] == r['watcherSHA256']
            r['previousObserverEvidence'] = str(a.resume_observer)
        else:
            assert m.remote('test ! -e /tmp/qs-reset-after-arm-watch && echo absent').strip() == 'absent'
            args = list(m.SSH[1:-1])
            port = args.index('-p')
            args[port] = '-P'
            subprocess.run(['scp', '-O', *args, str(a.watcher), 'root@127.0.0.1:/tmp/qs-reset-after-arm-watch'], check=True, stdout=subprocess.DEVNULL)
        command = ['/tmp/qs-reset-after-arm-watch', '-boot', boot, '-task', task_id, '-owner', root['taskId'], '-lv', root['volume']['uuid'], '-fs', root['volume']['fsUUID'], '-firmware', root['firmwareId']]
        launch = 'exec ' + ' '.join(shlex.quote(v) for v in command) + ' >/tmp/qs-reset-after-arm-private.log 2>&1'
        r['observerPID'] = m.remote('set -eu; chmod 700 /tmp/qs-reset-after-arm-watch; umask 077; /sbin/start-stop-daemon -S -b -m -p /tmp/qs-reset-after-arm-watch.pid -x /bin/sh -- -c ' + shlex.quote(launch) + '; cat /tmp/qs-reset-after-arm-watch.pid').strip()
        assert r['observerPID'].isdigit()
        save()
        deadline = time.monotonic() + 10
        while True:
            raw = m.remote('if test -f /overlay/upper/etc/quickstart/storage/qs-after-arm-ready.json; then cat /overlay/upper/etc/quickstart/storage/qs-after-arm-ready.json; else echo pending; fi').strip()
            if raw != 'pending':
                ready = json.loads(raw)
                assert ready == {'bootId': boot, 'taskId': task_id, 'rootTaskId': root['taskId']}
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('observer not ready; no reset submission')
            time.sleep(.2)
        r['status'] = 'observer-ready-one-existing-reset-flow-only'
        save()
        subprocess.run(['python3', 'scripts/ops/storage-sandbox-reset-live.py', '--lab', 'config', '--attempt', '3', '--private-helper', a.private_helper, '--data', str(a.data), '--candidate', str(a.candidate), '--out', str(a.out / 'apply')], check=True)
        request = json.loads((a.out / 'apply/review.json').read_text())
        assert request['expectedTaskId'] == task_id and request['applyCount'] == 1
        r['resetApplyCount'], r['status'] = 1, 'accepted-original-task-observe-injection-and-boot-only'
        save()
    except BaseException as exc:
        receipt = a.out / 'apply/review.json'
        if receipt.exists():
            r['resetApplyCount'] = json.loads(receipt.read_text())['applyCount']
        r['status'], r['error'] = 'stopped-preserve-original-observer-and-task', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'taskId': task_id, 'resetApplyCount': r['resetApplyCount']}))


if __name__ == '__main__':
    main()
