#!/usr/bin/env python3
"""Install the already verified owner-receipt Web through the existing installer.

Fixed owned targets only; no backend/guard replacement, storage task or reboot.
"""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import zipfile

ROOT = Path('docs/product/storage-production-20261130/core-closure-20261207')
PROVENANCE = Path('docs/product/storage-production-20261130/ui-coverage-20261205/owner-settings-20261206/l3-r4/provenance.json')


def sha(p):
    return hashlib.file_digest(Path(p).open('rb'), 'sha256').hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--target', choices=['outer', 'dedicated'], required=True)
    parser.add_argument('--provenance', type=Path, default=PROVENANCE)
    parser.add_argument('--label', choices=['owner-Web', 'final-Web'], default='owner-Web')
    args = parser.parse_args()
    outer = args.target == 'outer'
    boot = '7ac53dfb-fadd-44f2-812d-a7cd822284e0' if outer else 'f74a0060-2bc1-4705-83de-d9714f9e9cbf'
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py' if outer else '/tmp/qs-manual-r3-api-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    out = ROOT / (args.label + '-install-' + args.target + '-r1')
    out.mkdir()
    provenance = json.loads(args.provenance.read_text())
    build = Path(provenance['artifacts']['quickstartWeb']['directory'])
    assert subprocess.check_output(['git', 'diff', provenance['quickstartProductSource'], '--', 'web'], text=True) == ''
    files = {str(p.relative_to(build)): sha(p) for p in sorted(build.rglob('*')) if p.is_file()}
    assert files == provenance['artifacts']['quickstartWeb']['files'] and len(files) == 40
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot
    assert m.remote('/usr/libexec/quickstart-storage-guard hotplug-install-check /').strip() == 'quickstart-block-hotplug-install-check-ok-v1'
    control = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/quickstart/storage/tasks/*.json; for f in /etc/quickstart/storage/*.json /etc/quickstart/sandbox/*.json; do case "$f" in */attention.json) continue;; esac; test ! -f "$f" || sha256sum "$f"; done'

    def snapshot():
        return {'boot': m.remote('cat /proc/sys/kernel/random/boot_id').strip(),
                'controlHashes': m.remote(control), 'mountinfo': m.remote('cat /proc/self/mountinfo'),
                'binaryHashes': m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /etc/init.d/quickstart'),
                'service': m.remote('ubus -S call service list ' + shlex.quote('{"name":"quickstart"}'))}

    before = snapshot()
    old = dict((line.split()[1], line.split()[0]) for line in before['binaryHashes'].splitlines())
    tasks = m.api('tasks/')
    assert len(tasks) == (35 if outer else 13) and all(t['state'] in ['succeeded', 'failed', 'cancelled'] for t in tasks)
    manifest = dict(line.split('=', 1) for line in m.remote('cat /usr/share/quickstart/MANIFEST').splitlines())
    asset = manifest['version'] + '-ui-' + hashlib.sha256(json.dumps(files, sort_keys=True).encode()).hexdigest()[:12]
    manifest.update(web_git_sha=provenance['quickstartProductSource'], asset_version=asset)
    for key, file in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
        manifest[key] = files[file]
    manifest_file = out / 'MANIFEST'
    manifest_file.write_text(''.join(k+'='+v+'\n' for k, v in manifest.items()))
    archive = out / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as bundle:
        for name in files:
            bundle.write(build/name, 'luci-static/quickstart/'+name)
    release = 'storage-' + args.label.lower() + '-20261207-' + args.target
    stage = '/tmp/'+release
    report = {'status': 'prepared', 'target': args.target, 'bootId': boot,
              'webSource': provenance['quickstartProductSource'], 'assetVersion': asset, 'files': files,
              'backup': '/root/quickstart-backups/'+release, 'checks': [], 'storageWrites': 0, 'reboots': 0,
              'runtimeInstall': False, 'ownerWebInstalled': False}

    def save():
        (out/'review.json').write_text(json.dumps(report, indent=2)+'\n')

    save()
    try:
        m.remote('set -eu\numask 077\nmkdir '+stage+'\ncp -p /usr/share/quickstart/MANIFEST '+stage+'/MANIFEST-before')
        scp = ['scp', '-O'] + ['-P' if part == '-p' else part for part in m.SSH[1:-1]]
        destination = m.SSH[-1]
        for file, name in [(archive, 'web.zip'), (manifest_file, 'MANIFEST'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run(scp+[str(file), destination+':'+stage+'/'+name], check=True, capture_output=True)
        m.remote('chmod 755 '+stage+'/install.sh')
        command = [stage+'/install.sh', release, '-', stage+'/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart',
                   '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups', '/etc/init.d/quickstart',
                   old['/usr/sbin/quickstart'], files['index.js'], files['i18n/en.json'], asset,
                   'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '10', '/', files['style.css'], files['vendor.js'], '1']
        result = subprocess.run(m.SSH+[shlex.join(command)], text=True, capture_output=True, timeout=120)
        (out/'install.log').write_text(result.stdout+result.stderr)
        assert result.returncode == 0, 'installer stopped; preserve backup'
        m.remote('set -eu\ncp -p '+stage+'/MANIFEST-before '+report['backup']+'/MANIFEST\ncp '+stage+'/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        after = snapshot()
        assert before == after, 'business/control/mounts/binaries/service changed'
        actual = m.remote('cd /www/luci-static/quickstart\nsha256sum '+shlex.join(list(files)))
        assert dict((line.split()[1], line.split()[0]) for line in actual.splitlines()) == files
        assert m.remote('sha256sum /usr/share/quickstart/MANIFEST').split()[0] == sha(manifest_file)
        report.update(status='passed-standard-Web-only-install', checks=['all 40 verified Web files and manifest read back',
                      'same boot, task/control bytes and complete mounts', 'backend/guard/init/service unchanged'])
        save()
    except BaseException as e:
        report.update(status='stopped-preserve-backup', error=type(e).__name__+': '+str(e))
        save()
        raise
    print(json.dumps({'status': report['status'], 'target': args.target, 'checks': len(report['checks']), 'storageWrites': 0}))


if __name__ == '__main__':
    main()
