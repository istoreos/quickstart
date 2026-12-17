#!/usr/bin/env python3
"""Install a complete candidate only in a new, cold-fenced commit lab VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import zipfile

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--vm-round', type=int, choices=[2, 3], required=True)
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], required=True)
    parser.add_argument('--candidate-round', type=int, choices=[2, 3], default=2)
    parser.add_argument('--commit-revision', type=int, choices=[1, 2], default=1)
    parser.add_argument('--fault-mode', choices=['base', 'clear'])
    parser.add_argument('--fault-round', type=int, choices=[1, 2, 3], default=1)
    parser.add_argument('--private-helper', type=Path, required=True)
    parser.add_argument('--cold-boot', type=Path, required=True)
    parser.add_argument('--trust-precheck', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    port, http = {2: (25672, 25680), 3: (25772, 25780)}[args.vm_round]
    if args.fault_mode:
        assert args.vm_round == 3 and args.candidate_round == 3 and args.commit_revision == 1
        port, http = (26072, 26080) if args.fault_mode == 'base' else (26172, 26180)
    helper_text = args.private_helper.read_text()
    assert 'http://127.0.0.1:' + str(http) + '/' in helper_text
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(port)
    assert args.commit_revision == 1 or args.vm_round == 3 and args.candidate_round == 3
    root = WORK / (('m4-commit-v5b-r' if args.commit_revision == 2 else 'm4-commit-v5-r') + str(args.vm_round) + '-20261202')
    if args.fault_mode:
        root = WORK / ('m4-cf-' + args.fault_mode + '-r' + str(args.fault_round) + '-20261202')
        assert (root / '.qs-commit-fault-owned').read_text() == 'quickstart-root-commit-fault-v5-20261202\n'
    else:
        assert (root / '.qs-commit-owned').read_text() == 'quickstart-root-commit-v5-20261202\n'
    cold = json.loads(args.cold_boot.read_text())
    trust = json.loads(args.trust_precheck.read_text())
    assert cold['status'] == 'passed-cold-boot-no-association'
    boot = cold['bootId']
    assert trust['status'] == 'passed-owned-blank-vm-deploy-trust-precheck' and trust['bootId'] == boot
    started = json.loads((root / 'started.json').read_text())
    assert started['sshPort'] == port and started['webPort'] == http
    assert not args.fault_mode or started.get('testFirmwareOnly') is True and started['faultMode'] == args.fault_mode
    fds = subprocess.check_output(['sudo', '-n', 'ls', '-l', '/proc/' + str(started['pid']) + '/fd'], text=True)
    assert str(root / 'base.qcow2') in fds and str(root / 'nvme.qcow2') in fds

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /sys/class/block/nvme0n1/device/serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot]
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    fence()
    args.out.mkdir(exist_ok=False)
    evidence = Path('docs/product/storage-production-20261130/M4/maintenance-commit')
    candidate = json.loads((evidence / ('d3-r3-candidate-readback.json' if args.candidate_round == 3 else 'd3-overlay-candidate-readback.json')).read_text())
    binaries = WORK / ('bin/m4/commit-v5-r' + str(args.candidate_round))
    binary, guard = binaries / 'quickstart.amd64', binaries / 'quickstart-storage-guard.amd64'
    assert sha(binary) == candidate['backendSHA256'] and sha(guard) == candidate['guardSHA256']
    firmware = json.loads((root / 'firmware-readback.json').read_text())
    assert not args.fault_mode or firmware.get('testFirmwareOnly') is True
    assert firmware['manifest']['files']['/usr/libexec/quickstart-storage-guard'] == sha(guard)
    web = WORK / 'd4-web-r1/quickstart_web.zip'
    web_proof = json.loads((evidence / 'd4-build-readback.json').read_text())
    assert sha(web) == web_proof['files']['quickstart_web.zip']
    with zipfile.ZipFile(web) as archive:
        hashes = {name: hashlib.sha256(archive.read('luci-static/quickstart/' + name)).hexdigest() for name in ['index.js', 'app.js', 'i18n/en.json', 'style.css', 'vendor.js']}
    platform = json.loads((evidence / 'd3-platform-inputs-readback.json').read_text())
    inputs = WORK / 'd3-platform-inputs'
    for name in ['service', 'gateway']:
        assert sha(inputs / name) == platform['files'][name]['sha256']
    proof_command = 'sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json'
    before = m.remote(proof_command)
    report = {'status': 'uploading-owned-candidate-only', 'bootId': boot, 'backendSHA256': sha(binary), 'guardSHA256': sha(guard), 'indexSHA256': hashes['index.js'], 'appSHA256': hashes['app.js'], 'storageApplyCount': 0, 'sshPort': port, 'httpPort': http, 'formalPlatformPackageIntegrationVerified': False}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')

    save()
    scp = ['scp', '-O', *m.SSH[1:]]
    scp[scp.index('-p')] = '-P'
    scp.pop()  # SSH destination is added with a fixed absolute target below.
    staging = '/tmp/qs-commit-candidate-r' + str(args.vm_round) + '-a' + str(args.attempt)
    release = 'd3-commit-v5-r' + str(args.vm_round) + '-a' + str(args.attempt)
    if args.fault_mode:
        staging = '/tmp/qs-commit-fault-' + args.fault_mode + '-r' + str(args.fault_round) + '-a' + str(args.attempt)
        release = 'd3-commit-fault-' + args.fault_mode + '-r' + str(args.fault_round) + '-a' + str(args.attempt)
    try:
        fence()
        m.remote('umask 077\nmkdir ' + staging)
        uploads = [(binary, 'backend'), (guard, 'guard'), (web, 'web.zip'), (Path('backend/modules/storage/hotplug/10-mount'), 'hook'), (Path('scripts/ops/install-candidate-remote.sh'), 'install.sh'), (inputs / 'service', 'service'), (inputs / 'gateway', 'gateway')]
        for local, name in uploads:
            subprocess.run([*scp, str(local), 'root@127.0.0.1:' + staging + '/' + name], check=True, capture_output=True)
        fence()
        m.remote('set -eu\ncp -p /etc/init.d/quickstart ' + staging + '/service-before\ncp -p /usr/lib/lua/luci/controller/istore_backend.lua ' + staging + '/gateway-before\ncp ' + staging + '/service /etc/init.d/quickstart\nchmod 755 /etc/init.d/quickstart\ncp ' + staging + '/gateway /usr/lib/lua/luci/controller/istore_backend.lua\nchmod 644 /usr/lib/lua/luci/controller/istore_backend.lua\n/etc/init.d/quickstart enable\nchmod 755 ' + staging + '/install.sh')
        argv = [staging + '/install.sh', release, staging + '/backend', staging + '/web.zip', '/usr/sbin/quickstart', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view/quickstart/main.htm', '/tmp/quickstart-backups', '/etc/init.d/quickstart', sha(binary), hashes['index.js'], hashes['i18n/en.json'], release, 'unix:/var/run/quickstart/http.sock', '/tmp/quickstart-candidates', '5', '/', hashes['style.css'], hashes['vendor.js'], '0', staging + '/guard', staging + '/hook', sha(guard), sha(Path('backend/modules/storage/hotplug/10-mount'))]
        result = subprocess.run(m.SSH + [' '.join(map(shlex.quote, argv))], capture_output=True, text=True, timeout=120)
        (args.out / 'install.log').write_text(result.stdout + result.stderr)
        assert result.returncode == 0, 'installer failed; preserve backup and diagnostic evidence'
        fence()
        actual = m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js /www/luci-static/quickstart/app.js').splitlines()
        assert [x.split()[0] for x in actual] == [sha(binary), sha(guard), hashes['index.js'], hashes['app.js']]
        assert before == m.remote(proof_command)
        m.create(boot)
        status = m.api('sandbox/')
        assert status['readState'] == 'fresh' and status['current']['kind'] == 'base' and status['association'] is None
        report.update(status='passed-new-v5-candidate-deployment-only', configurationRegistryAndGenerationPreserved=True, installedHashes=actual, rootAssociationAbsent=True)
        save()
    except BaseException as exc:
        report.update(status='failed-preserve-new-owned-vm-and-install-backups', error=str(exc))
        save()
        raise
    print(json.dumps({'status': report['status'], 'storageApplyCount': 0, 'sshPort': port, 'httpPort': http}))


if __name__ == '__main__':
    main()
