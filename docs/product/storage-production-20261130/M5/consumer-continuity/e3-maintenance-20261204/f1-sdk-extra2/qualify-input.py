#!/usr/bin/env python3
"""Read-only checks for this explicitly authorized, immutable SDK build."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess

p = argparse.ArgumentParser(description=__doc__)
p.add_argument('--build-root', type=Path, required=True)
p.add_argument('--builder-root', type=Path, required=True)
p.add_argument('--out', type=Path, required=True)
a = p.parse_args()
assert not a.out.exists()
build = 'quickstart-storage-x64-ipk-20261204-e3-source-extra2'
assert a.build_root.name == build
assert (a.build_root / 'build.status').read_text().strip() == 'status=success'
subprocess.run(['sha256sum', '-c', 'SHA256SUMS'], cwd=a.build_root, check=True, stdout=subprocess.DEVNULL)
env = dict(line.split('=', 1) for line in (a.build_root / 'build.env').read_text().splitlines())
expected = dict(build_id=build, profile='quickstart-storage-x64', platform='storage-x64-2410',
                source_mode='feeds', build_mode='fast', feed_refresh='auto', formats='ipk',
                packages='quickstart luci-app-quickstart block-mount dockerd', jobs='2',
                runtime_release='runtime-910a12dfb63e', ipk_arch='x86_64',
                ipk_sdk='openwrt-sdk-24.10.1-x86-64_gcc-13.3.0_musl.Linux-x86_64',
                ipk_sdk_sha256='ff013b90ea4912c2c9fd55aef6b399fedf2bb3e1d702a3e62ef17afcafdab221')
assert all(env.get(k) == v for k, v in expected.items()), 'actual SDK build inputs differ'
locks = [line.split('\t') for line in (a.build_root / 'feeds.lock.tsv').read_text().splitlines()]
assert len(locks) == 6 and len({x[1] for x in locks}) == 6
pins = {'base': ('d183d7bb7827a469f09bf77f2f22fd9d70ac0ed6', 'https://git.openwrt.org/openwrt/openwrt.git'),
        'luci': ('2ac26e56cc55102cb10e7b0867c2b78e0f6d5fd8', 'https://git.openwrt.org/project/luci.git'),
        'nas': ('0ab76485a991cccd7fa04a6bfe101ecf4aaff239', 'https://github.com/linkease/nas-packages.git'),
        'nas_luci': ('4b5cec731597b60b9644635ca72983655d2aa58f', 'https://github.com/linkease/nas-packages-luci.git'),
        'packages': ('079b8812c32aa23f2f4855f896a46a0a1e928611', 'https://github.com/openwrt/packages.git'),
        'istore': (None, 'https://github.com/linkease/istore.git')}
for fmt, name, commit, origin in locks:
    assert fmt == 'ipk' and name in pins and re.fullmatch('[a-f0-9]{40}', commit)
    pin, canonical = pins[name]
    assert origin == canonical and (pin is None or commit == pin)
inputs = {'quickstart-storage-x64.env': 'configs/profiles/quickstart-storage-x64.env',
          'storage-x64-2410.env': 'configs/platforms/storage-x64-2410.env',
          'quickstart-storage.conf': 'configs/feeds/quickstart-storage.conf',
          'builder-9-19.tsv': 'configs/git-mirrors/builder-9-19.tsv',
          'profile-patches/quickstart-runtime.patch': 'patches/storage/quickstart-runtime.patch',
          'profile-patches/native-owned-hooks.patch': 'patches/storage/native-owned-hooks.patch'}
hashes = {}
for saved, source in inputs.items():
    data = (a.build_root / 'input' / saved).read_bytes()
    assert data == (a.builder_root / source).read_bytes(), source
    hashes[saved] = hashlib.sha256(data).hexdigest()
subprocess.run(['sha256sum', '-c', 'SHA256SUMS'], cwd=a.build_root / 'input/profile-patches', check=True, stdout=subprocess.DEVNULL)
a.out.write_text(json.dumps({'status': 'passed-exact-SDK-build-inputs-only', 'build': env,
                            'feeds': locks, 'inputSHA256': hashes, 'packageInstallationCount': 0}, indent=2) + '\n')
print(json.dumps({'status': 'passed-exact-SDK-build-inputs-only', 'feeds': len(locks), 'inputSnapshots': len(inputs)}))
