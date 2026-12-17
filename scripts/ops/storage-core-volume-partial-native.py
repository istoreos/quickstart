#!/usr/bin/env python3
"""K2 actual new raw LV -> real EXT4 -> occupied-target failure; preserve for UI resume.

The temporary watcher reads only this 128MiB LV and writes one blocker through
an empty test directory FD. It never modifies the block device or other data.
"""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import time

ROOT = Path('docs/product/storage-production-20261130/core-closure-20261207')
WATCH = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/core-closure-20261207/volume-watch')


def module(name, filename):
    spec = importlib.util.spec_from_file_location(name, filename)
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


def verify_original_partial(number=3):
    prior = json.loads((ROOT / 'volume-partial-r2/review.json').read_text())
    observed = json.loads((ROOT / 'volume-partial-r2/after-failure-readonly.json').read_text())
    original = json.loads((ROOT / 'k1-final-preservation.json').read_text())
    target = observed['volume']
    live = module('live', Path(__file__).with_name('storage-api-identity-live.py'))
    live.OUT, live.BOOT = ROOT, original['bootId']
    g = live.Gate('volume-partial', number)
    g.r.update(scope='read-only final continuation of the actual r2 partial state; no create, format, apply or reboot',
               continuationOf='volume-partial-r2/review.json', phaseStage='read-original-failed-task-and-filesystem')
    g.save()
    try:
        task = g.api('task/?id=' + prior['tasks'][0]['id'])
        failures = [step.get('error', '') for step in task['steps'] if step['state'] == 'failed']
        g.check('actual failed task stores specific target occupancy in the failed step, with successful real mkfs stage',
                task['state'] == 'failed' and any('MOUNT_TARGET_NOT_EMPTY' in error for error in failures) and
                any(step['name'] == '格式化新建卷为EXT4' and step['state'] == 'succeeded' for step in task['steps']))
        snapshot = g.snapshot()
        lv = next(r for r in snapshot['resources'] if r['id'] == prior['retained']['resourceId'])
        fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['parents'] == [lv['id']])
        registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
        current = next(v for v in registry['volumes'] if v['id'] == target['id'])
        g.check('same original LV and actual EXT4 UUID retained unmounted; original mount intent remains unfinished',
                current['uuid'] == target['uuid'] and current['state'] == 'preparing' and current['initialization'] == 'mount' and
                current['mountPoint'] == target['mountPoint'] and current.get('autoMount', False) is False and
                lv['capacity']['blockBytes'] == '134217728' and fs['identity']['uuid'] == target['fsUUID'] and not fs['mounts'])
        g.check('same owned pool, original K1 file and all prior tasks preserved',
                registry['pools'] == json.loads((ROOT / 'baseline.json').read_text())['registry']['pools'] and
                g.remote('sha256sum ' + shlex.quote(original['target']['mountPoint'] + '/qs-core-k1-preserve')).split()[0] == original['target']['fileSHA256'])
        assert 'autoMount' not in current or isinstance(current['autoMount'], bool), 'invalid bool is not a disabled policy'
        g.r.update(autoMountFieldPresent='autoMount' in current, autoMountValue=current.get('autoMount', False),
                   autoMountContract='ownership.Volume.AutoMount bool json omitempty; absent encodes false', retained={**current, 'resourceId': lv['id'], 'source': prior['retained']['source'],
                            'fixtureStage': prior['retained']['fixtureStage'], 'testMount': target['mountPoint']},
                   filesystem=fs, failedTaskId=task['id'], failedSteps=[step for step in task['steps'] if step['state'] == 'failed'],
                   watcherResult=prior['watcherResult'], phaseStage='native-partial-proof-passed-original-target-retained-for-UI')
        g.finish()
    except BaseException as error:
        g.r.update(status='stopped-preserve-K2-original-volume-and-receipts', error=type(error).__name__ + ': ' + str(error))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': 0, 'reboots': 0}))


def remove_owned_blocker():
    proof = json.loads((ROOT / 'volume-partial-r4/review.json').read_text())
    assert proof['status'] == 'passed-native-anonymous-volume-partial'
    destination = ROOT / 'volume-partial-r4/blocker-removal.json'
    assert not destination.exists(), 'preserve the one removal receipt'
    target = proof['retained']
    assert target['testMount'] == '/mnt/qs-core-k2-' + target['id']
    private = module('private', '/tmp/qs-storage-api-30-7-private.py')
    assert private.remote('cat /proc/sys/kernel/random/boot_id').strip() == proof['bootId']
    snapshot = private.api('inventory/?refresh=1')
    fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['parents'] == [target['resourceId']])
    assert fs['identity']['uuid'] == target['fsUUID'] and not fs['mounts']
    task = private.api('task/?id=' + proof['failedTaskId'])
    assert task['state'] == 'failed'
    blocker = target['testMount'] + '/qs-core-k2-owned-blocker'
    expected = hashlib.sha256(b'qs-core-k2-target-occupancy-fixture\n').hexdigest()
    q = shlex.quote
    assert private.remote('sha256sum ' + q(blocker)).split()[0] == expected
    command = ('set -eu\n! mountpoint -q ' + q(target['testMount']) + '\ntest ! -L ' + q(blocker) +
               '\ntest -f ' + q(blocker) + '\ntest "$(ls -A ' + q(target['testMount']) + ')" = qs-core-k2-owned-blocker\n' +
               'rm -- ' + q(blocker) + '\ntest -z "$(ls -A ' + q(target['testMount']) + ')"')
    private.remote(command)
    record = {'status': 'removed-only-exact-owned-blocker', 'blocker': blocker, 'markerSHA256': expected,
              'volumeUUID': target['uuid'], 'filesystemUUID': target['fsUUID'], 'originalFailedTask': task['id'],
              'storageApplyCount': 0, 'reboots': 0, 'scope': 'self-created empty target directory; no filesystem contents changed'}
    destination.write_text(json.dumps(record, indent=2) + '\n')
    print(json.dumps({'status': record['status'], 'storageApplyCount': 0, 'reboots': 0}))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3, 4], default=1)
    parser.add_argument('--remove-owned-blocker', action='store_true')
    args = parser.parse_args()
    if args.remove_owned_blocker:
        return remove_owned_blocker()
    if args.round in [3, 4]:
        return verify_original_partial(args.round)
    original = json.loads((ROOT / 'k1-final-preservation.json').read_text())
    live = module('live', Path(__file__).with_name('storage-api-identity-live.py'))
    host = module('reboot', Path(__file__).with_name('storage-api-identity-reboot.py')).host
    live.OUT, live.BOOT = ROOT, original['bootId']
    g = live.Gate('volume-partial', args.round)
    g.r.update(scope='new owned 128MiB LV only; real filesystem and actual target-occupancy guard', hostBefore=host(), watcherSHA256=hashlib.sha256(WATCH.read_bytes()).hexdigest(), phaseStage='read-only-original-pool')
    g.save()
    try:
        registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
        assert len(registry['pools']) == 1
        known = []
        for number in range(1, args.round):
            previous = json.loads((ROOT / ('volume-partial-r' + str(number)) / 'review.json').read_text())
            assert previous['status'].startswith('stopped'), 'prior unknown receipt/intent requires query, not new fixture'
            retained = previous.get('retained')
            if not retained and number == 1:
                retained = json.loads((ROOT / 'volume-partial-r1/raw-readonly.json').read_text())['registryVolume']
            assert retained, 'prior volume not independently identified'
            known.append(retained['id'])
        assert sorted(v['id'] for v in registry['volumes']) == sorted(known), 'preserve any external volume'
        pool = registry['pools'][0]
        pool_resource = next(r for r in g.snapshot()['resources'] if r['id'] == 'lv:' + pool['poolUUID'])
        assert pool_resource['owner'] == 'system' and pool_resource['details']['systemOwnershipState'] == 'verified'
        g.private['poolsBefore'] = registry['pools']
        if args.round == 2 and len(known) == 1:
            evidence = json.loads((ROOT / 'volume-partial-r1/raw-readonly.json').read_text())
            saved = json.loads(Path('/tmp/qs-device-identity-volume-partial-r1-private.json').read_text())
            signed_volume = saved['receipts']['create-only-new-raw-128MiB-volume']['body']['plan']['request']['parameters']['operations'][0]['volume']
            assert signed_volume['id'] == evidence['registryVolume']['id'] == known[0]
            assert evidence['filesystemCount'] == 0
            volume_id = known[0]
            g.r['reuseRawFrom'] = 'volume-partial-r1/raw-readonly.json'
        else:
            preview = g.api('lvm/plans/', {'operations': [{'kind': 'create-system-volume', 'resourceId': pool_resource['id'],
                            'purpose': 'generic', 'bytes': '134217728', 'initialization': 'raw', 'name': 'K2 失败续作核对 ' + str(args.round)}]})
            volume_id = preview['volume']['id']
            g.submit('create-only-new-raw-128MiB-volume', 'layout/apply/', preview)
        registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
        volume = next(v for v in registry['volumes'] if v['id'] == volume_id)
        resource_id = 'lv:' + volume['uuid']
        resources = g.snapshot()['resources']
        resource = next(r for r in resources if r['id'] == resource_id)
        assert volume['state'] == 'ready' and volume['initialization'] == 'raw' and resource['capacity']['blockBytes'] == '134217728'
        assert not any(r['kind'] == 'filesystem' and r['parents'] == [resource_id] for r in resources)
        g.check('original raw LV is ready as a block volume, correctly unformatted as a filesystem', resource['details']['systemVolumeState'] == 'unformatted')
        q = shlex.quote
        source = g.remote('readlink -f ' + q(resource['currentPath'])).strip()
        assert source.startswith('/dev/dm-') and source[8:].isdigit()
        mount, stage = '/mnt/qs-core-k2-' + volume_id, '/tmp/qs-core-k2-' + volume_id
        g.r['retained'] = {**volume, 'resourceId': resource_id, 'source': source, 'testMount': mount, 'fixtureStage': stage}
        g.r['phaseStage'] = 'prepare-empty-owned-directory-and-real-initialization-plan'
        g.save()
        g.remote('set -eu\numask 077\ntest ! -e ' + q(stage) + '\ntest ! -e ' + q(mount) + '\nmkdir ' + q(stage) + '\nmkdir -m 755 ' + q(mount))
        preview = g.api('lvm/plans/', {'operations': [{'kind': 'initialize-system-volume', 'resourceId': resource_id,
                       'initialization': 'mount', 'mountPoint': mount, 'autoMount': False}]})
        subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(WATCH), 'root@192.168.30.7:' + stage + '/watch'], check=True, capture_output=True)
        g.remote('chmod 700 ' + q(stage + '/watch'))
        status = stage + '/watch.json'
        command = shlex.join([stage + '/watch', '--background', source, volume['fsUUID'], mount, status])
        pid = g.remote(command).strip()
        assert pid.isdigit()
        g.r['watcherPID'] = int(pid)
        for _ in range(5):
            raw = g.remote('test ! -f ' + q(status) + ' || cat ' + q(status))
            if raw:
                break
            time.sleep(1)
        assert raw and json.loads(raw)['state'] == 'watching', 'watcher not ready; no apply'
        g.r['phaseStage'] = 'one-real-initialize-apply-with-owned-target-interference'
        g.save()
        failed = g.submit('initialize-real-EXT4-stop-on-occupied-target', 'layout/apply/', preview, expect='failed')
        watch = json.loads(g.remote('cat ' + q(status)))
        g.r['watcherResult'] = watch
        g.check('real target occupancy observed after actual EXT4, not a mocked command failure',
                watch['state'] == 'blocker-created-after-real-EXT4' and 'MOUNT_TARGET_NOT_EMPTY' in failed.get('error', ''))
        snapshot = g.snapshot()
        current_lv = next(r for r in snapshot['resources'] if r['id'] == resource_id)
        fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['parents'] == [resource_id])
        after_registry = json.loads(g.remote('cat /etc/quickstart/storage/system-volumes.json'))
        current = next(v for v in after_registry['volumes'] if v['id'] == volume_id)
        g.check('failed initialization retains one original LV/UUID and actual unmounted EXT4, with unfinished intent',
                current['uuid'] == volume['uuid'] and current['state'] == 'preparing' and
                fs['identity']['uuid'] == volume['fsUUID'] and fs['filesystem'] == 'ext4' and not fs['mounts'] and
                current_lv['capacity']['blockBytes'] == '134217728' and after_registry['pools'] == g.private['poolsBefore'])
        g.check('new current-boot fixture leaves K1 file/UUID and disabled mount policy intact',
                g.remote('sha256sum ' + q(original['target']['mountPoint'] + '/qs-core-k1-preserve')).split()[0] == original['target']['fileSHA256'])
        g.r.update(retained={**current, 'resourceId': resource_id, 'source': source, 'testMount': mount, 'fixtureStage': stage},
                   filesystem=fs, failedTaskId=failed['id'], phaseStage='actual-partial-state-retained-for-UI-and-explicit-resume',
                   fixtureCleanup='blocker retained until UI refusal checked; remove only exact owned file before original-volume resume')
        g.r['hostAfter'] = host()
        g.check('no added hypervisor block errors', g.r['hostAfter']['errors'] == g.r['hostBefore']['errors'])
        g.finish()
    except BaseException as error:
        g.r.update(status='stopped-preserve-K2-original-volume-and-receipts', error=type(error).__name__ + ': ' + str(error))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': len(g.r['tasks']), 'reboots': 0}))

if __name__ == '__main__':
    main()
