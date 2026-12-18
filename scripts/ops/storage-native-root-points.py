#!/usr/bin/env python3
"""Create two signed points and accept one restore on the qualified owned VM."""
import argparse
from storage_native_readiness import native_fixture
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'qualified', 'enabled', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    a = p.parse_args()
    v, qualified, enabled = [json.loads(path.read_text()) for path in [a.started, a.qualified, a.enabled]]
    native_fixture(v)
    assert v['dmi'] == enabled['dmi']
    assert qualified['status'] == 'passed-native-SDK-managed-root-enable-and-independent-consumer-only'
    assert qualified['rootRuntimeQualified'] and qualified['rootTaskID'] == enabled['rootTaskID']
    root, boot = qualified['rootAssociation'], qualified['bootId']
    assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'root-point-preflight-only', 'checks': [], 'tasks': [], 'beforeBootId': boot,
         'root': root, 'createApplyCount': 0, 'restoreApplyCount': 0, 'manualRebootRequests': 0,
         'qualifiedEvidence': str(a.qualified), 'enabledEvidence': str(a.enabled)}
    private = {}
    fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    private_file = os.fdopen(fd, 'w')

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def secret_save():
        private_file.seek(0)
        json.dump(private, private_file)
        private_file.truncate()
        private_file.flush()
        os.fsync(private_file.fileno())

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])

    def journal():
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))

    def preview(draft):
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api('sandbox/points/plans/', draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(2)

    def apply(ready, label):
        fence()
        key = secrets.token_hex(16)
        private[label] = {'key': key, 'plan': ready, 'state': 'acceptance-unknown-query-only'}
        secret_save()
        r['createApplyCount' if label.startswith('create-') else 'restoreApplyCount'] += 1
        r['status'] = 'acceptance-unknown-original-key-only'
        save()
        try:
            task = m.api('sandbox/points/apply/', {'plan': ready['plan'], 'idempotencyKey': key,
                                                 'confirmation': ready['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; query original key only'
            task = found['task']
        private[label].update(taskID=task['id'], state='accepted')
        secret_save()
        r['tasks'].append({'id': task['id'], 'label': label, 'state': task['state']})
        save()
        return task

    try:
        fence()
        m.create(boot)
        status = m.api('sandbox/')
        check('qualified original managed root remains running', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'] and not status['pointReason'])
        check('new owned root has no prior point or restore journal', m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-points.json && test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent').strip() == 'absent')
        r['controlBefore'] = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json')
        version = '/root/qs-native-root-version'
        m.remote('set -eu\ntest ! -e ' + version + '\nprintf %s root-version-a > ' + version + '\nchmod 640 ' + version + '\nsync')
        for label in ['create-a', 'create-b']:
            ready = preview({'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'Q3 根恢复点 ' + label[-1].upper()})
            params = ready['plan']['request']['parameters']
            check(label + ' signed original root and actual boot', params['rootTaskId'] == root['taskId'] and params['rootBootId'] == boot and ready['source']['kind'] == 'root_overlay')
            task = apply(ready, label)
            deadline = time.monotonic() + 240
            while task['state'] in ['queued', 'running']:
                assert time.monotonic() < deadline, 'create original task only; never repeat'
                time.sleep(2)
                task = m.api('task/?id=' + task['id'])
            r['tasks'][-1]['state'] = task['state']
            check(label + ' original point task succeeded with filesystem consistency', task['state'] == 'succeeded' and task['response']['point']['state'] == 'available' and task['response']['point']['consistency'] == 'filesystem')
            records = journal()['records']
            check(label + ' exactly one durable point freeze released', len(records) == (1 if label == 'create-a' else 2) and records[-1]['point']['id'] == task['response']['point']['id'] and records[-1]['freezeState'] == 'released' and records[-1]['root']['taskId'] == root['taskId'])
            if label == 'create-a':
                r['selectedPoint'] = records[-1]
                peer = enabled['dockerDataRoot'] + '/qs-rootqual-postpoint'
                assert peer.startswith('/mnt/') and shlex.quote(peer) == peer
                m.remote('set -eu\ntest ! -e ' + peer + '\nprintf %s independent-after-point > ' + peer + '\nchmod 640 ' + peer + '\nprintf %s root-version-b > ' + version + '\nsync')
                r['peerPath'] = peer
        r['journalBeforeRestore'] = journal()
        r['nativeMetadataBefore'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        selected = r['selectedPoint']
        draft = {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'restore', 'pointId': selected['point']['id']}
        ready = preview(draft)
        params = ready['plan']['request']['parameters']
        check('restore review binds selected snapshot base original root and boot', params['rootTaskId'] == root['taskId'] and params['rootBootId'] == boot and params['rootSnapshotUuid'] == selected['snapshotUuid'] and params['rootBase'] == selected['root']['base'])
        check('review and cancel have not restored or mutated points', journal() == r['journalBeforeRestore'] and m.remote('cat ' + version).strip() == 'root-version-b')
        r['peerProof'] = m.remote('sha256sum ' + r['peerPath'] + '\nstat -c %a:%u:%g ' + r['peerPath'])
        r['containerBeforeRestore'] = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))['Id']
        check('same independent container remains running before restore', r['containerBeforeRestore'] == enabled['containerID'] and 'QS_M3_DOCKER_FIXTURE_OK' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        task = apply(ready, 'restore-a')
        r.update(status='accepted-root-restore-original-task-and-new-boot-required', restoreTaskID=task['id'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-root-points-and-original-tasks', error=str(exc))
        save()
        raise
    finally:
        private_file.close()
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'createApplyCount': r['createApplyCount'], 'restoreApplyCount': r['restoreApplyCount'], 'restoreTaskID': r.get('restoreTaskID')}))


if __name__ == '__main__':
    main()
