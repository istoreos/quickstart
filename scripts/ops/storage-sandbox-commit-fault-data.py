#!/usr/bin/env python3
"""Add bounded partial-effect sentinels only in a NEW commit-fault lab VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--mode', choices=['base', 'clear'], required=True)
    parser.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    parser.add_argument('--phase', choices=['base', 'running'], required=True)
    parser.add_argument('--private-helper', type=Path, required=True)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    ssh, http = (26072, 26080) if args.mode == 'base' else (26172, 26180)
    assert m.SSH[m.SSH.index('-p') + 1] == str(ssh) and 'http://127.0.0.1:' + str(http) + '/' in args.private_helper.read_text()
    owned = WORK / ('m4-cf-' + args.mode + '-r' + str(args.round) + '-20261202')
    assert (owned / '.qs-commit-fault-owned').read_text() == 'quickstart-root-commit-fault-v5-20261202\n'
    firmware = json.loads((owned / 'firmware-readback.json').read_text())
    assert firmware['testFirmwareOnly'] is True
    data = json.loads(args.data.read_text())
    assert data['status'] == 'passed-commit-' + args.phase + '-data' and data['fixtureTag'] == args.mode + '-fault'
    boot = data['bootId']
    assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /sys/class/block/nvme0n1/device/serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot]
    assert m.remote('grep -Fq qs_interrupt_commit_fixture /rom/usr/sbin/mount_root && echo test-firmware').strip() == 'test-firmware'
    status = m.api('sandbox/')
    assert status['readState'] == 'fresh' and status['current']['kind'] == ('base' if args.phase == 'base' else 'managed-lv')
    assert status['association'] is None if args.phase == 'base' else status['association']['taskId'] == data['root']['taskId']
    args.out.mkdir(exist_ok=False)
    report = {'status': 'preparing-test-only-sentinels', 'mode': args.mode, 'phase': args.phase, 'bootId': boot, 'coreData': str(args.data), 'storageApplyCount': 0, 'formatCount': 0, 'rebootRequests': 0, 'topFiles': 512, 'rootLeaves': 4096 if args.phase == 'running' else 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')

    control_command = 'sha256sum /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json /etc/config/fstab'
    if args.phase == 'running':
        control_command += ' /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/tasks/' + data['root']['taskId'] + '.json /ext_overlay/.quickstart-root.json'
    before = m.remote(control_command)
    save()
    try:
        if args.phase == 'base':
            script = '''set -eu
test ! -e /overlay/upper/etc/quickstart/sandbox/root.json
test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json
qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 test ! -e "/$qs_leaf" && test ! -L "/$qs_leaf"
 qs_n=$((qs_n+1))
done
umask 027
qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 (set -C; printf %s qs-commit-base-old > "/$qs_leaf")
 chmod 640 "/$qs_leaf"
 qs_n=$((qs_n+1))
done
sync
'''
        else:
            script = '''set -eu
test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json
test ! -e /root/qs-commit-partial-files && test ! -L /root/qs-commit-partial-files
test ! -e /overlay/upper/root/qs-commit-partial-files
qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 test "$(cat "/$qs_leaf")" = qs-commit-base-old
 test "$(cat "/overlay/upper/$qs_leaf")" = qs-commit-base-old
 qs_n=$((qs_n+1))
done
qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 printf %s qs-commit-base-new > "/$qs_leaf"
 qs_n=$((qs_n+1))
done
umask 027
mkdir -m 700 /root/qs-commit-partial-files
qs_n=0
while test "$qs_n" -lt 4096; do
 qs_leaf=$(printf 'f%06d' "$qs_n")
 (set -C; printf %s qs-commit-partial-leaf > "/root/qs-commit-partial-files/$qs_leaf")
 qs_n=$((qs_n+1))
done
sync
'''
        result = subprocess.run(m.SSH + [script], capture_output=True, text=True, timeout=150)
        (args.out / 'prepare.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'keep partial test fixture; never rerun or overwrite'
        assert m.remote(control_command) == before
        check = '''set -eu
qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 test "$(cat "/overlay/upper/$qs_leaf")" = qs-commit-base-old
 test "$(cat "/$qs_leaf")" = REPLACE_EXPECTED
 test "$(stat -c %a:%u:%g "/$qs_leaf")" = 640:0:0
 qs_n=$((qs_n+1))
done
'''.replace('REPLACE_EXPECTED', 'qs-commit-base-old' if args.phase == 'base' else 'qs-commit-base-new')
        if args.phase == 'running':
            check += 'test "$(find /ext_overlay/upper/root/qs-commit-partial-files -type f | wc -l)" = 4096\ntest ! -e /overlay/upper/root/qs-commit-partial-files\n'
        result = subprocess.run(m.SSH + [check], capture_output=True, text=True, timeout=120)
        (args.out / 'verify.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'test sentinels not fully verified'
        report.update(status='passed-test-only-commit-fault-' + args.phase + '-sentinels', originalControlBytesPreserved=True, oldPayloadSHA256=hashlib.sha256(b'qs-commit-base-old').hexdigest(), newPayloadSHA256=hashlib.sha256(b'qs-commit-base-new').hexdigest(), leafPayloadSHA256=hashlib.sha256(b'qs-commit-partial-leaf').hexdigest())
        save()
    except BaseException as exc:
        report.update(status='failed-preserve-owned-test-sentinels', error=str(exc))
        save()
        raise
    print(json.dumps({'status': report['status'], 'topFiles': report['topFiles'], 'rootLeaves': report['rootLeaves'], 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
