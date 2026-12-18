#!/usr/bin/env python3
"""One bounded, paired manual installation; preserve all storage business state."""
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import sys
import zipfile

OUT = Path('docs/product/storage-production-20261130/ui-coverage-20261205/installed-r1')
WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
WEB = WORK / 'ui-coverage-20261205-mount-visual/web/luci-static/quickstart'
BIN = WORK / 'ui-coverage-20261205-installed/bin'
BOOT = 'b343c440-695c-4e00-8bde-789d1a87aaa3'
SOURCE = '276058fc'
RELEASE = 'storage-ui-20261205-' + SOURCE
PROTECTED = 'sha256sum /etc/init.d/quickstart /etc/hotplug.d/block/10-mount /usr/lib/lua/luci/controller/istore_backend.lua /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd /etc/config/fstab /etc/quickstart/storage/*.json /etc/quickstart/storage/tasks/*.json'
BLOCKS = 'lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'
SERVICE = 'ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')


def sha(p):
    with Path(p).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def main():
    assert sys.argv[1:] in [[], ['--preflight']]
    OUT.mkdir(exist_ok=True)
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)

    def snapshot():
        assert m.remote('cat /proc/sys/kernel/random/boot_id\nuname -m').splitlines() == [BOOT, 'x86_64']
        tasks = m.api('tasks/')
        assert len(tasks) == 30 and all(t['state'] in ['succeeded', 'failed', 'cancelled'] for t in tasks)
        return {'bootId': BOOT, 'protectedHashes': m.remote(PROTECTED),
                'mountinfo': m.remote('cat /proc/self/mountinfo'), 'blockState': m.remote(BLOCKS),
                'taskStates': {t['id']: t['state'] for t in tasks}}

    before = snapshot()
    assert m.remote('/usr/libexec/quickstart-storage-guard hotplug-install-check /').strip() == 'quickstart-block-hotplug-install-check-ok-v1'
    before['service'] = json.loads(m.remote(SERVICE))
    before['manifest'] = m.remote('cat /usr/share/quickstart/MANIFEST')
    before['resources'] = m.remote('free -k\ndf -Pk /tmp /overlay')
    before['oldBinaryHashes'] = m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard')
    assert before['oldBinaryHashes'].split()[0] == '40164799c2fd03c128aeddccae00b18f69de097767f92d8bee8fba6a5fc5388e'
    preflight = OUT / 'preflight.json'
    if sys.argv[1:] == ['--preflight']:
        assert not preflight.exists()
        preflight.write_text(json.dumps(before, ensure_ascii=False, indent=2) + '\n')
        print(json.dumps({'status': 'passed-readonly-deployment-preflight', 'terminalTasks': len(before['taskStates'])}))
        return
    saved_before = json.loads(preflight.read_text())
    assert {k: v for k, v in saved_before.items() if k != 'resources'} == {k: v for k, v in before.items() if k != 'resources'}, 'preflight changed; do not install'
    assert subprocess.check_output(['git', 'rev-parse', '--short=8', 'HEAD'], text=True).strip() == SOURCE
    assert subprocess.check_output(['git', 'diff', 'HEAD', '--', 'backend', 'web'], text=True) == ''
    for relative, count in [('extra2/candidate-home/review.json', 92), ('extra1/candidate-disk/review.json', 68), ('extra2/existing-ext4-visual/review.json', 32)]:
        proof = json.loads((OUT.parent / relative).read_text())
        assert proof['status'].startswith('passed') and len(proof['checks']) == count
        assert proof['errors'] == proof['blocked'] == []
    backend, guard, hook = BIN / 'quickstart.amd64', BIN / 'quickstart-storage-guard.amd64', Path('backend/modules/storage/hotplug/10-mount')
    assert sha(guard) == 'c3c04aa46da93c7107c795066ca65bd7809bb9d10487101a3a5b126436b5c0e8'
    version = subprocess.check_output([str(backend), 'version', '--more'], text=True).strip()
    assert SOURCE in version and 'dirty' not in version
    files = sorted(p for p in WEB.rglob('*') if p.is_file())
    assert 30 <= len(files) <= 60 and all(not p.is_symlink() for p in files)
    hashes = {str(p.relative_to(WEB)): sha(p) for p in files}
    archive = OUT / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as z:
        for p in files:
            z.write(p, 'luci-static/quickstart/' + str(p.relative_to(WEB)))
    source = subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip()
    asset = '0.18.1-test20261204a-ui-' + hashes['app.js'][:12]
    manifest = dict(line.split('=', 1) for line in before['manifest'].splitlines())
    manifest.update(git_sha=source, web_git_sha=source, asset_version=asset,
                    **{'quickstart.x86_64': sha(backend), 'quickstart-storage-guard.x86_64': sha(guard)})
    for key, name in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
        manifest[key] = hashes[name]
    manifest_path = OUT / 'MANIFEST'
    manifest_path.write_text(''.join(k + '=' + v + '\n' for k, v in manifest.items()))
    stage = '/tmp/' + RELEASE
    r = {'status': 'installing-paired-manual-candidate', 'source': source, 'version': version,
         'bootId': BOOT, 'assetVersion': asset, 'webFiles': hashes, 'zipSHA256': sha(archive),
         'backup': '/root/quickstart-backups/' + RELEASE, 'SDKQualified': False,
         'storageApplyCount': 0, 'rebootRequests': 0, 'checks': []}

    def save():
        (OUT / 'deploy.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    try:
        save()
        m.remote('set -eu\numask 077\nmkdir ' + stage + '\ncp -p /usr/share/quickstart/MANIFEST ' + stage + '/MANIFEST-before')
        for p, name in [(backend, 'backend'), (guard, 'guard'), (hook, 'hook'), (archive, 'web.zip'), (manifest_path, 'MANIFEST'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(p), 'root@192.168.30.7:' + stage + '/' + name], check=True, capture_output=True)
        m.remote('set -eu\nchmod 755 ' + stage + '/guard ' + stage + '/install.sh\n' + stage + '/guard hotplug-install-check /')
        assert snapshot() == {k: before[k] for k in ['bootId', 'protectedHashes', 'mountinfo', 'blockState', 'taskStates']}
        args = [stage + '/install.sh', RELEASE, stage + '/backend', stage + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart',
                '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups', '/etc/init.d/quickstart', sha(backend),
                hashes['index.js'], hashes['i18n/en.json'], asset, 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates',
                '10', '/', hashes['style.css'], hashes['vendor.js'], '0', stage + '/guard', stage + '/hook', sha(guard), sha(hook)]
        result = subprocess.run(m.SSH + [' '.join(map(shlex.quote, args))], text=True, capture_output=True, timeout=120)
        (OUT / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'paired installer stopped; preserve backups before diagnosis'
        m.remote('set -eu\ncp -p ' + stage + '/MANIFEST-before ' + r['backup'] + '/MANIFEST\ncp ' + stage + '/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        expected = {'/usr/sbin/quickstart': sha(backend), '/usr/libexec/quickstart-storage-guard': sha(guard), '/etc/hotplug.d/block/10-mount': sha(hook), '/usr/share/quickstart/MANIFEST': sha(manifest_path)}
        expected.update({'/www/luci-static/quickstart/' + k: v for k, v in hashes.items()})
        actual = m.remote('sha256sum ' + ' '.join(map(shlex.quote, expected)))
        assert {line.split()[1]: line.split()[0] for line in actual.splitlines()} == expected
        after = snapshot()
        assert after == {k: before[k] for k in after}
        new_service = json.loads(m.remote(SERVICE))
        assert new_service['quickstart']['instances']['instance1']['running']
        assert new_service['quickstart']['instances']['instance1']['pid'] != before['service']['quickstart']['instances']['instance1']['pid']
        (OUT / 'after-install.json').write_text(json.dumps(after, ensure_ascii=False, indent=2) + '\n')
        r.update(status='passed-paired-native-manual-install', installedHashes=actual, serviceBefore=before['service'], serviceAfter=new_service)
        r['checks'] = ['clean-source amd64 backend and paired guard; final Web bytes installed',
                       'existing trusted installer and private Unix HTTP health passed',
                       'all 40 Web files and backend/guard/hook/manifest read back exactly',
                       'same boot, all tasks/configuration/registry/UUID/full mount table unchanged',
                       'one controlled quickstart service replacement; gateway and service scripts unchanged']
        save()
    except BaseException as error:
        r.update(status='stopped-preserve-paired-install-and-backup', error=str(error))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'files': len(files), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
