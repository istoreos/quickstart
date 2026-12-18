#!/usr/bin/env python3
"""Build a NEW disposable interruption-test firmware; never patch a live VM."""
import hashlib
import argparse
import json
import os
import subprocess
from pathlib import Path

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
ROOT = WORK / 'm4-interrupt-20261201'
SOURCE = WORK / 'm4-firmware/base-original.raw'


def sha(path):
    h = hashlib.sha256()
    with path.open('rb') as handle:
        for block in iter(lambda: handle.read(4 * 1024 * 1024), b''):
            h.update(block)
    return h.hexdigest()


def main():
    global ROOT
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    args = parser.parse_args()
    if args.round != 1:
        ROOT = WORK / ('m4-interrupt-r' + str(args.round) + '-20261201')
    prior = json.loads(Path('docs/product/storage-production-20261130/M4/points/firmware-v2-r1/review.json').read_text())
    assert SOURCE.is_file() and not SOURCE.is_symlink() and sha(SOURCE) == prior['compose']['sourceSHA256']
    busy = subprocess.run(['sudo', '-n', 'fuser', str(SOURCE)], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    assert busy.returncode == 1 and not busy.stdout.strip(), 'offline source has an active owner'
    guard = WORK / 'bin/m4/guard-root-restore-v2-amd64'
    thin = WORK / 'bin/m4/thin_check-static'
    assert sha(guard) == prior['manifest']['files']['/usr/libexec/quickstart-storage-guard']
    assert sha(thin) == prior['manifest']['files']['/usr/sbin/thin_check']
    ROOT.mkdir(mode=0o700, exist_ok=False)
    (ROOT / '.qs-firmware-owned').write_text('quickstart-root-interrupt-20261201\n')
    (ROOT / 'source-readonly.json').write_text(json.dumps({'sourceSHA256': prior['compose']['sourceSHA256'], 'sourceBytes': SOURCE.stat().st_size, 'activeSourceOwner': False, 'originalSourceUntouched': True}, indent=2) + '\n')
    script = '''set -eu
qs_work=/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work
qs_dir=$qs_work/m4-interrupt-20261201
test "$(cat "$qs_dir/.qs-firmware-owned")" = quickstart-root-interrupt-20261201
test ! -e "$qs_dir/tree" && test ! -e "$qs_dir/rom-interrupt.squashfs"
unsquashfs -no-progress -d "$qs_dir/tree" "$qs_work/m4-firmware/rom-original.squashfs"
touch "$qs_dir/tree/.qs-firmware-owned"
python3 scripts/firmware/root-sandbox-stage.py --root "$qs_dir/tree" --guard "$qs_work/bin/m4/guard-root-restore-v2-amd64" --thin-check "$qs_work/bin/m4/thin_check-static" --root-restore
python3 - <<'PATCH'
import hashlib,json
from pathlib import Path
root=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-interrupt-20261201/tree')
target=root/'usr/sbin/mount_root'
raw=target.read_text()
fixture=Path('scripts/firmware/fixtures/root-restore-interrupt.sh').read_text()
anchor='mount_extroot()\\n{\\n'
call='\\t/usr/libexec/quickstart-storage-guard root-sandbox-prepare\\n'
assert raw.count(anchor)==1 and raw.count(call)==1
raw=raw.replace(anchor,fixture+'\\n'+anchor,1).replace(call,'\\tqs_interrupt_copy_fixture\\n',1)
target.write_text(raw);target.chmod(0o755)
manifest=root/'usr/share/quickstart/root-sandbox.json'
doc=json.loads(manifest.read_text());doc['files']['/usr/sbin/mount_root']=hashlib.sha256(target.read_bytes()).hexdigest()
manifest.chmod(0o600);manifest.write_text(json.dumps(doc,sort_keys=True,separators=(',',':')));manifest.chmod(0o444)
PATCH
sh -n "$qs_dir/tree/usr/sbin/mount_root"
mksquashfs "$qs_dir/tree" "$qs_dir/rom-interrupt.squashfs" -noappend -no-progress -comp xz -b 262144 -Xbcj x86 -all-root -processors 2
unsquashfs -ll "$qs_dir/rom-interrupt.squashfs" dev/console
'''
    script = script.replace('/m4-interrupt-20261201', '/' + ROOT.name)
    with (ROOT / 'build.log').open('x') as log:
        subprocess.run(['fakeroot', '--', 'bash', '-c', script], stdout=log, stderr=subprocess.STDOUT, check=True)
    rom = ROOT / 'rom-interrupt.squashfs'
    compose = json.loads(subprocess.check_output(['python3', 'scripts/firmware/compose-sandbox-lab.py', '--source', str(SOURCE), '--rom', str(rom), '--output', str(ROOT / 'base-interrupt.raw')]))
    manifest = json.loads(subprocess.check_output(['unsquashfs', '-cat', str(rom), 'usr/share/quickstart/root-sandbox.json']))
    assert manifest['version'] == 2 and manifest['protocol'] == prior['manifest']['protocol']
    for name, expected in manifest['files'].items():
        data = subprocess.check_output(['unsquashfs', '-cat', str(rom), name.lstrip('/')])
        assert hashlib.sha256(data).hexdigest() == expected
        if name != '/usr/sbin/mount_root':
            assert expected == prior['manifest']['files'][name]
        else:
            assert b'written_sectors * 512 + memory_kib * 1024 + 8388608' in data
    console = subprocess.check_output(['unsquashfs', '-ll', str(rom), 'dev/console'], text=True)
    assert any(line.startswith('crw') and '5,' in line and 'dev/console' in line for line in console.splitlines())
    assert compose['outsideROMUnchanged'] and compose['basePayloadSHA256'] == prior['compose']['basePayloadSHA256'] and compose['bootPayloadSHA256'] == prior['compose']['bootPayloadSHA256']
    assert sha(SOURCE) == prior['compose']['sourceSHA256']
    firmware_id = hashlib.sha256(json.dumps({'version': manifest['version'], 'protocol': manifest['protocol'], 'kernel': manifest['kernel'], 'files': dict(sorted(manifest['files'].items()))}, separators=(',', ':')).encode()).hexdigest()
    report = {'status': 'passed-offline-interruption-test-artifact-only', 'checks': ['closed source hash and owner fence', 'same six non-mount dependencies including production copy guard', 'test-only wrapper embedded in audited mount_root', 'all seven immutable package bytes verified', 'partial proof includes all RAM plus completed writes', 'console character node retained', 'GPT boot base and outside-ROM bytes unchanged', 'original source hash unchanged'], 'firmwareId': firmware_id, 'manifest': manifest, 'compose': compose, 'fixtureSHA256': sha(Path('scripts/firmware/fixtures/root-restore-interrupt.sh')), 'partialProofIncludesMemory': True, 'romBytes': rom.stat().st_size, 'coldBootVerified': False, 'rootInterruptionVerified': False}
    (ROOT / 'firmware-readback.json').write_text(json.dumps(report, indent=2) + '\n')
    (ROOT / 'base-interrupt.raw').chmod(0o400)
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'firmwareId': firmware_id, 'romBytes': report['romBytes']}))


if __name__ == '__main__':
    main()
