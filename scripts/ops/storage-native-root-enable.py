#!/usr/bin/env python3
"""Create one owned raw LV and submit one existing sandbox enable operation."""
import argparse
from storage_native_readiness import native_fixture
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'base-evidence', 'prepared', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--prepare-only', action='store_true', help='manual UI owns the one final enable request')
    a = p.parse_args()
    v, b, prepared = [json.loads(path.read_text()) for path in [a.started, a.base_evidence, a.prepared]]
    native_fixture(v)
    assert not a.prepare_only or v.get('deploymentKind') == 'manual-payload'
    assert v['dmi'] == b['dmi'] == prepared['dmi']
    assert b['status'] == 'passed-new-immutable-native-base-boot-only' and prepared['status'] == 'passed-native-independent-data-preparation-only'
    assert b['bootId'] == prepared['bootId']
    assert a.private_submission.is_absolute() and a.private_submission.parent == Path('/tmp')
    assert not a.private_submission.exists() and not a.private_submission.is_symlink(), 'retain the original key and task; never repeat enable'
    archive = WORK / 'm5-consumer-fixture-20261203/rootfs.tar'
    assert archive.is_file() and not archive.is_symlink()
    assert hashlib.file_digest(archive.open('rb'), 'sha256').hexdigest() == '7799891d9013b6d54fd687142925b7b7642eef1f94b12ec296ee61cfbad4a8b4'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'new-native-root-enable-pending', 'dmi': v['dmi'], 'beforeBootId': b['bootId'],
         'checks': [], 'tasks': [], 'rootEnableApplyCount': 0, 'lvmApplyCount': 0, 'manualRebootRequests': 0,
         'rootRuntimeQualified': False, 'baseUuid': v['baseUuid'], 'firmwareId': v['firmwareId']}
    private = {}
    fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    private_file = os.fdopen(fd, 'w')

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def private_save():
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
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], b['bootId']]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip() == 'absent'

    def apply(route, preview, label):
        fence()
        key = secrets.token_hex(16)
        private[label] = {'key': key, 'plan': preview, 'state': 'acceptance-unknown-query-only'}
        private_save()
        r['status'] = 'acceptance-unknown-query-only'
        r['rootEnableApplyCount' if label == 'root-enable' else 'lvmApplyCount'] += 1
        save()
        try:
            task = m.api(route, {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; preserve and query only'
            task = found['task']
        private[label].update(taskID=task['id'], state='accepted')
        private_save()
        r['tasks'].append({'id': task['id'], 'state': task['state'], 'label': label})
        save()
        return task

    try:
        fence()
        status = m.api('sandbox/')
        check('exact verified base is off without root association', status['state'] == 'off' and status['current']['uuid'] == v['baseUuid'])
        docker = m.api('docker/')
        check('Docker remains ready on independent generic filesystem', docker['ready'] and docker['runtime']['path'] == prepared['dockerAfter']['runtime']['path'])
        assert m.remote('docker ps -aq').strip() == ''
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        tar = '/tmp/qs-native-root-container.tar'
        subprocess.run([*scp, str(archive), 'root@127.0.0.1:' + tar], check=True, capture_output=True)
        assert m.remote('sha256sum ' + tar).split()[0] == hashlib.file_digest(archive.open('rb'), 'sha256').hexdigest()
        image = m.remote('docker import ' + tar + ' quickstart-rootqual:20261203').strip()
        assert image.startswith('sha256:')
        container = m.remote('docker run -d --name qs-rootqual-evidence --restart always --network none --env QS_M3_FIXTURE=owned-test-container --env QS_M4_KEEP_RUNNING=owned-test-container quickstart-rootqual:20261203 /qs-fixture').strip()
        assert len(container) == 64
        verified = m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture')
        check('real independent container verifies bytes hardlinks symlink and xattr before root enable', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in verified)
        r['containerID'], r['imageID'] = container, image
        info = json.loads(m.remote("docker info --format '{{json .}}'"))
        check('native Docker retains security and exact external data-root', info['DockerRootDir'] == prepared['dockerAfter']['runtime']['path'] and any('name=seccomp' in item for item in info['SecurityOptions']))
        r['dockerDataRoot'] = info['DockerRootDir']
        anchor = '/root/qs-native-root-anchor'
        fence()
        m.remote('set -eu\ntest ! -e ' + anchor + '\nprintf %s qs-native-root-owned-anchor > ' + anchor + '\nchmod 640 ' + anchor + '\nln ' + anchor + ' ' + anchor + '.hard')
        r['anchorBefore'] = {'sha256': m.remote('sha256sum ' + anchor).split()[0], 'attributes': m.remote('stat -c %a:%u:%g:%h ' + anchor).strip()}
        preview = m.api('lvm/plans/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + prepared['pool']['poolUUID'],
                                                    'purpose': 'generic', 'name': 'Q3 系统沙箱', 'bytes': '4294967296', 'initialization': 'raw'}]})
        task = apply('layout/apply/', preview, 'raw-root-volume')
        deadline = time.monotonic() + 120
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'raw LV task only; never repeat apply'
            time.sleep(1)
            task = m.api('task/?id=' + task['id'])
        r['tasks'][-1]['state'] = task['state']
        assert task['state'] == 'succeeded', task.get('error')
        registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
        volume = next(x for x in registry['volumes'] if x['id'] == preview['volume']['id'])
        r['rootVolume'] = volume
        r['pool'] = prepared['pool']
        snap = m.api('inventory/?refresh=1')
        lv = next(x for x in snap['resources'] if x['id'] == 'lv:' + volume['uuid'])
        check('trusted new raw generic root LV remains without any filesystem', volume['initialization'] == 'raw' and volume['state'] == 'ready' and not lv.get('filesystem') and not lv['mounts'] and not lv['protected'])
        if a.prepare_only:
            other = m.api('lvm/plans/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + prepared['pool']['poolUUID'],
                                                       'purpose': 'generic', 'name': '手动备用空白卷', 'bytes': '134217728', 'initialization': 'raw'}]})
            task = apply('layout/apply/', other, 'other-raw-volume')
            deadline = time.monotonic() + 120
            while task['state'] in ['queued', 'running']:
                assert time.monotonic() < deadline, 'only original raw task query'
                time.sleep(1)
                task = m.api('task/?id=' + task['id'])
            assert task['state'] == 'succeeded', task.get('error')
            r['tasks'][-1]['state'] = task['state']
            actual_registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
            r['otherVolume'] = next(v for v in actual_registry['volumes'] if v['id'] == other['volume']['id'])
            r['controlBefore'] = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json')
            r['containerBefore'] = json.loads(m.remote("docker inspect --format '{{json .State}}' qs-rootqual-evidence"))
            r['status'] = 'prepared-manual-UI-root-enable-fixture'
            save()
            print(json.dumps({'status': r['status'], 'rootEnableApplyCount': 0, 'lvmApplyCount': r['lvmApplyCount']}))
            return
        fence()
        preview = m.api('sandbox/plans/', {'kind': 'enable', 'resourceId': lv['id']})
        parameters = preview['plan']['request']['parameters']
        check('original sandbox preflight binds exact blank LV base firmware and original boot', preview['kind'] == 'enable' and preview['willFormat'] and parameters['allowFormat'] and parameters['volume'] == volume and parameters['pool']['id'] == prepared['pool']['id'] and parameters['baseUuid'] == v['baseUuid'] and parameters['firmwareId'] == v['firmwareId'] and parameters['beforeBootId'] == b['bootId'])
        r['controlBefore'] = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json')
        r['containerBefore'] = json.loads(m.remote("docker inspect --format '{{json .State}}' qs-rootqual-evidence"))
        task = apply('sandbox/apply/', preview, 'root-enable')
        r.update(status='accepted-awaiting-real-root-boot-query-only', rootTaskID=task['id'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-root-enable', error=str(exc))
        save()
        raise
    finally:
        private_file.close()
    print(json.dumps({'status': r['status'], 'rootEnableApplyCount': r['rootEnableApplyCount'], 'rootTaskID': r['rootTaskID']}))


if __name__ == '__main__':
    main()
