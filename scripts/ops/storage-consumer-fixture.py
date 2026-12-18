#!/usr/bin/env python3
"""Prepare a real Docker migration in a verified, new M5.3 package guest only."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import secrets
import re
import shlex
import subprocess
import time
import uuid


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'deployment', 'container-fixture', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--copied-registration-sha256', required=True,
                   help='exact historical lab registration retained in the immutable parent; archive only this new COW copy')
    a = p.parse_args()
    assert re.fullmatch('[a-f0-9]{64}', a.copied_registration_sha256)
    v, d, container = [json.loads(path.read_text()) for path in [a.started, a.deployment, a.container_fixture]]
    assert v['dmi'] == d['dmi'] == 'QS-M5-CONSUMER-20261203'
    assert v['round'] in [1, 2, 3] or v['round'] == 4 and v.get('additionalRoundAuthorization') == 'user-approved-P2-extra1-20261203'
    assert d['status'] == 'passed-new-consumer-SDK-package-install-only'
    assert d['sshPort'] == v['sshPort'] and d['webPort'] == v['webPort']
    archive = Path(container['archive'])
    assert archive.is_file() and not archive.is_symlink()
    assert hashlib.file_digest(archive.open('rb'), 'sha256').hexdigest() == container['archiveSHA256']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    assert 'http://127.0.0.1:' + str(v['webPort']) + '/' in a.private_helper.read_text()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], d['bootId']]
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    fence()
    historical_path = '/etc/quickstart/storage/docker.json'
    assert m.remote('sha256sum ' + historical_path).split()[0] == a.copied_registration_sha256
    historical_mode = m.remote('stat -c %u:%a:%F ' + historical_path).strip()
    assert historical_mode in ['0:600:regular file', '0:644:regular file']
    inventory = m.api('inventory/?refresh=1')
    for label in ['batch', 'ui']:
        disk = next(r for r in inventory['resources'] if r['id'] == d[label + 'Disk']['id'])
        assert disk['identity'] == d[label + 'Disk']['identity'] and not disk['protected'] and not disk['readOnly']
        assert not disk.get('partitionTable') and not disk.get('filesystem')
        assert not any(r['kind'] == 'partition' and disk['id'] in r['parents'] for r in inventory['resources'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'preparing-new-owned-consumer-fixture', 'bootId': d['bootId'],
         'runID': 'm5-consumer-generic-' + secrets.token_hex(8), 'tasks': [], 'storageApplyCount': 0,
         'sourceID': d['batchDisk']['id'], 'sourceIdentity': 'serial:' + v['batchSerial'],
         'fixtureLayoutRequests': 0, 'fixtureFormatRequests': 0, 'serviceStopped': False}
    r['copiedHistoricalRegistrationSHA256'] = a.copied_registration_sha256
    r['copiedHistoricalRegistrationMode'] = historical_mode

    def save():
        (a.out / 'fixture.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def apply(draft, label):
        fence()
        key = hashlib.sha256(('m5-consumer-' + d['bootId'] + '-' + label).encode()).hexdigest()[:32]
        assert m.api('task-by-key/?key=' + key)['state'] == 'not-found', 'preserve previously accepted task'
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api('lvm/plans/', {'operations': [draft]})
                break
            except RuntimeError as exc:
                if not str(exc).startswith('STORAGE_BUSY:') or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        op = preview['plan']['request']['parameters']['operations'][0]
        assert op['kind'] == draft['kind'] and preview['plan']['request']['action'] == 'system-lvm'
        assert (op['source'] if label == 'pool' else op['target'])['id'] == draft['resourceId']
        fence()
        r['submission'] = {'key': key, 'kind': draft['kind'], 'state': 'acceptance-unknown-query-only'}
        r['storageApplyCount'] += 1
        save()
        try:
            task = m.api('layout/apply/', {'plan': preview['plan'], 'idempotencyKey': key,
                         'confirmation': preview['confirmation'], 'acknowledged': True})
        except RuntimeError:
            original = m.api('task-by-key/?key=' + key)
            assert original['state'] == 'found', 'unknown acceptance: stop without repeating apply'
            task = original['task']
        r['submission'].update(state='accepted', taskID=task['id'])
        save()
        for _ in range(180):
            task = m.api('task/?id=' + task['id'])
            if task['state'] not in ['queued', 'running']:
                break
            time.sleep(1)
        r['tasks'].append({'id': task['id'], 'state': task['state'], 'steps': task['steps'], 'error': task.get('error', '')})
        save()
        assert task['state'] == 'succeeded', task.get('error')
        return preview, task

    save()
    try:
        _, pool_task = apply({'kind': 'create-system-pool', 'resourceId': r['sourceID']}, 'pool')
        pool_id = pool_task['plan']['request']['parameters']['operations'][0]['pool']['id']
        registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
        pool = next(p for p in registry['pools'] if p['id'] == pool_id)
        assert pool['state'] == 'ready' and pool['source']['key'] == r['sourceIdentity']
        r['pool'] = pool
        preview, task = apply({'kind': 'create-system-volume', 'resourceId': 'lv:' + pool['poolUUID'],
                              'purpose': 'generic', 'bytes': '1073741824', 'name': 'M5.3 Docker 迁移目标',
                              'initialization': 'mount'}, 'target')
        snapshot = m.api('inventory/?refresh=1')
        lv = next(x for x in snapshot['resources'] if x['kind'] == 'lv' and x.get('details', {}).get('systemVolumeID') == preview['volume']['id'])
        fs = next(x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['parents'] == [lv['id']])
        assert lv['details']['systemVolumePurpose'] == 'generic' and fs['filesystem'] == 'ext4'
        assert fs['identity']['uuid'] == preview['volume']['fsUUID'] and fs['mounts'] == [preview['volume']['mountPoint']]
        target = {'status': 'passed', 'poolID': pool_id, 'volume': preview['volume'], 'resourceID': lv['id'],
                  'filesystemID': fs['id'], 'actualLVUUID': lv['identity']['uuid'], 'task': r['tasks'][-1]}
        (a.out / 'target.json').write_text(json.dumps(target, ensure_ascii=False, indent=2) + '\n')
        fence()
        disk = d['uiDisk']['currentPath']
        assert disk in ['/dev/nvme0n1', '/dev/nvme1n1']
        assert m.remote('cat /sys/class/block/' + disk.removeprefix('/dev/') + '/device/serial').strip() == v['uiSerial']
        source_uuid = str(uuid.uuid4())
        mount = '/mnt/qs-m5-consumer-source-r' + str(v['round'])
        assert m.remote('test ! -e ' + mount + ' && ! pidof dockerd && echo clear').strip() == 'clear'
        m.remote('/etc/init.d/quickstart stop')
        r['serviceStopped'] = True
        save()
        section = 'fstab.qs_m5_consumer_source'
        commands = ['set -eu', 'uci set ' + section + '=mount']
        for k, value in {'uuid': source_uuid, 'target': mount, 'fstype': 'ext4', 'enabled': '0', 'options': 'rw,noatime'}.items():
            commands.append('uci set ' + section + '.' + k + '=' + shlex.quote(value))
        commands.append('uci commit fstab')
        m.remote('\n'.join(commands))
        fence()
        r['fixtureLayoutRequests'] = 1
        save()
        m.remote('set -eu\nparted --script ' + disk + ' mklabel gpt\nparted --script --align none ' + disk + ' unit s mkpart primary ext4 8192s 2105343s')
        fence()
        r['fixtureFormatRequests'] = 1
        save()
        part = disk + 'p1'
        m.remote('set -eu\nmkfs.ext4 -F -b 4096 -U ' + source_uuid + ' -E nodiscard,lazy_itable_init=1 ' + part + '\nmkdir ' + mount + '\nmount -t ext4 -o rw,noatime ' + part + ' ' + mount + '\nuci set ' + section + '.enabled=1\nuci commit fstab')
        assert 'UUID="' + source_uuid + '"' in m.remote('block info ' + part)
        m.remote('/etc/init.d/quickstart start')
        r['serviceStopped'] = False
        save()
        fence()
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        dest = '/tmp/qs-m5-consumer-rootfs.tar'
        subprocess.run([*scp, str(archive), 'root@127.0.0.1:' + dest], capture_output=True, check=True)
        assert m.remote('sha256sum ' + dest).split()[0] == container['archiveSHA256']
        r['dockerConfigBefore'] = m.remote('sha256sum /etc/config/dockerd /etc/init.d/dockerd')
        r['dockerSourcePath'] = mount + '/docker'
        m.remote('set -eu\nuci set dockerd.globals.data_root=' + r['dockerSourcePath'] + '\nuci commit dockerd\n/etc/init.d/dockerd enable\n/etc/init.d/dockerd start')
        deadline = time.monotonic() + 120
        while True:
            try:
                info = json.loads(m.remote("docker info --format '{{json .}}'"))
                break
            except RuntimeError:
                assert time.monotonic() < deadline, 'native dockerd startup deadline'
                fence()
                time.sleep(2)
        assert info['DockerRootDir'] == r['dockerSourcePath'] and info['Driver'] == 'overlay2' and info['Containers'] == 0
        r['nativeSecurityOptions'] = info['SecurityOptions']
        assert any('name=seccomp' in option for option in r['nativeSecurityOptions']), 'keep native seccomp security'
        m.remote("docker import --change 'ENTRYPOINT [\"/qs-fixture\"]' " + dest + ' quickstart-m5-consumer:20261203')
        r['containerID'] = m.remote('docker create --name qs-m3-evidence --network none --restart always --env QS_M3_FIXTURE=owned-test-container --env QS_M4_KEEP_RUNNING=owned-test-container quickstart-m5-consumer:20261203').strip()
        r['continuousContainer'] = True
        m.remote('docker start qs-m3-evidence')
        deadline = time.monotonic() + 30
        while 'QS_M3_DOCKER_FIXTURE_OK' not in m.remote('docker logs --tail 2 qs-m3-evidence'):
            assert time.monotonic() < deadline, 'native self-verifying container readiness deadline'
            time.sleep(1)
        r['containerVerification'] = m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-m3-evidence /qs-fixture')
        assert 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in r['containerVerification']
        fence()
        current = m.api('inventory/?refresh=1')
        source_fs = next(x for x in current['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == source_uuid)
        assert source_fs['mounts'] == [mount]
        # First prove the product refuses the incompatible historical record. The
        # following archive initializes a new disposable fixture, never a UI
        # bypass or a migration of the unavailable historical lab volume.
        status = m.api('docker/')
        assert not status['canPlan'] and status['reason'].startswith('DOCKER_REGISTRATION_INVALID:')
        assert status['handoff']['phase'] == 'active'
        assert status['handoff']['parameters']['target']['uuid'] not in [x['identity'].get('uuid') for x in current['resources'] if x['kind'] == 'filesystem']
        r['historicalRegistrationRejectedBeforeFixtureInitialization'] = status['reason']
        fence()
        m.remote('/etc/init.d/quickstart stop')
        r['serviceStopped'] = True
        save()
        backup = '/etc/quickstart/storage/m5-consumer-fixture-r' + str(v['round'])
        assert m.remote('sha256sum ' + historical_path).split()[0] == a.copied_registration_sha256
        m.remote('set -eu\numask 077\nmkdir ' + backup + '\nmv ' + historical_path + ' ' + backup + '/docker.before.json')
        assert m.remote('sha256sum ' + backup + '/docker.before.json').split()[0] == a.copied_registration_sha256
        assert m.remote('stat -c %u:%a:%F ' + backup + '/docker.before.json').strip() == historical_mode
        r['copiedHistoricalRegistrationArchive'] = backup + '/docker.before.json'
        m.remote('/etc/init.d/quickstart start')
        r['serviceStopped'] = False
        save()
        deadline = time.monotonic() + 60
        while True:
            try:
                status = m.api('docker/')
                break
            except RuntimeError:
                assert time.monotonic() < deadline
                time.sleep(2)
        assert status['canPlan'] and status['handoff'] is None and status['runtime']['path'] == r['dockerSourcePath']
        r.update(status='passed-new-consumer-fixture-ready-not-migration-acceptance', dockerSourceUUID=source_uuid,
                 dockerSourcePartition=part, dockerSourceFilesystemID=source_fs['id'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-new-consumer-fixture-and-original-tasks', error=str(exc))
        save()
        raise
    finally:
        if r['serviceStopped']:
            fence()
            m.remote('/etc/init.d/quickstart start')
            r['serviceStopped'] = False
            save()
    print(json.dumps({'status': r['status'], 'storageApplyCount': r['storageApplyCount'], 'tasks': len(r['tasks'])}))


if __name__ == '__main__':
    main()
