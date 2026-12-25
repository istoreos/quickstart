#!/usr/bin/env python3
"""Valid native preflights only; never apply a plan or change existing storage."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import urllib.error
import urllib.request

from storage_api_schema import Contract

parser = argparse.ArgumentParser()
parser.add_argument('--ext4-correction', action='store_true')
ARGS = parser.parse_args()
OUT = Path('docs/product/storage-production-20261130/api-contract-20261205') / ('native-ext4-preview' if ARGS.ext4_correction else 'native-preflights')
BOOT = 'f3429b87-f81b-4f98-92fa-38b52981b6de'
BASE = '/cgi-bin/luci/istore/storage/v1/'


def main():
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    assert 'af3fa98e' in m.remote('/usr/sbin/quickstart version --more')
    session = json.loads(m.SESSION.read_text())
    contract = Contract()
    OUT.mkdir(exist_ok=False)
    r = {'status': 'running', 'bootId': BOOT, 'storageApplyCount': 0,
         'notificationSendCount': 0, 'rebootRequests': 0, 'cases': [], 'checks': []}

    def save():
        (OUT / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def request(endpoint, body=None):
        method = 'POST' if body is not None else 'GET'
        path = BASE + endpoint
        if body is not None:
            schema = next(x['schema'] for x in contract.spec['paths'][path]['post'].get('parameters', []) if x['in'] == 'body')
            contract.validate(schema['$ref'].rsplit('/', 1)[1], body)
        req = urllib.request.Request('http://192.168.30.7' + path,
              data=None if body is None else json.dumps(body).encode(),
              headers={'Content-Type': 'application/json', 'Cookie': 'sysauth_http=' + session['sid']}, method=method)
        with urllib.request.urlopen(req, timeout=180) as response:
            value = json.load(response)
        contract.response(method, path, value)
        return value

    proof = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/quickstart/storage/tasks/*.json'
    before = m.remote(proof)
    mounts = m.remote('cat /proc/self/mountinfo')
    blocks = m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT')
    # Plans may contain MACs and signed execution details. Keep them private;
    # public evidence contains only result shape and the business refusal.
    private = Path('/tmp/qs-storage-api-preflights' + ('-ext4' if ARGS.ext4_correction else '') + '-private.json')
    fd = os.open(private, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    retained = {}
    try:
        inventory = request('inventory/')['result']
        resources = inventory['resources']
        runtime = next(x for x in resources if x['kind'] == 'filesystem' and x['identity'].get('uuid') == 'f371c867-d169-436f-b560-58dc3f4f482d')
        assert runtime['mounts'] == ['/mnt/vio5-0']
        root = next(x for x in resources if x['kind'] == 'filesystem' and x['identity'].get('uuid') == 'aeff47af-c4e3-43a2-a78b-92f13cfe5655')
        system_disk = next(x for x in resources if x['kind'] == 'disk' and x['currentPath'] == '/dev/sda')
        disk = next(x for x in resources if x['kind'] == 'disk' and x['currentPath'] == '/dev/sdc')
        calls = [
            ('backend-generated-mount-directory', 'editor/mount-point/', {'resourceId': runtime['id']}),
            ('retain-existing-EXT4-mount-preview-only', 'plans/', {'operations': [{'kind': 'mount-existing-ext4', 'resourceId': runtime['id'], 'mountPoint': '/mnt/vio5-0'}]}),
            ('system-root-edit-refused', 'editor/inspect/', {'diskId': system_disk['id']}),
            ('untrusted-empty-disk-layout-refused', 'editor/inspect/', {'diskId': disk['id']}),
            ('untrusted-empty-disk-pool-refused', 'lvm/plans/', {'operations': [{'kind': 'create-system-pool', 'resourceId': disk['id']}]}),
            ('new-test-image-preview-only', 'loops/plans/', {'action': 'create', 'resourceId': runtime['id'], 'mountPoint': '/mnt/vio5-0', 'name': 'API contract test fixture', 'purpose': 'test', 'bytes': '268435456', 'allocation': 'sparse', 'readOnly': False, 'autoAttach': False}),
            ('Docker-runtime-trust-refused', 'docker/plans/', {'kind': 'migrate', 'resourceId': runtime['id'], 'mountPoint': '/mnt/vio5-0', 'path': '/mnt/vio5-0/quickstart-api-test-docker'}),
            ('LightHost-owner-installation-refused', 'lighthost/plans/', {'kind': 'management', 'resourceId': runtime['id'], 'mountPoint': '/mnt/vio5-0', 'path': '/mnt/vio5-0/quickstart-api-test-lighthost'}),
            ('ordinary-root-never-overwritten', 'sandbox/plans/', {'kind': 'enable', 'resourceId': root['id']}),
            ('ordinary-EXT4-not-a-recovery-point', 'sandbox/points/plans/', {'owner': 'system', 'sourceId': root['id'], 'action': 'create', 'name': 'API contract test'}),
            ('root-maintenance-without-association-refused', 'sandbox/maintenance/plans/', {'action': 'exit', 'resourceId': root['id']}),
        ]
        if ARGS.ext4_correction:
            calls = [x for x in calls if x[0] == 'retain-existing-EXT4-mount-preview-only']
        for name, endpoint, body in calls:
            value = request(endpoint, body)
            error = value.get('error') or value.get('detail') or ''
            assert not any(x in error for x in ['unexpected EOF', 'unexpected end of JSON', 'unknown field', 'cannot unmarshal', 'OPERATION_UNSUPPORTED']), name
            if endpoint in ['docker/plans/', 'lighthost/plans/', 'sandbox/plans/', 'sandbox/points/plans/', 'sandbox/maintenance/plans/'] or name.endswith('-refused'):
                assert value['success'] != 0, name + ': expected capability/data-protection refusal'
            result = value.get('result')
            if value['success'] == 0:
                retained[name] = value
                with os.fdopen(os.dup(fd), 'w') as f:
                    f.seek(0)
                    json.dump(retained, f)
                    f.truncate()
                    f.flush()
                    os.fsync(f.fileno())
            case = {'name': name, 'endpoint': endpoint, 'success': value['success'], 'error': error[:400],
                    'coverage': 'successful-read-only-preflight' if value['success'] == 0 else 'valid-request-business-refusal'}
            if endpoint == 'editor/mount-point/' and value['success'] == 0:
                case['mountPoint'] = result['mountPoint']
                assert result['mountPoint'].startswith('/mnt/')
            r['cases'].append(case)
            save()
        assert m.remote(proof) == before
        assert m.remote('cat /proc/self/mountinfo') == mounts
        assert m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT') == blocks
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        r['checks'] = ['all request and response shapes validated against storage.yaml',
                       'valid JSON reached original domain preflight; no apply, unmount, format, reboot or notification',
                       'all original task/configuration bytes, block UUIDs, mount table and boot unchanged']
        r.update(status='passed-native-valid-preflight-matrix-only', protectedProof=before,
                 unverified=['no destructive positive storage workflow on this reset outer VM',
                             'no trusted dedicated destructive source; existing disks lack stable identity',
                             'root boot protocol and LightHost runtime unavailable; Docker config directory is untrusted'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-preflight-evidence', error=str(e))
        save()
        raise
    finally:
        os.close(fd)
    print(json.dumps({'status': r['status'], 'cases': len(r['cases']), 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
