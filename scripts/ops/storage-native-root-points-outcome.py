#!/usr/bin/env python3
"""Read only the original native SDK root restore and independent consumer."""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import time

from storage_native_readiness import await_new_boot, native_fixture


def original_disks(observed, expected):
    actual = [line.strip() for line in observed.splitlines()]
    return len(actual) == len(expected) == 2 and len(set(actual)) == 2 and set(actual) == set(expected)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'request', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--expected-boot-id', help='bind read-only continuation to the already observed new boot')
    a = p.parse_args()
    assert not a.expected_boot_id or re.fullmatch('[a-f0-9-]{36}', a.expected_boot_id)
    v, before = [json.loads(path.read_text()) for path in [a.started, a.request]]
    native_fixture(v)
    assert before['status'] == 'accepted-root-restore-original-task-and-new-boot-required'
    assert before['restoreApplyCount'] == 1 and before['createApplyCount'] == 2
    enabled = json.loads(Path(before['enabledEvidence']).read_text())
    qualified = json.loads(Path(before['qualifiedEvidence']).read_text())
    root, selected = before['root'], before['selectedPoint']
    private = json.loads(a.private_submission.read_text())['restore-a']
    assert private['taskID'] == before['restoreTaskID']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'observing-original-root-restore-only', 'checks': [], 'applyCount': 0,
         'rebootRequests': 0, 'manualServiceStarts': 0, 'restoreTaskID': before['restoreTaskID']}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def identities(value):
        return {lv['lv_uuid']: {k: lv[k] for k in ['lv_name', 'origin', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in value['report'] for lv in group['lv']}

    try:
        boot = await_new_boot(m.remote, before['beforeBootId'], v['dmi'], expected=a.expected_boot_id, timeout=300)
        r['bootId'] = boot
        check('actual new kernel boot on exact original dedicated guest and disks', original_disks(m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial'), [v['batchSerial'], v['uiSerial']]))
        m.create(boot)
        deadline = time.monotonic() + 180
        while True:
            found = m.api('task-by-key/?key=' + private['key'])
            assert found['state'] == 'found' and found['task']['id'] == before['restoreTaskID']
            task = found['task']
            if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                break
            assert time.monotonic() < deadline, 'query only the original task; never replay effects'
            time.sleep(2)
        r.update(taskState=task['state'], taskError=task.get('error', ''), response=task.get('response'), steps=task['steps'])
        check('original selected restore task succeeds after verified restoration and cleanup', task['state'] == 'succeeded' and task['response']['restoreState'] == 'verified' and task['response']['cleanupState'] == 'done')
        observation = task['response']['observation']
        check('actual original LV VG filesystem and root upper verified', observation['bootId'] == boot and observation['lvUuid'] == root['volume']['uuid'] and observation['vgUuid'] == root['pool']['vgUUID'] and observation['fsUuid'] == root['volume']['fsUUID'] and observation['root']['upper'] == '/ext_overlay/upper')
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
        r['intent'] = intent
        check('external intent binds same task snapshot and complete byte readback', intent['taskId'] == before['restoreTaskID'] and intent['pointId'] == selected['point']['id'] and intent['snapshotUuid'] == selected['snapshotUuid'] and intent['phase'] == 'done' and intent['observedBootId'] == boot and intent['writtenBytes'] == intent['changedBytes'] and intent['verifiedBytes'] == int(root['volume']['reservationBytes']))
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        r['rootAssociation'] = actual
        check('original root association updates only current observed boot', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['observedBootId'] == boot and actual['phase'] == 'active')
        check('selected point restores original root version and attributes', m.remote('cat /root/qs-native-root-version').strip() == 'root-version-a' and m.remote('stat -c %a:%u:%g /root/qs-native-root-version').strip() == '640:0:0')
        anchor = '/root/qs-native-root-anchor'
        check('original root anchor content owner mode and hardlinks retained', m.remote('sha256sum ' + anchor).split()[0] == enabled['anchorBefore']['sha256'] and m.remote('stat -c %a:%u:%g:%h ' + anchor).strip() == enabled['anchorBefore']['attributes'])
        journal = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        r['journalAfter'] = journal
        records, old = journal['records'], before['journalBeforeRestore']['records']
        check('only selected point used and other available point preserved exactly', len(records) == 2 and records[1] == old[1] and records[0]['point']['id'] == selected['point']['id'] and records[0]['point']['state'] == 'used' and records[0]['deletion'] == {'taskId': before['restoreTaskID'], 'state': 'done', 'restoreTaskId': before['restoreTaskID']} and records[0]['restoration'] == {'taskId': before['restoreTaskID'], 'state': 'done'})
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        r['nativeMetadata'] = metadata
        expected = identities(before['nativeMetadataBefore'])
        del expected[selected['snapshotUuid']]
        check('only selected snapshot physically removed all other LV identities retained', identities(metadata) == expected)
        check('external configuration generation and original enable task bytes retained', m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json') == before['controlBefore'])
        check('post-point independent file survives root restoration', m.remote('sha256sum ' + before['peerPath'] + '\nstat -c %a:%u:%g ' + before['peerPath']) == before['peerProof'])
        deadline = time.monotonic() + 120
        while True:
            docker = m.api('docker/')
            if docker['ready']:
                break
            assert time.monotonic() < deadline, 'native startup only; no manual start'
            time.sleep(2)
        container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        check('same independent container image and data-root start natively after root restore', docker['runtime']['path'] == enabled['dockerDataRoot'] and container['Id'] == enabled['containerID'] and container['Image'] == enabled['imageID'] and container['State']['Running'])
        check('original independent container re-verifies bytes hardlinks symlink and xattr', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        check('immutable firmware manifest identity unchanged', json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'))['firmwareId'] == v['firmwareId'])
        status = m.api('sandbox/')
        check('production status agrees with actual original root and new boot', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'] and status['bootId'] == boot)
        check('original SDK root-enable qualification remains same owner', qualified['rootAssociation']['taskId'] == actual['taskId'])
        r.update(status='passed-native-SDK-root-points-restore-and-independent-consumer-only', rootRuntimeQualified=True, rootPointsRestoreQualified=True, maintenanceQualified=False)
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-native-root-restore', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'applyCount': 0, 'bootId': r.get('bootId')}))


if __name__ == '__main__':
    main()
