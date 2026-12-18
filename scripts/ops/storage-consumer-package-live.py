#!/usr/bin/env python3
"""Install verified SDK packages only in a newly owned M5.3 COW guest."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def installed_status(fields, expected):
    return (fields.get('Version') == expected['Version'] and fields.get('Architecture') == expected['Architecture']
            and fields.get('Status') in ['install ok installed', 'install user installed'])


def copied_docker_status(fields):
    status = fields.get('Status', '').split()
    if len(status) != 3 or status[0] != 'install' or status[2] != 'installed':
        return False
    flags = set(status[1].split(','))
    return (fields.get('Package') == 'dockerd' and fields.get('Version') == '27.3.1-r4'
            and fields.get('Architecture') == 'x86_64' and 'hold' in flags and flags <= {'hold', 'user'})


def require_safe_package_stop(mountinfo, prerm, fstab_init):
    """Admission for this fixed base-boot lab installer, never a repair API."""
    try:
        records = [line.split() for line in mountinfo.splitlines()]
        root = [row for row in records if row[4] == '/' and row[row.index('-') + 1] == 'overlay']
        base = [row for row in records if row[2:5] == ['8:3', '/', '/overlay'] and row[row.index('-') + 1] == 'ext4' and 'rw' in row[5].split(',')]
        rom = [row for row in records if row[2:5] == ['8:2', '/', '/rom'] and row[row.index('-') + 1] == 'squashfs' and 'ro' in row[5].split(',')]
        if len(root) != 1 or len(base) != 1 or len(rom) != 1 or 'upperdir=/overlay/upper,workdir=/overlay/work' not in root[0][-1]:
            raise ValueError('base backing not exact')
    except (ValueError, IndexError):
        raise RuntimeError('PACKAGE_ROOT_BACKING_UNVERIFIED: 根挂载来源未核实，停止包安装；不自动补挂载') from None
    if 'default_prerm' in prerm and '/sbin/block umount' in fstab_init:
        raise RuntimeError('PACKAGE_LIVE_FSTAB_STOP_UNSAFE: 原生包停止会卸载根挂载来源，停止在线升级；保留配置与现状')
    # A different hook is not evidence of safety. Only this exact inert script
    # can skip the old-package stop; there is no ignore/force approval flag.
    if prerm != '#!/bin/sh\nexit 0\n':
        raise RuntimeError('PACKAGE_PRERM_UNVERIFIED: 原包停止钩子未核实，停止安装')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'packages-review', 'build-root', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--copied-docker-sha256', help='explicit new-COW fixture initialization of the historical held Docker package only')
    p.add_argument('--preflight-only', action='store_true', help='read-only qualification; never stage, change flags, stop services or install')
    a = p.parse_args()
    started, packages = [json.loads(path.read_text()) for path in [a.started, a.packages_review]]
    root = Path(started['labPath'])
    root_package = started['dmi'] == 'QS-M5-ROOTPKG-20261203'
    family = 'rootpkg' if root_package else 'consumer'
    assert started['round'] in [1, 2, 3] or not root_package and started['round'] == 4 and started.get('additionalRoundAuthorization') == 'user-approved-P2-extra1-20261203'
    assert root == WORK / ('m5-' + family + '-r' + str(started['round']) + '-20261203')
    assert (root / ('.qs-' + family + '-owned')).read_text() == 'quickstart-' + family + '-acceptance-20261203\n'
    assert started['dmi'] == ('QS-M5-ROOTPKG-20261203' if root_package else 'QS-M5-CONSUMER-20261203')
    assert packages['status'] == 'passed-exact-storage-SDK-package-payloads-only'
    assert sha(a.packages_review) == started['packageReviewSHA256']
    assert (a.build_root / 'build.status').read_text().strip() == 'status=success'
    subprocess.run(['sha256sum', '-c', 'SHA256SUMS'], cwd=a.build_root, check=True, stdout=subprocess.DEVNULL)
    inspector = module('package_inspector', Path(__file__).with_name('storage-package-review.py'))
    expected, inputs = {}, {}
    for entry in packages['packages']:
        file = a.build_root / entry['path']
        assert file.resolve().is_relative_to(a.build_root.resolve()) and sha(file) == entry['sha256']
        metadata, _, data = inspector.unpack(file)
        assert metadata == entry['metadata'] and metadata['Package'] not in inputs
        inputs[metadata['Package']] = file
        for name, content in data.items():
            if name.startswith(('usr/sbin/', 'usr/libexec/', 'usr/share/quickstart/', 'www/luci-static/quickstart/', 'usr/lib/lua/luci/')) or name in ['etc/init.d/quickstart', 'etc/init.d/dockerd', 'etc/hotplug.d/block/10-mount', 'usr/bin/dockerd', 'usr/bin/docker-proxy', 'sbin/block']:
                assert name not in expected
                expected[name] = hashlib.sha256(content).hexdigest()
    assert set(inputs) == {'quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd'}
    m = module('private', a.private_helper)
    assert m.SSH[m.SSH.index('-p') + 1] == str(started['sshPort'])
    assert 'http://127.0.0.1:' + str(started['webPort']) + '/' in a.private_helper.read_text()
    fds = subprocess.check_output(['sudo', '-n', 'ls', '-l', '/proc/' + str(started['pid']) + '/fd'], text=True)
    assert all(str(root / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'new-consumer-guest-fence-pending', 'checks': [], 'packageInstallRequests': 0,
         'storageApplyCount': 0, 'rebootRequests': 0, 'rootRuntimeQualified': False}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, condition):
        assert condition, name
        r['checks'].append(name)
        save()

    try:
        deadline = time.monotonic() + 120
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot):
                    break
            except RuntimeError:
                pass
            assert time.monotonic() < deadline, 'new guest SSH readiness deadline'
            time.sleep(2)
        r.update(bootId=boot, sshPort=started['sshPort'], webPort=started['webPort'], dmi=started['dmi'], round=started['round'], additionalRoundAuthorization=started.get('additionalRoundAuthorization'))

        def fence():
            assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [started['dmi'], boot]
            assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

        fence()
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        check('new DMI boot and exact two consumer NVMe serials', [v.strip() for v in serials] == [started['batchSerial'], started['uiSerial']])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo-before.txt').write_text(mounts)
        check('base boot without an activated managed root', '/ext_overlay' not in mounts and '/tmp/extroot/overlay' not in mounts)
        # This precedes every guest mutation, including chmod/staging/hold
        # changes and native service stops. Configuration bytes alone cannot
        # prove that a native package upgrade preserves root mount reachability.
        prerm = m.remote('cat /usr/lib/opkg/info/block-mount.prerm')
        fstab_init = m.remote('cat /etc/init.d/fstab')
        r['nativeStopInputs'] = {'prermSHA256': hashlib.sha256(prerm.encode()).hexdigest(),
                                 'fstabInitSHA256': hashlib.sha256(fstab_init.encode()).hexdigest()}
        save()
        require_safe_package_stop(mounts, prerm, fstab_init)
        check('old native package stop cannot detach live root backing', True)
        if a.preflight_only:
            r['status'] = 'passed-readonly-package-stop-preflight-only'
            save()
            print(json.dumps({'status': r['status'], 'packageInstallRequests': 0}))
            return
        control = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/docker.json'
        r['controlBefore'] = m.remote(control)
        parents = ['/usr', '/usr/libexec', '/www', '/www/luci-static', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view', '/usr/lib/lua/luci/view/quickstart']
        modes = m.remote('stat -c %u:%a:%F ' + ' '.join(parents)).splitlines()
        check('bounded root-owned package install parents', len(modes) == len(parents) and all(v in ['0:755:directory', '0:2755:directory', '0:775:directory', '0:2775:directory'] for v in modes))
        changed = [path for path, mode in zip(parents, modes) if mode in ['0:775:directory', '0:2775:directory']]
        if changed:
            fence()
            m.remote('chmod g-w ' + ' '.join(changed))
        r['installParentsBefore'] = modes
        r['installParentsAfter'] = m.remote('stat -c %u:%a:%F ' + ' '.join(parents)).splitlines()
        check('trusted package install parents', all(v in ['0:755:directory', '0:2755:directory'] for v in r['installParentsAfter']))
        staging = '/tmp/qs-m5-consumer-packages-r' + str(started['round'])
        fence()
        m.remote('umask 077\nmkdir ' + staging)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        paths = []
        for name in ['quickstart', 'luci-app-quickstart', 'block-mount', 'dockerd']:
            file = inputs[name]
            dest = staging + '/' + file.name
            subprocess.run([*scp, str(file), 'root@127.0.0.1:' + dest], capture_output=True, check=True)
            assert m.remote('sha256sum ' + shlex.quote(dest)).split()[0] == sha(file)
            paths.append(dest)
        command = ' '.join(map(shlex.quote, paths))
        fence()
        install_options = ''
        old_docker = dict(line.split(': ', 1) for line in m.remote('opkg status dockerd').splitlines() if ': ' in line)
        if a.copied_docker_sha256:
            assert re.fullmatch('[a-f0-9]{64}', a.copied_docker_sha256)
            assert copied_docker_status(old_docker), old_docker
            assert m.remote('sha256sum /usr/bin/dockerd').split()[0] == a.copied_docker_sha256
            r['copiedDockerPackageBefore'] = {k: old_docker[k] for k in ['Package', 'Version', 'Architecture', 'Status']}
            r['copiedDockerBinarySHA256'] = a.copied_docker_sha256
            m.remote('cp -p /usr/lib/opkg/status ' + staging + '/opkg-status.before\nopkg flag user dockerd')
            status = dict(line.split(': ', 1) for line in m.remote('opkg status dockerd').splitlines() if ': ' in line)
            assert status['Status'] == 'install user installed'
            r['disposableFixturePackageFlagInitialization'] = True
            install_options = '--force-reinstall '
            save()
        else:
            assert 'hold' not in old_docker['Status'], 'copied package is held; stop before any installation'
        dry = subprocess.run(m.SSH + ['opkg --noaction ' + install_options + 'install ' + command], capture_output=True, text=True, timeout=90)
        (a.out / 'opkg-noaction.log').write_text(dry.stdout + dry.stderr)
        check('native opkg dependency and conflict dry run', dry.returncode == 0)
        fence()
        m.remote('/etc/init.d/dockerd stop\n/etc/init.d/quickstart stop')
        r.update(packageInstallRequests=1, packageInstallState='acceptance-unknown-do-not-repeat')
        save()
        installed = subprocess.run(m.SSH + ['opkg ' + install_options + 'install ' + command], capture_output=True, text=True, timeout=180)
        (a.out / 'opkg-install.log').write_text(installed.stdout + installed.stderr)
        check('one native package installation returned success', installed.returncode == 0)
        r['packageInstallState'] = 'returned-success'
        fence()
        r['dockerdPIDsAfterNativePostinst'] = m.remote('pidof dockerd || true').strip()
        m.remote('/etc/init.d/dockerd stop')
        deadline = time.monotonic() + 30
        while m.remote('pidof dockerd || true').strip():
            assert time.monotonic() < deadline, 'native Docker stop not confirmed; do not prepare a new source'
            time.sleep(1)
        check('native Docker stopped before disposable source fixture preparation', True)
        for name in inputs:
            status = m.remote('opkg status ' + name)
            fields = dict(line.split(': ', 1) for line in status.splitlines() if ': ' in line)
            entry = next(v for v in packages['packages'] if v['metadata']['Package'] == name)
            assert installed_status(fields, entry['metadata']), fields
        check('all four native package versions installed', True)
        actual = m.remote('sha256sum ' + ' '.join(shlex.quote('/' + name) for name in expected)).splitlines()
        check('installed package backend guard Web gateway hook and native Docker bytes match SDK', {line.split()[1].lstrip('/'): line.split()[0] for line in actual} == expected)
        r['installedHashes'] = actual
        check('fstab Docker config and persistent control bytes survive native upgrade', r['controlBefore'] == m.remote(control))
        fence()
        m.remote('/etc/init.d/quickstart enable\n/etc/init.d/quickstart start\n/etc/init.d/uhttpd restart')
        m.create(boot)
        deadline = time.monotonic() + 60
        while True:
            try:
                snapshot = m.api('inventory/?refresh=1')
                break
            except RuntimeError:
                assert time.monotonic() < deadline, 'newly installed service readiness deadline'
                fence()
                time.sleep(2)
        service = json.loads(m.remote('ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')))
        instances = [v for v in service['quickstart']['instances'].values() if v.get('running')]
        check('one actual native QuickStart service instance', len(instances) == 1)
        instance = instances[0]
        check('actual native service uses both canonical Unix sockets', instance['command'] == ['/usr/sbin/quickstart', 'serve', '--http-unix', '/var/run/quickstart/http.sock', '--unix', '/var/run/quickstart/local.sock'])
        pid = instance['pid']
        assert isinstance(pid, int) and pid > 1
        process_sha = m.remote('sha256sum /proc/' + str(pid) + '/exe').split()[0]
        check('serving process executes the exact installed SDK backend', process_sha == expected['usr/sbin/quickstart'])
        r['serviceProcess'] = {'pid': pid, 'command': instance['command'], 'executableSHA256': process_sha}
        for label, size in [('batch', '8589934592'), ('ui', '2147483648')]:
            disks = [v for v in snapshot['resources'] if v['kind'] == 'disk' and v['identity']['key'] == 'serial:' + started[label + 'Serial']]
            assert len(disks) == 1
            disk = disks[0]
            check('actual API sees fresh blank dedicated ' + label + ' target', disk['identity']['reliable'] and disk['readState'] == 'fresh' and not disk['protected'] and not disk['readOnly'] and not disk.get('filesystem') and not disk.get('partitionTable') and disk['capacity']['blockBytes'] == size and not any(v['kind'] == 'partition' and disk['id'] in v['parents'] for v in snapshot['resources']))
            r[label + 'Disk'] = disk
        r['status'] = 'passed-new-consumer-SDK-package-install-only'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-new-consumer-package-VM', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
