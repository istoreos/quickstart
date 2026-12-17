#!/usr/bin/env python3
"""Build a new owned v4 mount-protected reset artifact, preserving all older VM inputs."""
import argparse
import hashlib
import importlib.util
import json
import subprocess
from pathlib import Path

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
ROOT = WORK / 'm4-config-v4-fw-r1-20261201'


def sha(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for chunk in iter(lambda: f.read(4 * 1024 * 1024), b''):
            h.update(chunk)
    return h.hexdigest()


def main():
    global ROOT
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--round', type=int, choices=[1, 2, 3, 4], required=True)
    parser.add_argument('--guard-round', type=int, choices=[1, 2, 3, 4])
    parser.add_argument('--partial-reset-test', action='store_true')
    args = parser.parse_args()
    guard_round = args.guard_round or args.round
    ROOT = WORK / ('m4-config-v4-fw-r' + str(args.round) + '-20261201')
    if args.partial_reset_test:
        ROOT = WORK / ('m4-rf-fw-r' + str(args.round) + '-20261202')
    marker = 'quickstart-root-reset-partial-v4-20261202' if args.partial_reset_test else 'quickstart-root-reset-config-v4-20261201'
    prior = json.loads(Path('docs/product/storage-production-20261130/M4/points/firmware-v2-r1/review.json').read_text())
    source = WORK / 'm4-firmware/base-original.raw'
    rom_source = WORK / 'm4-firmware/rom-original.squashfs'
    guard = WORK / ('bin/m4/config-v4-r' + str(guard_round) + '/quickstart-storage-guard.amd64')
    thin = WORK / 'bin/m4/thin_check-static'
    for path in [source, rom_source, guard, thin]:
        assert path.is_file() and not path.is_symlink()
    assert sha(source) == prior['compose']['sourceSHA256']
    assert sha(thin) == prior['manifest']['files']['/usr/sbin/thin_check']
    busy = subprocess.run(['sudo', '-n', 'fuser', str(source), str(rom_source)], capture_output=True)
    assert busy.returncode == 1 and not busy.stdout.strip(), 'offline inputs have an active owner'
    # The extracted ROM input must be exactly this reviewed source's partition.
    spec = importlib.util.spec_from_file_location('compose', 'scripts/firmware/compose-sandbox-lab.py')
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    with source.open('rb') as f:
        _, _, _, parts = module.read_gpt(f)
        start, end = parts[2]
        assert rom_source.stat().st_size == (end - start + 1) * 512
        assert module.digest_range(f, start * 512, rom_source.stat().st_size) == sha(rom_source)
    ROOT.mkdir(mode=0o700, exist_ok=False)
    (ROOT / '.qs-firmware-owned').write_text(marker + '\n')
    (ROOT / 'source-readonly.json').write_text(json.dumps({'sourceSHA256': sha(source), 'romSourceSHA256': sha(rom_source), 'guardSHA256': sha(guard), 'sourceOwnerAbsent': True}, indent=2) + '\n')
    # Device extraction and packing share one fakeroot session.
    script = '''set -eu
qs_work=/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work
qs_dir=$qs_work/m4-config-v4-fw-r1-20261201
test "$(cat "$qs_dir/.qs-firmware-owned")" = quickstart-root-reset-config-v4-20261201
test ! -e "$qs_dir/tree" && test ! -e "$qs_dir/rom-reset-v4.squashfs"
unsquashfs -no-progress -d "$qs_dir/tree" "$qs_work/m4-firmware/rom-original.squashfs"
touch "$qs_dir/tree/.qs-firmware-owned"
python3 scripts/firmware/root-sandbox-stage.py --root "$qs_dir/tree" --guard "$qs_work/bin/m4/config-v4-r1/quickstart-storage-guard.amd64" --thin-check "$qs_work/bin/m4/thin_check-static" --root-reset-config
sh -n "$qs_dir/tree/usr/sbin/mount_root"
mksquashfs "$qs_dir/tree" "$qs_dir/rom-reset-v4.squashfs" -noappend -no-progress -comp xz -b 262144 -Xbcj x86 -all-root -processors 2
'''
    script = script.replace('/m4-config-v4-fw-r1-20261201', '/' + ROOT.name).replace('/bin/m4/config-v4-r1/', '/bin/m4/config-v4-r' + str(guard_round) + '/')
    script = script.replace('= quickstart-root-reset-config-v4-20261201', '= ' + marker)
    if args.partial_reset_test:
        script = script.replace('sh -n "$qs_dir/tree/usr/sbin/mount_root"', 'python3 scripts/firmware/root-reset-interrupt-stage.py --root "$qs_dir/tree"\nsh -n "$qs_dir/tree/usr/sbin/mount_root"')
    with (ROOT / 'build.log').open('x') as log:
        subprocess.run(['fakeroot', '--', 'bash', '-c', script], stdout=log, stderr=subprocess.STDOUT, check=True)
    rom = ROOT / 'rom-reset-v4.squashfs'
    compose = json.loads(subprocess.check_output(['python3', 'scripts/firmware/compose-sandbox-lab.py', '--source', str(source), '--rom', str(rom), '--output', str(ROOT / 'base-v4.raw')]))
    manifest = json.loads(subprocess.check_output(['unsquashfs', '-cat', str(rom), 'usr/share/quickstart/root-sandbox.json']))
    assert manifest['version'] == 4 and manifest['protocol'] == prior['manifest']['protocol']
    for name, expected in manifest['files'].items():
        data = subprocess.check_output(['unsquashfs', '-cat', str(rom), name.lstrip('/')])
        assert hashlib.sha256(data).hexdigest() == expected
        if name != '/usr/libexec/quickstart-storage-guard' and not (args.partial_reset_test and name == '/usr/sbin/mount_root'):
            assert expected == prior['manifest']['files'][name]
    assert manifest['files']['/usr/libexec/quickstart-storage-guard'] == sha(guard)
    console = subprocess.check_output(['unsquashfs', '-ll', str(rom), 'dev/console'], text=True)
    assert any(line.startswith('crw') and '5,' in line and 'dev/console' in line for line in console.splitlines())
    assert compose['outsideROMUnchanged'] and compose['basePayloadSHA256'] == prior['compose']['basePayloadSHA256'] and compose['bootPayloadSHA256'] == prior['compose']['bootPayloadSHA256']
    assert sha(source) == prior['compose']['sourceSHA256']
    firmware_id = hashlib.sha256(json.dumps({'version': manifest['version'], 'protocol': manifest['protocol'], 'kernel': manifest['kernel'], 'files': dict(sorted(manifest['files'].items()))}, separators=(',', ':')).encode()).hexdigest()
    report = {'status': 'passed-offline-v4-reset-config-artifact-only', 'checks': ['reviewed source and exact ROM partition preserved', 'version 4 with signed mount configuration reset owner', 'all seven dependency bytes read back', 'console character node retained', 'GPT boot base and outside-ROM bytes unchanged', 'original source hash unchanged'], 'firmwareId': firmware_id, 'manifest': manifest, 'compose': compose, 'romBytes': rom.stat().st_size, 'romSHA256': sha(rom), 'baseArtifactSHA256': sha(ROOT / 'base-v4.raw'), 'coldBootVerified': False, 'resetVerified': False}
    if args.partial_reset_test:
        report['status'] = 'passed-offline-v4-partial-reset-test-artifact-only'
        report['testFirmwareOnly'] = True
        report['fixtureSHA256'] = sha(Path('scripts/firmware/fixtures/root-reset-interrupt.sh'))
        report['checks'].append('only mount_root test wrapper differs; unchanged production guard and exact partial-unlink proof required')
    (ROOT / 'firmware-readback.json').write_text(json.dumps(report, indent=2) + '\n')
    (ROOT / 'base-v4.raw').chmod(0o400)
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'firmwareId': firmware_id, 'romBytes': report['romBytes']}))


if __name__ == '__main__':
    main()
