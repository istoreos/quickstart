#!/usr/bin/env python3
"""Authorized 30.7 EXT4 cycle on sdb only, through existing production APIs."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import time

BOOT = 'f3429b87-f81b-4f98-92fa-38b52981b6de'
UUID = 'e11d1614-8475-4674-9f21-9174c2085d5d'
MOUNT = '/mnt/vio4-0'
OUT = Path('docs/product/storage-production-20261130/api-native-write-20261205/ext4-r1')
PRIVATE = Path('/tmp/qs-api-native-ext4-r1-private.json')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--read-only-finish', action='store_true')
    args = parser.parse_args()
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    assert 'af3fa98e' in m.remote('/usr/sbin/quickstart version --more')
    if args.read_only_finish:
        return finish_read_only(m)
    OUT.mkdir(parents=True, exist_ok=False)
    fd = os.open(PRIVATE, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    os.close(fd)
    private = {'bootId': BOOT, 'receipts': {}}
    r = {'status': 'running', 'target': '/dev/sdb', 'uuid': UUID, 'bootId': BOOT,
         'formatCount': 0, 'partitionWriteCount': 0, 'storageApplyRequests': 0,
         'checks': [], 'tasks': [], 'systemRebootRequests': 0}
    q = shlex.quote

    def save():
        # Persist the original receipt before a request can be accepted.
        journal = os.open(PRIVATE, os.O_WRONLY | os.O_TRUNC | os.O_NOFOLLOW)
        with os.fdopen(journal, 'w') as stream:
            json.dump(private, stream)
            stream.flush()
            os.fsync(stream.fileno())
        (OUT / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def fence():
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        snapshot = m.api('inventory/?refresh=1')
        fs = [x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == UUID]
        assert len(fs) == 1 and fs[0]['currentPath'] == '/dev/sdb' and not fs[0]['protected']
        block = next(x for x in snapshot['resources'] if x['id'] == fs[0]['parents'][0])
        assert block['currentPath'] == '/dev/sdb' and block['capacity']['blockBytes'] == '17179869184'
        assert block['details']['diskSequence'] == '10' and block['details']['bootID'] == BOOT
        return block, fs[0]

    def fstab():
        return m.remote('uci -q show fstab')

    def unrelated(raw):
        lines = raw.splitlines()
        sections = [x.split('=', 1)[0].rsplit('.', 1)[0] for x in lines if x.endswith(".uuid='" + UUID + "'")]
        return sorted(x for x in lines if not any(x.startswith(s + '.') or x.startswith(s + '=') for s in sections))

    def apply(kind, label, expected='succeeded'):
        block, _ = fence()
        preview = m.api('plans/', {'operations': [{'kind': kind, 'resourceId': block['id'], 'mountPoint': MOUNT}]})
        operations = preview['plan']['request']['parameters']['operations']
        assert len(operations) == 1 and operations[0]['kind'] == kind
        assert operations[0]['fsUUID'] == UUID and operations[0]['filesystemBinding']['UUID'] == UUID
        key = secrets.token_hex(16)
        body = {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True}
        private['receipts'][label] = {'body': body, 'acceptance': 'unknown-query-original-key-only'}
        save()
        try:
            r['storageApplyRequests'] += 1
            task = m.api('plans/apply/', body)
        except Exception:
            found = m.api('task-by-key/?key=' + key)
            if found['state'] != 'found':
                raise RuntimeError(label + ': acceptance unresolved; preserve original receipt, do not resubmit')
            task = found['task']
        private['receipts'][label].update(taskId=task['id'], acceptance='found')
        save()
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            task = m.api('task/?id=' + task['id'])
            if task['state'] in ['succeeded', 'failed']:
                break
            time.sleep(1)
        r['tasks'].append({'label': label, 'id': task['id'], 'state': task['state'], 'error': task.get('error', ''),
                           'steps': [{'name': x['name'], 'state': x['state'], 'error': x.get('error', '')} for x in task['steps']]})
        save()
        assert task['state'] == expected, label + ': ' + task.get('error', task['state'])
        # An accepted retry must observe the same receipt without new writes.
        before = m.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json')
        again = m.api('plans/apply/', body)
        found = m.api('task-by-key/?key=' + key)
        assert again['id'] == task['id'] and again['state'] == task['state']
        assert found['state'] == 'found' and found['task']['id'] == task['id']
        assert m.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json') == before
        r['checks'].append(label + ': original-key repeat/query retains exact terminal task bytes')
        save()
        return task

    busy_pid = None
    try:
        _, fs = fence()
        assert fs['mounts'] == [MOUNT]
        private['fstabBefore'] = fstab()
        original_fstab = m.remote('sha256sum /etc/config/fstab')
        controls = 'sha256sum /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd'
        before_controls = m.remote(controls)
        before_blocks = json.loads(m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'))
        # The EXT4 superblock starts at byte 1024. Mount times, state and
        # counters legitimately change during mount/unmount and file writes.
        original_header = m.remote('dd if=/dev/sdb bs=1024 count=1 2>/dev/null | sha256sum').split()[0]
        r['stablePrefixBytes'] = 1024
        r['headerBefore'] = original_header
        token = secrets.token_hex(8)
        owned = MOUNT + '/qs-api-ext4-' + token
        private['ownedDirectory'] = owned
        save()
        m.remote('set -eu\numask 077\nmkdir ' + q(owned) + '\nprintf %s ' + q('qs-api-' + token) + ' > ' + q(owned + '/sentinel') + '\nsync')
        sentinel = m.remote('sha256sum ' + q(owned + '/sentinel')).split()[0]
        # Own one finite test process, with its cwd inside the selected mount.
        pidfile = '/tmp/qs-api-ext4-' + token + '.pid'
        private['pidFile'] = pidfile
        cmd = 'cd ' + q(owned) + ' && exec sleep 180'
        m.remote('sh -c ' + q(cmd) + ' </dev/null >/dev/null 2>&1 & echo $! > ' + q(pidfile))
        busy_pid = m.remote('cat ' + q(pidfile)).strip()
        assert busy_pid.isdigit() and m.remote('readlink /proc/' + busy_pid + '/cwd').strip() == owned
        private['busyPID'] = busy_pid
        save()
        task = apply('unmount', 'busy-unmount', 'failed')
        assert any('busy' in x.get('error', '').lower() or '占用' in x.get('error', '') for x in task['steps']), 'expected real occupancy failure'
        assert fence()[1]['mounts'] == [MOUNT]
        assert m.remote('sha256sum /etc/config/fstab') == original_fstab
        assert not any(x['state'] == 'succeeded' and '核实实际卸载' in x['name'] for x in task['steps'])
        r['checks'].append('occupied normal unmount stops; actual mount and original fstab remain')
        assert m.remote('readlink /proc/' + busy_pid + '/cwd').strip() == owned
        m.remote('kill ' + busy_pid)
        busy_pid = None
        apply('unmount', 'normal-unmount')
        assert fence()[1]['mounts'] == []
        assert m.remote('sha256sum /etc/config/fstab') == original_fstab
        r['checks'].append('normal unmount confirmed in kernel; original boot mount configuration retained')
        apply('mount-existing-ext4', 'retained-remount')
        assert fence()[1]['mounts'] == [MOUNT]
        assert m.remote('sha256sum ' + q(owned + '/sentinel')).split()[0] == sentinel
        assert m.remote('dd if=/dev/sdb bs=1024 count=1 2>/dev/null | sha256sum').split()[0] == original_header
        assert unrelated(fstab()) == unrelated(private['fstabBefore'])
        assert m.remote(controls) == before_controls
        assert json.loads(m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT')) == before_blocks
        r['checks'].append('remount retains exact file, UUID and stable first 1KiB; all block layouts and unrelated UCI/network/Docker configuration preserved')
        r.update(status='passed-native-authorized-EXT4-occupancy-unmount-remount-only', sentinelSHA256=sentinel,
                 fstabBeforeSHA256=original_fstab.split()[0], fstabAfterSHA256=m.remote('sha256sum /etc/config/fstab').split()[0],
                 fixtureRetained=True, unverified=['GPT/LVM/RAID destructive operations still require genuine virtual disk identity',
                                                 'Docker/Incus and root sandbox are separate gates'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-original-task-files-and-mount-state', error=type(e).__name__ + ': ' + str(e))
        save()
        raise
    finally:
        if busy_pid and private.get('ownedDirectory'):
            if m.remote('readlink /proc/' + busy_pid + '/cwd 2>/dev/null || true').strip() == private['ownedDirectory']:
                m.remote('kill ' + busy_pid)
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'tasks': len(r['tasks']), 'formatCount': 0}))


def finish_read_only(m):
    """Complete the retained first run without another storage apply."""
    out = OUT.parent / 'ext4-r1-readonly'
    out.mkdir(exist_ok=False)
    private = json.loads(PRIVATE.read_text())
    first = json.loads((OUT / 'review.json').read_text())
    baseline = json.loads(Path('docs/product/storage-production-20261130/api-contract-20261205/deploy-r2/review.json').read_text())
    r = {'status': 'running', 'bootId': BOOT, 'target': '/dev/sdb', 'uuid': UUID,
         'newStorageApplyRequests': 0, 'newReboots': 0, 'checks': [], 'originalTasks': first['tasks']}

    def save():
        (out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    try:
        assert private['bootId'] == baseline['bootId'] == BOOT
        assert first['storageApplyRequests'] == 3 and len(first['tasks']) == 3
        assert [x['state'] for x in first['tasks']] == ['failed', 'succeeded', 'succeeded']
        for label, receipt in private['receipts'].items():
            old = next(x for x in first['tasks'] if x['label'] == label)
            task = m.api('task/?id=' + old['id'])
            found = m.api('task-by-key/?key=' + receipt['body']['idempotencyKey'])
            assert task['state'] == old['state'] and task['id'] == receipt['taskId']
            assert found['state'] == 'found' and found['task'] == task
            operation = receipt['body']['plan']['request']['parameters']['operations'][0]
            assert operation['fsUUID'] == UUID
            assert operation['kind'] in ['unmount', 'mount-existing-ext4']
            r['checks'].append(label + ': same original task/key/state; signed operation contains no format/layout action')
        fs = next(x for x in m.api('inventory/?refresh=1')['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == UUID)
        assert fs['currentPath'] == '/dev/sdb' and fs['mounts'] == [MOUNT]
        expected = next(iter(private['receipts'].values()))['body']['plan']['request']['parameters']['operations'][0]['filesystemBinding']
        assert expected['UUID'] == UUID and expected['DiskSequence'] == '10' and expected['BootID'] == BOOT
        assert fs['capacity']['filesystemBytes'] == expected['Bytes']
        owned = private['ownedDirectory']
        assert owned.startswith(MOUNT + '/qs-api-ext4-')
        token = owned.rsplit('-', 1)[1]
        import hashlib
        assert m.remote('sha256sum ' + shlex.quote(owned + '/sentinel')).split()[0] == hashlib.sha256(('qs-api-' + token).encode()).hexdigest()
        r['checks'].append('same mounted EXT4 UUID, filesystem size and exact owned sentinel retained')
        assert m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT') == baseline['blockStateBefore']
        for line in baseline['controlsBefore'].splitlines():
            digest, path = line.split()
            if path in ['/etc/config/network', '/etc/config/dhcp', '/etc/config/firewall', '/etc/config/dockerd']:
                assert m.remote('sha256sum ' + path).split()[0] == digest
        current = m.remote('uci -q show fstab')

        def unrelated(raw):
            lines = raw.splitlines()
            sections = [x.split('=', 1)[0].rsplit('.', 1)[0] for x in lines if x.endswith(".uuid='" + UUID + "'")]
            return sorted(x for x in lines if not any(x.startswith(s + '.') or x.startswith(s + '=') for s in sections))

        assert unrelated(current) == unrelated(private['fstabBefore'])
        r['checks'].append('all original block layouts/UUIDs/mount targets and unrelated UCI/network/Docker configuration retained')
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        r.update(status='passed-readonly-completion-of-native-EXT4-cycle',
                 initialStorageSubmissions=3, sameKeyRepeatPosts=3,
                 successfulUnmounts=1, successfulRemounts=1, expectedBusyFailures=1,
                 formats=0, partitionWrites=0, fixtureRetained=True,
                 correctedAssertion='first 4KiB includes mutable EXT4 superblock; original failed assertion is preserved, never used as a reason to format or replay',
                 fstabAfterSHA256=m.remote('sha256sum /etc/config/fstab').split()[0],
                 unverified=['GPT/LVM/RAID writes still require real configured disk identity', 'Docker/Incus/root startup remain separate gates'])
        save()
    except BaseException as e:
        r.update(status='stopped-readonly-completion', error=str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'newStorageApplyRequests': 0}))


if __name__ == '__main__':
    main()
