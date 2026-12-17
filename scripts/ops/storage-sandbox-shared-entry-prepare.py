#!/usr/bin/env python3
"""Prepare two raw volumes through existing production APIs in the fixed M4e VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--boot', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    api = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(api)
    assert api.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-SHARED-ENTRY-20261130'
    assert api.remote('cat /proc/sys/kernel/random/boot_id').strip() == args.boot
    assert api.remote('cat /sys/class/block/nvme0n1/device/serial').strip() == 'QS-M4E-ROOT-20261130'
    status = api.api('sandbox/')
    assert status['readState'] == 'fresh' and status['current']['kind'] == 'base'
    assert status['current']['uuid'] == 'aeff47af-c4e3-43a2-a78b-92f13cfe5655'
    assert status['association'] is None
    inventory = api.api('inventory/?refresh=1')
    sources = [r for r in inventory['resources'] if r['identity']['key'] == 'serial:QS-M4E-ROOT-20261130']
    assert len(sources) == 1
    source = sources[0]
    assert source['kind'] == 'disk' and source['capacity']['blockBytes'] == '8589934592'
    assert source['identity']['reliable'] and not source['protected'] and not source['readOnly']
    report = {'kind': 'fixed-M4e-production-raw-fixture', 'boot': args.boot, 'sourceID': source['id'], 'tasks': []}
    args.out.mkdir(parents=True, exist_ok=True)

    def save():
        (args.out / 'fixture.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def apply(draft, label):
        key = hashlib.sha256(('m4e-20261130-' + label).encode()).hexdigest()[:32]
        lookup = api.api('task-by-key/?key=' + key)
        if lookup['state'] == 'found':
            task = lookup['task']
        else:
            assert lookup['state'] == 'not-found'
            preview = api.api('lvm/plans/', {'operations': [draft]})
            request = preview['plan']['request']
            operation = request['parameters']['operations'][0]
            assert request['action'] == 'system-lvm' and operation['kind'] == draft['kind']
            bound = operation['source'] if draft['kind'] == 'create-system-pool' else operation['target']
            assert bound['id'] == draft['resourceId']
            task = api.api('layout/apply/', {'plan': preview['plan'], 'idempotencyKey': key,
                                           'confirmation': preview['confirmation'], 'acknowledged': True})
        for _ in range(120):
            task = api.api('task/?id=' + task['id'])
            if task['state'] not in ('queued', 'running'):
                break
            time.sleep(1)
        report['tasks'].append({'id': task['id'], 'state': task['state'], 'steps': task['steps']})
        save()
        assert task['state'] == 'succeeded', task.get('error')
        return task

    pool_task = apply({'kind': 'create-system-pool', 'resourceId': source['id']}, 'pool')
    pool_id = pool_task['plan']['request']['parameters']['operations'][0]['pool']['id']
    inventory = api.api('inventory/?refresh=1')
    pools = [r for r in inventory['resources'] if r['kind'] == 'thin-pool' and r.get('details', {}).get('systemPoolID') == pool_id]
    assert len(pools) == 1 and pools[0]['owner'] == 'system'
    report['poolResourceID'] = pools[0]['id']
    report['poolId'] = pool_id
    for label, name, size in [('root', 'M4e 系统沙箱', '4294967296'), ('other', 'M4e 备用空白卷', '67108864')]:
        task = apply({'kind': 'create-system-volume', 'resourceId': pools[0]['id'], 'purpose': 'generic',
                      'bytes': size, 'name': name, 'initialization': 'raw'}, label)
        volume = task['plan']['request']['parameters']['operations'][0]['volume']
        report[label + 'VolumeId'] = volume['id']
    status = api.api('sandbox/')
    assert status['state'] == 'off' and status['association'] is None
    report['candidates'] = status['candidates']
    for label in ['root', 'other']:
        candidates = [c for c in status['candidates'] if c['volumeId'] == report[label + 'VolumeId']]
        assert len(candidates) == 1 and candidates[0]['reason'] == '', candidates
        report[label + 'ResourceId'] = candidates[0]['resourceId']
    report['status'] = 'passed'
    save()
    print(json.dumps({'status': 'passed', 'tasks': len(report['tasks']), 'candidates': len(status['candidates'])}))


if __name__ == '__main__':
    main()
