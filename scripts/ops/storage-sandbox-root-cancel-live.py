#!/usr/bin/env python3
"""Fixed owned-COW real root block-wait cancellation gate; one invocation."""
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
    p.add_argument('--binary', type=Path, required=True)
    p.add_argument('--attempt', choices=('r1', 'r2', 'r3'), required=True)
    p.add_argument('--scope', choices=('origin', 'pool'), default='origin')
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'scope': 'native queued root I/O cancellation via ' + args.scope + ', not full LVM freeze sequence'}
    start = time.monotonic()

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    try:
        check('fixed owned guest', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'c314b144-f2e3-4fcf-ac96-df266564d191')
        helper.create('c314b144-f2e3-4fcf-ac96-df266564d191')
        before_status = helper.api('sandbox/')
        check('same running root before native gate', before_status['state'] == 'running' and before_status['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        report['proofBefore'] = proof()
        target = '/tmp/qs-m4f-snapshot-20261130/root-frozen-io-' + args.scope + '-' + args.attempt
        helper.remote('test ! -e ' + target + ' && test ! -L ' + target)
        ssh = ['-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes']
        subprocess.run(['scp', '-O', *ssh, '-P', '24072', str(args.binary), 'root@127.0.0.1:' + target], check=True)
        report['artifactSHA256'] = hashlib.sha256(args.binary.read_bytes()).hexdigest()
        check('native test executable hash read back', helper.remote('sha256sum ' + target).split()[0] == report['artifactSHA256'])
        helper.remote('chmod 755 ' + target)
        save()
        mode = '1' if args.scope == 'origin' else 'pool'
        result = subprocess.run(['ssh', *ssh, '-p', '24072', 'root@127.0.0.1', 'env QS_NATIVE_ROOT_CANCEL_M4=' + mode + ' ' + target + ' -test.run=^TestNativeRootFrozenIOCancellationOwnedM4$ -test.v -test.timeout=40s'], capture_output=True, text=True, timeout=50)
        report['nativeExitCode'], report['nativeOutput'], report['nativeStderr'] = result.returncode, result.stdout, result.stderr
        save()
        check('native cancellation test passed', result.returncode == 0)
        marker = 'NATIVE_ROOT_FROZEN_IO_M4 '
        report['native'] = native = json.loads(next(line.split(marker, 1)[1] for line in result.stdout.splitlines() if marker in line))
        check('real kernel D wait survived SIGKILL until resume', native['kernelDStateObserved'] and native['stateAfterKillBeforeResume'] == 'D')
        check('production supervisor resumed before and after reaping without rescue', native['cleanupCalls'] == 2 and native['childReaped'] and not native['rescueFired'] and native['seconds'] < 5)
        report['proofAfter'] = proof()
        check('root point records, owner, boot and both data files unchanged', report['proofAfter'] == report['proofBefore'])
        after = helper.api('sandbox/')
        check('actual root remains running with same filesystem identity', after['state'] == 'running' and after['bootId'] == before_status['bootId'] and after['current']['uuid'] == before_status['current']['uuid'])
        check('public recovery and maintenance remain closed', bool(after['pointReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        report['seconds'] = round(time.monotonic() - start, 3)
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
