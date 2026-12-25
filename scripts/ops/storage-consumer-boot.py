#!/usr/bin/env python3
"""Request one ordinary lab boot, then separately observe native Docker startup."""
import argparse
import datetime
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time


def verify_mounts(filesystem, mount_point, docker_root=None):
    """Observe mounts only; this never relaxes a production write guard."""
    expected = [mount_point] if mount_point else []
    if docker_root and docker_root in filesystem['mounts']:
        assert mount_point and docker_root == mount_point + '/docker'
        expected.append(docker_root)
    assert sorted(filesystem['mounts']) == sorted(expected)
    if not docker_root:
        return
    details = filesystem['details']
    assert filesystem['readState'] == details['mountState'] == 'fresh'
    assert filesystem['identity']['reliable'] and filesystem['filesystem'] == 'ext4'
    records = details['mountRecords'].splitlines()
    assert len(records) == len(expected)
    seen = []
    for line in records:
        fields = line.split()
        separator = fields.index('-')
        assert separator >= 6 and len(fields) == separator + 4
        device, root, path = fields[2:5]
        assert device == details['majorMinor'] and fields[separator + 1] == 'ext4'
        assert path in expected and path not in seen
        assert root == ('/docker' if path == docker_root else '/')
        if path == docker_root:
            assert any(re.fullmatch(r'shared:[1-9][0-9]*', flag) for flag in fields[6:separator])
        seen.append(path)


def verify_generic_filesystems(volume, lv, filesystems, docker_root=None):
    assert volume['state'] == 'ready'
    if volume['initialization'] == 'raw':
        assert not filesystems and not lv.get('filesystem') and not lv.get('mounts')
    else:
        assert len(filesystems) == 1 and filesystems[0]['identity']['uuid'] == volume['fsUUID']
        verify_mounts(filesystems[0], volume['mountPoint'] if volume.get('autoMount') else None, docker_root)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['request', 'observe'], required=True)
    for key in ['private-helper', 'started', 'deployment', 'fixture', 'migration', 'generic', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--prior', type=Path)
    p.add_argument('--expected-boot-id', help='Bind a read-only continuation to the already observed boot')
    a = p.parse_args()
    assert a.expected_boot_id is None or (a.phase == 'observe' and re.fullmatch('[a-f0-9-]{36}', a.expected_boot_id))
    v, d, f, migration, generic = [json.loads(path.read_text()) for path in [a.started, a.deployment, a.fixture, a.migration, a.generic]]
    assert v['dmi'] == d['dmi'] == 'QS-M5-CONSUMER-20261203'
    assert d['status'] == 'passed-new-consumer-SDK-package-install-only'
    assert f['status'] == 'passed-new-consumer-fixture-ready-not-migration-acceptance' and f['continuousContainer']
    assert migration['status'] == generic['status'] == 'passed' and len(migration['tasks']) == 1
    assert migration['tasks'][0]['state'] == 'succeeded'
    assert migration['after']['containerID'] == f['containerID']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    assert 'http://127.0.0.1:' + str(v['webPort']) + '/' in a.private_helper.read_text()
    a.out.mkdir(exist_ok=False)
    r = {'status': 'native-consumer-boot-check-pending', 'phase': a.phase, 'checks': [], 'storageApplyCount': 0,
         'rebootRequests': 0, 'manualDockerStarts': 0, 'rootRuntimeQualified': False, 'bootBefore': d['bootId']}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert [s.strip() for s in serials] == [v['batchSerial'], v['uiSerial']]
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    ids = sorted({t['id'] for t in [*f['tasks'], *migration['tasks'], *generic['tasks']]})
    assert all(re.fullmatch('[a-f0-9]{64}', task) for task in ids)
    control_paths = ['/etc/config/fstab', '/etc/config/dockerd', '/etc/quickstart/storage/system-volumes.json',
                     '/etc/quickstart/storage/root-base-generation.json', '/etc/quickstart/storage/docker.json',
                     f['copiedHistoricalRegistrationArchive']]

    def controls():
        return m.remote('sha256sum ' + ' '.join(map(shlex.quote, control_paths))).strip()

    def tasks():
        return m.remote('sha256sum ' + ' '.join('/etc/quickstart/storage/tasks/' + task + '.json' for task in ids)).strip()

    def package_bytes():
        return m.remote('sha256sum ' + ' '.join(shlex.quote(line.split()[1]) for line in d['installedHashes'])).splitlines()

    def file_proof(file):
        return {'sha256': m.remote('sha256sum ' + shlex.quote(file)).split()[0],
                'attributes': m.remote('stat -c %a:%u:%g:%h ' + shlex.quote(file)).strip()}

    def container_state():
        c = json.loads(m.remote("docker inspect --format '{{json .}}' qs-m3-evidence"))
        assert c['Id'] == f['containerID'] == migration['after']['containerID']
        assert c['Image'] == migration['after']['imageID']
        assert c['State']['Running'] and c['HostConfig']['RestartPolicy']['Name'] == 'always'
        assert c['GraphDriver']['Data']['UpperDir'] == migration['after']['upper']
        return {'id': c['Id'], 'image': c['Image'], 'startedAt': c['State']['StartedAt'], 'pid': c['State']['Pid']}

    def observe(prior):
        deadline = time.monotonic() + 180
        r['sshUnavailableSamples'] = 0
        while True:
            try:
                identity = m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()
                assert len(identity) == 2 and identity[0] == v['dmi']
                boot = identity[1]
                assert re.fullmatch('[a-f0-9-]{36}', boot)
                if boot != d['bootId']:
                    assert not a.expected_boot_id or boot == a.expected_boot_id, 'continuation boot changed; stop before authentication'
                    break
            except RuntimeError:
                r['sshUnavailableSamples'] += 1
            assert time.monotonic() < deadline, 'new boot SSH readiness deadline; never repeat reboot'
            time.sleep(2)
        r['bootAfter'] = boot
        save()
        fence(boot)
        check('new boot on the original dedicated base VM and two disks', boot != prior['bootBefore'])
        m.create(boot)
        deadline = time.monotonic() + 120
        r['nativeStartupSamples'] = 0
        while True:
            fence(boot)
            try:
                c = json.loads(m.remote("docker inspect --format '{{json .}}' qs-m3-evidence"))
                if c['State']['Running']:
                    break
            except RuntimeError:
                pass
            r['nativeStartupSamples'] += 1
            save()
            assert time.monotonic() < deadline, 'native Docker/container startup deadline; no manual start'
            time.sleep(2)
        r['containerAfter'] = container_state()
        before = datetime.datetime.fromisoformat(prior['containerBefore']['startedAt'].replace('Z', '+00:00'))
        after = datetime.datetime.fromisoformat(r['containerAfter']['startedAt'].replace('Z', '+00:00'))
        check('native restart starts the identical migrated container in the new boot', after > before)
        check('SDK binaries Web native init and hotplug bytes survive boot', package_bytes() == d['installedHashes'])
        info = json.loads(m.remote("docker info --format '{{json .}}'"))
        check('native driver data-root and security options preserved', info['Driver'] == 'overlay2' and info['DockerRootDir'] == migration['after']['dataRoot'] and info['SecurityOptions'] == prior['securityBefore'])
        check('native dockerd still reports the exact connection patch marker', m.remote("docker version --format '{{.Server.GitCommit}}'").strip() == '41ca978-qs-native-backoff1')
        status = m.api('docker/')
        check('existing product reads the original active Docker target as ready', status['ready'] and status['runtime']['path'] == migration['after']['dataRoot'] and status['runtime']['containerIds'] == [f['containerID']] and status['handoff']['phase'] == 'active')
        snapshot = m.api('inventory/?refresh=1')
        assert snapshot['readState'] == 'fresh'
        target_uuid = status['handoff']['parameters']['target']['uuid']
        targets = [x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == target_uuid]
        assert len(targets) == 1, 'original Docker target UUID must resolve uniquely'
        target = targets[0]
        target_volumes = [x for x in prior['registryBefore']['volumes'] if x.get('fsUUID') == target_uuid]
        assert len(target_volumes) == 1
        target_volume = target_volumes[0]
        assert target['parents'] == ['lv:' + target_volume['uuid']]
        assert target_volume['autoMount'] and target_volume['mountPoint'] + '/docker' == migration['after']['dataRoot']
        verify_mounts(target, target_volume['mountPoint'], migration['after']['dataRoot'])
        r['targetMountsAfter'] = {'uuid': target_uuid, 'parents': target['parents'], 'mounts': target['mounts'], 'details': target['details']}
        source = next(x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == f['dockerSourceUUID'])
        check('target UUID and original source filesystem remain mounted explicitly', target['identity']['uuid'] == status['handoff']['parameters']['target']['uuid'] and source['mounts'] == [f['dockerSourcePath'].removesuffix('/docker')])
        selected = [volume for volume in prior['registryBefore']['volumes'] if volume['poolId'] == f['pool']['id']]
        assert len(selected) >= 5
        for volume in selected:
            lv = next(x for x in snapshot['resources'] if x['kind'] == 'lv' and x['details'].get('systemVolumeID') == volume['id'])
            assert lv['identity']['uuid'] == volume['uuid'] and lv['details']['systemVolumePurpose'] == 'generic'
            filesystems = [x for x in snapshot['resources'] if x['kind'] == 'filesystem' and x['parents'] == [lv['id']]]
            verify_generic_filesystems(volume, lv, filesystems,
                                       migration['after']['dataRoot'] if volume['id'] == target_volume['id'] else None)
        check('all created generic identities persist and NoMount choices remain unmounted', True)
        for label, file in [('source', migration['before']['upper'] + '/state/a'), ('target', migration['after']['upper'] + '/state/a')]:
            check('new boot retains ' + label + ' file bytes hardlinks mode and owner', file_proof(file) == migration['before']['file'])
        verified = m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-m3-evidence /qs-fixture')
        check('running original container verifies content symlink and xattr after boot', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in verified)
        check('fstab Docker binding registry history and base-generation bytes preserved', controls() == prior['controlBefore'])
        check('original accepted task bytes persist without replay', tasks() == prior['taskHashesBefore'])
        for task_id in ids:
            assert m.api('task/?id=' + task_id)['state'] == 'succeeded'
        check('backend reconciles all original terminal tasks by read-only queries', True)
        fence(boot)
        r.update(status='passed-ordinary-boot-native-consumer-continuity-only', taskIDs=ids,
                 controlAfter=controls(), taskHashesAfter=tasks(), genericVolumeCount=len(selected))
        save()

    try:
        if a.phase == 'request':
            assert a.prior is None
            fence(d['bootId'])
            check('pre-boot installed SDK bytes and root association remain exact', package_bytes() == d['installedHashes'])
            status = m.api('docker/')
            check('pre-boot original Docker handoff is active and ready', status['ready'] and status['handoff']['phase'] == 'active' and status['runtime']['path'] == migration['after']['dataRoot'])
            r['containerBefore'] = container_state()
            check('same migrated container is actually running with native restart policy', True)
            for label, file in [('source', migration['before']['upper'] + '/state/a'), ('target', migration['after']['upper'] + '/state/a')]:
                check('pre-boot retained ' + label + ' file attributes match', file_proof(file) == migration['before']['file'])
            info = json.loads(m.remote("docker info --format '{{json .}}'"))
            r['securityBefore'] = info['SecurityOptions']
            check('native Docker security remains enabled', any('name=seccomp' in item for item in r['securityBefore']))
            r['controlBefore'] = controls()
            r['taskHashesBefore'] = tasks()
            r['taskIDs'] = ids
            r['registryBefore'] = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
            r.update(status='one-boot-request-acceptance-unknown-never-repeat', rebootRequests=1)
            save()
            try:
                m.remote('sync\nreboot')
                r['requestReturned'] = True
            except RuntimeError:
                r['requestReturned'] = False
            save()
        else:
            assert a.prior
            prior = json.loads(a.prior.read_text())
            assert prior['phase'] == 'request' and prior['rebootRequests'] == 1 and prior['bootBefore'] == d['bootId']
            assert prior['status'] == 'one-boot-request-acceptance-unknown-never-repeat' and prior['taskIDs'] == ids
            observe(prior)
    except BaseException as exc:
        r.update(status='stopped-preserve-consumer-boot-and-original-records', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rebootRequests': r['rebootRequests'], 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
