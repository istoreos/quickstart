#!/usr/bin/env python3
"""Install the checked storage UI and inspector on the disposable 30.7 test host."""
import hashlib
import json
from pathlib import Path
import shlex
import subprocess
import sys
import zipfile


ROOT = Path('docs/product/storage-production-20261130/design-live-audit-20261214')
WEB_ONLY_OUTPUTS = {
    '--web-only': 'deploy-r3',
    '--web-only-final': 'deploy-r3-final',
    '--web-only-system-free': 'deploy-system-free',
    '--web-only-tiny-range': 'deploy-tiny-range',
    '--web-only-partition-scope': 'deploy-partition-scope',
    '--web-only-partition-scope-final': 'deploy-partition-scope-final',
    '--web-only-map-state': 'deploy-map-state',
    '--web-only-current-map': 'deploy-current-map',
    '--web-only-current-map-final': 'deploy-current-map-final',
    '--web-only-visual-journal': 'deploy-visual-journal',
    '--web-only-visual-journal-final': 'deploy-visual-journal-final',
    '--web-only-whole-fidelity': 'deploy-whole-fidelity',
    '--web-only-volume-fidelity': 'deploy-volume-fidelity',
}
assert len(sys.argv) == 1 or len(sys.argv) == 2 and sys.argv[1] in WEB_ONLY_OUTPUTS
WEB_ONLY = len(sys.argv) == 2
OUT = ROOT / (WEB_ONLY_OUTPUTS[sys.argv[1]] if WEB_ONLY else 'deploy')
BUILD = Path('/var/cache/build-cache/users/911/projects/quickstart-eb64aa9fec9b/work')
WEB_CANDIDATES = {
    '--web-only-current-map': 'storage-current-map-candidate',
    '--web-only-current-map-final': 'storage-current-map-candidate',
    '--web-only-visual-journal': 'storage-visual-journal-candidate',
    '--web-only-visual-journal-final': 'storage-visual-journal-candidate',
    '--web-only-whole-fidelity': 'storage-whole-fidelity-candidate',
    '--web-only-volume-fidelity': 'storage-volume-fidelity-candidate',
}
WEB = BUILD / WEB_CANDIDATES.get(sys.argv[1] if WEB_ONLY else '', 'storage-audit-candidate') / 'luci-static/quickstart'
BACKEND = BUILD / 'storage-alignment-bin/quickstart.amd64'
SSH = ['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7']


def sha(file):
    with Path(file).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def remote(command):
    result = subprocess.run(SSH + [command], capture_output=True, text=True, timeout=80)
    if result.returncode:
        raise RuntimeError('remote command failed: ' + result.stderr[-500:])
    return result.stdout


def main():
    OUT.mkdir(exist_ok=False)
    files = sorted(file for file in WEB.rglob('*') if file.is_file())
    assert 30 <= len(files) <= 60 and not any(file.is_symlink() for file in files)
    hashes = {str(file.relative_to(WEB)): sha(file) for file in files}
    assert all(name in hashes for name in ['index.js', 'app.js', 'vendor.js', 'style.css', 'i18n/en.json'])
    assert BACKEND.is_file()
    archive = OUT / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as bundle:
        for file in files:
            bundle.write(file, 'luci-static/quickstart/' + str(file.relative_to(WEB)))
    binary_sha = sha(BACKEND)
    asset = '0.18.1-test20261214-ui-' + hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()[:12]
    release = 'storage-design-20261214-' + hashes['app.js'][:12]
    stage = '/tmp/' + release
    boot = remote('cat /proc/sys/kernel/random/boot_id').strip()
    assert remote('uname -m').strip() == 'x86_64'
    assert remote('/usr/libexec/quickstart-storage-guard hotplug-install-check /').strip() == 'quickstart-block-hotplug-install-check-ok-v1'
    before = {
        'bootId': boot,
        'backendSHA256': remote('sha256sum /usr/sbin/quickstart').split()[0],
        'guardSHA256': remote('sha256sum /usr/libexec/quickstart-storage-guard').split()[0],
        'mountinfo': remote('cat /proc/self/mountinfo'),
        'blockState': remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'),
        'configs': remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/quickstart/storage/tasks/*.json'),
    }
    if WEB_ONLY:
        assert before['backendSHA256'] == binary_sha, 'installed backend differs from checked candidate'
    original_manifest = remote('cat /usr/share/quickstart/MANIFEST')
    manifest = dict(line.split('=', 1) for line in original_manifest.splitlines())
    manifest.update(asset_version=asset, **{'quickstart.x86_64': binary_sha})
    for key, name in [('web.index.js', 'index.js'), ('web.i18n.en.json', 'i18n/en.json'), ('web.style.css', 'style.css'), ('web.vendor.js', 'vendor.js')]:
        manifest[key] = hashes[name]
    manifest_file = OUT / 'MANIFEST'
    manifest_file.write_text(''.join(key + '=' + value + '\n' for key, value in manifest.items()))
    report = {
        'status': 'preflight', 'release': release, 'bootId': boot, 'assetVersion': asset,
        'candidateBackendSHA256': binary_sha, 'candidateWebSHA256': hashes,
        'sourceCommit': subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip(),
        'sourceDiffSHA256': hashlib.sha256(subprocess.check_output(['git', 'diff', '--', 'web', 'backend'])).hexdigest(),
        'before': {key: value for key, value in before.items() if key != 'mountinfo'},
        'backup': '/root/quickstart-backups/' + release,
        'storageApplyCount': 0, 'checks': [],
    }

    def save():
        (OUT / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    try:
        save()
        remote('set -eu\numask 077\nmkdir ' + shlex.quote(stage) + '\ncp -p /usr/share/quickstart/MANIFEST ' + shlex.quote(stage + '/MANIFEST-before'))
        staged = [(archive, 'web.zip'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh'), (manifest_file, 'MANIFEST')]
        if not WEB_ONLY:
            staged.append((BACKEND, 'backend'))
        for file, name in staged:
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(file), 'root@192.168.30.7:' + stage + '/' + name], check=True, capture_output=True)
        remote('chmod 755 ' + (shlex.quote(stage + '/backend') + ' ' if not WEB_ONLY else '') + shlex.quote(stage + '/install.sh'))
        assert remote('cat /proc/sys/kernel/random/boot_id').strip() == boot
        assert remote('sha256sum /usr/sbin/quickstart').split()[0] == before['backendSHA256']
        args = [stage + '/install.sh', release, '-' if WEB_ONLY else stage + '/backend', stage + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/root/quickstart-backups', '/etc/init.d/quickstart', binary_sha, hashes['index.js'], hashes['i18n/en.json'], asset, 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '10', '/', hashes['style.css'], hashes['vendor.js'], '1' if WEB_ONLY else '0']
        result = subprocess.run(SSH + [shlex.join(args)], capture_output=True, text=True, timeout=160)
        (OUT / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'paired installer rejected the candidate; preserve its backup and log'
        remote('set -eu\ncp -p ' + shlex.quote(stage + '/MANIFEST-before') + ' ' + shlex.quote(report['backup'] + '/MANIFEST') + '\ncp ' + shlex.quote(stage + '/MANIFEST') + ' /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync')
        assert remote('cat /proc/sys/kernel/random/boot_id').strip() == boot
        assert remote('sha256sum /usr/sbin/quickstart').split()[0] == binary_sha
        assert remote('sha256sum /usr/libexec/quickstart-storage-guard').split()[0] == before['guardSHA256']
        assert remote('cat /proc/self/mountinfo') == before['mountinfo']
        assert remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT') == before['blockState']
        assert remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/quickstart/storage/tasks/*.json') == before['configs']
        actual = remote('sha256sum ' + ' '.join(shlex.quote('/www/luci-static/quickstart/' + name) for name in hashes))
        assert {line.split()[1].removeprefix('/www/luci-static/quickstart/'): line.split()[0] for line in actual.splitlines()} == hashes
        assert remote('sha256sum /usr/share/quickstart/MANIFEST').split()[0] == sha(manifest_file)
        report.update(status='passed-Web-only-install' if WEB_ONLY else 'passed-paired-install', checks=['candidate backend and every Web asset read back exactly', 'private HTTP health passed through existing installer', 'guard, block layout, mounts, configuration and task records unchanged', 'boot unchanged; backup preserved'])
        save()
    except BaseException as error:
        report.update(status='stopped-preserve-backup', error=str(error))
        save()
        raise
    print(json.dumps({'status': report['status'], 'files': len(files), 'checks': len(report['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
