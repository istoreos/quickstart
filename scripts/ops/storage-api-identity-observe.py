#!/usr/bin/env python3
"""Read-only continuation after connectivity recovers; never creates/deletes MD."""
import argparse
import importlib.util
import json
from pathlib import Path

BASE = Path('docs/product/storage-production-20261130/device-identity-20261205')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--attempt', type=int, choices=[1, 2, 3], required=True)
    args = parser.parse_args()
    out = BASE / ('raid-readonly-' + str(args.attempt))
    out.mkdir(exist_ok=False)
    prior = json.loads((BASE / 'raid-r1/review.json').read_text())
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    r = {'status': 'observing-only', 'storageApplyCount': 0, 'systemRebootRequests': 0, 'tasks': []}
    try:
        boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
        r.update(bootId=boot, bootChanged=boot != prior['bootId'], backendVersion=m.remote('/usr/sbin/quickstart version --more').strip())
        r['resources'] = m.remote('cat /proc/meminfo | head -n 3; cat /proc/loadavg; cat /proc/pressure/io; cat /proc/pressure/memory')
        r['blocks'] = json.loads(m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT,SERIAL,WWN'))
        r['mdstat'] = m.remote('cat /proc/mdstat')
        r['mdKernel'] = m.remote('if test -d /sys/class/block/md1/md; then for n in uuid sync_action sync_completed degraded; do echo "$n"; cat /sys/class/block/md1/md/$n; done; fi; true')
        r['oomRecords'] = m.remote('dmesg | grep -c -E "Out of memory|Killed process|oom-kill" || test $? = 1').strip()
        for old in prior['tasks']:
            task_id = old['id']
            assert len(task_id) == 64 and all(c in '0123456789abcdef' for c in task_id)
            raw = m.remote('if test -f /etc/quickstart/storage/tasks/' + task_id + '.json; then cat /etc/quickstart/storage/tasks/' + task_id + '.json; else echo "{}"; fi')
            task = json.loads(raw)
            r['tasks'].append({'id': task_id, 'oldState': old['state'], 'currentState': task.get('state', 'missing'),
                               'error': task.get('error', ''), 'steps': task.get('steps', [])})
        r.update(status='observed-native-retained-scene-only',
                 nextStep='verify original MD UUID, exact members and current sync state before a fresh delete preview; never restart creation')
    except BaseException as e:
        r.update(status='stopped-readonly-observation', error=type(e).__name__ + ': ' + str(e))
        raise
    finally:
        (out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': r['status'], 'bootChanged': r['bootChanged'], 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
