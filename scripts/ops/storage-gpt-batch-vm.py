#!/usr/bin/env python3
"""Create an owned storage acceptance VM; preserve every retained root/fault VM."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def root_qualified_round(number, extra, extra2=False):
    if extra2:
        return not extra and number == 5
    return number == 4 if extra else number in [1, 2, 3]


def require_native_package_binding(firmware, installed, install_sha, review_sha):
    assert firmware['packageInstallProofSHA256'] == install_sha, 'immutable artifact installation proof changed'
    assert installed['status'] == 'passed-native-offline-SDK-install-only'
    assert installed['packageReviewSHA256'] == review_sha, 'package review is not the one installed in the immutable artifact'
    assert firmware.get('qualification', 'legacy-20261203') == installed.get('qualification', 'legacy-20261203'), 'native qualification scopes differ'


def require_lab_headroom(available, free, guest_mib):
    assert available >= 4 * 1024**3 + guest_mib * 1024**2, 'reserve host memory before allocating another lab guest'
    assert free >= 29 * 1024**3, 'reserve 25GiB SSD plus bounded test growth'


def vm_console_path(root, manual, number):
    if manual:
        assert number in [1, 2, 3]
        return Path('/tmp') / ('qs-storage-manual-20261205-r' + str(number)) / 's'
    return root / 's'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--round', type=int, choices=[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11], required=True)
    p.add_argument('--milestone', choices=['gpt', 'consumer', 'root-package', 'root-qualified', 'root-maintenance', 'manual'], default='gpt')
    p.add_argument('--packages-review', type=Path, help='required passed P1 SDK payload review for consumer VMs')
    p.add_argument('--manual-payload', type=Path, help='explicit manual payload proof; never SDK qualification')
    p.add_argument('--manual-raid-fixture', action='store_true', help='two new 512MiB disposable RAID members on manual R3 only')
    p.add_argument('--firmware-review', type=Path, help='required passed native offline artifact for root-qualified VMs only')
    p.add_argument('--authorized-consumer-extra1', action='store_true', help='user-approved one extra M5.3 P2 round only')
    p.add_argument('--authorized-copy-extra1', action='store_true', help='user-approved single E1 diagnostic round after the first three only')
    p.add_argument('--authorized-copy-extra2', action='store_true', help='user-approved single E1 stack diagnostic with a 1GiB guest')
    p.add_argument('--ui-sector-size', type=int, choices=[512, 4096], default=512)
    p.add_argument('--clone-batch', type=Path, help='offline frozen owned 128-partition source; originals remain read-only')
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    consumer = a.milestone == 'consumer'
    root_package = a.milestone == 'root-package'
    manual = a.milestone == 'manual'
    assert bool(a.manual_payload) == manual
    assert not a.manual_raid_fixture or manual and a.round == 3
    root_maintenance = a.milestone in ['root-maintenance', 'manual']
    root_qualified = a.milestone == 'root-qualified' or root_maintenance
    assert not a.authorized_copy_extra1 or root_qualified and a.round == 4
    assert not a.authorized_copy_extra2 or root_qualified and a.round == 5 and not a.authorized_copy_extra1
    if root_package:
        assert a.round <= 3 and not a.authorized_consumer_extra1
    if root_maintenance:
        assert a.round in [1, 2, 3] and not any([a.authorized_copy_extra1, a.authorized_copy_extra2, a.authorized_consumer_extra1])
    if root_qualified:
        assert root_qualified_round(a.round, a.authorized_copy_extra1, a.authorized_copy_extra2) and not a.authorized_consumer_extra1
    if not root_qualified:
        assert a.firmware_review is None
    else:
        assert a.firmware_review and not a.firmware_review.is_symlink()
    if consumer or root_package or root_qualified:
        assert (a.round <= 3 or a.round == 4 and (a.authorized_consumer_extra1 or a.authorized_copy_extra1) or a.round == 5 and a.authorized_copy_extra2) and a.clone_batch is None and a.ui_sector_size == 512
        assert not a.authorized_consumer_extra1 or a.round == 4
        assert a.packages_review and not a.packages_review.is_symlink()
        packages = json.loads(a.packages_review.read_text())
        assert packages['status'] == 'passed-exact-storage-SDK-package-payloads-only'
        assert {v['metadata']['Package'] for v in packages['packages']} == {'quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd'}
        assert packages['installCount'] == 0 and not packages['runtimeAcceptance']
    family = 'manual' if manual else 'rootmaint' if root_maintenance else 'rootqual' if root_qualified else ('rootpkg' if root_package else ('consumer' if consumer else 'gpt'))
    stamp = '20261205' if manual else '20261204' if root_maintenance else '20261203' if consumer or root_package or root_qualified else '20261202'
    manual_work = Path(__file__).resolve().parents[2] / 'bin/storage-manual-20261205'
    root = manual_work / ('vm-r' + str(a.round)) if manual else WORK / ('m5-' + family + '-r' + str(a.round) + '-' + stamp)
    ssh, web = (29072, 29080) if manual else (28572, 28580) if root_maintenance else (28072, 28080) if root_qualified else ((27772, 27780) if root_package else ((27372, 27380) if consumer else (26272, 26280)))
    ssh, web = ssh + (a.round - 1) * 100, web + (a.round - 1) * 100
    dmi = 'QS-M5-' + family.upper() + '-' + stamp
    serial_prefix = 'QS-M5-' + family.upper() + '-'
    source = WORK / 'm4-commit-flow3-fw-r1-20261202'
    proof = json.loads((source / 'firmware-readback.json').read_text())
    image = source / 'base-v5.raw'
    kernel = WORK / 'm4-restore-local-20261201/vmlinuz'
    if root_qualified:
        proof = json.loads(a.firmware_review.read_text())
        assert proof['status'] == ('passed-offline-manual-v5-artifact-only' if manual else 'passed-offline-native-SDK-v5-artifact-only') and proof['coldBootVerified'] is False
        owner = Path(proof['artifactPath'])
        scope = proof.get('qualification', 'legacy-20261203')
        if manual:
            assert scope == 'manual-20261205' and proof['SDKQualified'] is False
            assert owner == manual_work / ('artifact-r' + str(a.round))
            marker = 'quickstart-manual-image-20261205\n'
        elif scope == 'commit-source-20261204':
            assert root_maintenance, 'new commit-source artifact is not E1 qualification'
            assert owner.parent == WORK and owner.name in ['m5-native-root-source-r' + str(n) + '-20261204' for n in [1, 2, 3]]
            marker = 'quickstart-native-package-image-commit-source-20261204\n'
        else:
            assert scope == 'legacy-20261203'
            assert owner.parent == WORK and owner.name in ['m5-native-root-fw-r' + str(n) + '-20261203' for n in [1, 2, 3]]
            marker = 'quickstart-native-package-image-20261203\n'
        assert (owner / ('.qs-manual-image-owned' if manual else '.qs-native-package-owned')).read_text() == marker
        assert proof['buildAttempt'] in [1, 2, 3]
        install_proof = owner / ('manual-payload.json' if manual else 'package-install.json')
        if manual:
            assert a.manual_payload.resolve() == install_proof.resolve() and sha(install_proof) == proof['manualPayloadProofSHA256']
            installed = json.loads(install_proof.read_text())
            assert installed['status'] == 'passed-offline-manual-payload-only' and installed['SDKQualified'] is False
            assert installed['baselinePackageReviewSHA256'] == sha(a.packages_review)
        else:
            require_native_package_binding(proof, json.loads(install_proof.read_text()), sha(install_proof), sha(a.packages_review))
        image = owner / ('b' + str(proof['buildAttempt'])) / 'base-native-v5.raw'
        assert str(image) == proof['imagePath'] and sha(kernel) == proof['kernelSHA256']
    else:
        assert proof['status'] == 'passed-offline-v5-commit-artifact-only' and not proof.get('testFirmwareOnly')
    assert image.is_file() and not image.is_symlink() and image.stat().st_mode & 0o222 == 0
    assert sha(image) == proof['baseArtifactSHA256']
    for port in [ssh, web]:
        assert not subprocess.check_output(['ss', '-H', '-ltn', 'sport = :' + str(port)], text=True), 'preserve occupied port'
    serial_socket = vm_console_path(root, manual, a.round)
    assert len(str(serial_socket).encode()) < 108
    if manual:
        assert not serial_socket.parent.exists(), 'preserve any existing manual console owner'
    available = next(int(line.split()[1]) * 1024 for line in Path('/proc/meminfo').read_text().splitlines() if line.startswith('MemAvailable:'))
    stats = os.statvfs(manual_work if manual else WORK)
    if manual:
        assert available >= 5 * 1024**3 and stats.f_bavail * stats.f_frsize >= 10 * 1024**3, 'manual VM headroom'
    else:
        require_lab_headroom(available, stats.f_bavail * stats.f_frsize, 1024 if a.authorized_copy_extra2 or root_maintenance else 512)
    a.out.mkdir(exist_ok=False)
    root.mkdir(mode=0o700, exist_ok=False)
    if manual:
        serial_socket.parent.mkdir(mode=0o700, exist_ok=False)
        (serial_socket.parent / '.qs-manual-console-owned').write_text(str(root) + '\n')
    (root / ('.qs-' + family + '-owned')).write_text('quickstart-' + family + '-acceptance-' + stamp + '\n')
    (root / 'firmware-readback.json').write_text(json.dumps(proof, indent=2) + '\n')
    (root / 'vmlinuz').open('xb').write(kernel.read_bytes())
    (root / 'vmlinuz').chmod(0o400)

    def run(args):
        return subprocess.check_output(args, text=True).strip()

    clone = None
    if a.clone_batch:
        parent = a.clone_batch
        assert a.round in [3, 4, 5, 6, 7, 8] and parent == WORK / 'm5-gpt-r1-20261202'
        assert (parent / '.qs-gpt-owned').read_text() == 'quickstart-gpt-acceptance-20261202\n'
        clone = json.loads((parent / 'frozen.json').read_text())
        assert clone['status'] == 'frozen-offline-owned-128-partition-source'
        assert not Path('/proc/' + str(clone['pid'])).exists()
        for name in ['base', 'batch', 'ui']:
            source_disk = parent / (name + '.qcow2')
            assert not source_disk.is_symlink() and source_disk.stat().st_mode & 0o222 == 0
            assert sha(source_disk) == clone['hashes'][name]
        for name in ['base', 'batch']:
            run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'qcow2', '-b', str(parent / (name + '.qcow2')), str(root / (name + '.qcow2'))])
    else:
        run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'raw', '-b', str(image), str(root / 'base.qcow2')])
        run(['qemu-img', 'create', '-f', 'qcow2', str(root / 'batch.qcow2'), '8G'])
    run(['qemu-img', 'create', '-f', 'qcow2', str(root / 'ui.qcow2'), '2G'])
    raid_members = []
    if a.manual_raid_fixture:
        for name in ['raida', 'raidb']:
            file = root / (name + '.qcow2')
            run(['qemu-img', 'create', '-f', 'qcow2', str(file), '512M'])
            raid_members.append({'name': name, 'path': str(file), 'serial': 'QS-M5-MANUAL-' + name.upper(), 'bytes': '536870912'})
    if a.round == 4 and a.milestone == 'gpt':
        run(['qemu-img', 'create', '-f', 'qcow2', str(root / 'probe.qcow2'), '256M'])
    cmd = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-m5-' + family, '-smbios', 'type=1,serial=' + dmi, '-pidfile', str(root / 'qemu.pid'), '-kernel', str(root / 'vmlinuz'), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file=' + str(root / 'base.qcow2') + ',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=' + serial_prefix + 'BASE']
    if a.authorized_copy_extra2 or root_maintenance:
        cmd[cmd.index('-m') + 1] = '1024'
    for name in ['batch', 'ui']:
        cmd += ['-drive', 'file=' + str(root / (name + '.qcow2')) + ',if=none,id=' + name + ',format=qcow2', '-device', 'nvme,drive=' + name + ',serial=' + (serial_prefix + name.upper())[:20]]
        if name == 'ui':
            cmd[-1] += ',logical_block_size=' + str(a.ui_sector_size) + ',physical_block_size=' + str(a.ui_sector_size)
    for member in raid_members:
        cmd += ['-drive', 'file=' + member['path'] + ',if=none,id=' + member['name'] + ',format=qcow2', '-device', 'nvme,drive=' + member['name'] + ',serial=' + member['serial']]
    if a.round == 4 and a.milestone == 'gpt':
        cmd += ['-drive', 'file=' + str(root / 'probe.qcow2') + ',if=none,id=probe,format=qcow2', '-device', 'nvme,drive=probe,serial=QS-M5-GPT-PROBE']
    cmd += ['-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:' + str(ssh) + '-:22,hostfwd=tcp:127.0.0.1:' + str(web) + '-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:20', '-chardev', 'socket,id=serial,path=' + str(serial_socket) + ',server=on,wait=off,logfile=' + str(root / 'serial-private.log') + ',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
    run(cmd)
    pid = int(run(['sudo', '-n', 'cat', str(root / 'qemu.pid')]))
    assert run(['sudo', '-n', 'readlink', '/proc/' + str(pid) + '/exe']).endswith('/qemu-system-x86_64')
    fds = run(['sudo', '-n', 'ls', '-l', '/proc/' + str(pid) + '/fd'])
    assert all(str(root / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    assert all(member['path'] in fds for member in raid_members)
    assert sha(image) == proof['baseArtifactSHA256']
    report = {'status': 'started-new-owned-' + family + '-vm-cold-verification-pending', 'round': a.round, 'pid': pid, 'labPath': str(root), 'sshPort': ssh, 'webPort': web, 'dmi': dmi, 'batchSerial': (serial_prefix + 'BATCH')[:20], 'uiSerial': (serial_prefix + 'UI')[:20], 'baseArtifactSHA256': proof['baseArtifactSHA256'], 'firmwareId': proof['firmwareId'], 'kernelSHA256': sha(root / 'vmlinuz'), 'sourceUnchanged': True, 'storageApplyCount': 0, 'purpose': 'ordinary GPT only; immutable old root firmware does not qualify new sandbox runtime'}
    report['uiLogicalSectorBytes'] = a.ui_sector_size
    if a.round == 4 and a.milestone == 'gpt':
        report['probeSerial'] = 'QS-M5-GPT-PROBE'
    if 4 <= a.round <= 8:
        report['additionalRoundAuthorization'] = 'user-confirmed-one-diagnostic-fix-and-acceptance-round'
    if a.round >= 9:
        report['milestone'] = 'M5.2 ordinary MBR rebuild C round ' + str(a.round - 8)
        report['purpose'] = 'new disposable ordinary MBR fixtures only; old GPT and sandbox VMs unchanged'
        report['authorization'] = 'original task finite next-milestone gate; maximum three failures'
    if clone:
        report['frozenSource'] = clone
    if consumer:
        report['milestone'] = 'M5.3 P2/P3 consumer round ' + str(a.round)
        report['purpose'] = 'new disposable package/consumer fixture only; old GPT/MBR and root VMs unchanged; root runtime not qualified'
        report['authorization'] = 'original task finite next-milestone gate; maximum three failures'
        report['packageReviewSHA256'] = sha(a.packages_review)
        if a.round == 4:
            report['additionalRoundAuthorization'] = 'user-approved-P2-extra1-20261203'
    if root_package:
        report['milestone'] = 'M5.3 root package qualification round ' + str(a.round)
        report['purpose'] = 'new disposable root/package diagnosis only; passed consumer and all old roots unchanged'
        report['authorization'] = 'original task remaining root-runtime gap; maximum three failures per gate'
        report['packageReviewSHA256'] = sha(a.packages_review)
    if root_qualified:
        report['milestone'] = 'M5.3 Q3 native immutable root qualification round ' + str(a.round)
        report['purpose'] = 'new immutable SDK package image and fresh private base; no old root or online package replacement'
        report['authorization'] = 'original task remaining root-runtime gate; maximum three failures'
        report['packageReviewSHA256'] = sha(a.packages_review)
        report['firmwareReviewSHA256'] = sha(a.firmware_review)
        report['baseUuid'] = proof['baseUuid']
        report['rootRuntimeQualified'] = False
        if a.authorized_copy_extra1:
            report['milestone'] = 'M5.3 E1 user-approved extra1 diagnostic round'
            report['authorization'] = 'user-approved-E1-extra1-20261203'
            report['additionalRoundAuthorization'] = 'user-approved-E1-extra1-20261203'
        if a.authorized_copy_extra2:
            report['milestone'] = 'M5.3 E1 user-approved extra2 stack diagnostic round'
            report['authorization'] = 'user-approved-E1-extra2-20261204'
            report['additionalRoundAuthorization'] = 'user-approved-E1-extra2-20261204'
            report['memoryMiB'] = 1024
            report['vCPUs'] = 2
    if root_maintenance:
        report.update(milestone='M5.3 E3 native maintenance round ' + str(a.round), authorization='original-task-E3-native-maintenance-three-rounds', memoryMiB=1024, vCPUs=2, purpose='new disposable SDK root maintenance only; every E1 root and failure scene retained')
    if manual:
        report.update(deploymentKind='manual-payload', SDKQualified=False, authorization='user-manual-functional-validation-20261205', purpose='manual backend guard Web on isolated native OS; no new SDK package claim', manualPayloadProofSHA256=sha(a.manual_payload), serialSocket=str(serial_socket))
        if raid_members:
            report['manualRAIDMembers'] = raid_members
    (root / 'started.json').write_text(json.dumps(report, indent=2) + '\n')
    (a.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({k: report[k] for k in ['status', 'pid', 'labPath', 'sshPort', 'webPort', 'sourceUnchanged']}))


if __name__ == '__main__':
    main()
