#!/usr/bin/env python3
"""E3 system-only commit and one ordinary boot; receipts precede all effects."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import time

from storage_native_readiness import await_new_boot, native_fixture, terminal_task_states

FIXTURE = '/root/qs-native-sdk-commit-20261204'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['request', 'observe', 'request-boot', 'observe-boot'], required=True)
    for name in ['private-helper', 'started', 'previous', 'enabled', 'points-request', 'base-evidence', 'private-submission', 'out']:
        p.add_argument('--' + name, type=Path, required=True)
    a = p.parse_args()
    v, previous, enabled, points, base = [json.loads(x.read_text()) for x in [a.started, a.previous, a.enabled, a.points_request, a.base_evidence]]
    native_fixture(v)
    assert v['dmi'] == enabled['dmi'] == base['dmi'] == ('QS-M5-MANUAL-20261205' if v.get('deploymentKind') == 'manual-payload' else 'QS-M5-ROOTMAINT-20261204')
    expected = {'request': 'passed-native-SDK-post-reset-ordinary-boot-only', 'observe': 'accepted-native-SDK-commit-query-original-key-only',
                'request-boot': 'passed-native-SDK-commit-and-independent-consumer-only', 'observe-boot': 'one-native-SDK-post-commit-boot-requested-query-only'}
    assert previous['status'] == expected[a.phase]
    assert a.private_submission.parent == Path('/tmp')
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    root, boot = previous['rootAssociation'], previous['bootId']
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'native-commit-preflight-only', 'phase': a.phase, 'checks': [], 'bootId': boot, 'rootAssociation': root,
         'applyCount': 0, 'manualRebootRequests': 0, 'manualServiceStarts': 0}

    def save():
        with (a.out / 'review.json').open('w') as f:
            json.dump(r, f, ensure_ascii=False, indent=2)
            f.write('\n')
            f.flush()
            os.fsync(f.fileno())

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(expected_boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], expected_boot]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])

    def read(path):
        return json.loads(m.remote('cat ' + shlex.quote(path)))

    def controls(ordinary=False):
        names = '/etc/config/fstab /overlay/upper/etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-points.json /root/qs-native-root-anchor /ext_overlay/.quickstart-root.json'
        if ordinary:
            names += ' /etc/quickstart/storage/root-base-generation.json /overlay/upper/etc/quickstart/storage/root-maintenance.json'
        return m.remote('sha256sum ' + names)

    def task_hashes():
        return m.remote('sha256sum /etc/quickstart/storage/tasks/*.json')

    def metadata():
        doc = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid ' + shlex.quote(root['pool']['vgName'])))
        return {lv['lv_uuid']: lv for group in doc['report'] for lv in group['lv']}

    def fileproof(prefix=''):
        target = prefix + FIXTURE
        rows = m.remote('sha256sum ' + target + '/value ' + target + '/hard\nstat -c %i:%h:%a:%u:%g ' + target + '/value ' + target + '/hard\nreadlink ' + target + '/peer').splitlines()
        assert len(rows) == 5 and all(line.split()[0] == hashlib.sha256(b'qs-native-sdk-commit-value').hexdigest() for line in rows[:2])
        assert rows[2] == rows[3] and rows[2].endswith(':2:640:0:0') and rows[4] == points['peerPath']
        return {'sha256': rows[0].split()[0], 'attributes': ':'.join(rows[2].split(':')[1:]), 'symlink': rows[4]}

    def container():
        item = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        assert item['Id'] == enabled['containerID'] and item['Image'] == enabled['imageID'] and item['State']['Running']
        assert item['GraphDriver']['Data']['UpperDir'].startswith(enabled['dockerDataRoot'] + '/overlay2/')
        return {'id': item['Id'], 'image': item['Image'], 'startedAt': item['State']['StartedAt']}

    try:
        if a.phase in ['request', 'request-boot']:
            fence(boot)
            m.create(boot)
            status = m.api('sandbox/')
            check('actual original managed root is fresh running and not pending', status['state'] == 'running' and status['readState'] == 'fresh' and status['association']['taskId'] == root['taskId'] and status['current']['uuid'] == root['volume']['fsUUID'])
            tasks = terminal_task_states(v, m.api('tasks/'))
            r.update(taskStates=tasks, taskHashesBefore=task_hashes(), controlsBefore=controls(a.phase == 'request-boot'), metadataBefore=metadata(),
                     containerBefore=container(), directoryProof=m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work'))
            if a.phase == 'request-boot':
                r.update(committedFileProof=fileproof(), status='one-native-SDK-post-commit-boot-requested-query-only', manualRebootRequests=1)
                save()
                fence(boot)
                m.remote('(sleep 1; sync; reboot) </dev/null >/tmp/qs-e3-post-commit-boot-private.log 2>&1 &')
                return
            check('system-only commit capability is actually open', status['commitReason'] == '')
            assert points['peerPath'].startswith(enabled['dockerDataRoot'] + '/')
            fence(boot)
            m.remote('set -eu\ntest ! -e ' + FIXTURE + '\nmkdir -m 700 ' + FIXTURE + '\nprintf %s qs-native-sdk-commit-value > ' + FIXTURE + '/value\nchmod 640 ' + FIXTURE + '/value\nln ' + FIXTURE + '/value ' + FIXTURE + '/hard\nln -s ' + shlex.quote(points['peerPath']) + ' ' + FIXTURE + '/peer')
            r['committedFileProof'] = fileproof()
            check('new owned system change excludes independent mount data', m.remote('test ! -e /overlay/upper' + FIXTURE + ' && echo base-absent').strip() == 'base-absent')
            until = time.monotonic() + 60
            while True:
                try:
                    preview = m.api('sandbox/maintenance/plans/', {'action': 'commit', 'resourceId': 'lv:' + root['volume']['uuid']})
                    break
                except RuntimeError as exc:
                    if not str(exc).startswith('STORAGE_BUSY:') or time.monotonic() >= until:
                        raise
                    time.sleep(2)
            params = preview['plan']['request']['parameters']
            binding = params['commit']
            check('signed original commit binds root boot original basis and current fstab', params['action'] == 'commit' and params['root'] == root and params['beforeBootId'] == boot and binding['base']['firmwareId'] == v['firmwareId'] and binding['currentFstabSHA256'] == r['controlsBefore'].split()[0])
            check('confirmed A commit requires independent final confirmation', preview['confirmation'] == '回写基础系统并重启' and preview['impact'] == '将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。')
            check('review and cancel retain controls all original task bytes and independent file', controls() == r['controlsBefore'] and task_hashes() == r['taskHashesBefore'] and m.remote('sha256sum ' + points['peerPath'] + '\nstat -c %a:%u:%g ' + points['peerPath']) == points['peerProof'])
            key = secrets.token_hex(16)
            task_id = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
            fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, 'w') as f:
                json.dump({'key': key, 'taskID': task_id, 'plan': preview}, f)
                f.flush()
                os.fsync(f.fileno())
            r.update(status='accepted-native-SDK-commit-query-original-key-only', taskID=task_id, commitBinding=binding, applyCount=1)
            save()
            fence(boot)
            try:
                task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
            except Exception:
                return
            assert task['id'] == task_id
            return
        actual = await_new_boot(m.remote, boot, v['dmi'], timeout=300)
        fence(actual)
        m.create(actual)
        r['bootId'] = actual
        check('actual new kernel boot belongs to original dedicated resources', True)
        if a.phase == 'observe':
            private = json.loads(a.private_submission.read_text())
            assert private['taskID'] == previous['taskID']
            until = time.monotonic() + 120
            while True:
                found = m.api('task-by-key/?key=' + private['key'])
                assert found['state'] == 'found' and found['task']['id'] == previous['taskID']
                task = found['task']
                if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                    break
                assert time.monotonic() < until, 'original commit reconciliation only'
                time.sleep(2)
            r.update(taskID=task['id'], taskState=task['state'], response=task.get('response'), steps=task['steps'])
            save()
            intent = read('/overlay/upper/etc/quickstart/storage/root-maintenance.json')
            commit = intent['commit']
            progress, cleanup = commit.get('progress', {}), commit.get('cleanup', {})
            basis = progress.get('resultBase', {})
            check('one original task succeeds only after verified base and complete cleanup', task['state'] == 'succeeded' and intent['phase'] == 'done' and commit['phase'] == 'prepared' and commit['bootId'] == actual and commit['binding'] == previous['commitBinding'] and progress['objects'] > 0 and progress['verifiedObjects'] == progress['objects'] and cleanup['objects'] == cleanup['removedObjects'])
            check('original result binds same root LV FS and actual changed base', basis['digest'] != previous['commitBinding']['base']['digest'] and task['response'] == {'action': 'commit', 'bootId': actual, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID'], 'state': 'running', 'baseDigest': basis['digest']})
            generation = read('/overlay/upper/etc/quickstart/storage/root-base-generation.json')
            r.update(generation=generation, resultBase=basis)
            check('new independent base generation retains exact commit and root ownership', generation['version'] == 1 and generation['kind'] == 'commit' and generation['taskId'] == task['id'] and generation['rootTaskId'] == root['taskId'] and generation['firmwareId'] == root['firmwareId'] and generation['baseUuid'] == root['baseUuid'])
            until = time.monotonic() + 60
            while True:
                try:
                    sampled = json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-base-proof'))
                    break
                except RuntimeError:
                    assert time.monotonic() < until, 'base sampler read only; never repair or replay'
                    time.sleep(2)
            check('immutable sampler independently confirms the actual entire new base', sampled == basis)
            old_available = [x['point']['id'] for x in read('/overlay/upper/etc/quickstart/storage/root-points.json')['records'] if x['point']['state'] == 'available']
            until = time.monotonic() + 90
            while True:
                view = m.api('sandbox/points/')
                selected = [x for x in view['points'] if x['id'] in old_available]
                if len(selected) == len(old_available) and all(x['state'] == 'unknown' and x['reason'].startswith('ROOT_RECOVERY_BASE_CHANGED:') for x in selected):
                    break
                assert time.monotonic() < until, 'old point history retained without restoration'
                time.sleep(2)
            check('old available points remain visible and cannot restore new base', bool(old_available))
            r['pointView'] = view
        association = read('/overlay/upper/etc/quickstart/sandbox/root.json')
        r['rootAssociation'] = association
        check('same active original root owner LV FS and base UUID remain', all(association[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and association['phase'] == 'active' and association['observedBootId'] == actual)
        rows = [line.split() for line in m.remote('cat /proc/self/mountinfo').splitlines()]
        check('actual complete managed filesystem remains root upper and work', any(row[4] == '/' and 'upperdir=/ext_overlay/upper' in row[-1].split(',') and 'workdir=/ext_overlay/work' in row[-1].split(',') for row in rows) and any(row[3:5] == ['/', '/ext_overlay'] and row[row.index('-') + 1] == 'ext4' for row in rows))
        check('controls registry all point histories fstab and original marker remain', controls(a.phase == 'observe-boot') == previous['controlsBefore'])
        check('all original task states and bytes remain without replacement', all(m.api('task/?id=' + key)['state'] == state for key, state in previous['taskStates'].items()) and m.remote('sha256sum ' + ' '.join('/etc/quickstart/storage/tasks/' + key + '.json' for key in sorted(previous['taskStates']))) == previous['taskHashesBefore'])
        check('same LV identities thin IDs snapshot origins and sizes remain', metadata() == previous['metadataBefore'])
        check('original upper and work identities and attributes remain', m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work') == previous['directoryProof'])
        check('current view and actual base retain committed content hardlinks modes and symlink', fileproof() == fileproof('/overlay/upper') == previous['committedFileProof'])
        check('committed fixture was cleaned from original upper without following peer symlink', m.remote('test ! -e /ext_overlay/upper' + FIXTURE + ' && echo absent').strip() == 'absent')
        r['committedFileProof'] = previous['committedFileProof']
        check('independent post-point file bytes owner and mode remain', m.remote('sha256sum ' + points['peerPath'] + '\nstat -c %a:%u:%g ' + points['peerPath']) == points['peerProof'])
        until = time.monotonic() + 120
        while True:
            docker = m.api('docker/')
            if docker['ready']:
                break
            assert time.monotonic() < until, 'native Docker startup only'
            time.sleep(2)
        after = container()
        check('original independent container and image start natively on unchanged target', docker['runtime']['path'] == enabled['dockerDataRoot'] and docker['runtime']['containerIds'] == [enabled['containerID']] and after['startedAt'] != previous['containerBefore']['startedAt'])
        check('independent container bytes hardlinks symlink and xattr remain', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        check('all installed SDK program Web hook and Docker bytes remain', m.remote('sha256sum ' + ' '.join(x.split()[1] for x in base['installedHashes'])).splitlines() == base['installedHashes'])
        status = m.api('sandbox/')
        check('production current root and completed commit reflect actual new boot', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'] and status['maintenance']['action'] == 'commit' and status['maintenance']['phase'] == 'done' and status['maintenance']['baseVerified'] is True)
        r['resourcesAfter'] = m.remote('sed -n "/^MemAvailable:/p" /proc/meminfo; sed -n "/^oom_kill /p" /proc/vmstat')
        r['status'] = 'passed-native-SDK-commit-and-independent-consumer-only' if a.phase == 'observe' else 'passed-native-SDK-post-commit-ordinary-boot-only'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-SDK-commit-original-task-and-partial-effects', error=str(exc))
        save()
        raise
    finally:
        save()


if __name__ == '__main__':
    main()
