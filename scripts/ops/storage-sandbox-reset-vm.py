#!/usr/bin/env python3
"""Start a fresh fenced reset COW VM; retained maintenance and restore VMs are never modified."""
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
    parser.add_argument('--artifact-round', type=int, choices=[1, 2, 3, 4], required=True)
    parser.add_argument('--config-protection', action='store_true')
    parser.add_argument('--config-race', action='store_true', help='new isolated race VM on 24872/24880; preserve the passed VM on 24772/24780')
    parser.add_argument('--partial-reset-test', action='store_true', help='new test-firmware VM on 24972/24980; never patch retained VMs')
    parser.add_argument('--production-ui', action='store_true', help='fresh normal v4 C3 VM in its bounded 251/253/254 slot; preserve earlier VMs')
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--root-commit', action='store_true', help='new v5 commit artifact/VM only; preserve all reset and existing root VMs')
    parser.add_argument('--commit-flow-round', type=int, choices=[2, 3])
    parser.add_argument('--commit-revision', type=int, choices=[1, 2], default=1)
    parser.add_argument('--root-commit-fault', choices=['base', 'clear'], help='new TEST-only VM; retained normal roots never reused')
    args = parser.parse_args()
    assert not args.commit_flow_round or args.root_commit
    assert args.commit_revision == 1 or args.root_commit and args.round == 3 and args.commit_flow_round == 3
    assert not args.root_commit_fault or args.root_commit and not args.commit_flow_round and args.commit_revision == 1
    assert not args.root_commit or not (args.config_protection or args.config_race or args.partial_reset_test or args.production_ui)
    assert not args.config_race or args.config_protection
    assert not args.partial_reset_test or args.config_protection and not args.config_race
    assert not args.production_ui or args.config_protection and not args.config_race and not args.partial_reset_test
    ssh_port, web_port = (24972, 24980) if args.partial_reset_test else (24872, 24880) if args.config_race else (24772, 24780) if args.config_protection else (24672, 24680)
    root = WORK / (('m4-config-v4-r' if args.config_protection else 'm4-reset-native-r') + str(args.round) + '-20261201')
    if args.partial_reset_test:
        root = WORK / ('m4-rf-r' + str(args.round) + '-20261202')
    if args.production_ui:
        root = WORK / ('m4-c3-r' + str(args.round) + '-20261202')
        ssh_port, web_port = {1: (25172, 25180), 2: (25372, 25380), 3: (25472, 25480)}[args.round]
    if args.root_commit:
        root = WORK / (('m4-commit-v5b-r' if args.commit_revision == 2 else 'm4-commit-v5-r') + str(args.round) + '-20261202')
        ssh_port, web_port = {1: (25572, 25580), 2: (25672, 25680), 3: (25772, 25780)}[args.round]
    if args.root_commit_fault:
        root = WORK / ('m4-cf-' + args.root_commit_fault + '-r' + str(args.round) + '-20261202')
        ssh_port, web_port = (26072, 26080) if args.root_commit_fault == 'base' else (26172, 26180)
    assert len(os.fsencode(root / 's')) < 108, 'serial socket must fit native UNIX socket bound'

    def run(command):
        return subprocess.check_output(command, text=True).strip()

    def sha(path):
        h = hashlib.sha256()
        with path.open('rb') as f:
            for chunk in iter(lambda: f.read(4 * 1024 * 1024), b''):
                h.update(chunk)
        return h.hexdigest()

    source = WORK / (('m4-config-v4-fw-r' if args.config_protection else 'm4-reset-v3-r') + str(args.artifact_round) + '-20261201')
    if args.partial_reset_test:
        source = WORK / ('m4-rf-fw-r' + str(args.artifact_round) + '-20261202')
    if args.root_commit:
        source = WORK / ('m4-commit-v5-fw-r' + str(args.artifact_round) + '-20261202')
    if args.commit_flow_round:
        source = WORK / ('m4-commit-flow' + str(args.commit_flow_round) + '-fw-r' + str(args.artifact_round) + '-20261202')
    if args.root_commit_fault:
        source = WORK / ('m4-commit-fault-fw-r' + str(args.artifact_round) + '-20261202')
    artifact = json.loads((source / 'firmware-readback.json').read_text())
    assert artifact['status'] == ('passed-offline-v5-commit-artifact-only' if args.root_commit else 'passed-offline-v4-partial-reset-test-artifact-only' if args.partial_reset_test else 'passed-offline-v4-reset-config-artifact-only' if args.config_protection else 'passed-offline-v3-reset-artifact-only')
    assert not args.partial_reset_test or artifact.get('testFirmwareOnly') is True
    assert not args.root_commit_fault or artifact.get('testFirmwareOnly') is True
    assert artifact['manifest']['version'] == (5 if args.root_commit else 4 if args.config_protection else 3) and len(artifact['firmwareId']) == 64
    image = source / ('base-v5.raw' if args.root_commit else 'base-v4.raw' if args.config_protection else 'base-v3.raw')
    kernel = WORK / 'm4-restore-local-20261201/vmlinuz'
    assert image.is_file() and not image.is_symlink() and image.stat().st_mode & 0o222 == 0
    assert kernel.is_file() and not kernel.is_symlink()
    for port in [str(ssh_port), str(web_port)]:
        assert not run(['ss', '-H', '-ltn', 'sport = :' + port]), 'preserve any existing VM on reserved port'
    before = sha(image)
    assert before == artifact['baseArtifactSHA256']
    args.out.mkdir(exist_ok=False)
    root.mkdir(mode=0o700, exist_ok=False)
    (root / ('.qs-commit-fault-owned' if args.root_commit_fault else '.qs-commit-owned' if args.root_commit else '.qs-reset-owned')).write_text('quickstart-root-commit-fault-v5-20261202\n' if args.root_commit_fault else 'quickstart-root-commit-v5-20261202\n' if args.root_commit else 'quickstart-root-reset-20261201\n')
    (root / 'firmware-readback.json').write_text(json.dumps(artifact, indent=2) + '\n')
    with (root / 'vmlinuz').open('xb') as f:
        f.write(kernel.read_bytes())
        f.flush()
        os.fsync(f.fileno())
    (root / 'vmlinuz').chmod(0o400)
    run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'raw', '-b', str(image), str(root / 'base.qcow2')])
    run(['qemu-img', 'create', '-f', 'qcow2', str(root / 'nvme.qcow2'), '8G'])
    command = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-m4-reset-v3', '-smbios', 'type=1,serial=QS-M4-RESET-20261201', '-pidfile', str(root / 'qemu.pid'), '-kernel', str(root / 'vmlinuz'), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file=' + str(root / 'base.qcow2') + ',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4-RESET-BASE', '-drive', 'file=' + str(root / 'nvme.qcow2') + ',if=none,id=root-target,format=qcow2', '-device', 'nvme,drive=root-target,serial=QS-M4-RESET-ROOT', '-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:24672-:22,hostfwd=tcp:127.0.0.1:24680-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:0b', '-chardev', 'socket,id=serial,path=' + str(root / 's') + ',server=on,wait=off,logfile=' + str(root / 'serial-private.log') + ',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
    if args.config_protection:
        command = [v.replace('quickstart-m4-reset-v3', 'quickstart-m4-config-v4').replace('QS-M4-RESET', 'QS-M4-CONFIG').replace(':24672-', ':24772-').replace(':24680-', ':24780-').replace('52:54:00:3d:0a:0b', '52:54:00:3d:0a:0c') for v in command]
    if args.config_race:
        command = [v.replace(':24772-', ':24872-').replace(':24780-', ':24880-').replace('52:54:00:3d:0a:0c', '52:54:00:3d:0a:0d') for v in command]
    if args.partial_reset_test:
        command = [v.replace(':24772-', ':24972-').replace(':24780-', ':24980-').replace('52:54:00:3d:0a:0c', '52:54:00:3d:0a:0e') for v in command]
    if args.production_ui:
        command = [v.replace(':24772-', ':' + str(ssh_port) + '-').replace(':24780-', ':' + str(web_port) + '-').replace('52:54:00:3d:0a:0c', '52:54:00:3d:0a:10') for v in command]
    if args.root_commit:
        command = [v.replace('quickstart-m4-reset-v3', 'quickstart-m4-commit-v5').replace('QS-M4-RESET', 'QS-M4-COMMIT').replace(':24672-', ':' + str(ssh_port) + '-').replace(':24680-', ':' + str(web_port) + '-').replace('52:54:00:3d:0a:0b', '52:54:00:3d:0a:15') for v in command]
    if args.root_commit_fault:
        command = [v.replace('52:54:00:3d:0a:15', '52:54:00:3d:0a:1a' if args.root_commit_fault == 'base' else '52:54:00:3d:0a:1b') for v in command]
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
    report = {'status': 'started-awaiting-readonly-cold-boot-fence', 'pid': pid, 'dmi': 'QS-M4-RESET-20261201', 'serial': 'QS-M4-RESET-ROOT', 'sshPort': 24672, 'webPort': 24680, 'baseArtifactSHA256': before, 'firmwareId': artifact['firmwareId'], 'kernelSHA256': sha(root / 'vmlinuz'), 'labPath': str(root), 'existingImagesUnmodified': True}
    if args.config_protection:
        report.update(dmi='QS-M4-CONFIG-20261201', serial='QS-M4-CONFIG-ROOT', sshPort=ssh_port, webPort=web_port)
    if args.root_commit:
        report.update(dmi='QS-M4-COMMIT-20261201', serial='QS-M4-COMMIT-ROOT', sshPort=ssh_port, webPort=web_port)
    if args.partial_reset_test:
        report['testFirmwareOnly'] = True
    if args.root_commit_fault:
        report.update(testFirmwareOnly=True, faultMode=args.root_commit_fault)
    (root / 'started.json').write_text(json.dumps(report, indent=2) + '\n')
    (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps(report))


if __name__ == '__main__':
    main()
