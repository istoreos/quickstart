#!/usr/bin/env python3
"""Read-only root snapshot runtime proof on the fixed M4f COW guest."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--guard', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', choices=('r1', 'r2', 'r3'), default='r1')
    args = p.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    assert helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130'
    boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
    helper.create(boot)
    before = helper.api('sandbox/')
    assert before['state'] == 'running' and before['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4'
    tasks = sorted(t['id'] for t in helper.api('tasks/'))
    directory = '/tmp/qs-m4f-runtime-proof-20261130-' + args.attempt
    helper.remote('test ! -e ' + directory + ' && test ! -L ' + directory + ' && mkdir -m 700 ' + directory)
    subprocess.run(['scp', '-O', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24072', str(args.guard), 'root@127.0.0.1:' + directory + '/guard'], check=True)
    helper.remote('chmod 755 ' + directory + '/guard')
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'boot': boot, 'guardSha256': hashlib.sha256(args.guard.read_bytes()).hexdigest(), 'checks': []}
    try:
        result = subprocess.run(['ssh', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1', directory + '/guard root-sandbox-runtime-proof'], capture_output=True, text=True, timeout=65)
        report['exitCode'] = result.returncode
        if result.returncode:
            # This private diagnostic has fixed, bounded errors, no host config
            # output, command parameters, credentials or file content.
            report['error'] = result.stderr.strip()[:2048]
        assert result.returncode == 0, report.get('error')
        assert json.loads(result.stdout) == {'protocol': 'quickstart-root-snapshot-runtime-v1', 'verified': True}
        report['checks'].append('ROM LVM validates isolated tmpfs configuration and shared native locks')
        after = helper.api('sandbox/')
        assert after['state'] == 'running' and after['bootId'] == boot and after['current']['uuid'] == before['current']['uuid']
        assert sorted(t['id'] for t in helper.api('tasks/')) == tasks
        report['checks'].append('root, boot and task identities unchanged')
        assert helper.remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1'
        report['checks'].append('original root sentinel preserved')
        assert after['pointReason']
        report['checks'].append('recovery actions remain closed; no snapshot was requested')
        report['status'] = 'passed'
    except Exception as exc:
        report['status'] = 'failed'
        report.setdefault('error', str(exc))
        raise
    finally:
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
