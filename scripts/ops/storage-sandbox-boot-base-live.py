#!/usr/bin/env python3
"""Read-only base gates on fixed running COW; never boot, restore or install."""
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
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'storageWrites': 0, 'preRootPositiveVerified': False}
    target = '/tmp/qs-m4f-boot-base-r1/guard'
    ssh = ['-o', 'ConnectTimeout=5', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes']

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/tasks/880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    def run(mode):
        until = time.monotonic() + 65
        while True:
            result = subprocess.run(['rtk', 'proxy', 'ssh', *ssh, '-p', '24072', 'root@127.0.0.1', target + ' ' + mode], capture_output=True, text=True, timeout=80)
            if 'STORAGE_BUSY:' not in result.stderr or time.monotonic() >= until:
                return result
            time.sleep(2)

    try:
        check('fixed disposable guest and unchanged boot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'bc9395fd-18f2-4b83-8a4b-f853efda90ea')
        report['proofBefore'] = proof()
        root = json.loads(helper.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('exact preserved root LV and EXT4 UUID', root['volume']['uuid'] == '1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3' and root['volume']['fsUUID'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        helper.remote('mkdir -m 700 /tmp/qs-m4f-boot-base-r1 && test ! -e ' + target)
        subprocess.run(['rtk', 'proxy', 'scp', '-O', *ssh, '-P', '24072', str(args.guard), 'root@127.0.0.1:' + target], check=True)
        report['guardSHA256'] = hashlib.sha256(args.guard.read_bytes()).hexdigest()
        check('owned tmpfs diagnostic binary hash matches', helper.remote('sha256sum ' + target).split()[0] == report['guardSHA256'])
        helper.remote('chmod 755 ' + target)
        negative = run('root-sandbox-boot-base-proof')
        report['runtimePreRootDenial'] = {'exitCode': negative.returncode, 'diagnostic': negative.stderr.strip(), 'stdoutBytes': len(negative.stdout)}
        check('running overlay cannot impersonate immutable pre-root context', negative.returncode != 0 and negative.stderr.strip() == 'SANDBOX_FIRMWARE_NOT_IMMUTABLE' and not negative.stdout)
        positive = run('root-sandbox-base-proof')
        check('existing live base sampler still works after sharing tree implementation', positive.returncode == 0)
        report['runningBaseIdentity'] = identity = json.loads(positive.stdout)
        check('actual base content identity unchanged', identity['firmwareId'] == root['firmwareId'] and identity['baseUuid'] == root['baseUuid'] and identity['digest'] == 'ec1c059d662a7083a69a02701d01f57d7559ae4bee008f31241452ba2e3aacba')
        report['proofAfter'] = proof()
        check('all eleven histories, original control/task and both files/modes unchanged', report['proofAfter'] == report['proofBefore'])
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'preRootPositiveVerified': False}))


if __name__ == '__main__':
    main()
