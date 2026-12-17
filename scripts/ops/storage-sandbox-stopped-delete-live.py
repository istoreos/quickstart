#!/usr/bin/env python3
"""Delete one exact owned maintenance-VM point; later commands only observe."""
import argparse
import hashlib
import importlib.util
import json
import os
import re
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--point', required=True)
    p.add_argument('--key', required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    assert re.fullmatch('[a-f0-9]{32}', a.point) and re.fullmatch('[a-z0-9-]{8,96}', a.key)
    data = json.loads(a.data.read_text())
    assert data['status'] == 'passed-maintenance-stopped-delete-data-baseline'
    root = data['root']
    assert root['taskId'] == '096b09f9b3ea8e626f44a6b4e6dfc34f25bf2c7d6e4f15c0cf4b0f3014311747'
    point = next(r for r in data['pointRecords']['records'] if r['point']['id'] == a.point)
    assert point['point']['state'] not in ['deleted', 'used'] and point['snapshotUuid'] != root['volume']['uuid']
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    report = {'status': 'preflight', 'checks': [], 'applyCount': 0, 'root': root, 'point': point,
              'key': a.key, 'expectedTaskId': hashlib.sha256(json.dumps(a.key).encode()).hexdigest(), 'dataEvidence': str(a.data)}

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def fence(boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', boot]

    try:
        boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
        fence(boot)
        m.create(boot)
        status = m.api('sandbox/')
        assert status['state'] == 'stopped' and status['association']['taskId'] == root['taskId']
        report['beforeBootId'], report['exitTaskId'] = boot, status['maintenance']['taskId']
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords']
        report['pointRecordsBefore'] = data['pointRecords']
        report['protectedProofCommand'] = 'sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /overlay/upper/etc/quickstart/storage/tasks/' + report['exitTaskId'] + '.json /etc/config/fstab /root/qs-f4a-root-data /mnt/f4a-independent/f4a-peer /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard'
        report['protectedProofBefore'] = m.remote(report['protectedProofCommand'])
        report['nativeMetadataBefore'] = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid ' + root['pool']['vgName']))
        report['checks'].append('exact owned stopped root and retained point metadata/history before operation')
        assert m.api('task-by-key/?key=' + a.key)['state'] == 'not-found', 'observe existing acceptance; never apply again'
        deadline = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/points/plans/', {'owner': 'system', 'action': 'delete', 'sourceId': root['volume']['id'], 'pointId': a.point})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
        params = preview['plan']['request']['parameters']
        assert preview['plan']['request']['action'] == 'recovery-delete' and params['rootTaskId'] == root['taskId'] and params['rootExitTaskId'] == report['exitTaskId'] and params['rootBootId'] == boot and params['rootSnapshotUuid'] == point['snapshotUuid'] and params['draft']['pointId'] == a.point
        assert m.remote(report['protectedProofCommand']) == report['protectedProofBefore']
        report['checks'].append('signed exact exit/boot/snapshot review changed no control or data')
        private = Path('/tmp/qs-' + a.key + '-private-request.json')
        payload = {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': a.key}
        with open(private, 'x', opener=lambda path, flags: os.open(path, flags, 0o600)) as f:
            json.dump(payload, f, ensure_ascii=False)
        fence(boot)
        report['status'], report['applyCount'] = 'acceptance-unknown-query-original-key-only', 1
        save()
        task = m.api('sandbox/points/apply/', payload)
        assert task['id'] == report['expectedTaskId']
        report['status'], report['responseDiscarded'] = 'response-discarded-query-original-key-only', True
    except BaseException as exc:
        report['error'], report['status'] = str(exc), 'failed-preserve-original-root-point-and-task'
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'taskId': report['expectedTaskId'], 'applyCount': report['applyCount']}))


if __name__ == '__main__':
    main()
