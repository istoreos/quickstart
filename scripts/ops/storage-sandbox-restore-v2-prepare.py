#!/usr/bin/env python3
"""Prepare fresh root/peer raw volumes through real APIs in the dedicated v2 VM."""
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
    parser.add_argument('--lab', choices=['restore-v2', 'interrupt', 'maintenance', 'reset', 'config', 'partial', 'c3', 'commit'], default='restore-v2')
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    parser.add_argument('--fixture-tag', choices=['base-fault', 'clear-fault'])
    parser.add_argument('--candidate', type=Path, help='explicit candidate evidence for reset-only VM')
    parser.add_argument('--resume-busy', type=Path, help='recorded explicitly rejected preparation; preserve its original key')
    args = parser.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    api = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(api)
    assert not args.fixture_tag or args.lab == 'commit'
    if args.fixture_tag:
        ssh_port, http_port = (26072, 26080) if args.fixture_tag == 'base-fault' else (26172, 26180)
        assert api.SSH[api.SSH.index('-p') + 1] == str(ssh_port) and 'http://127.0.0.1:' + str(http_port) + '/' in Path(args.private_helper).read_text()
        assert api.remote('grep -Fq qs_interrupt_commit_fixture /rom/usr/sbin/mount_root && echo test-firmware').strip() == 'test-firmware'
    dmi = 'QS-M4-INTERRUPT-20261201' if args.lab == 'interrupt' else 'QS-M4-RESTORE-V2-20261201'
    serial = 'QS-M4-INTERRUPT-ROOT' if args.lab == 'interrupt' else 'QS-M4-RESTORE-V2-ROO'
    if args.lab == 'maintenance':
        dmi, serial = 'QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT'
    if args.lab == 'reset':
        dmi, serial = 'QS-M4-RESET-20261201', 'QS-M4-RESET-ROOT'
    if args.lab in ['config', 'partial', 'c3', 'commit']:
        dmi, serial = 'QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT'
    if args.lab == 'commit':
        dmi, serial = 'QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT'
    assert api.remote('cat /sys/class/dmi/id/product_serial').strip() == dmi
    assert api.remote('cat /proc/sys/kernel/random/boot_id').strip() == args.boot
    assert api.remote('cat /sys/class/block/nvme0n1/device/serial').strip() == serial
    if args.lab in ['maintenance', 'reset', 'config', 'partial', 'c3', 'commit']:
        candidate_file = 'docs/product/storage-production-20261130/M4/maintenance/candidate-artifacts-r1.json' if args.lab == 'maintenance' else 'docs/product/storage-production-20261130/M4/maintenance-reset/c2/candidate-artifacts-r2.json'
        if args.lab in ['reset', 'config', 'partial', 'c3', 'commit'] and args.candidate:
            candidate_file = args.candidate
        candidate = json.loads(Path(candidate_file).read_text())
        actual = api.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js').splitlines()
        assert [line.split()[0] for line in actual] == [candidate['backendSHA256'], candidate['guardSHA256'], candidate['indexSHA256']], 'candidate not fully deployed; no resource preparation'
    status = api.api('sandbox/')
    assert status['readState'] == 'fresh' and status['current']['kind'] == 'base'
    assert status['current']['uuid'] == 'aeff47af-c4e3-43a2-a78b-92f13cfe5655'
    assert status['association'] is None
    inventory = api.api('inventory/?refresh=1')
    sources = [r for r in inventory['resources'] if r['identity']['key'] == 'serial:' + serial]
    assert len(sources) == 1
    source = sources[0]
    assert source['kind'] == 'disk' and source['capacity']['blockBytes'] == '8589934592'
    assert source['identity']['reliable'] and not source['protected'] and not source['readOnly']
    report = {'kind': 'fixed-v2-production-raw-fixture', 'boot': args.boot, 'sourceID': source['id'], 'tasks': []}
    if args.fixture_tag:
        report['fixtureTag'] = args.fixture_tag
    if args.lab == 'reset':
        report['kind'] = 'fixed-v3-reset-production-raw-fixture'
    if args.lab in ['config', 'partial', 'c3', 'commit']:
        report['kind'] = 'fixed-v4-config-production-raw-fixture'
    if args.lab == 'commit':
        report['kind'] = 'fixed-v5-commit-production-raw-fixture'
    if args.resume_busy:
        previous = json.loads(args.resume_busy.read_text())
        assert args.lab == 'partial' and previous['boot'] == args.boot and previous['sourceID'] == source['id'] and previous['tasks'] == [] and previous['submission']['kind'] == 'create-system-pool'
        # Explicit STORAGE_BUSY was recorded separately. A fresh canonical
        # not-found result and still blank source permit this known refusal's
        # original key; unknown network/HTTP acceptance never enters here.
        assert api.api('task-by-key/?key=' + previous['submission']['key'])['state'] == 'not-found'
        assert not source.get('children') and not source.get('filesystem')
        report['previousBusyEvidence'] = str(args.resume_busy)
    args.out.mkdir(parents=True, exist_ok=args.lab == 'restore-v2')

    def save():
        (args.out / 'fixture.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def apply(draft, label):
        prefix = 'm4h-interrupt-20261201-' if args.lab == 'interrupt' else 'm4f-v2-20261201-'
        if args.lab == 'maintenance':
            prefix = 'm4a-maintenance-20261201-r' + str(args.attempt) + '-'
        if args.lab == 'reset':
            prefix = 'm4c-reset-20261201-r' + str(args.attempt) + '-'
        if args.lab in ['config', 'partial', 'c3', 'commit']:
            prefix = 'm4c-config-20261201-r' + str(args.attempt) + '-'
        if args.lab == 'partial':
            prefix = 'm4c-partial-20261202-r' + str(args.attempt) + '-'
        if args.lab == 'c3':
            prefix = 'm4c-c3-20261202-r' + str(args.attempt) + '-'
        if args.lab == 'commit':
            prefix = 'm4d-commit-20261202-r' + str(args.attempt) + '-'
        if args.fixture_tag:
            prefix = 'm4d-commit-' + args.fixture_tag + '-20261202-r' + str(args.attempt) + '-'
        if args.lab == 'interrupt' and args.attempt != 1:
            prefix += 'r' + str(args.attempt) + '-'
        key = hashlib.sha256((prefix + label).encode()).hexdigest()[:32]
        if args.resume_busy and label == 'pool':
            assert key == previous['submission']['key'], 'resume must preserve the original explicitly rejected pool key'
        lookup = api.api('task-by-key/?key=' + key)
        if lookup['state'] == 'found':
            task = lookup['task']
        else:
            assert lookup['state'] == 'not-found'
            deadline = time.monotonic() + 60
            while True:
                try:
                    preview = api.api('lvm/plans/', {'operations': [draft]})
                except RuntimeError as exc:
                    if not str(exc).startswith('STORAGE_BUSY:') or time.monotonic() >= deadline:
                        raise
                    time.sleep(1)
                    continue
                request = preview['plan']['request']
                operation = request['parameters']['operations'][0]
                assert request['action'] == 'system-lvm' and operation['kind'] == draft['kind']
                bound = operation['source'] if draft['kind'] == 'create-system-pool' else operation['target']
                assert bound['id'] == draft['resourceId']
                report['submission'] = {'key': key, 'kind': draft['kind'], 'state': 'acceptance-unknown-query-original-key-only'}
                save()
                try:
                    task = api.api('layout/apply/', {'plan': preview['plan'], 'idempotencyKey': key,
                                                   'confirmation': preview['confirmation'], 'acknowledged': True})
                    break
                except RuntimeError as exc:
                    if not str(exc).startswith('STORAGE_BUSY:'):
                        raise
                    original = api.api('task-by-key/?key=' + key)
                    if original['state'] == 'found':
                        task = original['task']
                        break
                    assert original['state'] == 'not-found'
                    report.setdefault('knownBusyRejections', []).append({'key': key, 'kind': draft['kind'], 'canonicalState': 'not-found'})
                    report['submission']['state'] = 'explicit-busy-rejection-original-key-unaccepted'
                    save()
                    if time.monotonic() >= deadline:
                        raise
                    time.sleep(1)
            report['submission']['state'] = 'accepted'
            report['submission']['taskId'] = task['id']
            save()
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
    for label, name, size in [('root', 'F3v2 系统沙箱', '4294967296'), ('other', 'F3v2 独立数据卷', '134217728')]:
        if args.lab == 'maintenance':
            name = name.replace('F3v2', 'F4a')
        if args.lab == 'reset':
            name = name.replace('F3v2', 'F4c')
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
