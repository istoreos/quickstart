#!/usr/bin/env python3
"""K1 real small GPT/EXT4 autoMount=false test on the authorized VM sdb only.

One new submission per stage, persisted keys, one ordinary reboot, no shell mkfs
or mount. Re-running refuses to replace evidence; failures preserve the scene.
"""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time
import urllib.error

ROOT = Path('docs/product/storage-production-20261130/core-closure-20261207')

def module(name, filename):
    spec = importlib.util.spec_from_file_location(name, filename)
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


def continue_original(number):
    first = json.loads((ROOT / 'mount-policy-r1/review.json').read_text())
    first_private = json.loads(Path('/tmp/qs-device-identity-mount-policy-r1-private.json').read_text())
    expected = first['retained']
    original = first_private['receipts']['preserve-existing-file-mount-current-boot']
    key = original['body']['idempotencyKey']
    assert first['phaseStage'] == 'fresh-current-boot-preserve-file-mount'
    assert first['newBootId'] != first['bootId']
    if number == 3:
        previous = json.loads(Path('/tmp/qs-device-identity-mount-policy-r2-private.json').read_text())
        rejected = previous['receipts']['preserve-existing-file-mount-original-key']
        assert rejected['acceptance'] == 'rejected-before-admission', 'unknown result permits query only'
        assert rejected['body']['idempotencyKey'] == key
    live = module('live', Path(__file__).with_name('storage-api-identity-live.py'))
    host = module('reboot', Path(__file__).with_name('storage-api-identity-reboot.py')).host
    live.OUT, live.BOOT = ROOT, first['newBootId']
    g = live.Gate('mount-policy', number)
    g.r.update(continuationOf='mount-policy-r1/review.json', retained=expected,
               scope='same original UUID/key, fresh confirmed current-boot plan; no create/format/reboot',
               phaseStage='readonly-original-receipt-and-binding')
    g.save()
    try:
        found = g.api('task-by-key/?key=' + key)
        g.r['originalLookup'] = found['state']
        g.save()
        assert found['state'] == 'not-found', 'already accepted original task: query and verify only'
        assert g.remote('cat /etc/quickstart/storage/system-volumes.json') == first_private['registryBefore']
        assert g.remote('uci -q show fstab') == first_private['fstabBeforeBoot']
        g.check('original UUID, disabled policy, managed pool and preboot task bytes retained before fresh review',
                g.remote('blkid -s UUID -o value /dev/sdb1').strip() == expected['filesystemUUID'] and
                g.remote('sha256sum /etc/quickstart/storage/tasks/*.json') == first_private['tasksBeforeBoot'])
        resources = g.snapshot()['resources']
        part = next(r for r in resources if r['kind'] == 'partition' and r['currentPath'] == '/dev/sdb1')
        fs = next(r for r in resources if r['kind'] == 'filesystem' and r['identity'].get('uuid') == expected['filesystemUUID'])
        assert fs['parents'] == [part['id']] and not fs['mounts'] and fs['readState'] == 'fresh'
        preview = g.api('plans/', {'operations': [{'kind': 'mount-existing-ext4', 'resourceId': part['id'],
                       'mountPoint': expected['mountPoint'], 'autoMount': False}]})
        op = preview['plan']['request']['parameters']['operations'][0]
        assert op['kind'] == 'mount-existing-ext4' and op['autoMount'] is False and op['fsUUID'] == expected['filesystemUUID']
        g.check('fresh plan is only a preserve-file mount with original UUID/path and false boot policy', True)
        g.private['originalReceiptSource'] = 'K1 r1 received explicit STORAGE_BUSY before admission; independent original-key lookup is not-found. This continuation keeps the same key; no blind new operation.'
        g.r['phaseStage'] = 'fresh-preserve-file-mount-original-key'
        g.save()
        g.submit('preserve-existing-file-mount-original-key', 'plans/apply/', preview, key=key)
        mount, uuid = expected['mountPoint'], expected['filesystemUUID']
        sentinel = mount + '/qs-core-k1-preserve'
        q = shlex.quote
        g.check('real preserve-file remount retains UUID, file hash and hardlink inode without mkfs or LV action',
                g.remote('sha256sum ' + q(sentinel)).split()[0] == expected['fileSHA256'] and
                g.remote('stat -c %i:%h ' + q(sentinel)).strip() == expected['inode'] and
                g.remote('blkid -s UUID -o value /dev/sdb1').strip() == uuid)
        fs = next(r for r in g.snapshot()['resources'] if r['kind'] == 'filesystem' and r['identity'].get('uuid') == uuid)
        g.check('actual mount now present while exact disabled fstab remains unchanged',
                fs['mounts'] == [mount] and g.remote('uci -q show fstab') == first_private['fstabBeforeBoot'])
        g.r['hostAfter'] = host()
        g.check('no new host block failure counter or current-boot IO/EXT4/OOM error',
                g.r['hostAfter']['errors'] == first['hostBefore']['errors'] and
                not re.search('I/O error|EXT4-fs error|Aborting journal|Out of memory|Killed process', g.remote('dmesg'), re.I))
        g.r.update(phaseStage='retained-for-installed-page-joint-review', cleanup='only new 128MiB test partition/file retained for K5 joint review')
        g.finish()
    except BaseException as error:
        g.r.update(status='stopped-preserve-K1-original-target-and-key', error=type(error).__name__ + ': ' + str(error))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': len(g.r['tasks']), 'reboots': 0}))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3], default=1)
    args = parser.parse_args()
    if args.round != 1:
        return continue_original(args.round)
    baseline = json.loads((ROOT / 'baseline.json').read_text())
    live = module('live', Path(__file__).with_name('storage-api-identity-live.py'))
    host = module('reboot', Path(__file__).with_name('storage-api-identity-reboot.py')).host
    live.OUT, live.BOOT = ROOT, baseline['bootId']
    g = live.Gate('mount-policy', 1)
    g.r.update(scope='real 128MiB GPT/ordinary EXT4; installed backend; autoMount=false and one ordinary boot', phaseStage='preflight', hostBefore=host(), maxNewFilesystemBytes=134217728)
    g.private['registryBefore'] = g.remote('cat /etc/quickstart/storage/system-volumes.json')
    g.private['versionBefore'] = g.remote('/usr/sbin/quickstart version --more')
    g.save()
    try:
        disk = g.disk('/dev/sdb')
        resources = g.snapshot()['resources']
        parts = [r for r in resources if r['kind'] == 'partition' and disk['id'] in r['parents']]
        assert len(parts) == 1 and parts[0]['currentPath'] == '/dev/sdb1'
        assert not parts[0].get('filesystem') and not parts[0]['mounts'] and not disk['mounts']
        assert not any(r['kind'] == 'filesystem' and parts[0]['id'] in r['parents'] for r in resources)
        before_table = g.remote('dd if=/dev/sdb bs=512 count=34 2>/dev/null | sha256sum')
        inspection = g.api('editor/inspect/', {'diskId': disk['id']})
        assert inspection.get('ready') and not inspection.get('unmount')
        preview = g.api('editor/plans/', {'ready': inspection['ready'], 'operations': [
            {'id': 'remove-authorized-blank', 'kind': 'delete', 'resourceId': parts[0]['id']},
            {'id': 'small-no-auto', 'kind': 'create', 'startSector': '8192', 'bytes': '134217728',
             'alignmentMiB': 4, 'partitionName': 'K1 no-auto 128MiB', 'autoMount': False}]})
        operation = preview['operations'][1]
        signed = preview['plan']['request']['parameters']['operations'][1]
        mount, uuid = operation['mountPoint'], operation['fsUUID']
        assert operation['autoMount'] is signed['autoMount'] is False
        assert mount.startswith('/mnt/') and operation['bounds'] == {'start': '8192', 'end': '270335'}
        g.check('exact 128MiB/4MiB and false policy bound in installed editor signature; GPT untouched before final apply',
                g.remote('dd if=/dev/sdb bs=512 count=34 2>/dev/null | sha256sum') == before_table)
        g.r['planOperations'] = preview['operations']
        g.r['phaseStage'] = 'single-create-and-format-mount-apply'
        g.save()
        g.submit('create-128MiB-ext4-without-boot-mount', 'layout/apply/', preview)
        snapshot = g.snapshot()
        part = next(r for r in snapshot['resources'] if r['kind'] == 'partition' and r['currentPath'] == '/dev/sdb1')
        fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['identity'].get('uuid') == uuid)
        assert fs['parents'] == [part['id']]
        g.check('actual 128MiB EXT4 mounted at backend-generated directory with signed UUID',
                part['capacity']['blockBytes'] == '134217728' and fs['mounts'] == [mount] and fs['filesystem'] == 'ext4')
        section = 'fstab.quickstart_storage_' + uuid.replace('-', '')
        fstab = g.remote('uci -q show fstab')
        target_lines = [line for line in fstab.splitlines() if line.startswith(section + '.')]
        g.check('only selected UUID receives disabled boot policy while mounted now',
                section + ".enabled='0'" in target_lines and section + ".target='" + mount + "'" in target_lines
                and '\n'.join(line for line in fstab.splitlines() if line != section + '=mount' and not line.startswith(section + '.')) + '\n' == g.private['fstabBefore'])
        sentinel = mount + '/qs-core-k1-preserve'
        content = 'qs-core-k1-disabled-boot-mount'
        q = shlex.quote
        g.remote('set -eu\ntest ! -e ' + q(sentinel) + '\nprintf %s ' + q(content) + ' > ' + q(sentinel) +
                 '\nln ' + q(sentinel) + ' ' + q(sentinel + '.link') + '\nsync')
        digest = hashlib.sha256(content.encode()).hexdigest()
        inode = g.remote('stat -c %i:%h ' + q(sentinel)).strip()
        assert g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and inode.endswith(':2')
        g.private.update(fstabBeforeBoot=fstab, tasksBeforeBoot=g.remote('sha256sum /etc/quickstart/storage/tasks/*.json'))
        g.r.update(retained={'filesystemUUID': uuid, 'mountPoint': mount, 'fileSHA256': digest, 'inode': inode,
                            'partitionBytes': '134217728'}, phaseStage='one-ordinary-reboot-recorded', systemReboots=1)
        g.save()
        try:
            g.remote('sync\nreboot')
        except Exception:
            pass  # Lost reboot response never authorizes a second reboot.
        deadline = time.monotonic() + 240
        while True:
            try:
                boot = g.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if boot != live.BOOT and re.fullmatch('[0-9a-f-]{36}', boot):
                    break
            except Exception:
                pass
            assert time.monotonic() < deadline, 'boot result unknown; no repeated reboot'
            time.sleep(3)
        live.BOOT = boot
        g.r.update(newBootId=boot, phaseStage='observe-original-after-boot')
        g.save()
        g.m.create(boot)
        deadline = time.monotonic() + 150
        while True:
            try:
                snapshot = g.snapshot()
                fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['identity'].get('uuid') == uuid)
                break
            except (urllib.error.URLError, TimeoutError, ConnectionError, StopIteration):
                assert time.monotonic() < deadline, 'startup API/inventory not ready; query only'
                time.sleep(2)
        # Observe through the normal startup period; no manual unmount/activation.
        for _ in range(3):
            assert not fs['mounts'], 'autoMount=false unexpectedly mounted during startup; preserve scene'
            time.sleep(3)
            fs = next(r for r in g.snapshot()['resources'] if r['kind'] == 'filesystem' and r['identity'].get('uuid') == uuid)
        g.check('ordinary new boot leaves selected UUID unmounted without manual intervention', not fs['mounts'] and fs['readState'] == 'fresh')
        g.check('boot keeps exact fstab, preboot tasks and managed pool registry; no task replay',
                g.remote('uci -q show fstab') == g.private['fstabBeforeBoot'] and
                g.remote('sha256sum /etc/quickstart/storage/tasks/*.json') == g.private['tasksBeforeBoot'] and
                g.remote('cat /etc/quickstart/storage/system-volumes.json') == g.private['registryBefore'])
        g.check('same installed product bytes/version after ordinary reboot', g.remote('/usr/sbin/quickstart version --more') == g.private['versionBefore'])
        part = next(r for r in g.snapshot()['resources'] if r['kind'] == 'partition' and r['currentPath'] == '/dev/sdb1')
        preview = g.api('plans/', {'operations': [{'kind': 'mount-existing-ext4', 'resourceId': part['id'], 'mountPoint': mount, 'autoMount': False}]})
        assert preview['plan']['request']['parameters']['operations'][0]['autoMount'] is False
        g.r['phaseStage'] = 'fresh-current-boot-preserve-file-mount'
        g.save()
        g.submit('preserve-existing-file-mount-current-boot', 'plans/apply/', preview)
        g.check('existing EXT4 remounted without format: UUID, file hash, hardlink inode and disabled policy retained',
                g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and
                g.remote('stat -c %i:%h ' + q(sentinel)).strip() == inode and
                g.remote('blkid -s UUID -o value /dev/sdb1').strip() == uuid and
                g.remote('uci -q show fstab') == fstab)
        g.r['hostAfter'] = host()
        g.check('no new host block failure counters or guest IO/EXT4/OOM errors',
                g.r['hostAfter']['errors'] == g.r['hostBefore']['errors'] and
                not re.search('I/O error|EXT4-fs error|Aborting journal|Out of memory|Killed process', g.remote('dmesg'), re.I))
        g.r.update(phaseStage='retained-small-volume-for-installed-page-joint-review', cleanup='deferred until UI joint review; only new test partition/file retained')
        g.finish()
    except BaseException as error:
        g.r.update(status='stopped-preserve-K1-target-and-original-receipts', error=type(error).__name__ + ': ' + str(error))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': len(g.r['tasks']), 'reboots': g.r['systemReboots']}))

if __name__ == '__main__':
    main()
