#!/usr/bin/env python3
"""Compose a NEW private v5 lab image from native-installed SDK packages."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import uuid

from importlib.util import spec_from_file_location, module_from_spec

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def load(name, path):
    spec = spec_from_file_location(name, path)
    result = module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--installed', type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], required=True)
    p.add_argument('--block-size', type=int, choices=[262144, 1048576], default=262144)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    installed = json.loads(a.installed.read_text())
    manual = installed.get('deploymentKind') == 'manual-payload'
    assert installed['status'] == ('passed-offline-manual-payload-only' if manual else 'passed-native-offline-SDK-install-only')
    root = Path(installed['artifactPath'])
    scope = installed.get('qualification', 'legacy-20261203')
    image_scope = load('native_image', 'scripts/firmware/manual-storage-image.py' if manual else 'scripts/firmware/native-package-image.py')
    expected_root, marker = image_scope.manual_scope(installed['round']) if manual else image_scope.native_scope(scope, installed['round'])
    assert root == expected_root
    assert (root / ('.qs-manual-image-owned' if manual else '.qs-native-package-owned')).read_text() == marker
    tree = root / 'tree'
    if manual:
        image_scope.validate_payload(installed, tree)
        image_scope.validate_initial_docker(installed, tree)
    output = root / ('b' + str(a.attempt))
    output.mkdir(mode=0o700, exist_ok=False)
    a.out.mkdir(exist_ok=False)
    compose = load('compose', 'scripts/firmware/compose-sandbox-lab.py')
    provision = load('provision', 'scripts/firmware/base-generation-provision.py')
    stage = load('stage', 'scripts/firmware/root-sandbox-stage.py')
    source = WORK / 'm4-firmware/base-original.raw'
    original_rom = WORK / 'm4-firmware/rom-original.squashfs'
    private_source = WORK / 'm4-commit-flow3-fw-r1-20261202/base-new.ext4'
    private_proof = json.loads((private_source.parent / 'firmware-readback.json').read_text())
    assert sha(source) == installed['sourceSHA256'] and sha(original_rom) == installed['sourceROMSHA256']
    assert sha(private_source) == private_proof['basePayloadSHA256'] and private_source.stat().st_mode & 0o222 == 0
    runtime = Path(installed['runtimePath']) if manual else WORK / ('e3-source-block-release-20261204/quickstart-binary-0.18.1-test20261204a' if scope == 'commit-source-20261204' else 'm5-extra1-release-20261203/quickstart-binary-0.18.1-test20261203a')
    guard = runtime / 'quickstart-storage-guard.x86_64'
    thin = WORK / 'bin/m4/thin_check-static'
    expected_guard = sha(tree / 'usr/libexec/quickstart-storage-guard')
    manifest_input = dict(line.split('=', 1) for line in (runtime / 'MANIFEST').read_text().splitlines())
    assert sha(guard) == expected_guard == manifest_input['quickstart-storage-guard.x86_64']
    if scope == 'legacy-20261203':
        assert expected_guard == '646ca2f2eed21a1cbd220893f6c72ec79f1189646fcb254f2efd53bf5585d863'
    elif not manual:
        assert manifest_input['version'] == '0.18.1-test20261204a'
    assert sha(thin) == private_proof['manifest']['files']['/usr/sbin/thin_check']
    provision.closed([source, original_rom, private_source, guard, thin])
    (output / '.qs-firmware-owned').write_text(provision.MARKER + '\n')
    r = {'status': 'new-native-root-artifact-pending', 'artifactPath': str(root), 'qualification': scope, 'buildAttempt': a.attempt,
         'checks': [], 'packageInstallProofSHA256': sha(a.installed), 'sourceSHA256': sha(source),
         'sourceROMSHA256': sha(original_rom), 'privateFixtureSourceUnchanged': True,
         'existingFilesystemFormatCount': 0, 'newEmptyFilesystemFormatCount': 0,
         'livePackageInstallRequests': 0, 'storageApplyCount': 0, 'rebootRequests': 0, 'rootRuntimeQualified': False, 'deploymentKind': 'manual-payload' if manual else 'native-sdk', 'SDKQualified': not manual}

    if manual:
        r['manualPayloadProofSHA256'] = r.pop('packageInstallProofSHA256')

    def save():
        text = json.dumps(r, ensure_ascii=False, indent=2) + '\n'
        (output / 'firmware-readback.json').write_text(text)
        (a.out / 'review.json').write_text(text)

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def packed(name):
        return subprocess.check_output(['unsquashfs', '-cat', str(rom), name.lstrip('/')])

    try:
        baseline = subprocess.check_output(['unsquashfs', '-cat', str(original_rom), 'usr/sbin/mount_root']).decode()
        expected_mount = stage.patch(baseline, root_commit=True).encode()
        (tree / '.qs-firmware-owned').touch(exist_ok=True)
        if (tree / 'usr/sbin/mount_root').read_bytes() == baseline.encode():
            stage.stage(tree, guard, thin, root_commit=True)
        else:
            assert (tree / 'usr/sbin/mount_root').read_bytes() == expected_mount
        stage.stage_runtime_entry(tree)
        estimate = subprocess.run([str(tree / 'usr/sbin/thin_metadata_size'), '--block-size', '65536b',
                                   '--pool-size', '8589934592b', '--max-thins', '256', '--unit', 'b', '--numeric-only'],
                                  check=True, capture_output=True, text=True)
        r['thinMetadataEstimateBytes'] = int(estimate.stdout.strip())
        check('reviewed immutable toolbox provides its original metadata-size entry', r['thinMetadataEstimateBytes'] > 0 and sha(tree / 'usr/sbin/thin_metadata_size') == sha(thin))
        for name in ['usr/sbin/quickstart', 'usr/libexec/quickstart-storage-guard', 'etc/init.d/quickstart',
                     'etc/rc.d', 'www/luci-static/quickstart/index.js']:
            current = tree / name
            if not current.is_dir():
                current = current.parent
            while current != tree:
                assert not current.is_symlink()
                current.chmod(current.stat().st_mode & ~0o022)
                current = current.parent
        rom = output / 'rom-native-v5.squashfs'
        devices = subprocess.check_output(['unsquashfs', '-lln', str(original_rom), 'dev'], text=True)
        nodes = [line for line in devices.splitlines() if line[:1] in ['c', 'b']]
        assert len(nodes) == 1 and nodes[0].startswith('crw-------') and '5,' in nodes[0] and nodes[0].endswith('/dev/console')
        # Native opkg may reuse inodes. Reloading extraction-time fakeroot
        # state can therefore misclassify new regular control scripts as old
        # symlinks. Start fresh and recreate the sole reviewed device node in
        # the same session that packs it; all artifact ownership is root.
        packing = '''set -eu
test -f "$1/.qs-firmware-owned"
test ! -L "$1/dev/console"
rm -- "$1/dev/console"
mknod -m 600 "$1/dev/console" c 5 1
exec mksquashfs "$1" "$2" -noappend -no-progress -comp xz -b "$3" -Xbcj x86 -all-root -processors 2
'''
        with (output / 'pack.log').open('x') as log:
            subprocess.run(['fakeroot', '--', 'bash', '-c', packing, '--', str(tree), str(rom), str(a.block_size)], check=True, stdout=log, stderr=subprocess.STDOUT)
        assert 'Failed to read' not in (output / 'pack.log').read_text(), 'packed file omission is not accepted'
        manifest = json.loads(packed('/usr/share/quickstart/root-sandbox.json'))
        assert manifest['version'] == 5 and manifest['protocol'] == 'quickstart-root-sandbox-v1'
        assert set(manifest['files']) == set(stage.FILES)
        for name, digest in manifest['files'].items():
            assert hashlib.sha256(packed(name)).hexdigest() == digest
        assert manifest['files']['/usr/libexec/quickstart-storage-guard'] == expected_guard
        assert packed('/usr/sbin/mount_root') == expected_mount
        entry = subprocess.check_output(['unsquashfs', '-lln', str(rom), 'usr/sbin/thin_metadata_size'], text=True)
        assert entry.rstrip().endswith(' -> thin_check')
        r['thinMetadataEntry'] = {'target': 'thin_check', 'toolSHA256': sha(thin)}
        r['manifest'] = manifest
        # Firmware.ID marshals its struct keys in this stable order.
        identity = {key: manifest[key] for key in ['version', 'protocol', 'kernel', 'files']}
        identity['files'] = dict(sorted(identity['files'].items()))
        r['firmwareId'] = hashlib.sha256(json.dumps(identity, separators=(',', ':')).encode()).hexdigest()
        check('immutable v5 manifest and exact seven dependencies read back', True)
        for name in ['usr/sbin/quickstart', 'etc/init.d/quickstart', 'etc/init.d/dockerd',
                     'etc/hotplug.d/block/10-mount', 'usr/bin/dockerd', 'www/luci-static/quickstart/index.js']:
            assert packed(name) == (tree / name).read_bytes()
        console = subprocess.check_output(['unsquashfs', '-ll', str(rom), 'dev/console'], text=True)
        check('native SDK runtime bytes and console character node preserved', any(line.startswith('crw') and '5,' in line for line in console.splitlines()))
        controls = {}
        for package in ['quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd']:
            for file in sorted((tree / 'usr/lib/opkg/info').glob(package + '.*')):
                name = str(file.relative_to(tree))
                if file.is_symlink():
                    listing = subprocess.check_output(['unsquashfs', '-lln', str(rom), name], text=True)
                    assert listing.rstrip().endswith(' -> ' + os.readlink(file)), name
                else:
                    assert packed(name) == file.read_bytes(), name
                controls[name] = sha(file)
        assert packed('usr/lib/opkg/status') == (tree / 'usr/lib/opkg/status').read_bytes()
        r['packageControlHashes'] = controls
        r['squashfsBlockBytes'] = a.block_size
        check('all four package control scripts lists metadata and installed status read back', len(controls) >= 16)
        with source.open('rb') as stream:
            size, header, entries, parts = compose.read_gpt(stream)
        r['romBytes'] = rom.stat().st_size
        r['romSHA256'] = sha(rom)
        check('new ROM fits original partition without GPT or boot layout changes', rom.stat().st_size <= (parts[2][1] - parts[2][0] + 1) * 512)
        partition = output / 'base-fresh.ext4'
        length = (parts[3][1] - parts[3][0] + 1) * 512
        with partition.open('xb') as stream:
            stream.truncate(length)
        base_uuid = str(uuid.uuid4())
        subprocess.run(['mkfs.ext4', '-q', '-F', '-b', '4096', '-L', 'etc', '-U', base_uuid, str(partition)], check=True, capture_output=True)
        r['newEmptyFilesystemFormatCount'] = 1
        r['baseUuid'] = base_uuid
        provision.closed([partition])
        assert provision.geometry(partition) == base_uuid
        created = set()

        def directory(name, mode='040755'):
            if name in created:
                return
            parent = str(Path(name).parent)
            if parent != '/':
                directory(parent)
            provision.debug(partition, 'mkdir ' + name, write=True)
            for key, value in [('mode', mode), ('uid', '0'), ('gid', '0')]:
                provision.debug(partition, 'set_inode_field ' + name + ' ' + key + ' ' + value, write=True)
            created.add(name)

        directory('/upper')
        directory('/work', '040700')
        private = output / 'private-fixture-seed'
        private.mkdir(mode=0o700)
        # Private experiment access/configuration only, never printed or copied
        # to review logs. All other old upper/data/control bytes stay solely in
        # the preserved source, rather than shadowing new immutable packages.
        for index, name in enumerate(['etc/config/network', 'etc/config/dropbear', 'etc/shadow',
                                      'etc/dropbear/dropbear_ed25519_host_key', 'etc/dropbear/dropbear_rsa_host_key',
                                      'etc/dropbear/authorized_keys']):
            source_path = '/upper/' + name
            info = provision.debug(private_source, 'stat ' + source_path)
            if not re.search(r'Type:\s+regular\s+Mode:\s+0600\b', info):
                if name in ['etc/config/dropbear', 'etc/shadow'] and not provision.exists(private_source, source_path):
                    continue
                raise ValueError('required private lab fixture file unavailable')
            file = private / str(index)
            subprocess.run(['debugfs', '-R', 'dump ' + source_path + ' ' + str(file), str(private_source)], check=True, capture_output=True)
            file.chmod(0o600)
            directory(str(Path(source_path).parent))
            provision.debug(partition, 'write ' + str(file) + ' ' + source_path, write=True)
            for key, value in [('mode', '0100600'), ('uid', '0'), ('gid', '0')]:
                provision.debug(partition, 'set_inode_field ' + source_path + ' ' + key + ' ' + value, write=True)
        r['initialGeneration'] = provision.seed_partition(partition, r['firmwareId'], base_uuid)
        check('fresh private base and initial generation provisioned without old authority', provision.geometry(partition) == base_uuid)
        image = output / 'base-native-v5.raw'
        r['composeBeforeFreshBase'] = compose.compose(source, rom, image)
        offset = parts[3][0] * 512
        with image.open('r+b') as dest, partition.open('rb') as src:
            dest.seek(offset)
            while chunk := src.read(4 << 20):
                dest.write(chunk)  # Includes zeros over the previous payload.
            dest.flush()
            os.fsync(dest.fileno())
        with image.open('rb') as actual, source.open('rb') as original:
            assert compose.read_gpt(actual) == (size, header, entries, parts)
            assert compose.digest_range(actual, offset, length) == sha(partition)
            rom_start, rom_end = parts[2][0] * 512, (parts[2][1] + 1) * 512
            for begin, end in [(0, rom_start), (rom_end, offset), (offset + length, size)]:
                assert compose.digest_range(actual, begin, end - begin) == compose.digest_range(original, begin, end - begin)
        check('exact original GPT and bytes outside new ROM and fresh base remain unchanged', True)
        check('all original source images and private source remain unchanged', sha(source) == r['sourceSHA256'] and sha(original_rom) == r['sourceROMSHA256'] and sha(private_source) == private_proof['basePayloadSHA256'])
        r.update(status='passed-offline-manual-v5-artifact-only' if manual else 'passed-offline-native-SDK-v5-artifact-only', baseArtifactSHA256=sha(image),
                 basePayloadSHA256=sha(partition), imagePath=str(image), kernelSHA256=sha(WORK / 'm4-restore-local-20261201/vmlinuz'),
                 coldBootVerified=False, outsideROMAndBaseUnchanged=True)
        for path in [image, partition, rom]:
            path.chmod(0o400)
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-root-artifact', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'romBytes': r['romBytes'], 'firmwareId': r['firmwareId']}))


if __name__ == '__main__':
    main()
