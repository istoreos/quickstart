#!/usr/bin/env python3
"""Fence a blank GPT VM and install the already-built paired candidate."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def sha(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--started', type=Path, required=True)
    p.add_argument('--candidate', type=Path, required=True)
    p.add_argument('--web', type=Path, required=True)
    p.add_argument('--preserved-ui', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    started, candidate, web = [json.loads(v.read_text()) for v in [a.started, a.candidate, a.web]]
    root = Path(started['labPath'])
    assert root.parent == WORK and root.name == 'm5-gpt-r' + str(started['round']) + '-20261202'
    assert (root / '.qs-gpt-owned').read_text() == 'quickstart-gpt-acceptance-20261202\n'
    assert started['dmi'] == 'QS-M5-GPT-20261202' and candidate.get('webCommit', candidate['commit']) == web['commit']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(started['sshPort'])
    assert 'http://127.0.0.1:' + str(started['webPort']) + '/' in a.private_helper.read_text()
    fds = subprocess.check_output(['sudo', '-n', 'ls', '-l', '/proc/' + str(started['pid']) + '/fd'], text=True)
    assert all(str(root / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'cold-fence-pending', 'commit': candidate['commit'], 'storageApplyCount': 0, 'formalPlatformPackageVerified': False, 'checks': []}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    try:
        deadline = time.monotonic() + 120
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if len(boot) == 36:
                    break
            except RuntimeError:
                pass
            assert time.monotonic() < deadline, 'new VM SSH not ready'
            time.sleep(2)
        r['bootId'] = boot

        def fence():
            assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [started['dmi'], boot]
            assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

        fence()
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        check('new DMI boot and two exact dedicated NVMe serials', [v.strip() for v in serials] == [started['batchSerial'], started['uiSerial']])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'cold-mountinfo.txt').write_text(mounts)
        check('base root only without existing managed root activation', '/ext_overlay' not in mounts and '/tmp/extroot/overlay' not in mounts)
        before = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
        paths = ['/usr', '/usr/libexec', '/www', '/www/luci-static', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view', '/usr/lib/lua/luci/view/quickstart']
        states = m.remote('stat -c %u:%a:%F ' + ' '.join(paths)).splitlines()
        check('only fixed root-owned install parents in new blank VM', len(states) == len(paths) and all(v in ['0:755:directory', '0:2755:directory', '0:775:directory', '0:2775:directory'] for v in states))
        changed = [p for p, state in zip(paths, states) if state in ['0:775:directory', '0:2775:directory']]
        if changed:
            fence()
            m.remote('chmod g-w ' + ' '.join(changed))
        r['installParentModesBefore'] = states
        r['installParentModesAfter'] = m.remote('stat -c %u:%a:%F ' + ' '.join(paths)).splitlines()
        check('install parents trustworthy after bounded fixture preparation', all(v in ['0:755:directory', '0:2755:directory'] for v in r['installParentModesAfter']))
        binaries = candidate['binaries']
        backend, guard = [Path(binaries[name]['path']) for name in ['quickstart.amd64', 'quickstart-storage-guard.amd64']]
        assert sha(backend) == binaries[backend.name]['sha256'] and sha(guard) == binaries[guard.name]['sha256'] and sha(web['zip']) == web['zipSHA256']
        platform = WORK / 'd3-platform-inputs'
        assert sha(platform / 'service') == 'c24cfd0f706e7d34dfa245d47cbd826b1678cc8ee89c995ec482d6f0b4e00823'
        assert sha(platform / 'gateway') == '93f0c3e3e20db7a1dcf986b053dcac8773a504b96a21b5eef9df58cb28a19f3d'
        staging = '/tmp/qs-m5-gpt-candidate-r' + str(started['round']) + '-' + candidate['commit']
        release = 'm5-gpt-r' + str(started['round']) + '-20261202-' + candidate['commit']
        fence()
        m.remote('umask 077\nmkdir ' + staging)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        hook = Path('backend/modules/storage/hotplug/10-mount')
        for local, name in [(backend, 'backend'), (guard, 'guard'), (Path(web['zip']), 'web.zip'), (hook, 'hook'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh'), (platform / 'service', 'service'), (platform / 'gateway', 'gateway')]:
            subprocess.run([*scp, str(local), 'root@127.0.0.1:' + staging + '/' + name], capture_output=True, check=True)
        fence()
        m.remote('set -eu\ncp -p /etc/init.d/quickstart ' + staging + '/service-before\ncp -p /usr/lib/lua/luci/controller/istore_backend.lua ' + staging + '/gateway-before\ncp ' + staging + '/service /etc/init.d/quickstart\nchmod 755 /etc/init.d/quickstart\ncp ' + staging + '/gateway /usr/lib/lua/luci/controller/istore_backend.lua\nchmod 644 /usr/lib/lua/luci/controller/istore_backend.lua\n/etc/init.d/quickstart enable\nchmod 755 ' + staging + '/install.sh')
        hashes = web['files']
        args = [staging + '/install.sh', release, staging + '/backend', staging + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/tmp/quickstart-backups', '/etc/init.d/quickstart', sha(backend), hashes['index.js'], hashes['i18n/en.json'], release, 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '5', '/', hashes['style.css'], hashes['vendor.js'], '0', staging + '/guard', staging + '/hook', sha(guard), sha(hook)]
        result = subprocess.run(m.SSH + [' '.join(map(shlex.quote, args))], capture_output=True, text=True, timeout=120)
        (a.out / 'install.log').write_text(result.stdout + result.stderr)
        check('existing paired installer and actual HTTP socket health', result.returncode == 0)
        fence()
        actual = m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js /www/luci-static/quickstart/app.js').splitlines()
        check('installed backend guard and Web bytes match committed candidate', [v.split()[0] for v in actual] == [sha(backend), sha(guard), hashes['index.js'], hashes['app.js']])
        check('fstab Docker registry and initial generation unchanged', before == m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json'))
        m.create(boot)
        snapshot = m.api('inventory/?refresh=1')
        for label, serial, size in [('batch', started['batchSerial'], '8589934592'), ('ui', started['uiSerial'], '2147483648')]:
            disks = [v for v in snapshot['resources'] if v['kind'] == 'disk' and v['identity']['key'] == 'serial:' + serial]
            if label == 'batch' and started.get('frozenSource'):
                source = started['frozenSource']
                assert source['status'] == 'frozen-offline-owned-128-partition-source'
                parts = [v for v in snapshot['resources'] if v['kind'] == 'partition' and disks[0]['id'] in v['parents']]
                actual = sorted((p['currentPath'], p['identity']['uuid'], p['details']['filesystemUUID']) for p in parts)
                expected = sorted((p['path'], p['partUUID'], p['fsUUID']) for p in source['partitions'])
                check('new COW retains all 128 original partition and filesystem UUIDs', len(disks) == 1 and disks[0]['readState'] == 'fresh' and disks[0]['identity']['reliable'] and not disks[0]['protected'] and not disks[0]['readOnly'] and disks[0].get('partitionTable') == 'gpt' and disks[0]['capacity']['blockBytes'] == size and actual == expected)
                r['copiedLegacyBootMountedPartitions'] = sum(bool(p['mounts']) for p in parts)
                r['frozenSourceConfigurationProof'] = source['configurationProof']
                r['copiedLegacyBootConfigurationProof'] = before
            elif label == 'ui' and a.preserved_ui:
                ui = json.loads(a.preserved_ui.read_text())
                assert ui['status'] == 'passed' and ui['nativeDisk'] and ui['vmSSHPort'] == started['sshPort'] and ui['logicalSectorBytes'] == '4096' and ui['finalLayoutApplyCount'] == 1
                parts = [v for v in snapshot['resources'] if v['kind'] == 'partition' and disks[0]['id'] in v['parents']]
                assert len(parts) == 13 and len(ui['filesystems']) == 13
                for item in ui['filesystems']:
                    part = next(v for v in parts if v['id'] == item['partID'])
                    fs = next(v for v in snapshot['resources'] if v['kind'] == 'filesystem' and part['id'] in v['parents'])
                    assert part['currentPath'] == item['path'] and fs['identity']['uuid'] == item['uuid'] and part['capacity']['blockBytes'] == item['bytes']
                    assert fs['mounts'] == ([ui['retainedFile']['mount']] if item['uuid'] == ui['retainedFile']['uuid'] else [])
                check('already-passed 13-partition native UI source and exact mount choices retained', True)
                check('UI existing EXT4 sentinel hash preserved across paired deployment', m.remote('sha256sum ' + shlex.quote(ui['retainedFile']['mount'] + '/a-sentinel')).split()[0] == ui['retainedFile']['sha256'])
            else:
                check('fresh blank dedicated ' + label + ' source via real LuCI API', len(disks) == 1 and disks[0]['readState'] == 'fresh' and disks[0]['identity']['reliable'] and not disks[0]['protected'] and not disks[0]['readOnly'] and not disks[0].get('filesystem') and not disks[0].get('partitionTable') and disks[0]['capacity']['blockBytes'] == size and not any(v['kind'] == 'partition' and disks[0]['id'] in v['parents'] for v in snapshot['resources']))
            r[label + 'Disk'] = disks[0]
            if label == 'ui':
                check('native UI logical sector size matches explicit VM configuration', disks[0]['details']['logicalSectorBytes'] == str(started.get('uiLogicalSectorBytes', 512)))
        r.update(status='passed-owned-gpt-cold-boot-and-paired-deployment', installedHashes=actual, configurationProof=before, sshPort=started['sshPort'], webPort=started['webPort'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-new-gpt-vm-and-install-backups', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
