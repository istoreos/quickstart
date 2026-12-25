#!/usr/bin/env python3
"""Read-only original-task and actual-root outcome for rootqual enable."""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import time

from storage_native_readiness import await_new_boot, native_fixture


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'prior', 'base-evidence', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--expected-boot-id', help='bind read-only continuation to the already observed new boot')
    a = p.parse_args()
    v, before, base = [json.loads(path.read_text()) for path in [a.started, a.prior, a.base_evidence]]
    native_fixture(v)
    assert v['dmi'] == before['dmi'] == base['dmi']
    assert before['status'] == 'accepted-awaiting-real-root-boot-query-only' and before['rootEnableApplyCount'] == 1
    assert before['beforeBootId'] == base['bootId']
    private = json.loads(a.private_submission.read_text())['root-enable']
    assert private['taskID'] == before['rootTaskID'] and re.fullmatch('[a-f0-9]{32}', private['key'])
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'deploymentKind': v.get('deploymentKind', 'native-sdk'), 'SDKQualified': v.get('deploymentKind') != 'manual-payload', 'status': 'native-root-outcome-pending', 'checks': [], 'rootEnableApplyCount': 0, 'rebootRequests': 0,
         'manualServiceStarts': 0, 'rootTaskID': before['rootTaskID'], 'rootRuntimeQualified': False}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence(boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])

    try:
        boot = await_new_boot(m.remote, before['beforeBootId'], v['dmi'], expected=a.expected_boot_id)
        fence(boot)
        r['bootId'] = boot
        check('new kernel boot on exact original dedicated guest and disks', True)
        m.create(boot)
        deadline = time.monotonic() + 120
        while True:
            task = m.api('task/?id=' + before['rootTaskID'])
            if task['state'] not in ['queued', 'running', 'awaiting-reboot']:
                break
            assert time.monotonic() < deadline, 'only original root task reconciliation may continue'
            time.sleep(2)
        r['taskState'], r['taskError'] = task['state'], task.get('error', '')
        check('owning backend reconciles original accepted task', task['state'] == 'succeeded')
        found = m.api('task-by-key/?key=' + private['key'])
        check('private original acceptance key resolves to the same terminal task', found['state'] == 'found' and found['task']['id'] == before['rootTaskID'] and found['task']['state'] == 'succeeded')
        root = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        r['rootAssociation'] = root
        check('active association retains original LV FS VG and new observed boot', root['taskId'] == before['rootTaskID'] and root['phase'] == 'active' and root['observedBootId'] == boot and root['volume']['uuid'] == before['rootVolume']['uuid'] and root['volume']['fsUUID'] == before['rootVolume']['fsUUID'] and root['pool']['vgUUID'] == before['pool']['vgUUID'] and root['baseUuid'] == v['baseUuid'])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        rows = [line.split() for line in mounts.splitlines()]
        host_roots = [row for row in rows if row[4] == '/']
        backing = [row for row in rows if row[4] == '/ext_overlay']
        check('actual root upper and work use the complete managed LV filesystem', len(host_roots) == 1 and 'upperdir=/ext_overlay/upper' in host_roots[0][-1].split(',') and 'workdir=/ext_overlay/work' in host_roots[0][-1].split(',') and len(backing) == 1 and backing[0][3] == '/' and backing[0][backing[0].index('-') + 1] == 'ext4' and 'rw' in backing[0][5].split(','))
        marker = json.loads(m.remote('cat /ext_overlay/.quickstart-root.json'))
        check('volume marker keeps original LV VG and filesystem identities', marker['lvUuid'] == before['rootVolume']['uuid'] and marker['vgUuid'] == before['pool']['vgUUID'] and marker['fsUuid'] == before['rootVolume']['fsUUID'])
        alias = m.remote('stat -Lc %d:%i /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines()
        check('global control remains bound outside the managed root', len(alias) == 2 and alias[0] == alias[1])
        check('base filesystem UUID remains the original fresh-artifact identity', m.remote('blkid -s UUID -o value /dev/sda3').strip() == v['baseUuid'])
        actual = m.remote('sha256sum ' + ' '.join(line.split()[1] for line in base['installedHashes'])).splitlines()
        check('live SDK backend guard Web gateway and native Docker bytes retained', actual == base['installedHashes'])
        audit = json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'))
        check('immutable firmware owner and kernel identity retained', audit == base['firmwareAudit'])
        anchor = '/root/qs-native-root-anchor'
        evidence = {'sha256': m.remote('sha256sum ' + anchor).split()[0], 'attributes': m.remote('stat -c %a:%u:%g:%h ' + anchor).strip()}
        check('root anchor bytes mode owner and hardlinks retained', evidence == before['anchorBefore'])
        check('mount Docker registration and base-generation bytes retained', m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json') == before['controlBefore'])
        deadline = time.monotonic() + 120
        while True:
            docker = m.api('docker/')
            if docker['ready']:
                break
            assert time.monotonic() < deadline, 'native Docker startup only; never manually start'
            time.sleep(2)
        container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        check('native startup retains identical independent container and image', docker['runtime']['path'] == before['dockerDataRoot'] and container['Id'] == before['containerID'] and container['Image'] == before['imageID'] and container['State']['Running'])
        verified = m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture')
        check('original independent container re-verifies bytes hardlinks symlink and xattr', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in verified)
        status = m.api('sandbox/')
        r['sandboxAfter'] = status
        check('production status verifies running managed LV and original root task', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['kind'] == 'managed-lv' and status['current']['uuid'] == before['rootVolume']['fsUUID'] and status['association']['taskId'] == before['rootTaskID'])
        fence(boot)
        r.update(status='passed-native-SDK-managed-root-enable-and-independent-consumer-only',
                 rootRuntimeQualified=True, rootPointsAndMaintenanceQualified=False,
                 containerID=container['Id'], imageID=container['Image'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-native-root-task', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rootEnableApplyCount': 0, 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
