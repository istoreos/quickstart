#!/usr/bin/env python3
"""Create bounded fixtures only in the new fenced reset VM, one apply per key."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--fixture', type=Path, required=True)
    p.add_argument('--lab', choices=['reset', 'config', 'partial', 'c3', 'commit'], default='reset')
    p.add_argument('--mount-scene', choices=['same', 'different'], default='different')
    p.add_argument('--partial-files', action='store_true', help='4096 owned upper-only leaves for the separate partial-unlink VM')
    p.add_argument('--phase', choices=['base', 'running'], required=True)
    p.add_argument('--enabled', type=Path)
    p.add_argument('--base-data', type=Path)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    p.add_argument('--fixture-tag', choices=['base-fault', 'clear-fault'])
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    assert not a.fixture_tag or a.lab == 'commit'
    assert not a.partial_files or a.lab == 'partial' and a.phase == 'running'
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    fixture = json.loads(a.fixture.read_text())
    assert fixture.get('fixtureTag') == a.fixture_tag
    assert fixture['status'] == 'passed' and fixture['kind'] == ('fixed-v5-commit-production-raw-fixture' if a.lab=='commit' else 'fixed-v4-config-production-raw-fixture' if a.lab in ['config', 'partial', 'c3'] else 'fixed-v3-reset-production-raw-fixture')
    enabled = json.loads(a.enabled.read_text()) if a.enabled else None
    base_data = json.loads(a.base_data.read_text()) if a.base_data else None
    assert a.phase == 'base' or enabled and base_data and enabled['status'] == ('passed-actual-v5-root-enable' if a.lab=='commit' else 'passed-actual-v4-root-enable' if a.lab in ['config', 'partial', 'c3'] else 'passed-actual-v3-root-enable') and base_data['status'] == ('passed-commit-base-data' if a.lab=='commit' else 'passed-reset-base-data')
    boot = fixture['boot'] if a.phase == 'base' else enabled['bootId']
    report = {'status': 'preparing-owned-reset-data', 'phase': a.phase, 'bootId': boot, 'checks': [], 'tasks': [], 'resetApplyCount': 0, 'mountScene': a.mount_scene, 'lab': a.lab}
    if a.fixture_tag:
        report['fixtureTag'] = a.fixture_tag

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == (['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot] if a.lab=='commit' else ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot] if a.lab in ['config', 'partial', 'c3'] else ['QS-M4-RESET-20261201', 'QS-M4-RESET-ROOT    ', boot])
        if a.fixture_tag:
            assert m.SSH[m.SSH.index('-p') + 1] == ('26072' if a.fixture_tag == 'base-fault' else '26172')
            assert m.remote('grep -Fq qs_interrupt_commit_fixture /rom/usr/sbin/mount_root && echo test-firmware').strip() == 'test-firmware'

    def action(draft, label, point=False):
        fence()
        key = ('f4d-commit-data-' if a.lab=='commit' else 'f4c-c3-data-' if a.lab == 'c3' else 'f4c-partial-data-' if a.lab == 'partial' else 'f4c-config-data-' if a.lab == 'config' else 'f4c-reset-data-') + label + '-20261201-r' + str(a.attempt)
        if a.fixture_tag:
            key = 'f4d-commit-' + a.fixture_tag + '-data-' + label + '-20261202-r' + str(a.attempt)
        assert m.api('task-by-key/?key=' + key)['state'] == 'not-found', 'continue only the recorded original task, never rerun this fixture'
        receipt = {'key': key, 'applyCount': 0, 'state': 'preflight'}
        report['tasks'].append(receipt)
        save()
        until = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/points/plans/' if point else 'lvm/plans/', draft if point else {'operations': [draft]})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(1)
        fence()
        receipt['applyCount'], receipt['state'] = 1, 'acceptance-unknown-query-original-key-only'
        save()
        task = m.api('sandbox/points/apply/' if point else 'layout/apply/', {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': key})
        receipt['id'] = task['id']
        save()
        until = time.monotonic() + 180
        while task['state'] in ['queued', 'running'] and time.monotonic() < until:
            time.sleep(1)
            task = m.api('task/?id=' + task['id'])
        receipt['state'], receipt['steps'] = task['state'], task['steps']
        save()
        assert task['state'] == 'succeeded', task.get('error')
        return task

    try:
        fence()
        m.create(boot)
        if a.phase == 'base':
            check('no existing sandbox or reset intent', m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent')
            action({'kind': 'initialize-system-volume', 'resourceId': fixture['otherResourceId'], 'initialization': 'mount', 'mountPoint': '/mnt/f4c-before', 'autoMount': True}, 'peer-before-enable')
            fence()
            m.remote('set -eu; test ! -e /mnt/f4c-before/f4c-peer; test ! -e /root/qs-f4c-base-anchor; test ! -e /root/qs-f4c-root-change; test ! -e /root/qs-f4c-whiteout; printf %s f4c-peer-preserved > /mnt/f4c-before/f4c-peer; printf %s f4c-base-preserved > /root/qs-f4c-base-anchor; printf %s f4c-base-value > /root/qs-f4c-root-change; printf %s f4c-whiteout-base > /root/qs-f4c-whiteout; chmod 640 /mnt/f4c-before/f4c-peer /root/qs-f4c-base-anchor /root/qs-f4c-root-change /root/qs-f4c-whiteout; sync')
            if a.mount_scene == 'same':
                new_task = action({'kind': 'create-system-volume', 'resourceId': fixture['poolResourceID'], 'purpose': 'generic', 'bytes': '134217728', 'name': 'F4c 基础独立数据', 'initialization': 'mount', 'mountPoint': '/mnt/f4c-new', 'autoMount': True}, 'new-peer-before-enable')
                report['newVolume'] = new_task['plan']['request']['parameters']['operations'][0]['volume']
            report['fstabSHA256'] = m.remote('sha256sum /etc/config/fstab').split()[0]
            report['registry'] = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json'))
            peer = next(v for v in report['registry']['volumes'] if v['id'] == fixture['otherVolumeId'])
            check('pre-enable peer UUID and automatic target recorded', peer['fsUUID'] and peer['mountPoint'] == '/mnt/f4c-before' and peer['autoMount'])
            report['peer'] = peer
            report['fileProof'] = m.remote('sha256sum /mnt/f4c-before/f4c-peer /root/qs-f4c-base-anchor /root/qs-f4c-root-change; stat -c %a:%u:%g /mnt/f4c-before/f4c-peer /root/qs-f4c-base-anchor')
        else:
            root = enabled['root']
            check('actual original managed root', m.api('sandbox/')['current']['lvUuid'] == root['volume']['uuid'])
            check('base and independent data copied unchanged', m.remote('sha256sum /root/qs-f4c-base-anchor').split()[0] == hashlib.sha256(b'f4c-base-preserved').hexdigest() and m.remote('sha256sum /mnt/f4c-before/f4c-peer').split()[0] == hashlib.sha256(b'f4c-peer-preserved').hexdigest())
            if a.mount_scene == 'different':
                # Explicit negative fixture changes only the current root view.
                action({'kind': 'unmount-system-volume', 'resourceId': fixture['otherResourceId']}, 'peer-unmount-after-enable')
                action({'kind': 'mount-system-volume', 'resourceId': fixture['otherResourceId'], 'mountPoint': '/mnt/f4c-after', 'autoMount': True}, 'peer-remount-after-enable')
                new_task = action({'kind': 'create-system-volume', 'resourceId': fixture['poolResourceID'], 'purpose': 'generic', 'bytes': '134217728', 'name': 'F4c 开启后独立数据', 'initialization': 'mount', 'mountPoint': '/mnt/f4c-new', 'autoMount': True}, 'new-peer-after-enable')
                report['newVolume'] = new_task['plan']['request']['parameters']['operations'][0]['volume']
            else:
                assert base_data['mountScene'] == 'same'
                report['newVolume'] = base_data['newVolume']
            peer_target = '/mnt/f4c-before' if a.mount_scene == 'same' else '/mnt/f4c-after'
            report['peerTarget'] = peer_target
            fence()
            m.remote('set -eu; test ! -e /mnt/f4c-new/f4c-new-peer; test ! -e /root/qs-f4c-root-link; test ! -e /root/qs-f4c-peer-link; test -f /root/qs-f4c-whiteout; printf %s f4c-new-peer-preserved > /mnt/f4c-new/f4c-new-peer; chmod 640 /mnt/f4c-new/f4c-new-peer; printf %s f4c-point-a > /root/qs-f4c-root-change; ln /root/qs-f4c-root-change /root/qs-f4c-root-link; ln -s /mnt/f4c-new/f4c-new-peer /root/qs-f4c-peer-link; rm /root/qs-f4c-whiteout; sync')
            for label in ['A', 'B']:
                if label == 'B':
                    fence()
                    m.remote('printf %s f4c-point-b > /root/qs-f4c-root-change && sync')
                task = action({'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'F4c 重置前 ' + label}, 'point-' + label.lower(), point=True)
                report['point' + label] = task['response']['point']
                check('point ' + label + ' filesystem consistency', task['response']['point']['consistency'] == 'filesystem')
            fence()
            m.remote('printf %s f4c-running-change > /root/qs-f4c-root-change && sync')
            if a.partial_files:
                fence()
                m.remote('set -eu; test ! -e /root/qs-reset-partial-files; test ! -e /overlay/upper/root/qs-reset-partial-files; umask 027; mkdir -m 700 /root/qs-reset-partial-files; qs_n=0; while test "$qs_n" -lt 4096; do qs_leaf=$(printf "f%06d" "$qs_n"); printf %s qs-partial-delete-sentinel > "/root/qs-reset-partial-files/$qs_leaf"; qs_n=$((qs_n+1)); done; sync')
                count = int(m.remote('find /root/qs-reset-partial-files -type f | wc -l').strip())
                check('4096 upper-only original leaves synced before partial reset', count == 4096 and m.remote('test ! -e /overlay/upper/root/qs-reset-partial-files && echo base-absent').strip() == 'base-absent')
                report['partialFiles'] = {'count': count, 'directory': '/root/qs-reset-partial-files', 'payloadSHA256': hashlib.sha256(b'qs-partial-delete-sentinel').hexdigest()}
            report['root'] = root
            report['baseDataEvidence'] = str(a.base_data)
            report['pointRecords'] = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
            report['registry'] = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json'))
            peer = next(v for v in report['registry']['volumes'] if v['id'] == fixture['otherVolumeId'])
            new_peer = next(v for v in report['registry']['volumes'] if v['id'] == report['newVolume']['id'])
            report['peer'], report['newVolume'] = peer, new_peer
            check('existing peer UUID and expected target retained', peer['fsUUID'] == base_data['peer']['fsUUID'] and peer['mountPoint'] == peer_target and peer['autoMount'])
            check('second independent peer remains mounted', new_peer['fsUUID'] and new_peer['mountPoint'] == '/mnt/f4c-new' and new_peer['autoMount'])
            check('two original physical point records retained', len(report['pointRecords']['records']) == 2 and len({v['point']['id'] for v in report['pointRecords']['records']}) == 2)
            report['fstabSHA256'] = m.remote('sha256sum /etc/config/fstab').split()[0]
            report['baseFstabSHA256'] = m.remote('sha256sum /overlay/upper/etc/config/fstab').split()[0]
            check('expected configuration relation to preserved base', (report['fstabSHA256'] == report['baseFstabSHA256']) == (a.mount_scene == 'same') and report['baseFstabSHA256'] == base_data['fstabSHA256'])
            report['fileProof'] = m.remote('sha256sum /root/qs-f4c-root-change /root/qs-f4c-root-link ' + peer_target + '/f4c-peer /mnt/f4c-new/f4c-new-peer /overlay/upper/root/qs-f4c-base-anchor; stat -c %i:%h:%a:%u:%g /ext_overlay/upper/root/qs-f4c-root-change /ext_overlay/upper/root/qs-f4c-root-link; stat -c %d:%i /ext_overlay /ext_overlay/upper /ext_overlay/work; readlink /root/qs-f4c-peer-link')
            report['directoryProof'] = m.remote('stat -c %i:%a:%u:%g /ext_overlay/upper /ext_overlay/work')
            report['independentFileStats'] = m.remote('stat -c %i:%h:%a:%u:%g ' + peer_target + '/f4c-peer /mnt/f4c-new/f4c-new-peer').splitlines()
            report['nativeMetadata'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + shlex.quote(root['pool']['vgName'])))
            report['controlProof'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard /ext_overlay/.quickstart-root.json')
            check('original enable history immutable', m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == enabled['originalEnableTaskSHA256'])
        report['status'] = ('passed-commit-' if a.lab=='commit' else 'passed-reset-') + a.phase + '-data'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-owned-data-and-original-tasks', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'tasks': len(report['tasks']), 'checks': len(report['checks']), 'resetApplyCount': 0, 'mountScene': a.mount_scene, 'lab': a.lab}))


if __name__ == '__main__':
    main()
