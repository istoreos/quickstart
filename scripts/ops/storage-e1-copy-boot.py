#!/usr/bin/env python3
"""One ordinary extra2 boot and separate read-only native consumer verification."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import time

from storage_native_readiness import await_new_boot


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['request', 'observe'], required=True)
    for name in ['private-helper', 'started', 'resumed', 'base-evidence', 'out']:
        p.add_argument('--' + name, type=Path, required=True)
    p.add_argument('--request', type=Path)
    p.add_argument('--expected-boot-id')
    a = p.parse_args()
    v, resumed, base = [json.loads(path.read_text()) for path in [a.started, a.resumed, a.base_evidence]]
    assert v['round'] == 5 and v['additionalRoundAuthorization'] == 'user-approved-E1-extra2-20261204' and v['sshPort'] == 28472
    assert resumed['status'] == 'passed-extra2-native-partial-copy-resume-only' and resumed['resumeApplyCount'] == 1
    assert base['status'] == 'passed-new-immutable-native-base-boot-only'
    assert (a.request is not None) == (a.phase == 'observe')
    assert not a.expected_boot_id or a.phase == 'observe' and re.fullmatch('[a-f0-9-]{36}', a.expected_boot_id)
    m = module('private', a.private_helper)
    verify = module('native_mounts', Path(__file__).with_name('storage-consumer-boot.py'))
    assert m.SSH[m.SSH.index('-p') + 1] == '28472'
    boot, root = resumed['bootId'], resumed['root']
    paths = [resumed['sourcePath'], resumed['targetPath']]
    assert all(re.fullmatch('/mnt/volume-[a-f0-9]{24}/docker', path) for path in paths)
    a.out.mkdir(exist_ok=False)
    r = {'status': 'ordinary-boot-preflight-only', 'phase': a.phase, 'checks': [], 'bootBefore': boot,
         'rebootRequests': 0, 'storageApplyCount': 0, 'manualDockerStarts': 0}
    control_paths = '/etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/docker.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/root-maintenance.json'

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(expected):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], expected]
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])

    def proof(path):
        return m.remote('cd ' + path + '/qs-e1-copy\nsha256sum *.bin\nstat -c %a:%u:%g:%h 000.bin 000.hard\nreadlink first')

    def metadata():
        doc = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid ' + root['pool']['vgName']))
        return {lv['lv_uuid']: lv for group in doc['report'] for lv in group['lv']}

    def container():
        item = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        assert item['Id'] == resumed['containerID'] and item['Image'] == resumed['imageID']
        assert item['State']['Running'] and item['HostConfig']['RestartPolicy']['Name'] == 'always'
        assert item['GraphDriver']['Data']['UpperDir'].startswith(resumed['targetPath'] + '/overlay2/')
        return {'id': item['Id'], 'image': item['Image'], 'startedAt': item['State']['StartedAt']}

    try:
        if a.phase == 'request':
            fence(boot)
            m.create(boot)
            tasks = m.api('tasks/')
            check('all original tasks are terminal before one ordinary boot', tasks and all(x['state'] in ['succeeded', 'failed'] for x in tasks))
            r['taskStates'] = {x['id']: x['state'] for x in tasks}
            assert resumed['taskID'] in r['taskStates'] and r['taskStates'][resumed['failedTaskID']] == 'failed'
            assert all(re.fullmatch('[a-f0-9]{64}', key) for key in r['taskStates'])
            r['taskHashesBefore'] = m.remote('sha256sum ' + ' '.join('/etc/quickstart/storage/tasks/' + key + '.json' for key in sorted(r['taskStates'])))
            r['controlsBefore'] = m.remote('sha256sum ' + control_paths)
            r['metadataBefore'] = metadata()
            r['containerBefore'] = container()
            check('both directories retain all source data before boot', all(proof(path) == resumed['sourceFixtureProof'] for path in paths))
            status = m.api('sandbox/')
            check('actual managed root is active and has no pending restore or maintenance', status['state'] == 'running' and status['readState'] == 'fresh' and status['association']['taskId'] == root['taskId'] and status['current']['uuid'] == root['volume']['fsUUID'])
            docker = m.api('docker/')
            check('original native consumer is ready on the resumed target', docker['ready'] and docker['runtime']['path'] == resumed['targetPath'] and docker['runtime']['containerIds'] == [resumed['containerID']] and docker['handoff']['phase'] == 'active')
            r.update(status='one-ordinary-boot-requested-query-only', rebootRequests=1)
            save()
            with (a.out / 'review.json').open() as f:
                os.fsync(f.fileno())
            fence(boot)
            m.remote('(sleep 1; sync; reboot) </dev/null >/tmp/qs-e1-extra2-boot-private.log 2>&1 &')
        else:
            prior = json.loads(a.request.read_text())
            assert prior['phase'] == 'request' and prior['status'] == 'one-ordinary-boot-requested-query-only' and prior['rebootRequests'] == 1 and prior['bootBefore'] == boot
            actual = await_new_boot(m.remote, boot, v['dmi'], expected=a.expected_boot_id, timeout=300)
            r['bootAfter'] = actual
            fence(actual)
            check('one new kernel boot on the same owned guest and disks', True)
            m.create(actual)
            deadline = time.monotonic() + 120
            while True:
                docker = m.api('docker/')
                if docker['ready']:
                    break
                assert time.monotonic() < deadline, 'native consumer startup only; no manual start or reboot replay'
                time.sleep(2)
            r['containerAfter'] = container()
            check('native boot starts the same original container image at the resumed data-root', docker['runtime']['path'] == resumed['targetPath'] and docker['runtime']['containerIds'] == [resumed['containerID']] and r['containerAfter']['startedAt'] != prior['containerBefore']['startedAt'])
            status = m.api('sandbox/')
            check('production status retains original managed root association and FS UUID', status['state'] == 'running' and status['readState'] == 'fresh' and status['bootId'] == actual and status['current']['uuid'] == root['volume']['fsUUID'] and status['association']['taskId'] == root['taskId'])
            mounts = m.remote('cat /proc/self/mountinfo')
            rows = [line.split() for line in mounts.splitlines()]
            check('actual complete managed filesystem remains the running root upper and work', any(row[4] == '/' and 'upperdir=/ext_overlay/upper' in row[-1].split(',') and 'workdir=/ext_overlay/work' in row[-1].split(',') for row in rows) and any(row[3:5] == ['/', '/ext_overlay'] and row[row.index('-') + 1] == 'ext4' for row in rows))
            check('all LV identities thin IDs origins and sizes remain unchanged', metadata() == prior['metadataBefore'])
            check('source and resumed target retain all bytes modes links and symlink', all(proof(path) == resumed['sourceFixtureProof'] for path in paths))
            check('native original container verifies file xattr and link evidence', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
            check('configuration bindings registry point restore and maintenance bytes retained without replay', m.remote('sha256sum ' + control_paths) == prior['controlsBefore'])
            check('all original success and failure task bytes retained', m.remote('sha256sum ' + ' '.join('/etc/quickstart/storage/tasks/' + key + '.json' for key in sorted(prior['taskStates']))) == prior['taskHashesBefore'])
            for key, state in prior['taskStates'].items():
                assert m.api('task/?id=' + key)['state'] == state
            check('backend reads original terminal tasks without creating a replacement', True)
            inventory = m.api('inventory/?refresh=1')
            registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
            count = 0
            for volume in registry['volumes']:
                if volume['uuid'] == root['volume']['uuid']:
                    continue
                assert volume['poolId'] == root['pool']['id']
                lv = next(x for x in inventory['resources'] if x['kind'] == 'lv' and x['details'].get('systemVolumeID') == volume['id'])
                filesystems = [x for x in inventory['resources'] if x['kind'] == 'filesystem' and x['parents'] == [lv['id']]]
                verify.verify_generic_filesystems(volume, lv, filesystems, resumed['targetPath'] if volume['fsUUID'] == resumed['targetVolume']['fsUUID'] else None)
                count += 1
            check('all three independent generic UUIDs and mounts are preserved with only the known Docker shared bind', count == 3)
            installed = m.remote('sha256sum ' + ' '.join(line.split()[1] for line in base['installedHashes'])).splitlines()
            check('all immutable SDK backend guard Web gateway and native consumer bytes unchanged', installed == base['installedHashes'])
            r['resourceAfter'] = m.remote('sed -n "/^MemTotal:/p;/^MemAvailable:/p" /proc/meminfo; sed -n "/^oom_kill /p" /proc/vmstat; cat /proc/pressure/memory /proc/pressure/io')
            fence(actual)
            r.update(status='passed-extra2-native-copy-resume-ordinary-boot-only', originalTaskCount=len(prior['taskStates']))
            save()
    except BaseException as exc:
        r.update(status='stopped-preserve-extra2-ordinary-boot-original-evidence', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rebootRequests': r['rebootRequests'], 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
