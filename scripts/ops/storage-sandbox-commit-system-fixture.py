#!/usr/bin/env python3
"""Build a system-only lab fixture, preserving embedded Docker data by rename.

Not a production migration. Only a NEW owned copy of the frozen journal-test
partition is writable. Source images and all retained root VMs remain intact.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
SOURCE = WORK / 'm4-commit-journal-vm-20261202/isolated-data.ext4'
MARKER = 'quickstart-commit-system-only-fixture-20261202\n'
SSH = ['ssh', '-o', 'ConnectTimeout=5', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-o', 'HostKeyAlias=[127.0.0.1]:24072', '-p', '25972', 'root@127.0.0.1']


def run(args):
    return subprocess.check_output(args, text=True).strip()


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def provision():
    spec = importlib.util.spec_from_file_location('provision', 'scripts/firmware/base-generation-provision.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('phase', choices=['start', 'preserve', 'finish'])
    parser.add_argument('--round', type=int, choices=[1, 2, 3, 4], required=True, help='round 4 is the user-authorized single extra round; previous copies remain untouched')
    args = parser.parse_args()
    ROOT = WORK / ('m4-commit-sysbase-r' + str(args.round) + '-20261202')
    source_proof = json.loads((SOURCE.parent / 'clean-base-proof.json').read_text())
    assert source_proof['status'] == 'passed-isolated-v6-normal-journal-replay-and-full-unmount'
    assert not SOURCE.is_symlink() and SOURCE.stat().st_mode & 0o222 == 0
    assert sha(SOURCE) == source_proof['cleanBaseSHA256']
    data = ROOT / 'system-only.ext4'
    if args.phase == 'start':
        for port in [25972, 25980]:
            assert not run(['ss', '-H', '-ltn', 'sport = :' + str(port)])
        provision().closed([SOURCE])
        ROOT.mkdir(mode=0o700, exist_ok=False)
        (ROOT / '.qs-commit-system-owned').write_text(MARKER)
        with SOURCE.open('rb') as src, data.open('xb') as dest:
            shutil.copyfileobj(src, dest, 4 << 20)
            dest.flush()
            os.fsync(dest.fileno())
        assert sha(data) == source_proof['cleanBaseSHA256']
        base_source = WORK / 'm4-commit-v5-fw-r3-20261202/base-v5.raw'
        assert base_source.is_file() and not base_source.is_symlink() and base_source.stat().st_mode & 0o222 == 0
        base_sha = sha(base_source)
        base = ROOT / 'base-readonly.raw'
        with base_source.open('rb') as src, base.open('xb') as dest:
            shutil.copyfileobj(src, dest, 4 << 20)
            dest.flush()
            os.fsync(dest.fileno())
        base.chmod(0o400)
        assert sha(base) == base_sha and sha(base_source) == base_sha
        provision().closed([base, data])
        run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'raw', '-b', str(base), str(ROOT / 'base.qcow2')])
        kernel = WORK / 'm4-restore-local-20261201/vmlinuz'
        command = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-commit-system-fixture', '-smbios', 'type=1,serial=QS-COMMIT-SYSTEM-20261202', '-pidfile', str(ROOT / 'qemu.pid'), '-kernel', str(kernel), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file=' + str(ROOT / 'base.qcow2') + ',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-COMMIT-SYS-BASE', '-drive', 'file=' + str(data) + ',if=none,id=system-copy,format=raw', '-device', 'virtio-blk-pci,drive=system-copy,serial=QS-COMMIT-SYS-COPY', '-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:25972-:22,hostfwd=tcp:127.0.0.1:25980-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:19', '-chardev', 'socket,id=serial,path=' + str(ROOT / 's') + ',server=on,wait=off,logfile=' + str(ROOT / 'serial-private.log') + ',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
        assert len(os.fsencode(ROOT / 's')) < 108
        run(command)
        pid = int(run(['sudo', '-n', 'cat', str(ROOT / 'qemu.pid')]))
        fds = run(['sudo', '-n', 'ls', '-l', '/proc/' + str(pid) + '/fd'])
        assert str(data) in fds and str(ROOT / 'base.qcow2') in fds
        (ROOT / 'started.json').write_text(json.dumps({'pid': pid, 'sourceSHA256': sha(SOURCE), 'basePath': str(base), 'baseSourcePath': str(base_source), 'baseSHA256': base_sha, 'kernelSHA256': sha(kernel), 'rootEnableCount': 0, 'productionMigration': False}, indent=2) + '\n')
    else:
        assert (ROOT / '.qs-commit-system-owned').read_text() == MARKER
        started = json.loads((ROOT / 'started.json').read_text())
        if args.phase == 'preserve':
            # No following symlinks, no deletes, no mode/xattr changes. Both
            # tar and inode/attribute inventories must match after same-FS mv.
            script = r'''set -eu
set -o pipefail
test "$(cat /sys/class/dmi/id/product_serial)" = QS-COMMIT-SYSTEM-20261202
test "$(uname -r)" = 6.6.144
test "$(cat /sys/class/block/vda/serial)" = QS-COMMIT-SYS-COPY
test "$(cat /sys/class/block/vda/size)" = 4194304
test ! -e /etc/quickstart/sandbox/root.json
test ! -e /etc/quickstart/storage/root-maintenance.json
test ! -e /mnt/qs-system-fixture
mkdir /mnt/qs-system-fixture
mount -t ext4 -o rw /dev/vda /mnt/qs-system-fixture
qs_base=/mnt/qs-system-fixture
test -d "$qs_base/upper/opt/docker" && test ! -L "$qs_base/upper/opt/docker"
test ! -e "$qs_base/.qs-lab-preserved-docker"
test ! -e "$qs_base/upper/etc/quickstart/sandbox/root.json"
test ! -e "$qs_base/upper/etc/quickstart/storage/root-base-generation.json"
qs_device=$(stat -c %d "$qs_base")
test "$(stat -c %d "$qs_base/upper/opt/docker")" = "$qs_device"
qs_inode=$(stat -c %i "$qs_base/upper/opt/docker")
qs_registry=$(sha256sum "$qs_base/upper/etc/quickstart/storage/system-volumes.json" | cut -d ' ' -f 1)
qs_tar=$(cd "$qs_base/upper/opt/docker" && tar -cf - . | sha256sum | cut -d ' ' -f 1)
qs_stat=$(cd "$qs_base/upper/opt/docker" && find . -xdev -exec stat -c '%i:%h:%f:%u:%g:%s:%Y:%n' {} + | sha256sum | cut -d ' ' -f 1)
qs_attrs=$(cd "$qs_base/upper/opt/docker" && getfattr -R -h -d -m '.*' . 2>/dev/null | sha256sum | cut -d ' ' -f 1)
mv "$qs_base/upper/opt/docker" "$qs_base/.qs-lab-preserved-docker"
test "$(stat -c %d "$qs_base/.qs-lab-preserved-docker")" = "$qs_device"
test "$(stat -c %i "$qs_base/.qs-lab-preserved-docker")" = "$qs_inode"
test "$(cd "$qs_base/.qs-lab-preserved-docker" && tar -cf - . | sha256sum | cut -d ' ' -f 1)" = "$qs_tar"
test "$(cd "$qs_base/.qs-lab-preserved-docker" && find . -xdev -exec stat -c '%i:%h:%f:%u:%g:%s:%Y:%n' {} + | sha256sum | cut -d ' ' -f 1)" = "$qs_stat"
test "$(cd "$qs_base/.qs-lab-preserved-docker" && getfattr -R -h -d -m '.*' . 2>/dev/null | sha256sum | cut -d ' ' -f 1)" = "$qs_attrs"
test "$(sha256sum "$qs_base/upper/etc/quickstart/storage/system-volumes.json" | cut -d ' ' -f 1)" = "$qs_registry"
test ! -e "$qs_base/upper/opt/docker"
sync
umount "$qs_base"
! grep -q '/mnt/qs-system-fixture' /proc/self/mountinfo
printf '{"bootId":"%s","dockerInode":"%s","dockerTarSHA256":"%s","dockerStatSHA256":"%s","dockerAttrsSHA256":"%s","registrySHA256":"%s","unmounted":true}\n' "$(cat /proc/sys/kernel/random/boot_id)" "$qs_inode" "$qs_tar" "$qs_stat" "$qs_attrs" "$qs_registry"
'''
            result = subprocess.run(SSH + [script], text=True, capture_output=True, timeout=120)
            (ROOT / 'preserve.log').write_text(result.stdout + result.stderr)
            assert result.returncode == 0, 'preserve failed; leave owned VM/copy intact'
            proof = json.loads(result.stdout)
            assert proof['unmounted'] and proof['registrySHA256'] == source_proof['registrySHA256']
            (ROOT / 'preserved.json').write_text(json.dumps(proof, indent=2) + '\n')
            subprocess.run(SSH + ['poweroff'], capture_output=True, timeout=15)
        else:
            assert not Path('/proc/' + str(started['pid'])).exists(), 'wait for normal shutdown'
            provision().closed([data, ROOT / 'base.qcow2'])
            result = subprocess.run(['e2fsck', '-fn', str(data)], text=True, capture_output=True)
            (ROOT / 'readonly-fsck.log').write_text(result.stdout + result.stderr)
            assert result.returncode == 0, 'no automatic fsck repair'
            assert provision().geometry(data) == source_proof['baseUuid']
            proof = json.loads((ROOT / 'preserved.json').read_text())
            assert sha(SOURCE) == started['sourceSHA256'] and sha(Path(started['basePath'])) == started['baseSHA256'] and sha(Path(started['baseSourcePath'])) == started['baseSHA256']
            data.chmod(0o400)
            proof.update(status='passed-system-only-lab-fixture-with-unchanged-docker-archive', cleanBaseSHA256=sha(data), baseUuid=source_proof['baseUuid'], originalSourceSHA256=source_proof['originalSourceSHA256'], sourceCleanBaseSHA256=source_proof['cleanBaseSHA256'], readonlyFsckExit=0, sourceUnchanged=True, registryOriginalBytesPreserved=True, rootEnableCount=0, formatCount=0, fsckWriteCount=0, productionMigration=False, embeddedDockerCommitSupported=False)
            (ROOT / 'system-base-proof.json').write_text(json.dumps(proof, indent=2) + '\n')
    print(json.dumps({'phase': args.phase, 'status': 'passed-lab-fixture-phase-only', 'productionMigration': False}))


if __name__ == '__main__':
    main()
