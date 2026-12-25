#!/usr/bin/env python3
"""Read exact storage candidate IPKs; never install or extract their paths."""
import argparse
import hashlib
import io
import json
from pathlib import Path
import struct
import subprocess
import tarfile


def members(blob):
    # Same in-memory inspection as verify-home-ipk.py, with duplicate rejection.
    result = {}
    with tarfile.open(fileobj=io.BytesIO(blob), mode='r:*') as archive:
        for item in archive.getmembers():
            if not item.isfile():
                continue
            name = item.name.removeprefix('./')
            assert not name.startswith('/') and '..' not in Path(name).parts
            assert name not in result, 'duplicate package member'
            result[name] = archive.extractfile(item).read()
    return result


def unpack(file):
    # Preserve the existing verifier's support for both ar and tar IPKs.
    if file.read_bytes()[:8] == b'!<arch>\n':
        names = subprocess.check_output(['ar', 't', str(file)], text=True).splitlines()
        assert len(names) == len(set(names))
        outer = {n: subprocess.check_output(['ar', 'p', str(file), n]) for n in names}
    else:
        outer = members(file.read_bytes())
    control_names = [n for n in outer if n.startswith('control.tar')]
    data_names = [n for n in outer if n.startswith('data.tar')]
    assert len(control_names) == len(data_names) == 1
    control, data = members(outer[control_names[0]]), members(outer[data_names[0]])
    fields = dict(line.split(': ', 1) for line in control['control'].decode().splitlines() if ': ' in line)
    return fields, control, data


def digest(data):
    return hashlib.sha256(data).hexdigest()


def elf(binary):
    assert binary[:6] == b'\x7fELF\x02\x01' and struct.unpack_from('<H', binary, 18)[0] == 62
    return digest(binary)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--build-root', type=Path, required=True)
    p.add_argument('--runtime', type=Path, required=True)
    p.add_argument('--hook', type=Path, required=True)
    p.add_argument('--native-init', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    p.add_argument('--version', default='0.18.1-test20261203')
    a = p.parse_args()
    assert not a.output.exists()
    assert (a.build_root / 'build.status').read_text().strip() == 'status=success'
    subprocess.run(['sha256sum', '-c', 'SHA256SUMS'], cwd=a.build_root, check=True, stdout=subprocess.DEVNULL)
    manifest = dict(line.split('=', 1) for line in (a.runtime / 'MANIFEST').read_text().splitlines())
    assert manifest['version'] == a.version
    expected = {'quickstart': manifest['version'] + '-r1', 'luci-app-quickstart': manifest['version'] + '-r1',
                'block-mount': '2024.07.14~408c2cc4-r2', 'dockerd': '27.3.1-r4'}
    files = sorted((a.build_root / 'ipk').rglob('*.ipk'))
    assert len(files) == len(expected)
    r = {'status': 'checking-storage-SDK-package-payloads', 'checks': [], 'packages': [],
         'installCount': 0, 'storageApplyCount': 0, 'runtimeAcceptance': False}
    seen = set()
    for file in files:
        fields, control, data = unpack(file)
        name = fields['Package']
        assert name in expected and name not in seen
        seen.add(name)
        assert fields['Version'] == expected[name], fields
        assert fields['Architecture'] == ('all' if name.startswith('luci-') else 'x86_64'), fields
        binaries = {}
        if name == 'quickstart':
            payloads = [('usr/sbin/quickstart', 'quickstart.x86_64')]
            if manifest.get('storage_guard_mode') == 'embedded':
                assert 'usr/libexec/quickstart-storage-guard' not in data
            else:
                payloads.append(('usr/libexec/quickstart-storage-guard', 'quickstart-storage-guard.x86_64'))
            for path, source in payloads:
                assert data[path] == (a.runtime / source).read_bytes()
                assert digest(data[path]) == manifest[source]
                binaries[path] = elf(data[path])
            assert data['usr/share/quickstart/MANIFEST'] == (a.runtime / 'MANIFEST').read_bytes()
            assert '/etc/quickstart/' in data['lib/upgrade/keep.d/quickstart'].decode().splitlines()
            assert not any(n.startswith('etc/quickstart/') for n in data), 'package must not preseed control state'
            assert 'etc/hotplug.d/block/10-mount' not in data, 'block-mount owns this path'
            assert '/var/run/quickstart/http.sock' in data['etc/init.d/quickstart'].decode()
            assert '/etc/config/quickstart' in control['conffiles'].decode().splitlines()
            r['checks'].append('QuickStart installs exact manifest executable payloads and keeps control state without duplicate hook ownership')
        elif name == 'luci-app-quickstart':
            assets = a.runtime / 'web/luci-static/quickstart'
            source_files = {str(v.relative_to(assets)): v.read_bytes() for v in assets.rglob('*') if v.is_file()}
            prefix = 'www/luci-static/quickstart/'
            assert {n.removeprefix(prefix): b for n, b in data.items() if n.startswith(prefix)} == source_files
            assert len(source_files) == 40
            assert manifest['asset_version'] in data['usr/lib/lua/luci/view/quickstart/main.htm'].decode()
            gateway = data['usr/lib/lua/luci/controller/istore_backend.lua'].decode()
            assert '/var/run/quickstart/http.sock' in gateway and 'session_retrieve(sid, {"root"})' in gateway
            assert 'ISTOREOS_PORT' not in gateway
            r['checks'].append('LuCI contains the exact forty release assets/cache key and canonical Unix/root-session gateway')
        elif name == 'block-mount':
            assert data['etc/hotplug.d/block/10-mount'] == a.hook.read_bytes()
            binaries['sbin/block'] = elf(data['sbin/block'])
            r['checks'].append('native block-mount owns the exact embedded guarded/native-fallback hook')
        else:
            binaries['usr/bin/dockerd'] = elf(data['usr/bin/dockerd'])
            assert b'41ca978-qs-native-backoff1' in data['usr/bin/dockerd']
            assert data['etc/init.d/dockerd'] == a.native_init.read_bytes()
            assert b'quickstart-storage-guard' not in data['etc/init.d/dockerd']
            assert b'quickstart' not in data['etc/init.d/dockerd'].lower()
            binaries['usr/bin/docker-proxy'] = elf(data['usr/bin/docker-proxy'])
            r['checks'].append('native dockerd carries its explicit patch marker and unmodified service ownership')
        r['packages'].append({'path': str(file.relative_to(a.build_root)), 'sha256': digest(file.read_bytes()),
                              'metadata': fields, 'ELFs': binaries, 'payloadFiles': len(data)})
    assert seen == set(expected)
    r['status'] = 'passed-exact-storage-SDK-package-payloads-only'
    a.output.parent.mkdir(parents=True, exist_ok=True)
    a.output.write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': r['status'], 'packages': len(seen), 'checks': len(r['checks']), 'installCount': 0}))


if __name__ == '__main__':
    main()
