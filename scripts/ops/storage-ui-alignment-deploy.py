#!/usr/bin/env python3
"""Web-only installation using the existing paired installer on authorized 30.7."""
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import sys
import zipfile

BASE = Path('docs/product/storage-production-20261130/ui-alignment-20261205')
RUN = BASE / 'extra1'
BUILD = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/ui-alignment-20261205-extra1/web/luci-static/quickstart')
BOOT = 'b343c440-695c-4e00-8bde-789d1a87aaa3'


def sha(p):
    return hashlib.file_digest(Path(p).open('rb'), 'sha256').hexdigest()


def main():
    assert sys.argv[1:] in [[], ['--legacy-adapter']]
    legacy = sys.argv[1:] == ['--legacy-adapter']
    run, build = RUN, BUILD
    if legacy:
        run = Path('docs/product/storage-production-20261130/ui-coverage-20261205/installed-r1')
        build = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/ui-coverage-20261205-legacy-visual-r2/web/luci-static/quickstart')
        style = json.loads((run / 'maintenance-replay-r2/review.json').read_text())
        assert style['status'] == 'passed-synthetic-legacy-commit-release-readonly' and len(style['checks']) == 44
        assert style['errors'] == style['blocked'] == []
        for area, count in [('home', 92), ('disk', 68), ('pool', 52)]:
            proof = json.loads((run / area / 'review.json').read_text())
            assert proof['status'].startswith('passed-installed') and len(proof['checks']) == count
        paired = json.loads((run / 'deploy.json').read_text())
        assert paired['status'] == 'passed-paired-native-manual-install'
        backend_sha = paired['installedHashes'].split()[0]
    else:
        candidate = json.loads((run / 'candidate-disk/review.json').read_text())
        assert candidate['status'] == 'passed-candidate-native-readonly-A-disk-flow'
        assert candidate['errors'] == candidate['blocked'] == [] and len(candidate['checks']) == 68
        pool = json.loads((run / 'candidate-pool/review.json').read_text())
        assert pool['status'] == 'passed-candidate-native-pool-readonly'
        assert pool['errors'] == pool['blocked'] == [] and len(pool['checks']) == 52
        style = json.loads((run / 'style-green/review.json').read_text())
        assert style['status'] == 'passed-native-css-cascade-fixture' and len(style['checks']) == 12
        assert style['errors'] == style['blocked'] == [] and not style['classRemovalDiagnostic']
        backend_sha = '40164799c2fd03c128aeddccae00b18f69de097767f92d8bee8fba6a5fc5388e'
    assert subprocess.check_output(['git', 'diff', 'HEAD', '--', 'web'], text=True) == ''
    source = subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip()
    assert not legacy or source.startswith('cadad997')
    out = run / 'deploy'
    out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    assert m.remote('sha256sum /usr/sbin/quickstart').split()[0] == backend_sha
    files = sorted(p for p in build.rglob('*') if p.is_file())
    assert 30 <= len(files) <= 60 and not any(p.is_symlink() for p in files)
    hashes = {str(p.relative_to(build)): sha(p) for p in files}
    assert all(k in hashes for k in ['index.js', 'app.js', 'vendor.js', 'style.css', 'i18n/en.json'])
    archive = out / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as z:
        for p in files:
            z.write(p, 'luci-static/quickstart/' + str(p.relative_to(build)))
    # CSS-only changes must invalidate the template cache key as well.
    asset = '0.18.1-test20261204a-ui-' + hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()[:12]
    release = 'ui-alignment-20261205-' + source[:8]
    stage = '/tmp/' + release
    proof_command = 'sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /etc/init.d/quickstart /etc/hotplug.d/block/10-mount /usr/lib/lua/luci/controller/istore_backend.lua /etc/config/network /etc/config/dockerd /etc/config/fstab /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/tasks/*.json'
    before, mounts = m.remote(proof_command), m.remote('cat /proc/self/mountinfo')
    service_command = 'ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')
    service = json.loads(m.remote(service_command))
    manifest = dict(line.split('=', 1) for line in m.remote('cat /usr/share/quickstart/MANIFEST').splitlines())
    manifest.update(web_git_sha=source, asset_version=asset)
    for key, name in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
        manifest[key] = hashes[name]
    manifest_path = out / 'MANIFEST'
    manifest_path.write_text(''.join(k + '=' + v + '\n' for k, v in manifest.items()))
    r = {'status': 'installing-Web-only', 'bootId': BOOT, 'webSource': source, 'SDKQualified': False, 'storageApplyCount': 0,
         'rebootRequests': 0, 'serviceRestarts': 0, 'files': hashes, 'zipSHA256': sha(archive), 'assetVersion': asset,
         'backup': '/root/quickstart-backups/' + release, 'protectedBefore': before, 'checks': []}

    def save():
        (out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    try:
        save()
        m.remote('set -eu\numask 077\nmkdir ' + stage)
        for p, name in [(archive, 'web.zip'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh'), (manifest_path, 'MANIFEST')]:
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(p), 'root@192.168.30.7:' + stage + '/' + name], check=True, capture_output=True)
        m.remote('chmod 755 ' + stage + '/install.sh')
        args = [stage + '/install.sh', release, '-', stage + '/web.zip', '/usr/sbin/quickstart',
                '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups',
                '/etc/init.d/quickstart', before.split()[0], hashes['index.js'], hashes['i18n/en.json'], asset,
                'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '10', '/', hashes['style.css'], hashes['vendor.js'], '1']
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        p = subprocess.run(m.SSH + [' '.join(map(shlex.quote, args))], text=True, capture_output=True, timeout=120)
        (out / 'install.log').write_text(p.stdout + p.stderr)
        assert p.returncode == 0, 'existing Web-only installer stopped; preserve backups'
        m.remote('set -eu\ncp -p /usr/share/quickstart/MANIFEST ' + stage + '/MANIFEST-before\ncp ' + stage + '/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        actual = m.remote('sha256sum ' + ' '.join(shlex.quote('/www/luci-static/quickstart/' + k) for k in hashes))
        assert {line.split()[1].removeprefix('/www/luci-static/quickstart/'): line.split()[0] for line in actual.splitlines()} == hashes
        assert m.remote(proof_command) == before and m.remote('cat /proc/self/mountinfo') == mounts
        assert json.loads(m.remote(service_command)) == service
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        r.update(status='passed-native-Web-only-install', checks=['all built Web bytes match installed files',
                 'existing installer health and template asset version updated', 'backend/guard/gateway/service/hook/configuration/registry/tasks unchanged',
                 'same service PID and boot; full mount table unchanged'])
        save()
    except BaseException as error:
        r.update(status='stopped-preserve-Web-install-backup', error=str(error))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'files': len(files), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
