#!/usr/bin/env python3
"""Deploy the verified manual candidate to the explicitly authorized storage test server."""
import hashlib
import json
from pathlib import Path
import shlex
import subprocess
import sys

Q = Path('docs/product/storage-production-20261130/M5/manual-20261205')
VOLUME_BOOT = '--volume-boot' in sys.argv
ONLINE_GROW = '--online-grow' in sys.argv or VOLUME_BOOT
IDENTITY = '--device-identity' in sys.argv or ONLINE_GROW
API_R2 = '--api-contract-r2' in sys.argv
API_MODE = '--api-contract' in sys.argv or API_R2 or IDENTITY
OUT = Path('docs/product/storage-production-20261130/device-identity-20261205/deploy') if IDENTITY else (Path('docs/product/storage-production-20261130/api-contract-20261205/' + ('deploy-r2' if API_R2 else 'deploy')) if API_MODE else Q / 'outer-deploy-20261205')
SSH = ['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7']
RELEASE = 'storage-identity-20261205-e30f3bc0' if IDENTITY else ('storage-api-20261205-af3fa98e' if API_R2 else 'storage-api-20261205-120a74b4') if API_MODE else 'storage-manual-20261205-c601f62f'
BOOT = 'f3429b87-f81b-4f98-92fa-38b52981b6de' if API_MODE else '4045bf90-0a4d-4342-a301-223638a361f5'
if ONLINE_GROW:
    OUT = Path('docs/product/storage-production-20261130/device-identity-20261205/online-grow-deploy')
    RELEASE = 'storage-online-grow-20261205-e63c23b3'
    BOOT = 'c32b39b6-bba2-4e52-b2ee-7f2b0f2c5c16'
if VOLUME_BOOT:
    OUT = Path('docs/product/storage-production-20261130/device-identity-20261205/volume-boot-deploy')
    RELEASE = 'storage-volume-boot-20261205-be85f2b0'
    BOOT = 'b595f56e-6daa-4c7e-812b-a869f6ad2677'


def remote(cmd):
    r = subprocess.run(SSH + [cmd], capture_output=True, text=True, timeout=60)
    assert r.returncode == 0, 'remote command failed: ' + r.stderr[-400:]
    return r.stdout


def sha(p):
    with Path(p).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def main():
    OUT.mkdir(exist_ok=False)
    verified = json.loads((Q / 'r3/raid-cgi-deploy/review.json').read_text())
    web_proof = json.loads((Q / 'r3/raid-ui-extra1/deploy/review.json').read_text())
    assert web_proof['status'] == 'passed-RAID-Web-only-deployment'
    source = 'e30f3bc0' if IDENTITY else ('af3fa98e' if API_R2 else '120a74b4') if API_MODE else '8287846c'
    if ONLINE_GROW:
        source = 'e63c23b3'
    if VOLUME_BOOT:
        source = 'be85f2b0'
    assert subprocess.check_output(['git', 'diff', source, '--', 'backend'], text=True) == ''
    work = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
    binaries = work / ('device-identity-20261205/bin' if IDENTITY else (('api-contract-r2-20261205/bin' if API_R2 else 'api-contract-20261205/bin') if API_MODE else 'manual-20261205-raid-fix/bin'))
    if ONLINE_GROW:
        binaries = work / 'device-identity-online-grow-20261205/bin'
    if VOLUME_BOOT:
        binaries = work / 'device-identity-volume-boot-20261205/bin'
    backend = binaries / 'quickstart.amd64'
    guard = binaries / 'quickstart-storage-guard.amd64'
    archive = Q / 'r3/raid-ui-extra1/deploy/web.zip'
    service = Path('bin/storage-manual-20261205/artifact-r3/tree/etc/init.d/quickstart')
    gateway = Path('../nas-packages-luci-storage/luci/luci-app-quickstart/luasrc/controller/istore_backend.lua')
    hook = Path('backend/modules/storage/hotplug/10-mount')
    assert sha(backend) == ('40164799c2fd03c128aeddccae00b18f69de097767f92d8bee8fba6a5fc5388e' if VOLUME_BOOT else 'f41bfc39bbf54fe12526a5d570cb745c37d276a1b9d37d4ae65beb70c426a877' if ONLINE_GROW else '7a2671fd3f13a3b2702c197baffb437355aef462b0e9e01ac57b4b72a489353f' if IDENTITY else (('8935ba3359f20b1f0b87beb0e7abdc39c9900f5c41248301ada93dab7ff8c317' if API_R2 else '28fd8cb441c60de932e98cb361159a21fcc73b20831f70ca156d9d7ff8817321') if API_MODE else verified['payloadOverrides']['usr/sbin/quickstart']))
    assert sha(guard) == ('2b45491fd5d89bb6e89977cfef0be06623edd0f038e70a6fef0a8e5d8401fac6' if VOLUME_BOOT else 'b3ced4370b49a04e295d4def53261fdd36862739aec70abbffe68a86b71c3999' if ONLINE_GROW else 'd1ebf5752a5a51e020d4c95d58cb04da389a440ad990e1d50d4c0a4d1b69ccd7' if IDENTITY else '5412e310121aeb05a6ec03fbe5d4b09d5bc4edc9c55a818252458e02cd2206d5')
    assert sha(archive) == web_proof['zipSHA256']
    assert sha(gateway) == verified['payloadOverrides']['usr/lib/lua/luci/controller/istore_backend.lua']
    assert sha(service) == '7a5f87b87ff8945ddfacb744b6926b433fd6dbca9e76850c7d09a2d8794ca4cf'
    backup = '/root/quickstart-deployments/' + RELEASE
    stage = '/tmp/' + RELEASE
    r = {'status': 'preflight', 'target': 'root@192.168.30.7', 'release': RELEASE, 'SDKQualified': False,
         'storageApplyCount': 0, 'rebootRequests': 0, 'backendCommit': source, 'webCommit': '75e3a3eb',
         'gatewayCommit': '55b0d71', 'platformBackup': backup, 'installerBackup': '/root/quickstart-backups/' + RELEASE,
         'checks': [], 'parentPermissionsChanged': []}

    def save():
        (OUT / 'review.json').write_text(json.dumps(r, indent=2) + '\n')

    def fence():
        assert remote('cat /proc/sys/kernel/random/boot_id\nuname -m').splitlines() == [BOOT, 'x86_64']
        assert remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    controls = 'sha256sum /etc/quickstart/*.json /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/config/dhcp /etc/config/firewall'
    parents = ['/etc/init.d', '/etc/hotplug.d', '/usr/lib', '/usr/lib/lua/luci/controller', '/usr/lib/lua/luci/view', '/usr/lib/lua/luci/view/quickstart', '/www/luci-static', '/www/luci-static/quickstart']
    try:
        fence()
        r.update(bootId=BOOT, controlsBefore=remote(controls), mountinfoBefore=remote('cat /proc/self/mountinfo'),
                 blockStateBefore=remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'),
                 oldVersion=remote('/usr/sbin/quickstart version --more').strip())
        modes = remote('stat -c %u:%a:%F ' + ' '.join(parents)).splitlines()
        assert len(modes) == len(parents) and all(s in ['0:755:directory', '0:2755:directory', '0:775:directory', '0:2775:directory'] for s in modes)
        r['parentModesBefore'] = dict(zip(parents, modes))
        r['checks'].append('exact reset VM, ordinary EXT4 root and absent managed sandbox')
        save()
        # Back up original adapter bytes and directory modes before any changes.
        remote('set -eu\numask 077\nmkdir -p /root/quickstart-deployments\nmkdir ' + backup + '\nmkdir ' + stage + '\ncp -p /etc/init.d/quickstart ' + backup + '/service\ncp -p /usr/lib/lua/luci/controller/istore_backend.lua ' + backup + '/gateway\ncp -p /usr/share/quickstart/MANIFEST ' + backup + '/MANIFEST\nstat -c "%n %u %g %a" ' + ' '.join(parents) + ' > ' + backup + '/parent-modes\ntar -czf ' + backup + '/configuration-private.tar.gz /etc/quickstart /etc/config/fstab /etc/config/dockerd 2>/dev/null')
        # Only known root-owned group-writable install directories are hardened.
        changed = [p for p, mode in zip(parents, modes) if mode in ['0:775:directory', '0:2775:directory']]
        if changed:
            fence()
            remote('chmod g-w ' + ' '.join(changed))
        r['parentPermissionsChanged'] = changed
        manifest = dict(line.split('=', 1) for line in (work / 'manual-20261205-r3/runtime/MANIFEST').read_text().splitlines())
        manifest.update(git_sha=subprocess.check_output(['git', 'rev-parse', source], text=True).strip(), web_git_sha='75e3a3eb', asset_version=web_proof['assetVersion'], **{'quickstart.x86_64': sha(backend), 'quickstart-storage-guard.x86_64': sha(guard)})
        for key, name in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
            manifest[key] = web_proof['webFiles'][name]
        manifest_file = OUT / 'MANIFEST'
        manifest_file.write_text(''.join(k + '=' + value + '\n' for k, value in manifest.items()))
        for local, name in [(backend, 'backend'), (guard, 'guard'), (archive, 'web.zip'), (service, 'service'), (gateway, 'gateway'), (hook, 'hook'), (manifest_file, 'MANIFEST'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(local), 'root@192.168.30.7:' + stage + '/' + name], check=True, capture_output=True)
        fence()
        remote('set -eu\nchmod 755 ' + stage + '/guard ' + stage + '/install.sh\n' + stage + '/guard hotplug-install-check /\ncp ' + stage + '/service /etc/init.d/quickstart\nchmod 755 /etc/init.d/quickstart\ncp ' + stage + '/gateway /usr/lib/lua/luci/controller/istore_backend.lua\nchmod 644 /usr/lib/lua/luci/controller/istore_backend.lua')
        h = web_proof['webFiles']
        argv = [stage + '/install.sh', RELEASE, stage + '/backend', stage + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups', '/etc/init.d/quickstart', sha(backend), h['index.js'], h['i18n/en.json'], web_proof['assetVersion'], 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '10', '/', h['style.css'], h['vendor.js'], '0', stage + '/guard', stage + '/hook', sha(guard), sha(hook)]
        result = subprocess.run(SSH + [' '.join(map(shlex.quote, argv))], capture_output=True, text=True, timeout=120)
        (OUT / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'paired installer stopped; preserve backups and diagnose before retry'
        remote('set -eu\ncp ' + stage + '/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        fence()
        assert remote(controls) == r['controlsBefore']
        assert remote('cat /proc/self/mountinfo') == r['mountinfoBefore']
        assert remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT') == r['blockStateBefore']
        expected = {'/usr/sbin/quickstart': sha(backend), '/usr/libexec/quickstart-storage-guard': sha(guard), '/etc/hotplug.d/block/10-mount': sha(hook), '/etc/init.d/quickstart': sha(service), '/usr/lib/lua/luci/controller/istore_backend.lua': sha(gateway), '/usr/share/quickstart/MANIFEST': sha(manifest_file)}
        expected.update({'/www/luci-static/quickstart/' + name: value for name, value in h.items()})
        actual = remote('sha256sum ' + ' '.join(expected))
        assert {line.split()[1]: line.split()[0] for line in actual.splitlines()} == expected
        r.update(status='passed-paired-manual-outer-deployment', installedHashes=actual, newVersion=remote('/usr/sbin/quickstart version --more').strip())
        r['checks'] += ['existing paired installer and private Unix HTTP health passed', 'exact backend/guard/gateway/service/hook/manifest and 40 Web files', 'existing JSON/configuration bytes, all UUIDs and full mount table unchanged', 'same boot; no managed-root/boot/partition replacement']
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-outer-deployment-and-backups', error=str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
