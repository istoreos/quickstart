#!/usr/bin/env python3
"""Install the RAID/backend and paired gateway fixes only in the preserved R3 child VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import re
import zipfile
from storage_native_readiness import native_fixture

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def sha(path):
    return hashlib.file_digest(Path(path).open('rb'), 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['started', 'preservation', 'manual-payload', 'private-helper', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--previous-patch', type=Path)
    p.add_argument('--web-revision', choices=['cgi', 'inventory'], default='cgi')
    a = p.parse_args()
    v, saved, payload = [json.loads(x.read_text()) for x in [a.started, a.preservation, a.manual_payload]]
    native_fixture(v)
    assert v['deploymentKind'] == 'manual-payload' and v['round'] == 3 and v['fixtureRevision'] == 3
    assert saved['status'] == 'passed-complete-failed-scene-preservation-and-new-blank-children'
    assert saved['newPID'] == v['pid'] and sha(a.manual_payload) == v['manualPayloadProofSHA256']
    for item in saved['frozenImages'].values():
        assert sha(item['path']) == item['sha256'], 'frozen failed scene changed'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    boot = saved['bootId']

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    fence()
    a.out.mkdir(exist_ok=False)
    runtime = WORK / 'manual-20261205-r3/runtime'
    binaries = WORK / 'manual-20261205-raid-fix/bin'
    backend, guard = binaries / 'quickstart.amd64', binaries / 'quickstart-storage-guard.amd64'
    assert sha(guard) == payload['payloadFiles']['usr/libexec/quickstart-storage-guard']
    gateway = Path('../nas-packages-luci-storage/luci/luci-app-quickstart/luasrc/controller/istore_backend.lua')
    gateway_commit = subprocess.check_output(['git', '-C', str(gateway.parents[3]), 'rev-parse', 'HEAD'], text=True).strip()
    manifest = dict(line.split('=', 1) for line in (runtime / 'MANIFEST').read_text().splitlines())
    commit = subprocess.check_output(['git', 'rev-parse', '8287846c'], text=True).strip()
    if not a.previous_patch:
        assert subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip() == commit
    manifest.update(git_sha=commit, **{'quickstart.x86_64': sha(backend)})
    web_root = runtime / 'web'
    previous = None
    if a.previous_patch:
        previous = json.loads(a.previous_patch.read_text())
        assert previous['status'] == 'passed-manual-runtime-patch-only' and previous['bootId'] == boot and previous['firmwareId'] == v['firmwareId']
        assert sha(backend) == previous['payloadOverrides']['usr/sbin/quickstart'] and previous['backendCommit'] == commit
        web_root = WORK / ('manual-20261205-raid-mount/web' if a.web_revision == 'inventory' else 'manual-20261205-raid-fix/web')
        manifest['asset_version'] = manifest['version'] + '-manual-' + sha(web_root / 'luci-static/quickstart/app.js')[:12]
        for key, name in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
            manifest[key] = sha(web_root / 'luci-static/quickstart' / name)
    manifest_path = a.out / 'MANIFEST'
    manifest_path.write_text(''.join(k + '=' + value + '\n' for k, value in manifest.items()))
    web = a.out / 'web.zip'
    with zipfile.ZipFile(web, 'x', zipfile.ZIP_DEFLATED) as z:
        for file in sorted((web_root / 'luci-static/quickstart').rglob('*')):
            if file.is_file():
                z.write(file, str(file.relative_to(web_root)))
    hashes = {name: sha(web_root / 'luci-static/quickstart' / name) for name in ['index.js', 'app.js', 'style.css', 'vendor.js', 'i18n/en.json']}
    proof_cmd = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/tasks/*.json'
    before = m.remote(proof_cmd)
    gateway_path = '/usr/lib/lua/luci/controller/istore_backend.lua'
    assert m.remote('sha256sum ' + gateway_path).split()[0] == (previous['payloadOverrides'][gateway_path.lstrip('/')] if previous else payload['preservedOSFiles'][gateway_path.lstrip('/')])
    r = {'status': 'installing', 'SDKQualified': False, 'bootId': boot, 'firmwareId': v['firmwareId'],
         'manualPayloadProofSHA256': sha(a.manual_payload), 'storageApplyCount': 0, 'rebootRequests': 0,
         'backendCommit': commit, 'gatewayCommit': gateway_commit, 'guardUnchanged': True,
         'payloadOverrides': {'usr/sbin/quickstart': sha(backend), 'usr/share/quickstart/MANIFEST': sha(manifest_path), gateway_path.lstrip('/'): sha(gateway)}, 'checks': []}
    if previous:
        r['previousPatchProofSHA256'] = sha(a.previous_patch)
        r['payloadOverrides'].update({'www/' + str(file.relative_to(web_root)): sha(file) for file in (web_root / 'luci-static/quickstart').rglob('*') if file.is_file()})
        template_path = 'usr/lib/lua/luci/view/quickstart/main.htm'
        old_template = m.remote('cat /' + template_path)
        assert hashlib.sha256(old_template.encode()).hexdigest() == previous['payloadOverrides'].get(template_path, payload['payloadFiles'][template_path])
        new_template, count = re.subn(r'local asset_version = "[^"]+"', 'local asset_version = "' + manifest['asset_version'] + '"', old_template)
        assert count == 1
        r['payloadOverrides'][template_path] = hashlib.sha256(new_template.encode()).hexdigest()

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, indent=2) + '\n')

    suffix = ('-' + a.web_revision if previous else '')
    stage = '/tmp/qs-manual-r3-raid-fix' + suffix
    try:
        save()
        # Reuse the production paired installer; do not replace the immutable guard.
        m.remote('set -eu\numask 077\nmkdir ' + stage)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        hook = Path('backend/modules/storage/hotplug/10-mount')
        for source, name in [(backend, 'backend'), (guard, 'guard'), (web, 'web.zip'), (gateway, 'gateway'), (manifest_path, 'MANIFEST'), (hook, 'hook'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run([*scp, str(source), 'root@127.0.0.1:' + stage + '/' + name], check=True, capture_output=True)
        fence()
        m.remote('set -eu\ncp -p ' + gateway_path + ' ' + stage + '/gateway-before\ncp ' + stage + '/gateway ' + gateway_path + '\nchmod 644 ' + gateway_path + '\nchmod 755 ' + stage + '/install.sh')
        argv = [stage + '/install.sh', 'manual-r3-raid-fix' + suffix, stage + '/backend', stage + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/tmp/quickstart-backups', '/etc/init.d/quickstart', sha(backend), hashes['index.js'], hashes['i18n/en.json'], manifest['asset_version'], 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '10', '/', hashes['style.css'], hashes['vendor.js'], '0', stage + '/guard', stage + '/hook', sha(guard), sha(hook)]
        result = subprocess.run(m.SSH + [' '.join(map(shlex.quote, argv))], capture_output=True, text=True, timeout=120)
        (a.out / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'paired installer failed; retain backups'
        m.remote('set -eu\ncp -p /usr/share/quickstart/MANIFEST ' + stage + '/MANIFEST-before\ncp ' + stage + '/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nrm -f /tmp/luci-indexcache\nsync')
        fence()
        expected = dict(payload['payloadFiles'])
        expected[gateway_path.lstrip('/')] = payload['preservedOSFiles'][gateway_path.lstrip('/')]
        expected.update(r['payloadOverrides'])
        actual = m.remote('sha256sum ' + ' '.join(shlex.quote('/' + x) for x in expected))
        assert {line.split()[1].lstrip('/'): line.split()[0] for line in actual.splitlines()} == expected
        assert before == m.remote(proof_cmd)
        m.create(boot)
        assert m.api('sandbox/')['state'] == 'off'
        service = json.loads(m.remote('ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')))
        live = [x for x in service['quickstart']['instances'].values() if x.get('running')]
        assert len(live) == 1 and live[0]['command'] == ['/usr/sbin/quickstart', 'serve', '--http-unix', '/var/run/quickstart/http.sock', '--unix', '/var/run/quickstart/local.sock']
        assert m.remote('sha256sum /proc/' + str(live[0]['pid']) + '/exe').split()[0] == sha(backend)
        r.update(status='passed-manual-runtime-patch-only', installedHashes=actual.splitlines(), controlAndTaskProof=before,
                 checks=['unchanged immutable guard and all Web payload bytes', 'canonical serving executable matches new backend', 'paired installer health and real authenticated gateway', 'all original tasks/configuration/UUID registry preserved; no root association'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-install-backups', error=str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
