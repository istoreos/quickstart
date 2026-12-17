#!/usr/bin/env python3
"""Observe only the first native boot of a new immutable rootqual lab image."""
import argparse
from storage_native_readiness import native_fixture
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def sha(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'firmware', 'packages-review', 'build-root', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--manual-payload', type=Path, help='manual deployment proof; baseline package versions remain unchanged')
    p.add_argument('--manual-runtime-patch', type=Path, help='exact paired installer readback in the same preserved manual R3 child')
    p.add_argument('--components-only', action='store_true', help='prerequisite evidence only; never accepts root admission or this full gate')
    p.add_argument('--prepared', type=Path, help='exact independent-data fixture proof before final root-readiness observation')
    a = p.parse_args()
    v, f, packages = [json.loads(path.read_text()) for path in [a.started, a.firmware, a.packages_review]]
    lab = native_fixture(v)
    assert v['firmwareReviewSHA256'] == sha(a.firmware) and v['packageReviewSHA256'] == sha(a.packages_review)
    manual = v.get('deploymentKind') == 'manual-payload'
    assert bool(a.manual_payload) == manual
    assert f['status'] == ('passed-offline-manual-v5-artifact-only' if manual else 'passed-offline-native-SDK-v5-artifact-only')
    assert packages['status'] == 'passed-exact-storage-SDK-package-payloads-only'
    assert v['baseArtifactSHA256'] == f['baseArtifactSHA256'] and v['firmwareId'] == f['firmwareId']
    fds = subprocess.check_output(['sudo', '-n', 'ls', '-l', '/proc/' + str(v['pid']) + '/fd'], text=True)
    assert all(str(lab / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    m = module('private', a.private_helper)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    assert 'http://127.0.0.1:' + str(v['webPort']) + '/' in a.private_helper.read_text()
    inspector = module('inspect_sdk', 'scripts/ops/storage-package-review.py')
    expected = {}
    for entry in packages['packages']:
        file = a.build_root / entry['path']
        assert file.resolve().is_relative_to(a.build_root.resolve()) and sha(file) == entry['sha256']
        metadata, _, data = inspector.unpack(file)
        assert metadata == entry['metadata']
        for name, content in data.items():
            if name.startswith(('usr/sbin/', 'usr/libexec/', 'usr/share/quickstart/', 'www/luci-static/quickstart/', 'usr/lib/lua/luci/')) or name in ['etc/init.d/quickstart', 'etc/init.d/dockerd', 'etc/hotplug.d/block/10-mount', 'usr/bin/dockerd', 'usr/bin/docker-proxy', 'sbin/block']:
                assert name not in expected
                expected[name] = hashlib.sha256(content).hexdigest()
    if manual:
        assert sha(a.manual_payload) == f['manualPayloadProofSHA256'] == v['manualPayloadProofSHA256']
        payload = json.loads(a.manual_payload.read_text())
        assert payload['status'] == 'passed-offline-manual-payload-only' and payload['SDKQualified'] is False
        expected.update(payload['payloadFiles'])
    if a.manual_runtime_patch:
        assert manual and v['round'] == 3 and v['fixtureRevision'] == 3
        patch = json.loads(a.manual_runtime_patch.read_text())
        assert patch['status'] == 'passed-manual-runtime-patch-only' and patch['SDKQualified'] is False
        assert patch['firmwareId'] == v['firmwareId'] and patch['manualPayloadProofSHA256'] == sha(a.manual_payload) and patch['guardUnchanged']
        allowed = {'usr/sbin/quickstart', 'usr/share/quickstart/MANIFEST', 'usr/lib/lua/luci/controller/istore_backend.lua', 'usr/lib/lua/luci/view/quickstart/main.htm'}
        assert all(name in allowed or name.startswith('www/luci-static/quickstart/') for name in patch['payloadOverrides'])
        assert all(name in expected for name in patch['payloadOverrides'])
        expected.update(patch['payloadOverrides'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'new-native-base-boot-pending', 'checks': [], 'storageApplyCount': 0, 'packageInstallRequests': 0,
         'rebootRequests': 0, 'manualServiceStarts': 0, 'rootRuntimeQualified': False, 'dmi': v['dmi'], 'deploymentKind': 'manual-payload' if manual else 'native-sdk', 'SDKQualified': not manual}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    try:
        deadline = time.monotonic() + 120
        while True:
            try:
                identity = m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()
                assert len(identity) == 2 and identity[0] == v['dmi'] and re.fullmatch('[a-f0-9-]{36}', identity[1])
                boot = identity[1]
                break
            except RuntimeError:
                assert time.monotonic() < deadline, 'SSH readiness deadline; preserve host key trust'
                time.sleep(2)
        fence(boot)
        if a.manual_runtime_patch:
            assert boot == patch['bootId']
            r['manualRuntimePatchProofSHA256'] = sha(a.manual_runtime_patch)
        r.update(bootId=boot, sshPort=v['sshPort'], webPort=v['webPort'])
        check('new exact dedicated VM and disks without any root association', True)
        audit = json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'))
        check('immutable owner audits exact kernel firmware and all seven dependencies', audit == {'protocol': 'quickstart-root-sandbox-v1', 'kernel': f['manifest']['kernel'], 'firmwareId': f['firmwareId']})
        r['firmwareAudit'] = audit
        for name, digest in f['manifest']['files'].items():
            assert m.remote('sha256sum ' + shlex.quote('/rom' + name)).split()[0] == digest
            assert m.remote('sha256sum ' + shlex.quote(name)).split()[0] == digest
        check('runtime and immutable boot dependency bytes agree', True)
        if 'thinMetadataEntry' in f:
            assert m.remote('readlink /usr/sbin/thin_metadata_size').strip() == 'thin_check'
            estimate = m.remote('thin_metadata_size --block-size 65536b --pool-size 8589934592b --max-thins 256 --unit b --numeric-only').strip()
            check('immutable toolbox provides a working original metadata-size command', estimate.isdecimal() and int(estimate) == f['thinMetadataEstimateBytes'])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        rows = [line.split() for line in mounts.splitlines()]
        check('base overlay and ROM retain actual complete mount reachability',
              len([row for row in rows if row[2:5] == ['8:3', '/', '/overlay']]) == 1
              and len([row for row in rows if row[2:5] == ['8:2', '/', '/rom']]) == 1
              and any(row[4] == '/' and 'upperdir=/overlay/upper,workdir=/overlay/work' in row[-1] for row in rows))
        check('fresh base UUID matches the new offline artifact', m.remote('blkid -s UUID -o value /dev/sda3').strip() == f['baseUuid'])
        generation = json.loads(m.remote('cat /etc/quickstart/storage/root-base-generation.json'))
        check('original offline initial generation is reachable and exact', generation == f['initialGeneration'])
        for entry in packages['packages']:
            meta = dict(line.split(': ', 1) for line in m.remote('opkg status ' + entry['metadata']['Package']).splitlines() if ': ' in line)
            assert meta['Version'] == entry['metadata']['Version'] and meta['Architecture'] == entry['metadata']['Architecture']
            assert meta['Status'] in ['install ok installed', 'install user installed']
        check('all four native package versions remain installed after first boot', True)
        actual = m.remote('sha256sum ' + ' '.join(shlex.quote('/' + name) for name in expected)).splitlines()
        check('live manual payload and unchanged native OS files match declared hashes' if manual else 'live backend guard Web gateway hook and Docker bytes match SDK', {line.split()[1].lstrip('/'): line.split()[0] for line in actual} == expected)
        r['installedHashes'] = actual
        m.create(boot)
        deadline = time.monotonic() + 60
        while True:
            fence(boot)
            try:
                snapshot = m.api('inventory/?refresh=1')
                break
            except RuntimeError:
                assert time.monotonic() < deadline, 'native service/gateway readiness; never manually start'
                time.sleep(2)
        service = json.loads(m.remote('ubus -S call service list ' + shlex.quote('{"name":"quickstart"}')))
        instances = [item for item in service['quickstart']['instances'].values() if item.get('running')]
        check('native boot starts one canonical Unix-socket backend', len(instances) == 1 and instances[0]['command'] == ['/usr/sbin/quickstart', 'serve', '--http-unix', '/var/run/quickstart/http.sock', '--unix', '/var/run/quickstart/local.sock'])
        pid = instances[0]['pid']
        check('native serving process executes the exact installed backend', m.remote('sha256sum /proc/' + str(pid) + '/exe').split()[0] == expected['usr/sbin/quickstart'])
        status = m.api('sandbox/')
        r['sandboxBefore'] = status
        if a.components_only:
            assert a.prepared is None
            r['status'] = 'observed-native-components-only-root-admission-not-accepted'
            r['taskIDsBefore'] = [task['id'] for task in m.api('tasks/')]
            r['dockerBefore'] = m.api('docker/')
            save()
            print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))
            return
        check('product observes fresh base state without a managed sandbox', status['state'] == 'off' and status['readState'] == 'fresh' and status['current']['kind'] == 'base' and status['current']['uuid'] == f['baseUuid'] and status['bootId'] == boot)
        for label, size in [('batch', '8589934592'), ('ui', '2147483648')]:
            disks = [x for x in snapshot['resources'] if x['kind'] == 'disk' and x['identity']['key'] == 'serial:' + v[label + 'Serial']]
            assert len(disks) == 1
            disk = disks[0]
            if a.prepared and label == 'batch':
                prepared = json.loads(a.prepared.read_text())
                assert prepared['status'] == 'passed-native-independent-data-preparation-only' and prepared['dmi'] == v['dmi'] and prepared['bootId'] == boot
                old = prepared['batchDiskBefore']
                check('prepared dedicated pool retains original disk identity and capacity', disk['id'] == old['id'] and disk['identity'] == old['identity'] and disk['capacity']['blockBytes'] == size and not disk['protected'])
            else:
                check('fresh blank dedicated ' + label + ' target exposed by actual API', disk['readState'] == 'fresh' and disk['identity']['reliable'] and not disk['protected'] and not disk['readOnly'] and not disk.get('filesystem') and not disk.get('partitionTable') and disk['capacity']['blockBytes'] == size)
            r[label + 'Disk'] = disk
        r['dockerBefore'] = m.api('docker/')
        r['taskIDsBefore'] = [task['id'] for task in m.api('tasks/')]
        expected_tasks = sorted(task['id'] for task in json.loads(a.prepared.read_text())['tasks']) if a.prepared else []
        check('only explicitly prepared original tasks exist without replay', sorted(r['taskIDsBefore']) == expected_tasks)
        if a.prepared:
            r['preparationProofSHA256'] = sha(a.prepared)
            r['preparationStorageApplyCount'] = json.loads(a.prepared.read_text())['storageApplyCount']
        fence(boot)
        r['status'] = 'passed-new-immutable-native-base-boot-only'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-new-native-base', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0, 'rootRuntimeQualified': False}))


if __name__ == '__main__':
    main()
