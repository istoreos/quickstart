#!/usr/bin/env python3
"""Compose a new v5 disposable artifact; never patch retained images or VMs."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import shutil

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--round', type=int, choices=[1, 2, 3, 4], required=True)
    parser.add_argument('--guard-round', type=int, choices=[1, 2, 3])
    parser.add_argument('--reuse-rom-round', type=int, choices=[1, 2, 3], help='reuse exact already packed ROM only; recheck all immutable dependencies')
    parser.add_argument('--journal-base', action='store_true', help='use only the separately proved v6 fully unmounted owned diagnostic copy')
    parser.add_argument('--flow-round', type=int, choices=[2, 3], help='separate actual-flow revision; preserve every earlier artifact')
    parser.add_argument('--system-fixture-round', type=int, choices=[2, 3, 4], help='use only the separately proved system-only LAB copy; embedded Docker remains archived, unsupported by commit')
    parser.add_argument('--interrupt-test', action='store_true', help='new immutable TEST-ONLY wrapper; unchanged production guard, no runtime fault flag')
    parser.add_argument('--sparse-new-copy', action='store_true', help='TEST ONLY: sparse copy into new blank files/range; complete byte readback remains mandatory')
    args = parser.parse_args()
    assert not args.system_fixture_round or (args.flow_round or args.interrupt_test) and not args.journal_base
    assert not args.interrupt_test or not args.flow_round and not args.reuse_rom_round and args.system_fixture_round == 4
    assert not args.sparse_new_copy or args.interrupt_test
    compose = load('compose', 'scripts/firmware/compose-sandbox-lab.py')
    provision = load('provision', 'scripts/firmware/base-generation-provision.py')
    prior = json.loads(Path('docs/product/storage-production-20261130/M4/points/firmware-v2-r1/review.json').read_text())
    source, rom_source = WORK / 'm4-firmware/base-original.raw', WORK / 'm4-firmware/rom-original.squashfs'
    guard_round = args.guard_round or args.round
    guard = WORK / 'bin/m4' / ('commit-v5-r' + str(guard_round)) / 'quickstart-storage-guard.amd64'
    thin = WORK / 'bin/m4/thin_check-static'
    root = WORK / ('m4-commit-v5-fw-r' + str(args.round) + '-20261202')
    if args.flow_round:
        root = WORK / ('m4-commit-flow' + str(args.flow_round) + '-fw-r' + str(args.round) + '-20261202')
    if args.interrupt_test:
        root = WORK / ('m4-commit-fault-fw-r' + str(args.round) + '-20261202')
    for path in [source, rom_source, guard, thin]:
        assert path.is_file() and not path.is_symlink()
    assert sha(source) == prior['compose']['sourceSHA256'] and sha(thin) == prior['manifest']['files']['/usr/sbin/thin_check']
    provision.closed([source, rom_source, guard, thin])
    with source.open('rb') as f:
        size, header, entries, parts = compose.read_gpt(f)
        start, end = parts[2]
        assert rom_source.stat().st_size == (end - start + 1) * 512
        assert compose.digest_range(f, start * 512, rom_source.stat().st_size) == sha(rom_source)
    root.mkdir(mode=0o700, exist_ok=False)
    (root / '.qs-firmware-owned').write_text(provision.MARKER + '\n')
    script = '''set -eu
qs_work=/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work
qs_dir=$qs_work/m4-commit-v5-fw-r1-20261202
test "$(cat "$qs_dir/.qs-firmware-owned")" = quickstart-root-commit-v5-20261202
test ! -e "$qs_dir/tree"
unsquashfs -no-progress -d "$qs_dir/tree" "$qs_work/m4-firmware/rom-original.squashfs"
touch "$qs_dir/tree/.qs-firmware-owned"
python3 scripts/firmware/root-sandbox-stage.py --root "$qs_dir/tree" --guard "$qs_work/bin/m4/commit-v5-r1/quickstart-storage-guard.amd64" --thin-check "$qs_work/bin/m4/thin_check-static" --root-commit
sh -n "$qs_dir/tree/usr/sbin/mount_root"
mksquashfs "$qs_dir/tree" "$qs_dir/rom-commit-v5.squashfs" -noappend -no-progress -comp xz -b 262144 -Xbcj x86 -all-root -processors 2
'''.replace('/m4-commit-v5-fw-r1-20261202', '/' + root.name).replace('/commit-v5-r1/', '/commit-v5-r' + str(guard_round) + '/')
    if args.interrupt_test:
        script = script.replace('sh -n "$qs_dir/tree/usr/sbin/mount_root"', 'python3 scripts/firmware/root-commit-interrupt-stage.py --root "$qs_dir/tree"\nsh -n "$qs_dir/tree/usr/sbin/mount_root"')
    rom = root / 'rom-commit-v5.squashfs'
    if args.reuse_rom_round:
        assert args.reuse_rom_round != args.round
        old = WORK / ('m4-commit-v5-fw-r' + str(args.reuse_rom_round) + '-20261202')
        assert (old / '.qs-firmware-owned').read_text() == provision.MARKER + '\n'
        packed = old / rom.name
        assert packed.is_file() and not packed.is_symlink()
        provision.closed([packed])
        expected = sha(packed)
        with packed.open('rb') as src, rom.open('xb') as dest:
            shutil.copyfileobj(src, dest, 4 << 20)
            dest.flush()
            os.fsync(dest.fileno())
        assert sha(rom) == expected and sha(packed) == expected
        (root / 'build.log').write_text('Reused unchanged packed ROM; all seven files rechecked below.\n')
    else:
        with (root / 'build.log').open('x') as log:
            subprocess.run(['fakeroot', '--', 'bash', '-c', script], check=True, stdout=log, stderr=subprocess.STDOUT)
    manifest = json.loads(subprocess.check_output(['unsquashfs', '-cat', str(rom), 'usr/share/quickstart/root-sandbox.json']))
    assert manifest['version'] == 5 and manifest['protocol'] == prior['manifest']['protocol']
    for name, expected in manifest['files'].items():
        data = subprocess.check_output(['unsquashfs', '-cat', str(rom), name.lstrip('/')])
        assert hashlib.sha256(data).hexdigest() == expected
        if name not in ['/usr/libexec/quickstart-storage-guard', '/usr/sbin/mount_root']:
            assert expected == prior['manifest']['files'][name]
    assert manifest['files']['/usr/libexec/quickstart-storage-guard'] == sha(guard)
    seam = load('stage', 'scripts/firmware/root-sandbox-stage.py')
    baseline = subprocess.check_output(['unsquashfs', '-cat', str(rom_source), 'usr/sbin/mount_root']).decode()
    expected_mount = seam.patch(baseline, root_commit=True).encode()
    if args.interrupt_test:
        fault = load('commit_fault', 'scripts/firmware/root-commit-interrupt-stage.py')
        expected_mount = fault.patch(expected_mount.decode()).encode()
    assert hashlib.sha256(expected_mount).hexdigest() == manifest['files']['/usr/sbin/mount_root']
    console = subprocess.check_output(['unsquashfs', '-ll', str(rom), 'dev/console'], text=True)
    assert any(line.startswith('crw') and '5,' in line and 'dev/console' in line for line in console.splitlines())
    firmware_id = hashlib.sha256(json.dumps({'version': 5, 'protocol': manifest['protocol'], 'kernel': manifest['kernel'], 'files': dict(sorted(manifest['files'].items()))}, separators=(',', ':')).encode()).hexdigest()
    image = root / 'base-v5.raw'
    before_provision = compose.compose(source, rom, image)
    base_start, base_end = parts[3]
    offset, length = base_start * 512, (base_end - base_start + 1) * 512
    partition = root / 'base-new.ext4'
    journal_proof = None
    if args.journal_base or args.system_fixture_round:
        prepared = WORK / 'm4-commit-journal-vm-20261202'
        clean = prepared / 'isolated-data.ext4'
        if args.system_fixture_round:
            prepared = WORK / ('m4-commit-sysbase-r' + str(args.system_fixture_round) + '-20261202')
            assert (prepared / '.qs-commit-system-owned').read_text() == 'quickstart-commit-system-only-fixture-20261202\n'
            clean = prepared / 'system-only.ext4'
            journal_proof = json.loads((prepared / 'system-base-proof.json').read_text())
            assert journal_proof['status'] == 'passed-system-only-lab-fixture-with-unchanged-docker-archive'
            assert journal_proof['productionMigration'] is False and journal_proof['embeddedDockerCommitSupported'] is False and journal_proof['sourceUnchanged'] and journal_proof['unmounted']
        else:
            assert (prepared / '.qs-commit-journal-owned').read_text() == 'quickstart-commit-journal-only-20261202\n'
            journal_proof = json.loads((prepared / 'clean-base-proof.json').read_text())
            assert journal_proof['status'] == 'passed-isolated-v6-normal-journal-replay-and-full-unmount'
        assert journal_proof['originalSourceSHA256'] == prior['compose']['sourceSHA256']
        assert journal_proof['readonlyFsckExit'] == 0 and journal_proof['rootEnableCount'] == 0 and journal_proof['formatCount'] == 0 and journal_proof['fsckWriteCount'] == 0 and journal_proof['registryOriginalBytesPreserved']
        assert clean.is_file() and not clean.is_symlink() and clean.stat().st_mode & 0o222 == 0 and clean.stat().st_size == length
        assert sha(clean) == journal_proof['cleanBaseSHA256']
        provision.closed([clean])
        with clean.open('rb') as src, partition.open('xb') as dest:
            if args.sparse_new_copy:
                dest.truncate(length)
                compose.transfer(src, dest, 0, length, 0)
            else:
                shutil.copyfileobj(src, dest, 4 << 20)
            dest.flush()
            os.fsync(dest.fileno())
        assert sha(partition) == journal_proof['cleanBaseSHA256']
    else:
        with image.open('rb') as src, partition.open('xb') as dest:
            dest.truncate(length)
            compose.transfer(src, dest, offset, length, 0)
            dest.flush()
            os.fsync(dest.fileno())
    base_uuid = provision.geometry(partition)
    initial = provision.seed_partition(partition, firmware_id, base_uuid)
    provision.closed([image, partition])
    if args.sparse_new_copy:
        # Only the NEW owned, unpublished regular artifact is zeroed. Never
        # skip zero chunks over existing payload: first punch this exact base
        # range, then transfer, then compare every byte below. Other regions
        # and the original source are independently checked unchanged.
        assert image.is_file() and not image.is_symlink() and image.stat().st_nlink == 1 and image.parent == root
        subprocess.run(['fallocate', '--punch-hole', '--keep-size', '--offset', str(offset), '--length', str(length), str(image)], check=True)
    # The destination is no longer blank: write zero chunks too. Sparse-copy
    # skipping would retain stale bytes in an existing filesystem image.
    with image.open('r+b') as dest, partition.open('rb') as src:
        if args.sparse_new_copy:
            compose.transfer(src, dest, 0, length, offset)
        else:
            dest.seek(offset)
            while chunk := src.read(4 << 20):
                dest.write(chunk)
        dest.flush()
        os.fsync(dest.fileno())
    with image.open('rb') as actual, source.open('rb') as original:
        assert compose.read_gpt(actual) == (size, header, entries, parts)
        assert compose.digest_range(actual, offset, length) == sha(partition)
        rom_start, rom_end = parts[2][0] * 512, (parts[2][1] + 1) * 512
        # All bytes except the newly composed ROM and provisioned EXT4 remain
        # identical. In particular GPT, UUIDs and both boot areas are retained.
        for begin, end in [(0, rom_start), (rom_end, offset), (offset + length, size)]:
            assert compose.digest_range(actual, begin, end - begin) == compose.digest_range(original, begin, end - begin)
    assert sha(source) == prior['compose']['sourceSHA256']
    report = {'status': 'passed-offline-v5-commit-artifact-only', 'checks': ['reviewed source and exact ROM partition preserved', 'all seven immutable dependencies read back', 'console node retained', 'initial generation provisioned only in new clean EXT4 copy', 'existing authority cannot be relabelled', 'actual disk base partition matches seeded copy', 'GPT and all bytes outside ROM/base unchanged', 'source unchanged'], 'firmwareId': firmware_id, 'baseUuid': base_uuid, 'initialGeneration': initial, 'manifest': manifest, 'composeBeforeProvision': before_provision, 'outsideROMAndBaseUnchanged': True, 'basePayloadSHA256': sha(partition), 'baseArtifactSHA256': sha(image), 'romSHA256': sha(rom), 'romBytes': rom.stat().st_size, 'coldBootVerified': False, 'commitVerified': False}
    report['cleanBasePreparation'] = journal_proof
    if args.interrupt_test:
        report['testFirmwareOnly'] = True
        report['faultFixtureSHA256'] = sha(Path('scripts/firmware/fixtures/root-commit-interrupt.sh'))
        report['checks'].append('immutable test-only interruption wrapper; production guard exact bytes unchanged')
        report['newArtifactSparsePayload'] = args.sparse_new_copy
    (root / 'firmware-readback.json').write_text(json.dumps(report, indent=2) + '\n')
    image.chmod(0o400)
    partition.chmod(0o400)
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'firmwareId': firmware_id, 'baseUuid': base_uuid}))


if __name__ == '__main__':
    main()
