#!/usr/bin/env python3
"""Read-only gate for this task's disposable M4 VM, before any root-LV enable.

SSH credentials stay in a private local key, never in the report. The guard
prepare entry is called only after proving that no root control exists; it
must return the no-association code without creating state.
"""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import time

BASE_UUID = 'aeff47af-c4e3-43a2-a78b-92f13cfe5655'
SERIAL = 'QS-M4-ROOT-20261130'
OLD_BOOTS = {'22cfb84a-09da-465b-b035-fe889b1b7736', 'de812d55-0494-41db-984e-b3f40611e17f'}
CONTROL = '/overlay/upper/etc/quickstart/sandbox/root.json'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--expected-firmware', required=True)
    args = parser.parse_args()
    if not re.fullmatch('[a-f0-9]{64}', args.expected_firmware):
        raise ValueError('exact firmware identity required')
    key = os.environ['QS_M4_SSH_KEY']
    hosts = os.environ['QS_M4_KNOWN_HOSTS']
    command = ['ssh', '-o', 'ConnectTimeout=3', '-o', 'ConnectionAttempts=1', '-o', 'ServerAliveInterval=5',
               '-o', 'ServerAliveCountMax=2', '-i', key, '-o', 'UserKnownHostsFile=' + hosts,
               '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1']

    def ssh(script):
        return subprocess.run(command + [script], stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)

    report = {'kind': 'owned-vm-firmware-no-association-gate', 'checks': [], 'rootLVEnabled': False}
    args.out.mkdir(parents=True, exist_ok=True)

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, indent=2))

    def check(name, condition):
        if not condition:
            raise AssertionError(name)
        report['checks'].append(name)
        save()

    try:
        started = time.monotonic()
        deadline = started + 120
        while True:
            result = ssh('cat /proc/sys/kernel/random/boot_id')
            if result.returncode == 0:
                boot = result.stdout.decode().strip()
                break
            if b'HOST IDENTIFICATION HAS CHANGED' in result.stderr or b'Host key verification failed' in result.stderr:
                raise RuntimeError('guest host key changed; no trust override')
            if time.monotonic() >= deadline:
                raise RuntimeError('private SSH not ready within 120 seconds')
            time.sleep(2)
        check('new guest boot observed', bool(re.fullmatch('[0-9a-f-]{36}', boot)) and boot not in OLD_BOOTS)
        report['bootId'] = boot
        report['sshReadySeconds'] = round(time.monotonic() - started, 2)

        def read(script):
            value = ssh(script)
            if value.returncode:
                # Fixed read-only commands only; do not emit arbitrary output.
                raise RuntimeError('native readback rejected: exit ' + str(value.returncode))
            return value.stdout.decode().strip()

        block = read('block info /dev/sda3')
        check('base filesystem UUID preserved', 'UUID="' + BASE_UUID + '"' in block)
        raw = read('cat /proc/self/mountinfo')
        roots = [line for line in raw.splitlines() if len(line.split()) > 6 and line.split()[4] == '/']
        check('actual native base root preserved', len(roots) == 1 and ' - overlay ' in roots[0] and
              'upperdir=/overlay/upper,' in roots[0] and 'workdir=/overlay/work' in roots[0] and
              'rw' in roots[0].split()[5].split(',') and 'ro' not in roots[0].split()[5].split(','))
        bases = [line for line in raw.splitlines() if len(line.split()) > 6 and line.split()[4] == '/overlay']
        check('upper backing is the complete writable base EXT4 mount', len(bases) == 1 and bases[0].split()[3] == '/' and
              ' - ext4 /dev/sda3 ' in bases[0] and 'rw' in bases[0].split()[5].split(','))
        check('no external root mount active', not any(len(line.split()) > 6 and line.split()[4] == '/ext_overlay' for line in raw.splitlines()))
        serial = read('cat /sys/class/block/nvme0n1/device/serial')
        check('exclusive virtual NVMe identity matches', serial.strip() == SERIAL)
        disk = json.loads(read('lsblk -J -b -o NAME,SIZE,SERIAL,FSTYPE,UUID /dev/nvme0n1'))['blockdevices']
        check('NVMe remains unformatted and unpartitioned', len(disk) == 1 and disk[0]['name'] == 'nvme0n1' and
              disk[0]['size'] == 8589934592 and not disk[0].get('fstype') and not disk[0].get('uuid') and not disk[0].get('children'))
        audit = json.loads(read('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'))
        report['firmware'] = audit
        check('immutable firmware and kernel audit passed', audit == {'protocol': 'quickstart-root-sandbox-v1', 'kernel': '6.6.144', 'firmwareId': args.expected_firmware})
        check('ROM thin_check executes before any LV enable', read('/rom/usr/sbin/thin_check --version') == '1.0.12')
        before = read('sha256sum /etc/config/fstab /etc/config/dockerd')
        absence = read('test ! -e ' + CONTROL + ' && test ! -L ' + CONTROL + ' && echo CONTROL_ABSENT')
        check('root association absent before probe', absence == 'CONTROL_ABSENT')
        probe = read('if test -e ' + CONTROL + ' || test -L ' + CONTROL + '; then exit 1; fi; '
                     '/rom/usr/libexec/quickstart-storage-guard root-sandbox-prepare; qs_status=$?; test "$qs_status" = 10 && echo NO_ASSOCIATION_10')
        check('no-association guard preserves native path', probe == 'NO_ASSOCIATION_10')
        after = read('sha256sum /etc/config/fstab /etc/config/dockerd')
        check('fstab and Docker configuration unchanged by probe', before == after)
        check('probe creates no root control', read('test ! -e ' + CONTROL + ' && test ! -L ' + CONTROL + ' && echo CONTROL_ABSENT') == 'CONTROL_ABSENT')
        report['configurationHashes'] = after.splitlines()
        report['firmwareBootVerified'] = True
        report['status'] = 'passed'
        save()
        print(json.dumps({'status': 'passed', 'checks': len(report['checks']), 'bootId': boot, 'rootLVEnabled': False}))
    except Exception as exc:
        report['status'] = 'failed'
        report['error'] = str(exc)
        save()
        raise


if __name__ == '__main__':
    main()
