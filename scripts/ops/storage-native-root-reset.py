#!/usr/bin/env python3
"""One E3 native reset, one ordinary boot, and separate original-task observers."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import time

from storage_native_readiness import await_new_boot, native_fixture, terminal_task_states


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--phase', choices=['request-reset', 'observe-reset', 'request-boot', 'observe-boot'], required=True)
    for name in ['private-helper', 'started', 'previous', 'enabled', 'points-request', 'base-evidence', 'private-submission', 'out']:
        parser.add_argument('--' + name, type=Path, required=True)
    parser.add_argument('--expected-boot-id')
    a = parser.parse_args()
    v, previous, enabled, points, base = [json.loads(p.read_text()) for p in [a.started, a.previous, a.enabled, a.points_request, a.base_evidence]]
    native_fixture(v)
    assert v['dmi'] == ('QS-M5-MANUAL-20261205' if v.get('deploymentKind') == 'manual-payload' else 'QS-M5-ROOTMAINT-20261204')
    assert enabled['dmi'] == base['dmi'] == v['dmi']
    expected_status = {'request-reset': 'passed-native-SDK-root-points-restore-and-independent-consumer-only',
                       'observe-reset': 'accepted-native-SDK-reset-query-original-key-only',
                       'request-boot': 'passed-native-SDK-reset-and-independent-consumer-only',
                       'observe-boot': 'one-native-SDK-post-reset-boot-requested-query-only'}
    assert previous['status'] == expected_status[a.phase]
    assert not a.expected_boot_id or a.phase.startswith('observe-') and re.fullmatch('[a-f0-9-]{36}', a.expected_boot_id)
    assert a.private_submission.parent == Path('/tmp')
    m = module('private', a.private_helper)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    root = previous['rootAssociation']
    boot = previous['bootId']
    a.out.mkdir(exist_ok=False)
    report = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'native-reset-preflight-only', 'phase': a.phase, 'checks': [], 'bootId': boot,
              'rootAssociation': root, 'applyCount': 0, 'manualRebootRequests': 0, 'manualServiceStarts': 0}

    def save():
        with (a.out / 'review.json').open('w') as stream:
            json.dump(report, stream, ensure_ascii=False, indent=2)
            stream.write('\n')
            stream.flush()
            os.fsync(stream.fileno())

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def fence(expected):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], expected]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])

    def controls(include_maintenance=False):
        names = ['/etc/config/fstab', '/overlay/upper/etc/config/fstab', '/etc/config/dockerd',
                 '/etc/quickstart/storage/docker.json', '/etc/quickstart/storage/system-volumes.json',
                 '/overlay/upper/etc/quickstart/storage/root-points.json', '/etc/quickstart/storage/root-base-generation.json']
        if include_maintenance:
            names += ['/overlay/upper/etc/quickstart/storage/root-maintenance.json']
        return m.remote('sha256sum ' + ' '.join(names))

    def task_hashes(tasks):
        assert tasks and all(re.fullmatch('[a-f0-9]{64}', key) for key in tasks)
        return m.remote('sha256sum ' + ' '.join('/etc/quickstart/storage/tasks/' + key + '.json' for key in sorted(tasks)))

    def metadata():
        doc = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid ' + shlex.quote(root['pool']['vgName'])))
        return {lv['lv_uuid']: lv for group in doc['report'] for lv in group['lv']}

    def container():
        item = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        assert item['Id'] == enabled['containerID'] and item['Image'] == enabled['imageID'] and item['State']['Running']
        assert item['GraphDriver']['Data']['UpperDir'].startswith(enabled['dockerDataRoot'] + '/overlay2/')
        return {'id': item['Id'], 'image': item['Image'], 'startedAt': item['State']['StartedAt']}

    try:
        if a.phase.startswith('request-'):
            fence(boot)
            m.create(boot)
            status = m.api('sandbox/')
            check('fresh actual managed root retains original enable task and filesystem', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'])
            docker = m.api('docker/')
            check('independent original native consumer is ready before maintenance', docker['ready'] and docker['runtime']['path'] == enabled['dockerDataRoot'] and docker['runtime']['containerIds'] == [enabled['containerID']])
            tasks = terminal_task_states(v, m.api('tasks/'))
            report.update(controlsBefore=controls(a.phase == 'request-boot'), taskStates=tasks,
                          taskHashesBefore=task_hashes(tasks), metadataBefore=metadata(), containerBefore=container(),
                          directoryProof=m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work'))
            if a.phase == 'request-boot':
                report.update(status='one-native-SDK-post-reset-boot-requested-query-only', manualRebootRequests=1)
                save()
                fence(boot)
                m.remote('(sleep 1; sync; reboot) </dev/null >/tmp/qs-e3-ordinary-boot-private.log 2>&1 &')
                return
            check('effective and base independent mount configuration agree', status['resetReason'] == '' and report['controlsBefore'].splitlines()[0].split()[0] == report['controlsBefore'].splitlines()[1].split()[0])
            deadline = time.monotonic() + 60
            while True:
                try:
                    preview = m.api('sandbox/maintenance/plans/', {'action': 'reset', 'resourceId': 'lv:' + root['volume']['uuid']})
                    break
                except RuntimeError as exc:
                    if not str(exc).startswith('STORAGE_BUSY:') or time.monotonic() >= deadline:
                        raise
                    time.sleep(2)
            params = preview['plan']['request']['parameters']
            binding = params['reset']
            check('signed reset binds exact original root boot runtime and fstab', params['root'] == root and params['action'] == 'reset' and params['beforeBootId'] == boot and binding['mountConfig']['sha256'] == report['controlsBefore'].split()[0] and binding['base']['firmwareId'] == v['firmwareId'])
            check('confirmed A reset impact and final confirmation are retained', preview['confirmation'] == '重置沙箱并重启' and preview['impact'] == '清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。')
            check('review and cancellation leave controls and original task bytes untouched', controls() == report['controlsBefore'] and task_hashes(tasks) == report['taskHashesBefore'])
            check('upper-only system change and original base anchor are present before reset', m.remote('cat /root/qs-native-root-version').strip() == 'root-version-a' and m.remote('sha256sum /root/qs-native-root-anchor').split()[0] == enabled['anchorBefore']['sha256'])
            key = secrets.token_hex(16)
            expected = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
            private = {'key': key, 'taskID': expected, 'plan': preview}
            fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, 'w') as stream:
                json.dump(private, stream)
                stream.flush()
                os.fsync(stream.fileno())
            report.update(resetBinding=binding, taskID=expected, applyCount=1, status='accepted-native-SDK-reset-query-original-key-only')
            save()
            fence(boot)
            try:
                task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
            except Exception:
                # Unknown transport acceptance is retained in the private receipt;
                # the observer only looks up this key, never submits again.
                return
            assert task['id'] == expected
            return
        actual = await_new_boot(m.remote, boot, v['dmi'], expected=a.expected_boot_id, timeout=300)
        fence(actual)
        report.update(bootId=actual, beforeBootId=boot)
        check('actual new kernel boot belongs to the exact same guest and disks', True)
        m.create(actual)
        if a.phase == 'observe-reset':
            private = json.loads(a.private_submission.read_text())
            assert private['taskID'] == previous['taskID']
            deadline = time.monotonic() + 120
            while True:
                found = m.api('task-by-key/?key=' + private['key'])
                assert found['state'] == 'found' and found['task']['id'] == previous['taskID']
                task = found['task']
                if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                    break
                assert time.monotonic() < deadline, 'original reset reconciliation only'
                time.sleep(2)
            report.update(taskID=task['id'], taskState=task['state'], response=task.get('response'), steps=task['steps'])
            save()
            check('original signed reset task succeeds on original LV filesystem and new boot', task['state'] == 'succeeded' and task['response'] == {'action': 'reset', 'bootId': actual, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID'], 'state': 'running'})
            intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-maintenance.json'))
            check('immutable owner verifies complete reset without replay', intent['taskId'] == task['id'] and intent['phase'] == 'done' and intent['reset']['phase'] == 'prepared' and intent['reset']['bootId'] == actual and intent['reset']['binding'] == previous['resetBinding'] and intent['reset']['progress']['objects'] == intent['reset']['progress']['removedObjects'])
        association = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        report['rootAssociation'] = association
        check('same original root owner LV FS UUID and firmware remain active', all(association[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and association['phase'] == 'active' and association['observedBootId'] == actual)
        status = m.api('sandbox/')
        check('production status agrees with actual managed root', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'])
        rows = [line.split() for line in m.remote('cat /proc/self/mountinfo').splitlines()]
        check('complete original EXT4 is actual overlay upper and work', any(row[4] == '/' and 'upperdir=/ext_overlay/upper' in row[-1].split(',') and 'workdir=/ext_overlay/work' in row[-1].split(',') for row in rows) and any(row[3:5] == ['/', '/ext_overlay'] and row[row.index('-') + 1] == 'ext4' for row in rows))
        check('only upper system changes are cleared and base anchor hardlinks remain', m.remote('test ! -e /root/qs-native-root-version && echo absent').strip() == 'absent' and m.remote('sha256sum /root/qs-native-root-anchor').split()[0] == enabled['anchorBefore']['sha256'] and m.remote('stat -c %a:%u:%g:%h /root/qs-native-root-anchor').strip() == enabled['anchorBefore']['attributes'])
        check('original upper work directory identities and attributes remain', m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work') == previous['directoryProof'])
        check('all LV identities thin IDs origins and sizes remain', metadata() == previous['metadataBefore'])
        check('fstab bindings point history registry base generation and Docker config remain', controls(a.phase == 'observe-boot') == previous['controlsBefore'])
        check('all previous successful task bytes remain unchanged', task_hashes(previous['taskStates']) == previous['taskHashesBefore'] and all(m.api('task/?id=' + key)['state'] == state for key, state in previous['taskStates'].items()))
        check('independent post-point file retains bytes owner and permissions', m.remote('sha256sum ' + points['peerPath'] + '\nstat -c %a:%u:%g ' + points['peerPath']) == points['peerProof'])
        deadline = time.monotonic() + 120
        while True:
            docker = m.api('docker/')
            if docker['ready']:
                break
            assert time.monotonic() < deadline, 'native consumer startup only'
            time.sleep(2)
        after = container()
        check('native boot starts same independent container image and target', docker['runtime']['path'] == enabled['dockerDataRoot'] and docker['runtime']['containerIds'] == [enabled['containerID']] and after['startedAt'] != previous['containerBefore']['startedAt'])
        check('independent container content hardlinks symlink and xattr remain', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        installed = m.remote('sha256sum ' + ' '.join(line.split()[1] for line in base['installedHashes'])).splitlines()
        check('all installed SDK backend guard Web gateway and native Docker bytes remain', installed == base['installedHashes'])
        report['resourcesAfter'] = m.remote('sed -n "/^MemAvailable:/p" /proc/meminfo; sed -n "/^oom_kill /p" /proc/vmstat')
        report['status'] = 'passed-native-SDK-reset-and-independent-consumer-only' if a.phase == 'observe-reset' else 'passed-native-SDK-post-reset-ordinary-boot-only'
        save()
    except BaseException as exc:
        report.update(status='stopped-preserve-native-SDK-reset-original-task', error=str(exc))
        save()
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'applyCount': report['applyCount'], 'manualRebootRequests': report['manualRebootRequests']}))


if __name__ == '__main__':
    main()
