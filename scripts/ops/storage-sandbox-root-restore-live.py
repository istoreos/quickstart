#!/usr/bin/env python3
"""Create one new test point and accept one production restore on the v2 VM."""
import argparse
import hashlib
import importlib.util
import json
import time
import urllib.request
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    boot = '5efdaab6-f8b8-4164-86fb-cf98aca3edf5'
    create_key = 'f3g-normal-point-c-20261201-r1'
    restore_key = 'f3g-normal-restore-c-20261201-r1'
    base_file = '/overlay/upper/root/qs-f3g-base-fence-r1'
    report = {'status': 'running', 'checks': [], 'beforeBootId': boot, 'createKey': create_key, 'key': restore_key, 'createApplyPosts': 0, 'restoreApplyPosts': 0}
    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()
    def journal():
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
    def preview(draft):
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api('sandbox/points/plans/', draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
    base_written = False
    try:
        check('fixed dedicated VM and restored boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-RESTORE-V2-20261201', 'QS-M4-RESTORE-V2-ROO', boot])
        root = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        report['root'] = root
        check('tested production API candidate installed before new point', m.remote('sha256sum /usr/sbin/quickstart').split()[0] == '20b332e7ba90f202eb529fdb2a3c3449cfcd6d37fb4a1d8ff64be7ed6f06b1b0')
        check('previous cleanup done and selected C keys unused', json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))['phase'] == 'done' and m.api('task-by-key/?key=' + create_key)['state'] == 'not-found' and m.api('task-by-key/?key=' + restore_key)['state'] == 'not-found')
        before = journal()
        report['pointRecordsBefore'] = before
        check('original B remains available and old A only used history', len(before['records']) == 2 and {p['point']['id']: p['point']['state'] for p in before['records']} == {'2b6f704b4e99bcdc696f3a0f108acc5c': 'used', '6d3f46e827a8f0fa800b7f80c833178d': 'available'})
        check('restored original version before point C', m.remote('cat /root/qs-f3-v2-version').strip() == 'version-a')
        ready = preview({'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'create', 'name': 'F3g HTTP 根恢复 C'})
        report['createApplyPosts'] = 1
        save()
        created = m.api('sandbox/points/apply/', {'plan': ready['plan'], 'idempotencyKey': create_key, 'confirmation': ready['confirmation'], 'acknowledged': True})
        report['createTaskId'] = created['id']
        deadline = time.monotonic() + 180
        while created['state'] in ['queued', 'running'] and time.monotonic() < deadline:
            time.sleep(1)
            created = m.api('task/?id=' + created['id'])
        check('new C created once with actual filesystem consistency', created['state'] == 'succeeded' and created['response']['point']['state'] == 'available' and created['response']['point']['consistency'] == 'filesystem')
        point = created['response']['point']
        report['pointId'] = point['id']
        report['pointRecordsAccepted'] = journal()
        record = next(p for p in report['pointRecordsAccepted']['records'] if p['point']['id'] == point['id'])
        report['snapshotUuid'] = record['snapshotUuid']
        m.remote('printf %s version-d > /root/qs-f3-v2-version && chmod 640 /root/qs-f3-v2-version && sync')
        report['nativeMetadataBefore'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        report['proofBefore'] = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /overlay/upper/etc/quickstart/storage/tasks/64658be88a2347247cd76b98a7bdd3735829ef1bd095c9134d2416e168b8dd38.json /overlay/upper/etc/quickstart/storage/tasks/a961c85df9fb6e8e3ad34fed005edac1df11266efa8649df856143a1694a25ed.json /root/qs-f3-v2-anchor /mnt/f3-v2-independent/f3-independent /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')
        draft = {'owner': 'system', 'sourceId': root['volume']['id'], 'action': 'restore', 'pointId': point['id']}
        first = preview(draft)
        check('normal restore plan binds original root point base snapshot and boot', first['plan']['request']['action'] == 'recovery-restore' and first['point']['id'] == point['id'] and first['plan']['request']['parameters']['rootBootId'] == boot and first['plan']['request']['parameters']['rootSnapshotUuid'] == record['snapshotUuid'] and first['plan']['request']['parameters']['rootBase'] == record['root']['base'])
        check('preflight and cancel do not change point journal or restore task', journal() == report['pointRecordsAccepted'] and m.api('task-by-key/?key=' + restore_key)['state'] == 'not-found')
        # Only an owned, nonexisting base probe is created and removed. This is
        # the normal writable startup-control base, never claimed readonly.
        m.remote('test ! -e ' + base_file + ' && test ! -L ' + base_file + ' && (set -C; printf %s f3g-base-change > ' + base_file + ')')
        base_written = True
        try:
            preview(draft)
        except RuntimeError as exc:
            check('changed base refuses restore before acceptance', 'ROOT_RESTORE_POINT_UNAVAILABLE' in str(exc) or 'ROOT_RECOVERY_BASE_CHANGED' in str(exc))
        else:
            raise AssertionError('base change admitted')
        m.remote('test ! -L ' + base_file + ' && test "$(cat ' + base_file + ')" = f3g-base-change && rm ' + base_file)
        base_written = False
        ready = preview(draft)
        payload = {'plan': ready['plan'], 'idempotencyKey': restore_key, 'confirmation': ready['confirmation'], 'acknowledged': True}
        report['expectedTaskId'] = hashlib.sha256(json.dumps(restore_key, separators=(',', ':')).encode()).hexdigest()
        # Keep the exact signed plan private, for explicit idempotency checks
        # after success. An unknown response is queried, never resubmitted.
        private = Path('/tmp/qs-f3g-restore-c-private-request.json')
        with private.open('x') as handle:
            private.chmod(0o600)
            json.dump(payload, handle, ensure_ascii=False)
        report['restoreApplyPosts'] = 1
        report['status'] = 'acceptance-unknown-original-key-only'
        save()
        session = json.loads(m.SESSION.read_text())
        request = urllib.request.Request('http://127.0.0.1:24380/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/', data=json.dumps(payload, ensure_ascii=False).encode(), headers={'Cookie': 'sysauth_http=' + session['sid'], 'Content-Type': 'application/json'})
        with urllib.request.urlopen(request, timeout=180):
            pass
        report['applyResponseBodyDiscarded'] = True
        report['status'] = 'accepted-response-discarded-original-task-and-boot-readback-required'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-task-and-point', str(exc)
        save()
        raise
    finally:
        if base_written:
            m.remote('test ! -L ' + base_file + ' && test "$(cat ' + base_file + ')" = f3g-base-change && rm ' + base_file)
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'pointId': report.get('pointId'), 'restoreApplyPosts': report['restoreApplyPosts']}))


if __name__ == '__main__':
    main()
