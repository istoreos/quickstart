#!/usr/bin/env python3
"""Start only a new owned interruption-test VM, preserving every previous VM."""
import hashlib
import argparse
import json
import os
import subprocess
from pathlib import Path

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
ROOT = WORK / 'm4-interrupt-20261201'


def run(cmd):
    return subprocess.check_output(cmd, text=True).strip()


def main():
    global ROOT
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    args = parser.parse_args()
    if args.round != 1:
        ROOT = WORK / ('m4-interrupt-r' + str(args.round) + '-20261201')
    assert ROOT.is_dir() and not ROOT.is_symlink() and ROOT.stat().st_mode & 0o777 == 0o700
    assert (ROOT / '.qs-firmware-owned').read_text().strip() == 'quickstart-root-interrupt-20261201'
    evidence = json.loads((ROOT / 'firmware-readback.json').read_text())
    assert evidence['status'] == 'passed-offline-interruption-test-artifact-only'
    assert evidence.get('partialProofIncludesMemory') is True
    for name in ['qemu.pid', 'base.qcow2', 'nvme.qcow2', 'vmlinuz']:
        assert not (ROOT / name).exists()
    for port in ['24472', '24480']:
        assert not run(['ss', '-H', '-ltn', 'sport = :' + port])
    image = ROOT / 'base-interrupt.raw'
    assert image.is_file() and not image.is_symlink() and image.stat().st_mode & 0o222 == 0
    digest = hashlib.sha256()
    with image.open('rb') as file:
        for block in iter(lambda: file.read(4 * 1024 * 1024), b''):
            digest.update(block)
    run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'raw', '-b', str(image), str(ROOT / 'base.qcow2')])
    run(['qemu-img', 'create', '-f', 'qcow2', str(ROOT / 'nvme.qcow2'), '8G'])
    kernel = WORK / 'm4-restore-v2-20261201/vmlinuz'
    assert kernel.is_file() and not kernel.is_symlink()
    kernel_bytes = kernel.read_bytes()
    kernel_sha = hashlib.sha256(kernel_bytes).hexdigest()
    assert kernel_sha == 'e03249ea5a1e04578db57b953cf07552e6cb0e442c5583abe726c8b16a78ad91'
    with (ROOT / 'vmlinuz').open('xb') as file:
        file.write(kernel_bytes)
        file.flush()
        os.fsync(file.fileno())
    (ROOT / 'vmlinuz').chmod(0o400)
    cmd = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-m4-root-interruption', '-smbios', 'type=1,serial=QS-M4-INTERRUPT-20261201', '-pidfile', str(ROOT / 'qemu.pid'), '-kernel', str(ROOT / 'vmlinuz'), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file=' + str(ROOT / 'base.qcow2') + ',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4-INTERRUPT-BASE', '-drive', 'file=' + str(ROOT / 'nvme.qcow2') + ',if=none,id=root-target,format=qcow2', '-device', 'nvme,drive=root-target,serial=QS-M4-INTERRUPT-ROOT', '-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:24472-:22,hostfwd=tcp:127.0.0.1:24480-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:09', '-chardev', 'socket,id=serial,path=' + str(ROOT / 'serial.sock') + ',server=on,wait=off,logfile=' + str(ROOT / 'serial-private.log') + ',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
    run(cmd)
    pid = int(run(['sudo', '-n', 'cat', str(ROOT / 'qemu.pid')]))
    assert run(['sudo', '-n', 'readlink', '/proc/' + str(pid) + '/exe']).endswith('/qemu-system-x86_64')
    fds = run(['sudo', '-n', 'ls', '-l', '/proc/' + str(pid) + '/fd'])
    assert str(ROOT / 'base.qcow2') in fds and str(ROOT / 'nvme.qcow2') in fds and str(image) in fds
    report = {'status': 'started-awaiting-guest-readback', 'pid': pid, 'dmi': 'QS-M4-INTERRUPT-20261201', 'requestedRootSourceSerial': 'QS-M4-INTERRUPT-ROOT', 'sshPort': 24472, 'webPort': 24480, 'firmwareId': evidence['firmwareId'], 'baseArtifactSHA256': digest.hexdigest(), 'kernelSHA256': kernel_sha, 'parentsReadOnly': True, 'qemuFDsChecked': True, 'previousVMsUntouched': True}
    (ROOT / 'started.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps(report))


if __name__ == '__main__':
    main()
