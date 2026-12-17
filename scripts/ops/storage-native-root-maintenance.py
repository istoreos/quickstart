#!/usr/bin/env python3
"""One signed exit/reenter and original-task observation on the qualified VM."""
import argparse
from storage_native_readiness import native_fixture
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'previous', 'points-request', 'enabled', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--action', choices=['exit', 'reenter'], required=True)
    p.add_argument('--observe-request', type=Path, help='read-only continuation; never resubmits')
    p.add_argument('--expected-boot-id', help='exact already observed new boot for continuation')
    a = p.parse_args()
    v, previous, points, enabled = [json.loads(path.read_text()) for path in [a.started, a.previous, a.points_request, a.enabled]]
    native_fixture(v)
    assert v['dmi'] == enabled['dmi']
    assert previous['status'] == ('passed-native-SDK-root-points-restore-and-independent-consumer-only' if a.action == 'exit' else 'passed-native-SDK-maintenance-exit-and-independent-consumer-only')
    assert bool(a.observe_request) == bool(a.expected_boot_id)
    assert not a.expected_boot_id or re.fullmatch('[a-f0-9-]{36}', a.expected_boot_id)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    identity_spec = importlib.util.spec_from_file_location('identity', Path(__file__).with_name('storage-native-root-points-outcome.py'))
    identity = importlib.util.module_from_spec(identity_spec)
    identity_spec.loader.exec_module(identity)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'native-maintenance-preflight-only', 'action': a.action, 'checks': [], 'applyCount': 0,
         'manualRebootRequests': 0, 'manualServiceStarts': 0, 'beforeBootId': previous['bootId']}
    root, boot = previous['rootAssociation'], previous['bootId']
    journal_path = '/overlay/upper/etc/quickstart/storage/root-points.json'

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(expected):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], expected]
        assert identity.original_disks(m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial'), [v['batchSerial'], v['uiSerial']])

    def controls():
        return m.remote('sha256sum ' + journal_path + ' /etc/quickstart/storage/system-volumes.json /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json')

    def metadata():
        return json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid ' + root['pool']['vgName']))

    def identities(doc):
        return {lv['lv_uuid']: lv for group in doc['report'] for lv in group['lv']}

    try:
        if a.observe_request:
            accepted = json.loads(a.observe_request.read_text())
            assert accepted['action'] == a.action and accepted['applyCount'] == 1
            assert accepted.get('sourceRoot', accepted['rootAssociation']) == root and accepted['beforeBootId'] == boot
            private = json.loads(a.private_submission.read_text())
            assert private['taskID'] == accepted['taskID']
            r.update({key: accepted[key] for key in ['taskID', 'controlsBefore', 'journalBefore', 'metadataBefore']})
            r['sourceRoot'] = root
            key = private['key']
        else:
            fence(boot)
            m.create(boot)
            status = m.api('sandbox/')
            check('original current root association and action are qualified', status['state'] == ('running' if a.action == 'exit' else 'stopped') and status['readState'] == 'fresh' and not status[a.action + 'Reason'] and status['association']['taskId'] == root['taskId'])
            check('point records retain original restored and available histories', json.loads(m.remote('cat ' + journal_path)) == previous.get('journalAfter', previous.get('journalBefore')))
            r.update(rootAssociation=root, sourceRoot=root, controlsBefore=controls(), journalBefore=json.loads(m.remote('cat ' + journal_path)), metadataBefore=metadata())
            deadline = time.monotonic() + 60
            while True:
                try:
                    ready = m.api('sandbox/maintenance/plans/', {'action': a.action, 'resourceId': 'lv:' + root['volume']['uuid']})
                    break
                except RuntimeError as exc:
                    if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                        raise
                    time.sleep(2)
            params = ready['plan']['request']['parameters']
            check('signed maintenance binds exact original root current boot and point bytes', params['root'] == root and params['beforeBootId'] == boot and params['action'] == a.action and params['pointHistoryDigest'] == r['controlsBefore'].split()[0])
            check('review cancel have no control changes', controls() == r['controlsBefore'])
            assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
            key = secrets.token_hex(16)
            private = {'key': key, 'plan': ready, 'state': 'acceptance-unknown-query-only'}
            fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, 'w') as f:
                json.dump(private, f)
                f.flush()
                os.fsync(f.fileno())
            fence(boot)
            r.update(status='acceptance-unknown-original-key-only', applyCount=1)
            save()
            try:
                task = m.api('sandbox/maintenance/apply/', {'plan': ready['plan'], 'idempotencyKey': key, 'confirmation': ready['confirmation'], 'acknowledged': True})
            except RuntimeError:
                found = m.api('task-by-key/?key=' + key)
                assert found['state'] == 'found', 'unknown acceptance; retain original key only'
                task = found['task']
            private.update(taskID=task['id'], state='accepted')
            with a.private_submission.open('w') as f:
                json.dump(private, f)
                f.flush()
                os.fsync(f.fileno())
            r.update(status='accepted-observing-original-maintenance-only', taskID=task['id'])
            save()
        deadline = time.monotonic() + 300
        while True:
            try:
                actual_boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                assert re.fullmatch('[a-f0-9-]{36}', actual_boot)
                if a.expected_boot_id:
                    assert actual_boot == a.expected_boot_id
                if actual_boot != boot:
                    break
            except (RuntimeError, subprocess.TimeoutExpired):
                pass
            assert time.monotonic() < deadline, 'no new boot; never repeat effects'
            time.sleep(2)
        fence(actual_boot)
        r['bootId'] = actual_boot
        check('actual new kernel boot on exact original dedicated resources', True)
        m.create(actual_boot)
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found' and found['task']['id'] == r['taskID']
            task = found['task']
            if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                break
            assert time.monotonic() < deadline, 'only original task reconciliation'
            time.sleep(2)
        r.update(taskState=task['state'], taskError=task.get('error', ''), response=task.get('response'), steps=task['steps'])
        response = task.get('response', {})
        check('same key reconciles successful original maintenance and observed identities', task['state'] == 'succeeded' and response['action'] == a.action and response['rootTaskId'] == root['taskId'] and response['bootId'] == actual_boot and response['fsUuid'] == root['volume']['fsUUID'])
        status = m.api('sandbox/')
        check('production status agrees with actual base or managed root', status['state'] == ('stopped' if a.action == 'exit' else 'running') and status['readState'] == 'fresh' and status['current']['kind'] == ('base' if a.action == 'exit' else 'managed-lv') and status['current']['uuid'] == (root['baseUuid'] if a.action == 'exit' else root['volume']['fsUUID']))
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        r['rootAssociation'] = actual
        check('original association LV FS VG firmware and initial boot retained', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['observedBootId'] == actual_boot and actual['phase'] == ('exited' if a.action == 'exit' else 'active'))
        check('all physical LV identities thin IDs origins and sizes retained', identities(metadata()) == identities(r['metadataBefore']))
        check('all point histories retained byte-for-byte', controls() == r['controlsBefore'] and json.loads(m.remote('cat ' + journal_path)) == r['journalBefore'])
        r['journalAfter'] = r['journalBefore']
        check('independent post-point file retains bytes owner and mode', m.remote('sha256sum ' + points['peerPath'] + '\nstat -c %a:%u:%g ' + points['peerPath']) == points['peerProof'])
        if a.action == 'exit':
            check('base view excludes file created only in managed root', m.remote('test ! -e /root/qs-native-root-version && echo absent').strip() == 'absent')
        else:
            check('original restored root file resumes without reformat', m.remote('cat /root/qs-native-root-version').strip() == 'root-version-a' and m.remote('stat -c %a:%u:%g /root/qs-native-root-version').strip() == '640:0:0')
        deadline = time.monotonic() + 120
        while True:
            docker = m.api('docker/')
            if docker['ready']:
                break
            assert time.monotonic() < deadline, 'native service startup only'
            time.sleep(2)
        container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        check('same independent container image and external data-root start natively', docker['runtime']['path'] == enabled['dockerDataRoot'] and container['Id'] == enabled['containerID'] and container['Image'] == enabled['imageID'] and container['State']['Running'])
        check('independent container content hardlinks symlink and xattr retained', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-maintenance.json'))
        r['intent'] = intent
        check('external intent records only verified original maintenance result', intent['taskId'] == r['taskID'] and intent['phase'] == 'done' and intent['observedBootId'] == actual_boot and intent['root']['taskId'] == root['taskId'])
        check('immutable firmware and original base UUID retained', json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'))['firmwareId'] == v['firmwareId'] and m.remote('blkid -s UUID -o value /dev/sda3').strip() == v['baseUuid'])
        r.update(status='passed-native-SDK-maintenance-' + a.action + '-and-independent-consumer-only', rootRuntimeQualified=True,
                 rootPointsRestoreQualified=True, maintenanceQualified=a.action == 'reenter')
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-native-maintenance', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'applyCount': r['applyCount'], 'taskID': r.get('taskID'), 'bootId': r.get('bootId')}))


if __name__ == '__main__':
    main()
