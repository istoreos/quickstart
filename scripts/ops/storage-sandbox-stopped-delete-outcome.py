#!/usr/bin/env python3
"""Observe only the original stopped-root point deletion; never replay it."""
import argparse
import importlib.util
import json
import shlex
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    r = json.loads(a.request.read_text())
    assert r['applyCount'] == 1 and r['expectedTaskId'] and r['point']['snapshotUuid'] != r['root']['volume']['uuid']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    root, selected = r['root'], r['point']
    report = {'status': 'observing-original-delete-only', 'checks': [], 'applyCount': 0, 'rebootRequests': 0, 'taskId': r['expectedTaskId'], 'bootId': r['beforeBootId']}

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def metadata_identity(v):
        return {lv['lv_uuid']: {k: lv[k] for k in ['origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for g in v['report'] for lv in g['lv']}

    try:
        check('exact dedicated source and same actual base boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', r['beforeBootId']])
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + r['key'])
            assert found['state'] == 'found' and found['task']['id'] == r['expectedTaskId']
            task = found['task']
            if task['state'] in ['succeeded', 'failed', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original deletion remains unknown; never submit again')
            time.sleep(1)
        report['task'] = {k: task[k] for k in ['id', 'state', 'steps', 'response', 'error'] if k in task}
        check('original key finds only successful deletion and exact selected point', task['state'] == 'succeeded' and task['response']['point']['id'] == selected['point']['id'] and task['response']['point']['state'] == 'deleted')
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        report['pointRecords'] = actual
        expected = json.loads(json.dumps(r['pointRecordsBefore']))
        for point in expected['records']:
            if point['point']['id'] == selected['point']['id']:
                point['point']['state'] = 'deleted'
                point['deletion'] = {'taskId': task['id'], 'state': 'done'}
        check('only selected state and original deletion reference changed; creation freeze runtime base and other histories retained', actual == expected)
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
        report['nativeMetadata'] = metadata
        before = metadata_identity(r['nativeMetadataBefore'])
        del before[selected['snapshotUuid']]
        check('only the exact selected snapshot disappeared; original LV peer remaining point thin IDs origin and pool identities retained', metadata_identity(metadata) == before)
        origin = next(lv for g in metadata['report'] for lv in g['lv'] if lv['lv_uuid'] == root['volume']['uuid'])
        number = origin['lv_kernel_major'] + ':' + origin['lv_kernel_minor']
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        check('retained root remains unmounted at every path', not any(line.split()[2] == number for line in mounts.splitlines()))
        report['protectedProof'] = m.remote(r['protectedProofCommand'])
        check('original root controls registry enable exit histories fstab base file independent data and ROM unchanged', report['protectedProof'] == r['protectedProofBefore'])
        status = m.api('sandbox/')
        check('actual original base and stable stopped association remain; no initialization or reboot', status['state'] == 'stopped' and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['bootId'] == r['beforeBootId'] and status['association']['taskId'] == root['taskId'] and status['maintenance']['taskId'] == r['exitTaskId'])
        report['status'] = 'passed-real-stopped-point-delete-original-root-and-other-point-retained'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-delete-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'applyCount': 0, 'taskId': r['expectedTaskId']}))


if __name__ == '__main__':
    main()
