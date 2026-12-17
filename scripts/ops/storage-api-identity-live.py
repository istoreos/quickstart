#!/usr/bin/env python3
"""Native acceptance for the authorized anonymous 30.7 data disks only."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import time
import urllib.request

# Revalidated after the recorded normal reboot, not an old-plan replay.
BOOT = 'c32b39b6-bba2-4e52-b2ee-7f2b0f2c5c16'
OUT = Path('docs/product/storage-production-20261130/device-identity-20261205')


class Gate:
    def __init__(self, phase, number):
        self.out = OUT / (phase + '-r' + str(number))
        self.out.mkdir(exist_ok=False)
        self.private_path = Path('/tmp/qs-device-identity-' + phase + '-r' + str(number) + '-private.json')
        fd = os.open(self.private_path, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
        os.close(fd)
        self.private = {'receipts': {}}
        spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
        self.m = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.m)
        self.r = {'status': 'running', 'phase': phase, 'round': number, 'bootId': BOOT, 'tasks': [], 'checks': [], 'newSubmissions': 0, 'sameKeyPosts': 0, 'systemReboots': 0}
        self.fence()
        self.m.create(BOOT)
        self.protected = self.remote('sha256sum /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd; blkid /dev/sda1 /dev/sda2 /dev/sda3 /dev/sdd')
        self.old_tasks = self.remote('sha256sum /etc/quickstart/storage/tasks/*.json')
        self.private['protectedBefore'] = self.protected
        self.private['tasksBefore'] = self.old_tasks
        self.private['fstabBefore'] = self.remote('uci -q show fstab')
        self.save()

    def remote(self, command):
        return self.m.remote(command)

    def api(self, endpoint, body=None):
        return self.m.api(endpoint, body)

    def save(self):
        fd = os.open(self.private_path, os.O_WRONLY | os.O_TRUNC | os.O_NOFOLLOW)
        with os.fdopen(fd, 'w') as stream:
            json.dump(self.private, stream)
            stream.flush()
            os.fsync(stream.fileno())
        (self.out / 'review.json').write_text(json.dumps(self.r, ensure_ascii=False, indent=2) + '\n')

    def check(self, name, value):
        assert value, name
        self.r['checks'].append(name)
        self.save()

    def fence(self):
        assert self.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        memory = self.remote("awk '/MemAvailable:/ {print $2}' /proc/meminfo").strip()
        assert int(memory) >= 768 * 1024, 'reserve VM memory; stop heavy work'

    def snapshot(self):
        return self.api('inventory/?refresh=1')

    def disk(self, path='/dev/sdc'):
        self.fence()
        disk = next(x for x in self.snapshot()['resources'] if x['kind'] == 'disk' and x['currentPath'] == path)
        sequence = {'/dev/sdb': '10', '/dev/sdc': '11'}[path]
        assert disk['capacity']['blockBytes'] == '17179869184' and not disk['protected'] and not disk['readOnly']
        identity = disk['identity']
        assert identity['scope'] == 'boot' and identity['bootId'] == BOOT and identity['diskSequence'] == sequence
        assert identity['reliable'] and not identity.get('serial') and not identity.get('wwn')
        return disk

    def submit(self, label, route, preview, *, key=None, expect="succeeded"):
        self.fence()
        assert label not in self.private['receipts']
        key = key or secrets.token_hex(16)
        assert len(key) == 32 and all(c in '0123456789abcdef' for c in key), 'invalid original receipt'
        body = {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True}
        self.private['receipts'][label] = {'body': body, 'route': route, 'acceptance': 'unknown-query-original-key-only'}
        self.r['newSubmissions'] += 1
        self.save()
        try:
            task = self.api(route, body)
        except Exception as error:
            self.private['receipts'][label]['transportError'] = type(error).__name__ + ': ' + str(error)
            found = self.api('task-by-key/?key=' + key)
            self.private['receipts'][label]['lookupState'] = found['state']
            if found['state'] != 'found':
                self.private['receipts'][label]['acceptance'] = 'rejected-before-admission' if isinstance(error, RuntimeError) and str(error).startswith('STORAGE_BUSY:') else 'unknown-query-original-key-only'
                self.save()
                raise RuntimeError(label + ': original acceptance unresolved; no retry')
            task = found['task']
        self.private['receipts'][label].update(acceptance='found', taskId=task['id'])
        self.save()
        deadline = time.monotonic() + 300
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'query original task only; no new submit'
            time.sleep(1)
            task = self.api('task/?id=' + task['id'])
        self.r['tasks'].append({'label': label, 'id': task['id'], 'state': task['state'], 'error': task.get('error', ''),
                               'steps': [{'name': s['name'], 'state': s['state'], 'error': s.get('error', '')} for s in task['steps']]})
        self.save()
        assert expect in ['succeeded', 'failed'] and task['state'] == expect, label + ': ' + json.dumps(self.r['tasks'][-1], ensure_ascii=False)
        before = self.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json')
        self.r['sameKeyPosts'] += 1
        same = self.api(route, body)
        found = self.api('task-by-key/?key=' + key)
        self.check(label + ': exact original task/key/terminal bytes on repeat', same['id'] == task['id'] and same['state'] == task['state'] and found['state'] == 'found' and found['task']['id'] == task['id'] and self.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json') == before)
        return task

    def ordinary(self, label, kind, resource, mount=''):
        preview = self.api('plans/', {'operations': [{'kind': kind, 'resourceId': resource['id'], 'mountPoint': mount}]})
        return self.submit(label, 'plans/apply/', preview)

    def legacy(self, label, action, body):
        approval = self.api('raid/prepare/', {'action': action, 'body': body})
        key = secrets.token_hex(16)
        self.private['receipts'][label] = {'key': key, 'action': action, 'body': body, 'ticket': approval['ticket'], 'acceptance': 'unknown-query-original-key-only'}
        self.r['newSubmissions'] += 1
        self.save()

        def request():
            session = json.loads(self.m.SESSION.read_text())
            req = urllib.request.Request('http://192.168.30.7/cgi-bin/luci/istore/' + action + '/', data=json.dumps(body).encode(),
                  headers={'Content-Type': 'application/json', 'Cookie': 'sysauth_http=' + session['sid'],
                           'Authorization': 'QuickStart-Storage ' + key + '.' + approval['ticket']})
            with urllib.request.urlopen(req, timeout=180) as response:
                value = json.load(response)
            assert value.get('success', 0) == 0, value.get('error')
            return value

        try:
            request()
        except Exception:
            found = self.api('task-by-key/?key=' + key)
            if found['state'] != 'found':
                raise RuntimeError(label + ': original RAID acceptance unresolved; never reformat sources')
        found = self.api('task-by-key/?key=' + key)
        assert found['state'] == 'found'
        task = found['task']
        deadline = time.monotonic() + 300
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline
            time.sleep(1)
            task = self.api('task/?id=' + task['id'])
        self.private['receipts'][label].update(acceptance='found', taskId=task['id'])
        self.r['tasks'].append({'label': label, 'id': task['id'], 'state': task['state'], 'error': task.get('error', ''), 'steps': task['steps']})
        self.save()
        assert task['state'] == 'succeeded', label + ': ' + json.dumps(self.r['tasks'][-1], ensure_ascii=False)
        before = self.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json')
        self.r['sameKeyPosts'] += 1
        request()
        self.check(label + ': legacy CGI repeat retains original task bytes', self.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json') == before)
        return task

    def finish(self):
        self.check('system/boot/runtime disk UUIDs and network/Docker configuration unchanged', self.remote('sha256sum /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd; blkid /dev/sda1 /dev/sda2 /dev/sda3 /dev/sdd') == self.protected)
        for line in self.old_tasks.splitlines():
            digest, path = line.split()
            assert self.remote('sha256sum ' + path).split()[0] == digest
        self.check('all preexisting task bytes retained', True)
        self.r['status'] = 'passed-native-anonymous-' + self.r['phase']
        self.save()


def gpt(g):
    disk = g.disk()
    assert not disk.get('filesystem') and not disk.get('partitionTable') and not disk['mounts']

    def parts():
        snapshot = g.snapshot()
        return sorted([x for x in snapshot['resources'] if x['kind'] == 'partition' and disk['id'] in x['parents']], key=lambda x: int(x['details']['partitionNumber']))

    def fs(part):
        return next(x for x in g.snapshot()['resources'] if x['kind'] == 'filesystem' and x['parents'] == [part['id']])

    def layout(label, drafts, scope=None):
        ready = g.api('editor/inspect/', {'diskId': disk['id'], **({'rangeId': scope} if scope else {})})
        assert ready.get('ready') and not ready.get('unmount')
        preview = g.api('editor/plans/', {'ready': ready['ready'], 'operations': drafts})
        # No table writes before final apply.
        now = g.remote('dd if=/dev/sdc bs=512 count=34 2>/dev/null | sha256sum')
        assert now == boundary[0]
        g.submit(label, 'layout/apply/', preview)
        boundary[0] = g.remote('dd if=/dev/sdc bs=512 count=34 2>/dev/null | sha256sum')
        return preview

    boundary = [g.remote('dd if=/dev/sdc bs=512 count=34 2>/dev/null | sha256sum')]
    creation = layout('create-two', [{'id': 'a', 'kind': 'create', 'startSector': '8192', 'bytes': '33554432', 'alignmentMiB': 4, 'noMount': True, 'partitionName': 'API 无序列号 A'}, {'id': 'b', 'kind': 'create', 'startSector': '73728', 'bytes': '67108864', 'alignmentMiB': 4, 'noMount': True, 'partitionName': 'API 无序列号 B'}])
    a, b = parts()
    g.check('two native GPT partitions and EXT4 UUIDs match signed aligned plan', len(creation['operations']) == 2 and all(int(x['extent']['startSector']) * 512 % (4 * 1024 * 1024) == 0 and fs(x)['identity']['uuid'] == op['fsUUID'] for x, op in zip([a, b], creation['operations'])))
    mount = g.api('editor/mount-point/', {'resourceId': a['id']})['mountPoint']
    assert mount.startswith('/mnt/')
    g.ordinary('mount-a', 'mount-existing-ext4', a, mount)
    sentinel = mount + '/qs-device-identity-sentinel'
    q = shlex.quote
    g.remote('set -eu\ntest ! -e ' + q(sentinel) + '\nprintf %s qs-native-anonymous-gpt > ' + q(sentinel) + '\nln ' + q(sentinel) + ' ' + q(sentinel + '.link') + '\nsync')
    expected = hashlib.sha256(b'qs-native-anonymous-gpt').hexdigest()
    inode = g.remote('stat -c %i:%h ' + q(sentinel)).strip()
    a_uuid, old_b = fs(a)['identity']['uuid'], fs(b)['identity']['uuid']
    replacement = layout('replace-b', [{'id': 'delete-b', 'kind': 'delete', 'resourceId': b['id']}, {'id': 'b2', 'kind': 'create', 'startSector': b['extent']['startSector'], 'bytes': b['capacity']['blockBytes'], 'alignmentMiB': 4, 'noMount': True, 'partitionName': 'API 无序列号 B2'}], b['id'])
    a, b = parts()
    g.check('second format changes only B UUID; mounted A file/hardlink/UUID retained', fs(b)['identity']['uuid'] != old_b and fs(a)['identity']['uuid'] == a_uuid and g.remote('sha256sum ' + q(sentinel)).split()[0] == expected and g.remote('stat -c %i:%h ' + q(sentinel)).strip() == inode)
    g.r['filesystems'] = {'aUUID': a_uuid, 'oldBUUID': old_b, 'newBUUID': fs(b)['identity']['uuid'], 'sentinelSHA256': expected, 'replacementOperations': len(replacement['operations'])}
    g.ordinary('unmount-a', 'unmount', a)
    assert not fs(a)['mounts']
    layout('delete-two', [{'id': 'delete-a', 'kind': 'delete', 'resourceId': a['id']}, {'id': 'delete-b2', 'kind': 'delete', 'resourceId': b['id']}])
    g.check('actual unmount precedes final removal; kernel contains no remaining test partitions', parts() == [])
    g.finish()


def raid(g):
    a, b = g.disk('/dev/sdb'), g.disk('/dev/sdc')
    assert not [x for x in g.snapshot()['resources'] if x['kind'] == 'md']
    # Finish all unmounts before destructive preparation. The old data disk was
    # explicitly authorized for erasure; its UUID mount record is retired by
    # the original ordinary workflow, never by a test-only UCI rewrite.
    if a['mounts']:
        assert a['mounts'] == ['/mnt/vio4-0']
        g.ordinary('unmount-original-sdb', 'unmount', a)
    stage = '/mnt/qs-api-identity-raid-stage'
    g.ordinary('prepare-authorized-sdb', 'prepare-ext4-disk', g.disk('/dev/sdb'), stage)
    a = g.disk('/dev/sdb')
    part = next(x for x in g.snapshot()['resources'] if x['kind'] == 'partition' and a['id'] in x['parents'])
    g.ordinary('unmount-stage', 'unmount', part)
    ready = g.api('editor/inspect/', {'diskId': a['id']})
    assert ready.get('ready') and not ready.get('unmount')
    remove = g.api('editor/plans/', {'ready': ready['ready'], 'operations': [{'id': 'remove-stage', 'kind': 'delete', 'resourceId': part['id']}]})
    g.submit('remove-stage-partition', 'layout/apply/', remove)
    g.check('both anonymous disks unmounted and all original sdb UUID mount references retired through production workflow', not g.disk('/dev/sdb')['mounts'] and not g.disk('/dev/sdc')['mounts'])
    g.private['raidSpeedMaxBefore'] = g.remote('cat /proc/sys/dev/raid/speed_limit_max').strip()
    g.save()
    g.remote('echo 48000 > /proc/sys/dev/raid/speed_limit_max')
    g.r['raidSyncMaxKiBPerSecond'] = 48000
    created = g.legacy('create-raid1', 'raid/create', {'level': 'raid1', 'devicePaths': ['/dev/sdb', '/dev/sdc']})
    array = next(x for x in g.snapshot()['resources'] if x['kind'] == 'md')
    path = array['currentPath']
    assert path.startswith('/dev/md') and path[7:].isdigit()
    mount = array['mounts'][0]
    assert mount.startswith('/mnt/') and array['filesystem'] == 'ext4'
    members = [next(x for x in g.snapshot()['resources'] if x['id'] == value) for value in array['parents']]
    assert len(members) == 2 and all(x['identity']['scope'] == 'boot' and x['filesystem'] == 'linux_raid_member' for x in members)
    assert {next(x for x in g.snapshot()['resources'] if x['id'] == part['parents'][0])['currentPath'] for part in members} == {'/dev/sdb', '/dev/sdc'}
    sentinel = mount + '/qs-native-anonymous-raid'
    q = shlex.quote
    g.remote('set -eu\ntest ! -e ' + q(sentinel) + '\nprintf %s qs-native-raid1 > ' + q(sentinel) + '\nsync')
    g.check('native RAID1/EXT4 mount, exact anonymous members and file readback', g.remote('sha256sum ' + q(sentinel)).split()[0] == hashlib.sha256(b'qs-native-raid1').hexdigest())
    g.r['array'] = {'path': path, 'uuid': array['identity']['uuid'], 'filesystemUUID': array['details']['filesystemUUID'], 'mount': mount, 'members': [x['currentPath'] for x in members]}
    g.save()
    deadline = time.monotonic() + 1800
    while True:
        action = g.remote('cat /sys/class/block/' + path[5:] + '/md/sync_action').strip()
        if action == 'idle':
            break
        assert action in ['resync', 'recover'] and time.monotonic() < deadline, 'original RAID sync pending; never stop/clear a busy array'
        g.fence()
        g.r['syncProgress'] = g.remote('cat /sys/class/block/' + path[5:] + '/md/sync_completed').strip()
        g.save()
        time.sleep(10)
    g.check('normal RAID initialization reaches idle with both active members', g.remote('cat /sys/class/block/' + path[5:] + '/md/degraded').strip() == '0')
    g.legacy('delete-raid1', 'raid/delete', {'path': path, 'mountPath': mount, 'members': [x['currentPath'] for x in members]})
    g.check('original RAID delete really unmounts/stops/clears exact members', not [x for x in g.snapshot()['resources'] if x['kind'] == 'md'] and not [x for x in g.snapshot()['resources'] if x['filesystem'] == 'linux_raid_member'])
    g.remote('echo ' + g.private['raidSpeedMaxBefore'] + ' > /proc/sys/dev/raid/speed_limit_max')
    g.finish()


def lvm(g):
    if g.r['round'] == 2:
        return lvm_continue(g)
    disk = g.disk('/dev/sdc')
    snapshot = g.snapshot()
    assert not [x for x in snapshot['resources'] if x['kind'] in ['md', 'vg', 'lv', 'thin-pool']]
    part = next(x for x in snapshot['resources'] if x['kind'] == 'partition' and disk['id'] in x['parents'])
    assert not part.get('filesystem') and not part['mounts'] and part['identity']['scope'] == 'boot'
    for feature in ['lvm', 'thin', 'thin-check', 'thin-size']:
        assert next(x for x in snapshot['capabilities'] if x['feature'] == feature)['state'] == 'ready', feature

    def operation(label, draft):
        preview = g.api('lvm/plans/', {'operations': [draft]})
        task = g.submit(label, 'layout/apply/', preview)
        return preview, task

    pool_preview, pool_task = operation('create-system-pool', {'kind': 'create-system-pool', 'resourceId': part['id']})
    pool_id = pool_task['plan']['request']['parameters']['operations'][0]['pool']['id']
    registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
    pool = next(x for x in registry['pools'] if x['id'] == pool_id)
    g.r['pool'] = {k: pool[k] for k in ['id', 'pvUUID', 'vgUUID', 'poolUUID']}
    pool_resource = 'lv:' + pool['poolUUID']
    g.check('real PV/VG/thin-pool UUID/tag ownership verified on anonymous physical partition', pool['state'] == 'ready' and pool['source']['parentKey'].startswith('boot:'))
    preview, task = operation('create-raw-volume', {'kind': 'create-system-volume', 'resourceId': pool_resource, 'purpose': 'generic', 'name': '无序列号通用卷', 'bytes': '134217728', 'initialization': 'raw'})
    volume_id = preview['volume']['id']
    registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
    volume = next(x for x in registry['volumes'] if x['id'] == volume_id)
    resource_id = 'lv:' + volume['uuid']

    def lv():
        return next(x for x in g.snapshot()['resources'] if x['id'] == resource_id)

    def fs():
        return next(x for x in g.snapshot()['resources'] if x['kind'] == 'filesystem' and x['parents'] == [resource_id])

    g.check('raw generic LV created without a filesystem', not lv().get('filesystem') and not lv()['mounts'])
    operation('format-existing-raw-volume', {'kind': 'initialize-system-volume', 'resourceId': resource_id, 'initialization': 'format'})
    expected_uuid = fs()['identity']['uuid']
    assert expected_uuid == volume['fsUUID'] and not fs()['mounts']
    mount = '/mnt/qs-native-identity-volume'
    operation('mount-generic-volume', {'kind': 'mount-system-volume', 'resourceId': resource_id, 'mountPoint': mount})
    assert fs()['mounts'] == [mount]
    sentinel = mount + '/qs-native-lvm-sentinel'
    q = shlex.quote
    g.remote('set -eu\ntest ! -e ' + q(sentinel) + '\nprintf %s qs-native-anonymous-lvm > ' + q(sentinel) + '\nln ' + q(sentinel) + ' ' + q(sentinel + '.link') + '\nsync')
    digest = hashlib.sha256(b'qs-native-anonymous-lvm').hexdigest()
    inode = g.remote('stat -c %i:%h ' + q(sentinel)).strip()
    operation('grow-mounted-volume', {'kind': 'grow-system-volume', 'resourceId': resource_id, 'bytes': '268435456'})
    g.check('LV/EXT4 grow separately verified; UUID/file/hardlink preserved', lv()['capacity']['blockBytes'] == '268435456' and fs()['capacity']['filesystemBytes'] == '268435456' and fs()['identity']['uuid'] == expected_uuid and g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and g.remote('stat -c %i:%h ' + q(sentinel)).strip() == inode)
    operation('unmount-generic-volume', {'kind': 'unmount-system-volume', 'resourceId': resource_id})
    assert not fs()['mounts']
    operation('remount-generic-volume', {'kind': 'mount-system-volume', 'resourceId': resource_id, 'mountPoint': mount})
    g.check('generic remount keeps existing EXT4 UUID and content without another format', fs()['identity']['uuid'] == expected_uuid and g.remote('sha256sum ' + q(sentinel)).split()[0] == digest)
    operation('final-unmount-generic-volume', {'kind': 'unmount-system-volume', 'resourceId': resource_id})
    assert not fs()['mounts']
    operation('delete-generic-volume', {'kind': 'delete-system-volume', 'resourceId': resource_id})
    g.check('explicit unmount precedes native LV removal; original pool retained', not [x for x in g.snapshot()['resources'] if x['id'] == resource_id] and next(x for x in g.snapshot()['resources'] if x['id'] == pool_resource)['owner'] == 'system')
    g.r['retainedPool'] = True
    g.r['deletedVolume'] = {'uuid': volume['uuid'], 'filesystemUUID': expected_uuid, 'sentinelSHA256': digest}
    g.finish()


def lvm_continue(g):
    prior = json.loads((OUT / 'lvm-r1/review.json').read_text())
    assert prior['tasks'][-1]['label'] == 'grow-mounted-volume' and prior['tasks'][-1]['state'] == 'failed'
    registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
    assert len(registry['pools']) == len(registry['volumes']) == 1
    pool, volume = registry['pools'][0], registry['volumes'][0]
    assert pool['id'] == prior['pool']['id'] and volume['state'] == 'growing'
    assert volume['uuid'] == 'afN0DX-1n1K-9lSe-GSsf-BTOj-uQp0-Ggz3zs'
    resource_id, mount = 'lv:' + volume['uuid'], volume['mountPoint']
    sentinel = mount + '/qs-native-lvm-sentinel'
    digest = hashlib.sha256(b'qs-native-anonymous-lvm').hexdigest()
    q = shlex.quote

    def facts():
        resources = g.snapshot()['resources']
        lv = next(x for x in resources if x['id'] == resource_id)
        fs = next(x for x in resources if x['kind'] == 'filesystem' and x['parents'] == [resource_id])
        return lv, fs

    def content():
        return g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and g.remote('stat -c %i:%h ' + q(sentinel)).strip() == '13:2'

    def operation(label, draft):
        preview = g.api('lvm/plans/', {'operations': [draft]})
        return g.submit(label, 'layout/apply/', preview)

    lv, fs = facts()
    g.check('partial grow keeps original mounted EXT4/file/UUID: LV 256MiB, filesystem 128MiB', lv['capacity']['blockBytes'] == '268435456' and fs['capacity']['filesystemBytes'] == '134217728' and fs['identity']['uuid'] == volume['fsUUID'] and fs['mounts'] == [mount] and content())
    failed_id = prior['tasks'][-1]['id']
    failed_before = g.remote('sha256sum /etc/quickstart/storage/tasks/' + failed_id + '.json')
    operation('finish-only-filesystem-grow', {'kind': 'grow-system-filesystem', 'resourceId': resource_id})
    lv, fs = facts()
    g.check('filesystem-only recovery: same block size, UUID/file/hardlink; failed task retained', lv['capacity']['blockBytes'] == fs['capacity']['filesystemBytes'] == '268435456' and fs['identity']['uuid'] == volume['fsUUID'] and content() and failed_before == g.remote('sha256sum /etc/quickstart/storage/tasks/' + failed_id + '.json'))
    operation('unmount-original-volume', {'kind': 'unmount-system-volume', 'resourceId': resource_id})
    assert not facts()[1]['mounts']
    operation('remount-original-volume', {'kind': 'mount-system-volume', 'resourceId': resource_id, 'mountPoint': mount})
    g.check('remount original EXT4 without formatting preserves UUID and content', facts()[1]['identity']['uuid'] == volume['fsUUID'] and content())
    operation('final-unmount-original-volume', {'kind': 'unmount-system-volume', 'resourceId': resource_id})
    assert not facts()[1]['mounts']
    operation('delete-original-volume', {'kind': 'delete-system-volume', 'resourceId': resource_id})
    g.check('explicit native unmount precedes deletion; original pool retained', not [x for x in g.snapshot()['resources'] if x['id'] == resource_id] and next(x for x in g.snapshot()['resources'] if x['id'] == 'lv:' + pool['poolUUID'])['owner'] == 'system')
    g.r.update(pool=prior['pool'], deletedVolume={'uuid': volume['uuid'], 'filesystemUUID': volume['fsUUID'], 'sentinelSHA256': digest}, retainedPool=True)
    g.finish()


def raid_resume(g):
    """Only finish the previously created array; never create another array."""
    if g.r['round'] == 2:
        # Round 1 completed the real delete, then its optional-field assertion
        # failed. Query the original receipt; do not submit another delete.
        previous = json.loads((OUT / 'raid-resume-r1/review.json').read_text())
        assert previous['error'] == "KeyError: 'filesystem'"
        assert len(previous['tasks']) == 1 and previous['tasks'][0]['state'] == 'succeeded'
        task = g.api('task/?id=' + previous['tasks'][0]['id'])
        assert task['state'] == 'succeeded'
        now = g.snapshot()['resources']
        g.check('original successful delete task reobserved; no second delete submission', not [x for x in now if x['kind'] == 'md' or x.get('filesystem') == 'linux_raid_member'])
        reboot = json.loads((OUT / 'pve-io-reboot/review.json').read_text())
        for line in reboot['guestAfter']['tasks'].splitlines():
            digest, path = line.split()
            assert g.remote('sha256sum ' + path).split()[0] == digest
        g.check('all fourteen pre-delete tasks preserved across readonly continuation', True)
        g.r['originalDeleteTask'] = task['id']
        g.finish()
        return
    prior = json.loads((OUT / 'raid-r1/review.json').read_text())
    expected = prior['array']
    g.disk('/dev/sdb')
    g.disk('/dev/sdc')
    arrays = [x for x in g.snapshot()['resources'] if x['kind'] == 'md']
    assert len(arrays) == 1
    array = arrays[0]
    assert array['currentPath'] == expected['path'] == '/dev/md1'
    assert array['identity']['uuid'] == expected['uuid']
    assert array['details']['filesystemUUID'] == expected['filesystemUUID']
    assert array['mounts'] == [expected['mount']] and array['filesystem'] == 'ext4'
    members = [next(x for x in g.snapshot()['resources'] if x['id'] == p) for p in array['parents']]
    assert sorted(x['currentPath'] for x in members) == sorted(expected['members'])
    assert all(x['identity']['scope'] == 'boot' and x['identity']['bootId'] == BOOT for x in members)
    assert g.remote('cat /sys/class/block/md1/md/uuid').strip() == expected['uuid']
    assert g.remote('cat /sys/class/block/md1/md/sync_action; cat /sys/class/block/md1/md/degraded').splitlines() == ['idle', '0']
    sentinel = expected['mount'] + '/qs-native-anonymous-raid'
    assert g.remote('sha256sum ' + shlex.quote(sentinel)).split()[0] == hashlib.sha256(b'qs-native-raid1').hexdigest()
    for old in prior['tasks']:
        task = g.api('task/?id=' + old['id'])
        assert task['state'] == old['state'] == 'succeeded'
    g.r['originalArray'] = expected
    g.r['priorBootId'] = prior['bootId']
    g.check('original array autoassembled after reboot: exact UUIDs/members/file and five original terminal tasks', True)
    # Fresh current-boot admission, only for the still-unfinished delete.
    g.legacy('delete-retained-raid1', 'raid/delete', {'path': expected['path'], 'mountPath': expected['mount'], 'members': expected['members']})
    now = g.snapshot()['resources']
    g.check('original RAID delete really unmounts/stops/clears exact members', not [x for x in now if x['kind'] == 'md' or x.get('filesystem') == 'linux_raid_member'])
    g.finish()


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--phase', choices=['gpt', 'raid', 'raid-resume', 'lvm'], required=True)
    p.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    a = p.parse_args()
    g = Gate(a.phase, a.round)
    try:
        {'gpt': gpt, 'raid': raid, 'raid-resume': raid_resume, 'lvm': lvm}[a.phase](g)
    except BaseException as exc:
        g.r.update(status='stopped-preserve-native-task-and-disk-state', error=type(exc).__name__ + ': ' + str(exc))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': len(g.r['tasks'])}))


if __name__ == '__main__':
    main()
