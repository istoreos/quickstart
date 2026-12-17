#!/usr/bin/env python3
"""Place manual payloads in a NEW offline tree; retain the native OS baseline."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess

REPO = Path(__file__).resolve().parents[2]
MANUAL_WORK = REPO / 'bin/storage-manual-20261205'
WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
MARKER = 'quickstart-manual-image-20261205\n'


def manual_scope(number):
    if number not in [1, 2, 3]:
        raise ValueError('bounded manual image round required')
    return MANUAL_WORK / ('artifact-r' + str(number)), MARKER


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def normalize_assets(root):
    assert root.is_dir() and not root.is_symlink()
    entries = list(root.rglob('*'))
    assert all(not p.is_symlink() and (p.is_file() or p.is_dir()) for p in entries)
    root.chmod(0o755)
    for p in entries:
        p.chmod(0o755 if p.is_dir() else 0o644)


def copy_assets(source, target):
    assert source.is_dir() and not source.is_symlink()
    assert all(not p.is_symlink() and (p.is_file() or p.is_dir()) for p in source.rglob('*'))
    shutil.copytree(source, target)
    normalize_assets(target)


def validate_payload(proof, tree):
    assert proof['payloadFiles'], 'manual payload cannot be empty'
    for name, digest in proof['payloadFiles'].items():
        relative = Path(name)
        assert not relative.is_absolute() and '..' not in relative.parts
        path = tree / relative
        for component in [path, *path.parents]:
            if component == tree:
                break
            assert not component.is_symlink(), 'payload symlink refused'
            assert component.stat().st_mode & 0o022 == 0, 'manual runtime path is writable by other users'
        assert path.is_file() and sha(path) == digest, 'manual payload changed before compose'
        assert path.stat().st_mode & 0o022 == 0, 'manual runtime file is writable by other users'


def validate_initial_docker(proof, tree):
    entry = tree / 'etc/rc.d/S99dockerd'
    assert sha(tree / 'etc/init.d/dockerd') == proof['preservedOSFiles']['etc/init.d/dockerd']
    if proof.get('initialDockerStartDeferred'):
        assert proof['round'] == 3 and not entry.exists() and not entry.is_symlink()
        assert proof['initialDockerStartupTarget'] == '../init.d/dockerd'
        source = tree / 'opt/docker'
        assert not source.is_symlink() and (not source.exists() or not any(source.iterdir()))
    else:
        assert entry.is_symlink() and os.readlink(entry) == '../init.d/dockerd'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    p.add_argument('--runtime', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    root, marker = manual_scope(a.round)
    assert a.runtime == WORK / ('manual-20261205-r' + str(a.round) + '/runtime')
    manifest = dict(l.split('=', 1) for l in (a.runtime / 'MANIFEST').read_text().splitlines())
    for name in ['quickstart.x86_64', 'quickstart-storage-guard.x86_64']:
        assert not (a.runtime / name).is_symlink() and sha(a.runtime / name) == manifest[name]
    old = WORK / 'm5-native-root-fw-r3-20261203'
    assert (old / '.qs-native-package-owned').read_text() == 'quickstart-native-package-image-20261203\n'
    baseline_proof = old / 'b3/firmware-readback.json'
    baseline = json.loads(baseline_proof.read_text())
    rom = old / 'b3/rom-native-v5.squashfs'
    assert baseline['status'] == 'passed-offline-native-SDK-v5-artifact-only' and sha(rom) == baseline['romSHA256']
    baseline_install = old / 'package-install.json'
    assert sha(baseline_install) == baseline['packageInstallProofSHA256']
    package_review_sha = json.loads(baseline_install.read_text())['packageReviewSHA256']
    MANUAL_WORK.mkdir(mode=0o700, exist_ok=True)
    assert not MANUAL_WORK.is_symlink()
    stats = os.statvfs(MANUAL_WORK)
    assert stats.f_bavail * stats.f_frsize >= 10 * 1024**3, 'reserve selected image disk space'
    root.mkdir(mode=0o700, exist_ok=False)
    (root / '.qs-manual-image-owned').write_text(marker)
    a.out.mkdir(exist_ok=False)
    tree = root / 'tree'
    with (root / 'extract.log').open('x') as log:
        subprocess.run(['fakeroot', '--', 'unsquashfs', '-no-progress', '-d', str(tree), str(rom)], check=True, stdout=log, stderr=subprocess.STDOUT)
    preserved = ['etc/init.d/quickstart', 'etc/init.d/dockerd', 'etc/hotplug.d/block/10-mount',
                 'usr/bin/dockerd', 'usr/bin/docker-proxy', 'usr/lib/lua/luci/controller/istore_backend.lua', 'usr/lib/opkg/status']
    before = {name: sha(tree / name) for name in preserved}
    payload = {}

    def copy(source, target, mode):
        dest = tree / target
        assert not dest.is_symlink() and dest.is_file()
        shutil.copyfile(source, dest)
        dest.chmod(mode)
        payload[target] = sha(dest)

    copy(a.runtime / 'quickstart.x86_64', 'usr/sbin/quickstart', 0o755)
    copy(a.runtime / 'quickstart-storage-guard.x86_64', 'usr/libexec/quickstart-storage-guard', 0o755)
    copy(a.runtime / 'MANIFEST', 'usr/share/quickstart/MANIFEST', 0o644)
    assets = a.runtime / 'web/luci-static/quickstart'
    files = [v for v in assets.rglob('*') if v.is_file()]
    assert len(files) == 40 and not any(v.is_symlink() for v in assets.rglob('*'))
    target = tree / 'www/luci-static/quickstart'
    assert target.is_dir() and not target.is_symlink()
    shutil.rmtree(target)  # Only the uniquely created disposable tree.
    copy_assets(assets, target)
    for f in files:
        name = 'www/luci-static/quickstart/' + str(f.relative_to(assets))
        assert (tree / name).read_bytes() == f.read_bytes()
        payload[name] = sha(tree / name)
    template = tree / 'usr/lib/lua/luci/view/quickstart/main.htm'
    content, count = re.subn(r'local asset_version = "[^"\n]+"', 'local asset_version = "' + manifest['asset_version'] + '"', template.read_text())
    assert count == 1
    template.write_text(content)
    payload[str(template.relative_to(tree))] = sha(template)
    # Refresh immutable identity in this NEW ROM using the original stage.
    original_rom = WORK / 'm4-firmware/rom-original.squashfs'
    raw = subprocess.check_output(['unsquashfs', '-cat', str(original_rom), 'usr/sbin/mount_root'])
    (tree / 'usr/sbin/mount_root').write_bytes(raw)
    (tree / '.qs-firmware-owned').touch(exist_ok=True)
    stage = load('stage_manual', REPO / 'scripts/firmware/root-sandbox-stage.py')
    stage.stage(tree, a.runtime / 'quickstart-storage-guard.x86_64', WORK / 'bin/m4/thin_check-static', root_commit=True)
    assert before == {name: sha(tree / name) for name in preserved}
    assert sha(rom) == baseline['romSHA256']
    proof = {'status': 'passed-offline-manual-payload-only', 'deploymentKind': 'manual-payload', 'SDKQualified': False,
             'qualification': 'manual-20261205', 'round': a.round, 'artifactPath': str(root), 'runtimePath': str(a.runtime),
             'sourceSHA256': baseline['sourceSHA256'], 'sourceROMSHA256': baseline['sourceROMSHA256'],
             'baselinePackageReviewSHA256': package_review_sha, 'baselineProofSHA256': sha(baseline_proof), 'baselineROMSHA256': sha(rom),
             'baselinePackagesUnchanged': True, 'preservedOSFiles': before, 'payloadFiles': payload, 'payloadModes': {name: oct((tree / name).stat().st_mode & 0o777) for name in payload},
             'livePackageInstallRequests': 0, 'storageApplyCount': 0, 'rebootRequests': 0, 'oldImagesChanged': False}
    text = json.dumps(proof, indent=2) + '\n'
    (root / 'manual-payload.json').write_text(text)
    (a.out / 'review.json').write_text(text)
    print(json.dumps({'status': proof['status'], 'payloadFiles': len(payload), 'SDKQualified': False}))


if __name__ == '__main__':
    main()
