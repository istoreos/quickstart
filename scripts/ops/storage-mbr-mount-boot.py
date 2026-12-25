#!/usr/bin/env python3
"""Owned M5.2 result: ordinary preserve-file mount cycle and one normal boot."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time
import uuid


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['mount', 'request-boot', 'observe-boot'], required=True)
    for key in ['private-helper', 'deployment', 'batch', 'ui', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--previous', type=Path)
    p.add_argument('--expected-boot-id', help='exact already-observed boot; required for readonly observation')
    a = p.parse_args()
    if a.phase == 'observe-boot':
        assert a.expected_boot_id and str(uuid.UUID(a.expected_boot_id)) == a.expected_boot_id, 'exact expected boot is required'
    else:
        assert not a.expected_boot_id
    d, batch, ui = [json.loads(v.read_text()) for v in [a.deployment, a.batch, a.ui]]
    assert d['status'] == 'passed-owned-gpt-cold-boot-and-paired-deployment'
    assert d['sshPort'] in [27072, 27172, 27272]
    assert all(v['status'] == 'passed-independent-native-MBR-GPT-EXT4-readback' for v in [batch, ui])
    assert batch['label'] == 'batch' and ui['label'] == 'ui' and batch['bootId'] == ui['bootId'] == d['bootId']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(d['sshPort'])
    previous = json.loads(a.previous.read_text()) if a.previous else None
    a.out.mkdir(exist_ok=False)
    r = {'status': 'checking-preserve-file-mount-and-boot', 'phase': a.phase, 'checks': [],
         'acceptances': [], 'storageApplyCount': 0, 'layoutApplyCount': 0, 'formatCount': 0, 'rebootRequests': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M5-GPT-20261202'
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip() == 'absent'

    allfs = batch['filesystems'] + ui['filesystems']
    chosen = min(batch['filesystems'], key=lambda v: int(v['extent']['startSector']))
    target = '/mnt/qs-m5-mbr-retained-c' + str((d['sshPort'] - 27072) // 100 + 1)
    file, link = target + '/mbr-new-retained', target + '/mbr-new-hardlink'
    q = shlex.quote
    original_tasks = batch['tasks'] + ui['tasks']

    def controls():
        return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json').strip()

    def histories(tasks):
        ids = [t['id'] for t in tasks]
        assert ids and all(re.fullmatch('[a-f0-9]{64}', v) for v in ids)
        return m.remote('sha256sum ' + ' '.join('/overlay/upper/etc/quickstart/storage/tasks/' + v + '.json' for v in ids)).strip()

    def snapshot(mounted):
        s = m.api('inventory/?refresh=1')
        for key in ['batch', 'ui']:
            disk = next(v for v in s['resources'] if v['id'] == d[key + 'Disk']['id'])
            assert disk['identity'] == d[key + 'Disk']['identity'] and disk['partitionTable'] == 'gpt'
        for item in allfs:
            fs = next(v for v in s['resources'] if v['id'] == item['fsId'])
            part = next(v for v in s['resources'] if v['id'] == item['partId'])
            assert fs['filesystem'] == 'ext4' and fs['identity']['uuid'] == item['uuid']
            assert part['identity']['uuid'] == item['partUUID'] and part['extent'] == item['extent']
            assert fs['mounts'] == ([target] if mounted and item['fsId'] == chosen['fsId'] else [])
        return s

    def fileproof():
        return m.remote('sha256sum ' + q(file)).split()[0], m.remote('stat -c %i:%h:%a:%u:%g ' + q(file)).strip(), m.remote('stat -c %i:%h:%a:%u:%g ' + q(link)).strip()

    def submit(kind):
        fence()
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == d['bootId']
        key = 'm5-mbr-c' + str(d['sshPort']) + '-' + kind + '-' + str(len(r['acceptances']))
        assert m.api('task-by-key/?key=' + key)['state'] == 'not-found'
        op = {'kind': kind, 'resourceId': chosen['partId']}
        if kind == 'mount-existing-ext4':
            op['mountPoint'] = target
        preview = m.api('plans/', {'operations': [op]})
        operations = preview['plan']['request']['parameters']['operations']
        assert len(operations) == 1 and operations[0]['kind'] == kind
        receipt = {'key': key, 'id': hashlib.sha256(json.dumps(key).encode()).hexdigest(), 'kind': kind, 'state': 'acceptance-unknown'}
        r['acceptances'].append(receipt)
        r['storageApplyCount'] += 1
        save()
        task = m.api('plans/apply/', {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': key})
        assert task['id'] == receipt['id']
        deadline = time.monotonic() + 300
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'query original key only; no replay'
            time.sleep(2)
            task = m.api('task-by-key/?key=' + key)['task']
        receipt['state'] = task['state']
        save()
        assert task['state'] == 'succeeded'
        time.sleep(1)  # Let the terminal task release its existing lock.

    try:
        # SSH may still be down immediately after the already-requested boot.
        # Observation waits first, then proves identity before authenticating.
        if a.phase != 'observe-boot':
            fence()
        if a.phase == 'mount':
            assert previous is None and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == d['bootId']
            snapshot(False)
            original_history = histories(original_tasks)
            before = controls()
            submit('mount-existing-ext4')
            snapshot(True)
            m.remote('set -eu\ntest ! -e ' + q(file) + '\numask 027\nprintf %s qs-m5-mbr-retained-candidate > ' + q(file) + '\nln ' + q(file) + ' ' + q(link) + '\nsync')
            expected = fileproof()
            assert expected[0] == hashlib.sha256(b'qs-m5-mbr-retained-candidate').hexdigest() and expected[1] == expected[2]
            mounted_config = controls()
            submit('unmount')
            snapshot(False)
            check('ordinary unmount keeps exact configured UUID target and options', controls() == mounted_config)
            submit('mount-existing-ext4')
            snapshot(True)
            check('ordinary remount preserves file SHA hardlink inode mode owner and UUID', fileproof() == expected)
            check('only explicitly chosen result mounted; other NoMount results stay unmounted', True)
            check('original MBR preparation and rebuild task bytes unchanged', histories(original_tasks) == original_history)
            check('Docker registry and base generation unchanged', controls().splitlines()[1:] == before.splitlines()[1:])
            r.update(status='passed-MBR-result-ordinary-preserve-file-mount-cycle', bootId=d['bootId'], filesystems=allfs,
                     target=target, chosen=chosen, fileSHA256=expected[0], fileStat=expected[1], linkStat=expected[2],
                     configurationProof=controls(), originalTasks=original_tasks, originalHistory=original_history)
        else:
            assert previous and previous['status'] == ('passed-MBR-result-ordinary-preserve-file-mount-cycle' if a.phase == 'request-boot' else 'one-MBR-result-ordinary-reboot-requested')
            deadline = time.monotonic() + 180
            while True:
                try:
                    boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                    if len(boot) == 36 and (a.phase == 'request-boot' or boot != previous['beforeBootId']):
                        if a.phase == 'observe-boot':
                            assert boot == a.expected_boot_id, 'OBSERVED_BOOT_CHANGED: preserve the original boot receipt'
                        break
                except RuntimeError:
                    pass
                assert time.monotonic() < deadline, 'no new boot; never repeat reboot'
                time.sleep(2)
            fence()
            m.create(boot)
            deadline = time.monotonic() + 120
            while True:
                try:
                    snapshot(True)
                    break
                except AssertionError:
                    assert time.monotonic() < deadline, 'ordinary configured mounts not settled; no manual mount'
                    time.sleep(2)
            check('all original result UUIDs and exact ranges retained with only explicit mount', True)
            check('file SHA hardlink inode mode owner retained', fileproof() == (previous['fileSHA256'], previous['fileStat'], previous['linkStat']))
            check('fstab Docker registry generation and original task bytes unchanged', controls() == previous['configurationProof'] and histories(original_tasks) == previous['originalHistory'])
            cycle_tasks = previous['acceptances'] if a.phase == 'request-boot' else previous['cycleTasks']
            cycle_history = histories(cycle_tasks)
            if a.phase == 'request-boot':
                assert boot == d['bootId']
                r.update(previous, phase=a.phase, checks=r['checks'], status='one-MBR-result-ordinary-reboot-requested', beforeBootId=boot,
                         cycleTasks=cycle_tasks, cycleHistory=cycle_history, acceptances=[], storageApplyCount=0, rebootRequests=1)
                save()  # Persist one receipt before the only reboot request.
                try:
                    m.remote('reboot')
                except RuntimeError:
                    r['transport'] = 'reboot request disconnected; observe original boot only'
            else:
                assert previous['rebootRequests'] == 1
                check('mount cycle task bytes unchanged after new boot without replay', cycle_history == previous['cycleHistory'])
                for task in original_tasks + cycle_tasks:
                    assert m.api('task/?id=' + task['id'])['state'] == 'succeeded'
                r.update(status='passed-MBR-results-one-ordinary-boot-retention', bootId=boot, beforeBootId=previous['beforeBootId'],
                         rebootRequests=0, observedRebootRequests=1, configurationProof=controls(), fileSHA256=previous['fileSHA256'],
                         observedTaskIds=[t['id'] for t in original_tasks + cycle_tasks], chosen=chosen,
                         fileStat=previous['fileStat'], filesystems=allfs)
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-MBR-result-original-tasks-and-files', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'mountApplies': len(r['acceptances']), 'rebootRequests': r['rebootRequests'], 'layoutApplies': 0, 'formats': 0}))


if __name__ == '__main__':
    main()
