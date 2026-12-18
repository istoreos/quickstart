#!/usr/bin/env python3
"""Read the existing owned root snapshot; never creates/restores a point."""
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
    journal = '/overlay/upper/etc/quickstart/storage/root-points.json'
    journal_before = helper.remote('sha256sum ' + journal).split()[0]
    target = '/tmp/qs-m4f-snapshot-20261130/lab-read-' + args.attempt
    helper.remote('test ! -e ' + target + ' && test ! -L ' + target + ' && test ! -e /root/qs-m4f-after-point && test ! -L /root/qs-m4f-after-point')
    subprocess.run(['scp', '-O', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24072', str(args.lab), 'root@127.0.0.1:' + target], check=True)
    helper.remote('chmod 755 ' + target)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'boot': boot, 'checks': [], 'labSha256': hashlib.sha256(args.lab.read_bytes()).hexdigest()}
    started = time.monotonic()

    def check(name, condition):
        assert condition, name
        report['checks'].append(name)

    try:
        result = subprocess.run(['ssh', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1', target + ' read-root-point-owned-cow-m4'], capture_output=True, text=True, timeout=195)
        report['outcome'] = outcome = json.loads(result.stdout)
        check('existing point read completed without creating or restoring a point', result.returncode == 0 and outcome['status'] == 'passed' and outcome['productionPlanAcceptance'] is False)
        check('snapshot preserves original EXT4 UUID', outcome['filesystemUuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        check('snapshot contains original sentinel bytes', outcome['sentinelSha256'] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1')
        check('snapshot preserves original sentinel mode and ownership', outcome['fileMode'] == '640' and outcome['fileOwner'] == '0:0')
        check('later root file is excluded from the existing point', outcome['laterFileExcluded'] is True)
        check('only owned later-file fixture removed', 'fixtureCleanupError' not in outcome and helper.remote('test ! -e /root/qs-m4f-after-point && test ! -L /root/qs-m4f-after-point') == '')
        check('point journal byte identity preserved', helper.remote('sha256sum ' + journal).split()[0] == journal_before)
        after = helper.api('sandbox/')
        check('original actual root and boot retained after read-only view cleanup', after['state'] == 'running' and after['bootId'] == boot and after['current']['uuid'] == before['current']['uuid'])
        check('live original sentinel remains intact', helper.remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == outcome['sentinelSha256'])
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        report['seconds'] = round(time.monotonic() - started, 3)
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'seconds': report['seconds']}))


if __name__ == '__main__':
    main()
