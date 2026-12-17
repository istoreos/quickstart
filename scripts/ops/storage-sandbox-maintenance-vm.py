#!/usr/bin/env python3
"""Start a new maintenance-only COW VM; retained restore VMs are never modified."""
import argparse
import hashlib
import json
import os
import subprocess
from pathlib import Path

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    root = WORK / ('m4-maintenance-r' + str(args.round) + '-20261201')
    assert len(os.fsencode(root / 's')) < 108, 'serial socket must fit native UNIX socket bound'
    root.mkdir(mode=0o700, exist_ok=False)

    def run(command):
        return subprocess.check_output(command, text=True).strip()

    def sha(path):
        h = hashlib.sha256()
        with path.open('rb') as f:
            for chunk in iter(lambda: f.read(4 * 1024 * 1024), b''):
                h.update(chunk)
        return h.hexdigest()

    source = WORK / 'm4-restore-v2-20261201'
    artifact = json.loads((source / 'firmware-readback.json').read_text())
    assert artifact['status'] == 'passed-offline-artifact-only'
    assert artifact['firmwareId'] == '6e3bbe80776f3b197fbc566a3fa5255fe5c76cdc3a345a4d0530e8a160fae39f'
    image = source / 'base-v2.raw'
    kernel = WORK / 'm4-restore-local-20261201/vmlinuz'
    assert image.is_file() and not image.is_symlink() and image.stat().st_mode & 0o222 == 0
    assert kernel.is_file() and not kernel.is_symlink()
    for port in ['24572', '24580']:
        assert not run(['ss', '-H', '-ltn', 'sport = :' + port]), 'preserve any existing VM on reserved port'
    before = sha(image)
    (root / '.qs-maintenance-owned').write_text('quickstart-root-maintenance-20261201\n')
    (root / 'firmware-readback.json').write_text(json.dumps(artifact, indent=2) + '\n')
    with (root / 'vmlinuz').open('xb') as f:
        f.write(kernel.read_bytes())
        f.flush()
        os.fsync(f.fileno())
    (root / 'vmlinuz').chmod(0o400)
    run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'raw', '-b', str(image), str(root / 'base.qcow2')])
    run(['qemu-img', 'create', '-f', 'qcow2', str(root / 'nvme.qcow2'), '8G'])
    command = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-m4-maintenance', '-smbios', 'type=1,serial=QS-M4-MAINT-20261201', '-pidfile', str(root / 'qemu.pid'), '-kernel', str(root / 'vmlinuz'), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file=' + str(root / 'base.qcow2') + ',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4-MAINT-BASE', '-drive', 'file=' + str(root / 'nvme.qcow2') + ',if=none,id=root-target,format=qcow2', '-device', 'nvme,drive=root-target,serial=QS-M4-MAINT-ROOT', '-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:24572-:22,hostfwd=tcp:127.0.0.1:24580-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:0a', '-chardev', 'socket,id=serial,path=' + str(root / 's') + ',server=on,wait=off,logfile=' + str(root / 'serial-private.log') + ',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
    try:
        run(command)
    except subprocess.CalledProcessError as exc:
        (args.out / 'review.json').write_text(json.dumps({'status': 'failed-launch-preserve-owned-images', 'exitCode': exc.returncode, 'labPath': str(root), 'storageApiPosts': 0}, indent=2) + '\n')
        raise
    pid = int(run(['sudo', '-n', 'cat', str(root / 'qemu.pid')]))
    assert run(['sudo', '-n', 'readlink', '/proc/' + str(pid) + '/exe']).endswith('/qemu-system-x86_64')
    fds = run(['sudo', '-n', 'ls', '-l', '/proc/' + str(pid) + '/fd'])
    assert str(root / 'base.qcow2') in fds and str(root / 'nvme.qcow2') in fds
    assert sha(image) == before
    report = {'status': 'started-awaiting-readonly-cold-boot-fence', 'pid': pid, 'dmi': 'QS-M4-MAINT-20261201', 'serial': 'QS-M4-MAINT-ROOT', 'sshPort': 24572, 'webPort': 24580, 'baseArtifactSHA256': before, 'firmwareId': artifact['firmwareId'], 'kernelSHA256': sha(root / 'vmlinuz'), 'labPath': str(root), 'existingImagesUnmodified': True}
    (root / 'started.json').write_text(json.dumps(report, indent=2) + '\n')
    (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps(report))


if __name__ == '__main__':
    main()
