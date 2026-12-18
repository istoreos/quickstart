#!/usr/bin/env python3
"""Use existing LVM/Docker APIs to prepare independent data in rootqual only."""
import argparse
from storage_native_readiness import native_fixture
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'base-evidence', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--first-docker-payload', type=Path, help='owned manual R3 fixture: first Docker initialization is on a new independent mount')
    a = p.parse_args()
    v, b = [json.loads(path.read_text()) for path in [a.started, a.base_evidence]]
    native_fixture(v)
    assert v['dmi'] == b['dmi']
    assert b['status'] in ['stopped-preserve-new-native-base', 'observed-native-components-only-root-admission-not-accepted']
    if b['status'] == 'stopped-preserve-new-native-base':
        assert b['error'] == 'product observes fresh base state without a managed sandbox'
    assert len(b['checks']) in [10, 11]
    if a.first_docker_payload:
        assert v.get('deploymentKind') == 'manual-payload' and v['round'] == 3
        assert hashlib.file_digest(a.first_docker_payload.open('rb'), 'sha256').hexdigest() == v['manualPayloadProofSHA256']
        payload = json.loads(a.first_docker_payload.read_text())
        assert payload['initialDockerStartDeferred'] and payload['SDKQualified'] is False
        assert a.first_docker_payload.resolve() == Path(v['labPath']).parent / 'artifact-r3/manual-payload.json'
        assert b['sandboxBefore']['state'] == 'off' and b['sandboxBefore']['readState'] == 'fresh' and b['sandboxBefore']['current']['uuid'] == v['baseUuid']
    else:
        assert b['sandboxBefore']['reason'] == 'SANDBOX_ROOT_FILESYSTEM_UNKNOWN'
    assert a.private_submission.is_absolute() and a.private_submission.parent == Path('/tmp')
    assert not a.private_submission.exists() and not a.private_submission.is_symlink()
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'new-native-root-fixture-pending', 'dmi': v['dmi'], 'bootId': b['bootId'], 'checks': [],
         'tasks': [], 'storageApplyCount': 0, 'manualDockerConfigWrites': 0, 'rebootRequests': 0}
    pending = {}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], b['bootId']]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    def submit(route, draft, label):
        fence()
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api(route + 'plans/', draft)
                break
            except RuntimeError as exc:
                if not str(exc).startswith('STORAGE_BUSY:') or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        key = secrets.token_hex(16)
        pending[label] = {'key': key, 'route': route, 'state': 'acceptance-unknown-query-only'}
        flags = os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW
        fd = os.open(a.private_submission, flags, 0o600)
        with os.fdopen(fd, 'w') as stream:
            stream.write(json.dumps(pending) + '\n')
            stream.flush()
            os.fsync(stream.fileno())
        r['submission'] = {'label': label, 'state': 'acceptance-unknown-query-only', 'keyStoredPrivately': True}
        r['storageApplyCount'] += 1
        save()
        fence()
        try:
            task = m.api(('layout/' if route == 'lvm/' else route) + 'apply/',
                         {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        except RuntimeError:
            original = m.api('task-by-key/?key=' + key)
            assert original['state'] == 'found', 'unknown acceptance; stop without another apply'
            task = original['task']
        r['submission'].update(state='accepted', taskID=task['id'])
        save()
        deadline = time.monotonic() + 180
        while True:
            task = m.api('task/?id=' + task['id'])
            if task['state'] not in ['queued', 'running']:
                break
            assert time.monotonic() < deadline, 'only query original task; never repeat apply'
            time.sleep(1)
        r['tasks'].append({'id': task['id'], 'state': task['state'], 'steps': task['steps'], 'error': task.get('error', '')})
        save()
        assert task['state'] == 'succeeded', task.get('error')
        return preview, task

    def source_evidence(expected):
        status = m.api('docker/')
        source = status['runtime']['path']
        check('native empty Docker owns its exact original source', source == expected and status['runtime']['running'] and status['runtime']['containers'] == 0 and status['handoff'] is None)
        sentinel = source + '/qs-rootqual-preserved'
        fence()
        m.remote('set -eu\ntest ! -e ' + sentinel + '\nprintf %s quickstart-rootqual-owned-data > ' + sentinel + '\nchmod 640 ' + sentinel)
        r['sentinelBefore'] = m.remote('sha256sum ' + sentinel).split()[0]
        return sentinel

    try:
        fence()
        check('no old task history or root association in the new owned VM', not m.api('tasks/'))
        snap = m.api('inventory/?refresh=1')
        disks = [x for x in snap['resources'] if x['kind'] == 'disk' and x['identity']['key'] == 'serial:' + v['batchSerial']]
        assert len(disks) == 1
        disk = disks[0]
        check('exact new 8GiB blank non-system disk selected', disk['readState'] == 'fresh' and disk['identity']['reliable'] and not disk['protected'] and not disk['readOnly'] and not disk.get('filesystem') and not disk.get('partitionTable') and disk['capacity']['blockBytes'] == '8589934592')
        r['batchDiskBefore'] = disk
        if a.first_docker_payload:
            status = m.api('docker/')
            check('new fixture has never started Docker on its system base', not (status.get('runtime') or {}).get('running') and status['handoff'] is None and m.remote('test ! -e /etc/rc.d/S99dockerd && test ! -L /etc/rc.d/S99dockerd && test ! -e /overlay/upper/opt/docker && echo absent').strip() == 'absent')
            r.update(firstDockerInitializationFixture=True, manualNativeDockerStarts=0)
        else:
            sentinel = source_evidence('/overlay/upper/opt/docker')
        _, task = submit('lvm/', {'operations': [{'kind': 'create-system-pool', 'resourceId': disk['id']}]}, 'pool')
        pool_id = task['plan']['request']['parameters']['operations'][0]['pool']['id']
        registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
        pool = next(pool for pool in registry['pools'] if pool['id'] == pool_id)
        assert pool['state'] == 'ready' and pool['source']['key'] == 'serial:' + v['batchSerial']
        r['pool'] = pool
        if a.first_docker_payload:
            initial, _ = submit('lvm/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + pool['poolUUID'], 'purpose': 'generic', 'name': '手动测试 Docker 初始位置', 'bytes': '268435456', 'initialization': 'mount'}]}, 'initial-docker-volume')
            r['initialDockerVolume'] = initial['volume']
            source = initial['volume']['mountPoint'] + '/docker'
            assert re.fullmatch(r'/mnt/volume-[a-f0-9]{24}/docker', source)
            snapshot = m.api('inventory/?refresh=1')
            initial_lv = next(x for x in snapshot['resources'] if x['kind'] == 'lv' and x['details'].get('systemVolumeID') == initial['volume']['id'])
            initial_fs = next(x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['parents'] == [initial_lv['id']])
            check('new first-Docker filesystem has actual UUID and backend mount', initial_fs['identity']['uuid'] == initial['volume']['fsUUID'] and initial_fs['mounts'] == [initial['volume']['mountPoint']] and initial_lv['owner'] == 'system' and not initial_lv['protected'])
            r['initialDockerFilesystem'] = initial_fs
            r['dockerConfigBeforeFirstInitialization'] = m.remote('sha256sum /etc/config/dockerd')
            r.update(manualDockerConfigWrites=1, manualNativeDockerStarts=1)
            save()
            fence()
            m.remote('set -eu\ntest ! -e /etc/rc.d/S99dockerd\ntest ! -e /overlay/upper/opt/docker\ntest ! -e ' + shlex.quote(source) + '\ntest "$(blkid -s UUID -o value ' + shlex.quote(initial_lv['currentPath']) + ')" = ' + shlex.quote(initial['volume']['fsUUID']) + '\nuci set ' + shlex.quote('dockerd.globals.data_root=' + source) + '\nuci commit dockerd\n/etc/init.d/dockerd enable\n/etc/init.d/dockerd start')
            deadline = time.monotonic() + 120
            while True:
                status = m.api('docker/')
                runtime = status.get('runtime') or {}
                if runtime.get('running') and runtime.get('path') == source:
                    break
                assert time.monotonic() < deadline, 'first native owner start pending; never start again'
                time.sleep(1)
            sentinel = source_evidence(source)
            check('first Docker initialization left the system base empty', m.remote('test ! -e /overlay/upper/opt/docker && echo absent').strip() == 'absent')
        preview, _ = submit('lvm/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + pool['poolUUID'],
                                                  'purpose': 'generic', 'name': 'Q3 独立 Docker 数据', 'bytes': '1073741824', 'initialization': 'mount'}]}, 'docker-volume')
        r['targetVolume'] = preview['volume']
        snap = m.api('inventory/?refresh=1')
        lv = next(x for x in snap['resources'] if x['kind'] == 'lv' and x['details'].get('systemVolumeID') == preview['volume']['id'])
        fs = next(x for x in snap['resources'] if x['kind'] == 'filesystem' and x['parents'] == [lv['id']])
        check('new generic EXT4 is mounted by actual UUID at backend directory', fs['identity']['uuid'] == preview['volume']['fsUUID'] and fs['mounts'] == [preview['volume']['mountPoint']])
        r['targetFilesystemID'] = fs['id']
        _, _ = submit('docker/', {'kind': 'migrate', 'resourceId': fs['id'], 'mountPoint': preview['volume']['mountPoint'],
                                 'path': preview['volume']['mountPoint'] + '/docker'}, 'docker-migrate')
        after = m.api('docker/')
        check('original owner verifies active independent Docker binding', after['ready'] and after['handoff']['phase'] == 'active' and after['runtime']['path'] == preview['volume']['mountPoint'] + '/docker' and after['runtime']['containers'] == 0)
        for file in [sentinel, after['runtime']['path'] + '/qs-rootqual-preserved']:
            assert m.remote('sha256sum ' + shlex.quote(file)).split()[0] == r['sentinelBefore']
            assert m.remote('stat -c %a ' + shlex.quote(file)).strip() == '640'
        check('original and target sentinel bytes and mode retained by migration', True)
        r['dockerAfter'] = after
        root = m.api('sandbox/')
        r['sandboxAfter'] = root
        check('base root eligibility is verified after owner releases its original bind', root['state'] == 'off' and root['readState'] == 'fresh' and root['current']['uuid'] == v['baseUuid'])
        r['status'] = 'passed-native-independent-data-preparation-only'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-root-preparation', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': r['storageApplyCount'], 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
