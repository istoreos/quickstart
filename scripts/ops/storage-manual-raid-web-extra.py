#!/usr/bin/env python3
"""One user-authorized Web-only deployment to the already-verified manual R3 VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import zipfile
from storage_native_readiness import native_fixture, terminal_task_states

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
Q = Path('docs/product/storage-production-20261130/M5/manual-20261205/r3')


def sha(p):
    with Path(p).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', type=Path, required=True)
    a = p.parse_args()
    v = json.loads((Q / 'raid-failure-copy/started.json').read_text())
    final = json.loads((Q / 'commit-boot-outcome/review.json').read_text())
    previous = json.loads((Q / 'raid-cgi-deploy/review.json').read_text())
    native_fixture(v)
    assert v['round'] == 3 and v['fixtureRevision'] == 3
    assert final['status'] == 'passed-native-SDK-post-commit-ordinary-boot-only'
    assert previous['status'] == 'passed-manual-runtime-patch-only'
    assert subprocess.check_output(['git', 'diff', '75e3a3eb', '--', 'web'], text=True) == ''
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    boot = final['bootId']

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]

    def service():
        result = json.loads(m.remote('ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')))
        instances = [x for x in result['quickstart']['instances'].values() if x.get('running')]
        assert len(instances) == 1
        return instances[0]

    fence()
    m.create(boot)
    tasks = terminal_task_states(v, m.api('tasks/'))
    files = ['/usr/sbin/quickstart', '/usr/libexec/quickstart-storage-guard', '/usr/share/quickstart/MANIFEST',
             '/etc/init.d/quickstart', '/etc/init.d/dockerd', '/etc/hotplug.d/block/10-mount',
             '/usr/lib/lua/luci/controller/istore_backend.lua', '/etc/config/fstab', '/etc/config/dockerd',
             '/etc/quickstart/storage/system-volumes.json', '/etc/quickstart/storage/docker.json',
             '/etc/quickstart/storage/root-base-generation.json', '/overlay/upper/etc/quickstart/storage/root-points.json',
             '/overlay/upper/etc/quickstart/sandbox/root.json', '/overlay/upper/etc/quickstart/storage/root-maintenance.json']
    files += ['/etc/quickstart/storage/tasks/' + key + '.json' for key in sorted(tasks)]
    proof_cmd = 'sha256sum ' + ' '.join(map(shlex.quote, files))
    before = m.remote(proof_cmd)
    instance = service()
    before_mounts = m.remote('cat /proc/self/mountinfo')
    old_web = {k: value for k, value in previous['payloadOverrides'].items() if k.startswith('www/') or k.endswith('/main.htm')}
    actual = m.remote('sha256sum ' + ' '.join('/' + k for k in old_web))
    assert {line.split()[1].lstrip('/'): line.split()[0] for line in actual.splitlines()} == old_web
    web = WORK / 'manual-20261205-raid-ui-extra1/web/luci-static/quickstart'
    files_local = sorted(f for f in web.rglob('*') if f.is_file())
    assert len(files_local) == 40 and not any(f.is_symlink() for f in files_local)
    hashes = {str(f.relative_to(web)): sha(f) for f in files_local}
    out = Q / 'raid-ui-extra1/deploy'
    out.mkdir(exist_ok=False)
    archive = out / 'web.zip'
    with zipfile.ZipFile(archive, 'x', zipfile.ZIP_DEFLATED) as z:
        for f in files_local:
            z.write(f, 'luci-static/quickstart/' + str(f.relative_to(web)))
    asset = '0.18.1-test20261204a-manual-' + hashes['app.js'][:12]
    report = {'status': 'web-only-installing', 'authorization': 'user-RAID-Web-only-extra1-20261205',
              'SDKQualified': False, 'storageApplyCount': 0, 'rebootRequests': 0, 'serviceRestartRequests': 0,
              'bootId': boot, 'webSourceCommit': subprocess.check_output(['git', 'rev-parse', '75e3a3eb'], text=True).strip(),
              'buildSourceCommit': subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip(),
              'webFiles': hashes, 'zipSHA256': sha(archive), 'assetVersion': asset,
              'protectedFilesBefore': before, 'serviceBefore': instance, 'taskStatesBefore': tasks, 'checks': []}

    def save():
        (out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')

    try:
        save()
        stage = '/tmp/qs-manual-raid-web-extra1'
        m.remote('set -eu\numask 077\nmkdir ' + stage)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        for local, name in [(archive, 'web.zip'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh')]:
            subprocess.run([*scp, str(local), 'root@127.0.0.1:' + stage + '/' + name], check=True, capture_output=True)
        m.remote('chmod 755 ' + stage + '/install.sh')
        backend_sha = before.splitlines()[0].split()[0]
        argv = [stage + '/install.sh', 'manual-raid-web-extra1', '-', stage + '/web.zip', '/usr/sbin/quickstart',
                '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/tmp/quickstart-backups',
                '/etc/init.d/quickstart', backend_sha, hashes['index.js'], hashes['i18n/en.json'], asset,
                'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '5', '/', hashes['style.css'], hashes['vendor.js'], '1']
        fence()
        result = subprocess.run(m.SSH + [' '.join(map(shlex.quote, argv))], capture_output=True, text=True, timeout=120)
        (out / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'existing web_only installer failed; preserve backup'
        actual = m.remote('sha256sum ' + ' '.join(shlex.quote('/www/luci-static/quickstart/' + k) for k in hashes))
        assert {line.split()[1].removeprefix('/www/luci-static/quickstart/'): line.split()[0] for line in actual.splitlines()} == hashes
        assert before == m.remote(proof_cmd)
        assert service() == instance
        assert before_mounts == m.remote('cat /proc/self/mountinfo')
        assert terminal_task_states(v, m.api('tasks/')) == tasks
        assert 'local asset_version = "' + asset + '"' in m.remote('cat /usr/lib/lua/luci/view/quickstart/main.htm')
        fence()
        report.update(status='passed-RAID-Web-only-deployment', checks=['40 exact new Web assets and versioned template',
                      'backend/guard/gateway/init/manifest unchanged; same running backend PID',
                      'all task files, root/point/maintenance/configuration bytes unchanged',
                      'same boot and complete mount table; zero storage apply or service restart'])
        save()
    except BaseException as e:
        report.update(status='stopped-preserve-Web-deployment-backup', error=str(e))
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
