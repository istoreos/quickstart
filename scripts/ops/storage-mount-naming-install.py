#!/usr/bin/env python3
"""Mount naming backend/guard update through the established installer; keep Web bytes.

Does not run SDK, storage tasks, runtime installation, or system reboot.
"""
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import zipfile

ROOT = Path('docs/product/storage-production-20261130/mount-target-busy-20261207')
OUT = ROOT / 'install-r1'
WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
BIN = WORK / 'mount-target-busy-20261207/bin'
WEB = WORK / 'core-closure-20261207/k5-root-point/web/luci-static/quickstart'


def sha(file):
    with Path(file).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    OUT.mkdir()
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    source = subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip()
    assert subprocess.check_output(['git', 'diff', 'HEAD', '--', 'backend', 'web'], text=True) == ''
    expected_boot = '7ac53dfb-fadd-44f2-812d-a7cd822284e0'
    accepted_web = json.loads(Path('docs/product/storage-production-20261130/core-closure-20261207/final-Web-install-outer-r1/review.json').read_text())['files']
    hashes = {str(p.relative_to(WEB)): sha(p) for p in sorted(WEB.rglob('*')) if p.is_file()}
    assert hashes == accepted_web and len(hashes) == 40
    control = 'sha256sum /etc/init.d/quickstart /etc/hotplug.d/block/10-mount /usr/lib/lua/luci/controller/istore_backend.lua /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd /etc/config/fstab /etc/quickstart/storage/*.json /etc/quickstart/storage/tasks/*.json'
    blocks = 'lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'
    service = 'ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')

    def snapshot():
        assert m.remote('cat /proc/sys/kernel/random/boot_id\nuname -m').splitlines() == [expected_boot, 'x86_64']
        tasks = m.api('tasks/')
        assert len(tasks) == 36 and all(t['state'] in ['succeeded', 'failed', 'cancelled'] for t in tasks)
        protected = dict((line.split()[1], line.split()[0]) for line in m.remote(control).splitlines())
        attention = json.loads(m.remote('cat /etc/quickstart/storage/attention.json'))
        attention.pop('sampledAt', None)
        protected.pop('/etc/quickstart/storage/attention.json')
        return {'bootId': expected_boot, 'protectedHashes': protected, 'attentionSemanticsSHA256': hashlib.sha256(json.dumps(attention, sort_keys=True).encode()).hexdigest(),
                'mountinfo': m.remote('cat /proc/self/mountinfo'), 'blocks': json.loads(m.remote(blocks)),
                'tasks': {t['id']: t['state'] for t in tasks},
                'K1FileAndLink': m.remote('sha256sum /mnt/vio3-1/qs-core-k1-preserve /mnt/vio3-1/qs-core-k1-preserve.link\nstat -c %i:%h /mnt/vio3-1/qs-core-k1-preserve /mnt/vio3-1/qs-core-k1-preserve.link')}

    before = snapshot()
    old_hashes = dict((line.split()[1], line.split()[0]) for line in m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard').splitlines())
    installed_manifest = dict(line.split('=', 1) for line in m.remote('cat /usr/share/quickstart/MANIFEST').splitlines())
    assert installed_manifest['git_sha'].startswith('6d210d92')
    assert old_hashes['/usr/sbin/quickstart'] == installed_manifest['quickstart.x86_64']
    assert old_hashes['/usr/libexec/quickstart-storage-guard'] == installed_manifest['quickstart-storage-guard.x86_64']
    assert m.remote('/usr/libexec/quickstart-storage-guard hotplug-install-check /').strip() == 'quickstart-block-hotplug-install-check-ok-v1'
    before_service = json.loads(m.remote(service))
    backend, guard, hook = BIN / 'quickstart.amd64', BIN / 'quickstart-storage-guard.amd64', Path('backend/modules/storage/hotplug/10-mount')
    version = subprocess.check_output([str(backend), 'version', '--more'], text=True).strip()
    assert source in version and 'dirty' not in version
    before_manifest = m.remote('cat /usr/share/quickstart/MANIFEST')
    manifest = dict(line.split('=', 1) for line in before_manifest.splitlines())
    manifest.update(git_sha=source, **{'quickstart.x86_64': sha(backend), 'quickstart-storage-guard.x86_64': sha(guard)})
    manifest_file = OUT / 'MANIFEST'
    manifest_file.write_text(''.join(k + '=' + v + '\n' for k, v in manifest.items()))
    archive = OUT / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as bundle:
        for name in hashes:
            bundle.write(WEB / name, 'luci-static/quickstart/' + name)
    release = 'storage-mount-naming-20261207-' + source[:8]
    stage = '/tmp/' + release
    record = {'status': 'prepared-paired-core-update', 'source': source, 'version': version, 'bootId': expected_boot,
              'WebScope': 'unchanged installed 5f895151 bytes and asset_version', 'files': hashes,
              'oldHashes': old_hashes, 'backup': '/root/quickstart-backups/' + release,
              'storageApplyCount': 0, 'systemReboots': 0, 'SDKQualified': False, 'checks': []}

    def save():
        (OUT / 'review.json').write_text(json.dumps(record, indent=2) + '\n')

    (OUT / 'before.json').write_text(json.dumps(before, indent=2) + '\n')
    save()
    try:
        m.remote('set -eu\numask 077\nmkdir ' + stage + '\ncp -p /usr/share/quickstart/MANIFEST ' + stage + '/MANIFEST-before')
        for file, name in [(backend, 'backend'), (guard, 'guard'), (hook, 'hook'), (archive, 'web.zip'), (manifest_file, 'MANIFEST'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(file), 'root@192.168.30.7:' + stage + '/' + name], check=True, capture_output=True)
        m.remote('set -eu\nchmod 755 ' + stage + '/guard ' + stage + '/install.sh\n' + stage + '/guard hotplug-install-check /')
        assert snapshot() == before
        args = [stage + '/install.sh', release, stage + '/backend', stage + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart',
                '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups', '/etc/init.d/quickstart', sha(backend),
                hashes['index.js'], hashes['i18n/en.json'], manifest['asset_version'], 'unix:/var/run/quickstart/http.sock',
                '/tmp/quickstart-candidates', '10', '/', hashes['style.css'], hashes['vendor.js'], '0', stage + '/guard', stage + '/hook', sha(guard), sha(hook)]
        result = subprocess.run(m.SSH + [shlex.join(['flock', '-n', '/etc/quickstart/storage/tasks/writer.lock'] + args)], capture_output=True, text=True, timeout=120)
        (OUT / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'installer stopped; preserve backup and read diagnostics'
        m.remote('set -eu\ncp -p ' + stage + '/MANIFEST-before ' + record['backup'] + '/MANIFEST\ncp ' + stage + '/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        expected = {'/usr/sbin/quickstart': sha(backend), '/usr/libexec/quickstart-storage-guard': sha(guard), '/etc/hotplug.d/block/10-mount': sha(hook), '/usr/share/quickstart/MANIFEST': sha(manifest_file)}
        expected.update({'/www/luci-static/quickstart/' + name: value for name, value in hashes.items()})
        actual = dict((line.split()[1], line.split()[0]) for line in m.remote('sha256sum ' + shlex.join(expected)).splitlines())
        assert actual == expected
        after = snapshot()
        assert after == before, 'protected facts changed; stop and preserve evidence'
        after_service = json.loads(m.remote(service))
        assert after_service['quickstart']['instances']['instance1']['running']
        assert after_service['quickstart']['instances']['instance1']['pid'] != before_service['quickstart']['instances']['instance1']['pid']
        (OUT / 'after.json').write_text(json.dumps(after, indent=2) + '\n')
        fs = next(x for x in m.api('inventory/?refresh=1')['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == json.loads((Path('docs/product/storage-production-20261130/core-closure-20261207') / 'k1-final-preservation.json').read_text())['target']['filesystemUUID'])
        assert fs['details']['automaticMount'] == 'false' and fs['details']['configuredMount'] == fs['mounts'][0]
        locations = m.api('lighthost/locations/')
        assert locations['readState'] == 'fresh' and isinstance(locations['items'], list)
        record.update(status='passed-core-paired-manual-update', installedHashes=actual,
                      serviceBeforePID=before_service['quickstart']['instances']['instance1']['pid'], serviceAfterPID=after_service['quickstart']['instances']['instance1']['pid'],
                      checks=['same trusted installer and clean-source backend/guard under existing global writer lease', '40 Web files and template asset version remain the accepted installed composition',
                              'exact readback of backend/guard/hook/manifest', '36 original tasks, business configuration, pool, UUID and full mount table unchanged',
                              'actual K1 filesystem reports disabled boot policy without an app consumer', 'new read-only LightHost catalogue answers without runtime install or storage write'])
        save()
    except BaseException as error:
        record.update(status='stopped-preserve-core-update-backup', error=str(error))
        save()
        raise
    print(json.dumps({'status': record['status'], 'checks': len(record['checks']), 'storageApplyCount': 0, 'reboots': 0}))

if __name__ == '__main__':
    main()
