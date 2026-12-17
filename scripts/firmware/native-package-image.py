#!/usr/bin/env python3
"""Install locked SDK IPKs with native offline opkg in a NEW owned image tree."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
MARKER = 'quickstart-native-package-image-20261203\n'


def native_scope(qualification, number):
    if number not in [1, 2, 3]:
        raise ValueError('bounded new native artifact attempt required')
    if qualification == 'legacy-20261203':
        return WORK / ('m5-native-root-fw-r' + str(number) + '-20261203'), MARKER
    if qualification == 'commit-source-20261204':
        return WORK / ('m5-native-root-source-r' + str(number) + '-20261204'), 'quickstart-native-package-image-commit-source-20261204\n'
    raise ValueError('unknown native artifact qualification')


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def fields(text):
    return dict(line.split(': ', 1) for line in text.splitlines() if ': ' in line)


def config_expected(original, recorded_hash, candidate):
    if not re.fullmatch(r'(?:[a-f0-9]{32}|[a-f0-9]{64})', recorded_hash):
        raise ValueError('unverified original conffile metadata; preserve image input')
    algorithm = 'md5' if len(recorded_hash) == 32 else 'sha256'
    if hashlib.new(algorithm, original).hexdigest() != recorded_hash:
        raise ValueError('customized conffile; stop before forced image replacement')
    return candidate


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    p.add_argument('--qualification', choices=['legacy-20261203', 'commit-source-20261204'], default='legacy-20261203')
    for key in ['packages-review', 'build-root', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    a = p.parse_args()
    inspect = module('inspect_sdk', Path('scripts/ops/storage-package-review.py'))
    compose = module('compose', Path('scripts/firmware/compose-sandbox-lab.py'))
    provision = module('provision', Path('scripts/firmware/base-generation-provision.py'))
    source = WORK / 'm4-firmware/base-original.raw'
    rom = WORK / 'm4-firmware/rom-original.squashfs'
    prior = json.loads(Path('docs/product/storage-production-20261130/M4/points/firmware-v2-r1/review.json').read_text())
    review = json.loads(a.packages_review.read_text())
    assert review['status'] == 'passed-exact-storage-SDK-package-payloads-only'
    assert (a.build_root / 'build.status').read_text().strip() == 'status=success'
    subprocess.run(['sha256sum', '-c', 'SHA256SUMS'], cwd=a.build_root, check=True, stdout=subprocess.DEVNULL)
    assert not source.is_symlink() and not rom.is_symlink() and sha(source) == prior['compose']['sourceSHA256']
    with source.open('rb') as stream:
        _, _, _, parts = compose.read_gpt(stream)
        start, end = parts[2]
        assert rom.stat().st_size == (end - start + 1) * 512
        assert compose.digest_range(stream, start * 512, rom.stat().st_size) == sha(rom)
    provision.closed([source, rom])
    inputs = {}
    for entry in review['packages']:
        file = a.build_root / entry['path']
        assert file.resolve().is_relative_to(a.build_root.resolve()) and not file.is_symlink() and sha(file) == entry['sha256']
        metadata, control, data = inspect.unpack(file)
        assert metadata == entry['metadata'] and metadata['Package'] not in inputs
        inputs[metadata['Package']] = (file, metadata, control, data)
    assert set(inputs) == {'quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd'}
    root, marker = native_scope(a.qualification, a.round)
    root.mkdir(mode=0o700, exist_ok=False)
    (root / '.qs-native-package-owned').write_text(marker)
    a.out.mkdir(exist_ok=False)
    r = {'status': 'native-offline-package-image-pending', 'round': a.round, 'qualification': a.qualification, 'artifactPath': str(root),
         'checks': [], 'sourceSHA256': sha(source), 'sourceROMSHA256': sha(rom),
         'packageReviewSHA256': sha(a.packages_review), 'nativeInstallRequests': 0,
         'livePackageInstallRequests': 0, 'storageApplyCount': 0, 'rebootRequests': 0, 'rootRuntimeQualified': False}

    def save():
        text = json.dumps(r, ensure_ascii=False, indent=2) + '\n'
        (root / 'package-install.json').write_text(text)
        (a.out / 'review.json').write_text(text)

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    tree = root / 'tree'
    try:
        with (root / 'extract.log').open('x') as log:
            subprocess.run(['fakeroot', '-s', str(root / 'fakeroot.state'), '--', 'unsquashfs', '-no-progress', '-d', str(tree), str(rom)], check=True, stdout=log, stderr=subprocess.STDOUT)
        staging = tree / 'tmp/qs-offline-packages'
        assert (tree / 'tmp').is_dir() and not (tree / 'tmp').is_symlink()
        staging.mkdir(mode=0o700, exist_ok=False)
        for sub in ['tmp', 'lists']:
            (staging / sub).mkdir(mode=0o700)
        config = 'dest root /\nlists_dir ext /tmp/qs-offline-packages/lists\narch all 1\narch noarch 1\narch x86_64 10\n'
        (staging / 'opkg.conf').write_text(config)
        for file, _, _, _ in inputs.values():
            shutil.copyfile(file, staging / file.name)
            assert sha(staging / file.name) == sha(file)
        prefix = [str(Path('/config/.local/bin/proot')), '--kill-on-exit', '-0', '-r', str(tree), '-w', '/',
                   '-b', '/dev/null:/dev/null!', '-b', '/dev/zero:/dev/zero!', '-b', '/dev/urandom:/dev/urandom!',
                   '/bin/busybox', 'env', 'TMPDIR=/tmp/qs-offline-packages/tmp']
        command = [*prefix, '/bin/opkg',
                   '--offline-root', '/', '--conf', '/tmp/qs-offline-packages/opkg.conf', '--tmp-dir', '/tmp/qs-offline-packages/tmp']
        environment = {key: value for key, value in os.environ.items() if key not in ['LD_PRELOAD', 'FAKEROOTKEY', 'IPKG_INSTROOT', 'PKG_UPGRADE']}
        # /var is an absolute guest symlink. Resolve/create this inside the
        # isolated root, never with host pathlib traversal through that link.
        subprocess.run([*prefix, '/bin/mkdir', '-p', '/var/lock'], env=environment, check=True, capture_output=True)

        def native(args, label):
            result = subprocess.run([*command, *args], env=environment, capture_output=True, text=True, timeout=180)
            (root / (label + '.log')).write_text(result.stdout + result.stderr)
            assert result.returncode == 0, label + ' native opkg rejected; preserve stage and log'
            return result.stdout

        original_status = (tree / 'usr/lib/opkg/status').read_text()
        before = {fields(block).get('Package'): fields(block) for block in original_status.split('\n\n')}
        expected_old = {'block-mount': '2024.07.14~408c2cc4-r1', 'dockerd': '27.3.1-r4'}
        for name, version in expected_old.items():
            assert before[name]['Version'] == version and before[name]['Status'] == 'install hold installed'
        r['imageOnlyHeldPackagesBefore'] = {name: {key: before[name][key] for key in ['Version', 'Status']} for name in expected_old}
        paths = ['/tmp/qs-offline-packages/' + inputs[name][0].name for name in ['quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd']]
        preserved = {name: sha(tree / name) for name in ['etc/config/quickstart', 'etc/config/dockerd', 'etc/config/fstab'] if (tree / name).is_file()}
        expected_config = dict(preserved)
        old_config_hashes = dict(re.findall(r'^ (/\S+) ([a-f0-9]{32}|[a-f0-9]{64})$', original_status, re.M))
        for _, _, control, data in inputs.values():
            for line in control.get('conffiles', b'').decode().splitlines():
                name = line.split()[0].lstrip('/')
                if name in preserved and name in data:
                    candidate = config_expected((tree / name).read_bytes(), old_config_hashes.get('/' + name, ''), data[name])
                    expected_config[name] = hashlib.sha256(candidate).hexdigest()
        r['imageConfigDecisions'] = {name: {'originalSHA256': digest, 'expectedSHA256': expected_config[name],
                                           'policy': 'verified-maintainer-default-update' if digest != expected_config[name] else 'unchanged'}
                                    for name, digest in preserved.items()}
        save()
        native(['flag', 'user', 'block-mount', 'dockerd'], 'image-only-known-hold-selection')
        native(['--noaction', '--force-reinstall', 'install', *paths], 'native-dependency-preflight')
        check('native dependency preflight without remote feeds or ignored dependencies', True)
        r['nativeInstallRequests'] = 1
        save()
        native(['--force-reinstall', 'install', *paths], 'native-install')
        after = {fields(block).get('Package'): fields(block) for block in (tree / 'usr/lib/opkg/status').read_text().split('\n\n')}
        r['packagesAfter'] = {}
        for name, (_, metadata, _, _) in inputs.items():
            assert after[name]['Version'] == metadata['Version'] and after[name]['Architecture'] == metadata['Architecture']
            assert after[name]['Status'] in ['install ok installed', 'install user installed']
            r['packagesAfter'][name] = {key: after[name][key] for key in ['Version', 'Architecture', 'Status']}
        check('all four packages configured by native offline opkg', True)
        for name, digest in expected_config.items():
            assert sha(tree / name) == digest
        check('verified original defaults follow native opkg policy; customized or unknown inputs refuse replacement', True)
        count = 0
        for _, _, control, data in inputs.values():
            conffiles = {line.split()[0].lstrip('/') for line in control.get('conffiles', b'').decode().splitlines() if line.strip()}
            for name, content in data.items():
                if name in conffiles:
                    continue
                assert (tree / name).is_file() and (tree / name).read_bytes() == content, name
                count += 1
        r['exactNonConfigFiles'] = count
        check('every non-config SDK file has exact installed bytes', True)
        assets = [path for path in (tree / 'www/luci-static/quickstart').rglob('*') if path.is_file()]
        check('exact forty release Web assets', len(assets) == 40)
        r['startupLinks'] = {}
        for name in ['S92quickstart', 'S99dockerd', 'S11fstab']:
            path = tree / 'etc/rc.d' / name
            assert path.is_symlink() and os.readlink(path) == '../init.d/' + name[3:]
            r['startupLinks'][name] = os.readlink(path)
        check('native offline postinst enables original owner startup links', True)
        check('original source image and ROM unchanged', sha(source) == r['sourceSHA256'] and sha(rom) == r['sourceROMSHA256'])
        shutil.rmtree(staging)
        (tree / 'tmp/lock/opkg.lock').unlink(missing_ok=True)
        r['status'] = 'passed-native-offline-SDK-install-only'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-offline-package-image', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'nativeInstallRequests': r['nativeInstallRequests']}))


if __name__ == '__main__':
    main()
