#!/usr/bin/env python3
"""Read-only first-enable, reboot and original-task proof for the fixed M4e VM."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--fixture', type=Path, required=True)
    parser.add_argument('--browser-report', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    fixture = json.loads(args.fixture.read_text())
    browser = json.loads(args.browser_report.read_text())
    assert fixture['status'] == 'passed' and browser['status'] == 'passed-awaiting-real-boot-verification'
    task_id = browser['acceptedTaskId']
    assert re.fullmatch('[a-f0-9]{64}', task_id)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'kind': 'fixed-M4e-real-root-outcome', 'status': 'running', 'checks': []}

    def read(cmd):
        return helper.remote(cmd).strip()

    def check(name, value):
        assert value, name
        report['checks'].append(name)

    try:
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = read('cat /proc/sys/kernel/random/boot_id')
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != fixture['boot']:
                    break
            except Exception:
                pass
            assert time.monotonic() < deadline, 'new boot unreachable'
            time.sleep(2)
        check('new kernel boot in the exact owned VM', read('cat /sys/class/dmi/id/product_serial') == 'QS-M4-SHARED-ENTRY-20261130')
        check('same dedicated source serial', read('cat /sys/class/block/nvme0n1/device/serial') == 'QS-M4E-ROOT-20261130')
        helper.create(boot)
        for _ in range(60):
            status = helper.api('sandbox/')
            if status['state'] == 'running':
                break
            time.sleep(2)
        report['sandbox'] = status
        check('backend converges on actual managed LV root', status['state'] == 'running' and status['readState'] == 'fresh' and status['bootId'] == boot and status['current']['kind'] == 'managed-lv' and status['current']['resourceId'] == fixture['rootResourceId'] and status['current']['uuid'] == fixture['rootFSUUID'])
        check('public association is the one accepted browser task', status['association']['taskId'] == task_id and status['association']['taskState'] == 'succeeded' and status['association']['phase'] == 'active')
        root = json.loads(read('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('persisted owner binds actual boot, original LV, FS and new pool', root['phase'] == 'active' and root['observedBootId'] == boot and root['beforeBootId'] == fixture['boot'] and root['volume']['fsUUID'] == fixture['rootFSUUID'] and 'lv:' + root['volume']['uuid'] == fixture['rootResourceId'] and root['pool']['id'] == fixture['poolId'] and root['pool']['source']['key'] == 'serial:QS-M4E-ROOT-20261130')
        mounts = read('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts + '\n')
        rows = [line.split() for line in mounts.splitlines()]
        overlays = [row for row in rows if row[4] == '/']
        backing = [row for row in rows if row[4] == '/ext_overlay']
        check('actual root overlay upper/work are the managed EXT4', len(overlays) == 1 and 'upperdir=/ext_overlay/upper' in overlays[0][-1].split(',') and 'workdir=/ext_overlay/work' in overlays[0][-1].split(',') and len(backing) == 1 and backing[0][3] == '/' and backing[0][backing[0].index('-') + 1] == 'ext4')
        device = backing[0][2]
        assert re.fullmatch('[0-9]+:[0-9]+', device)
        names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', read('cat /sys/dev/block/' + device + '/uevent'), re.M)
        check('actual kernel node proves the intended EXT4 UUID', len(names) == 1 and 'UUID="' + fixture['rootFSUUID'] + '"' in read('block info /dev/' + names[0]))
        check('root mount directory permissions remain private', read('stat -c "%a" /ext_overlay /ext_overlay/upper /ext_overlay/work').splitlines() == ['755', '755', '700'])
        controls = read('stat -Lc "%d:%i" /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines()
        check('task control is physically outside the root LV', len(controls) == 2 and controls[0] == controls[1])
        task = helper.api('task/?id=' + task_id)
        params = task['plan']['request']['parameters']
        check('original enable task completed with one formatting command', task['state'] == 'succeeded' and params['kind'] == 'enable' and params['allowFormat'] is True and params['beforeBootId'] == fixture['boot'] and sum(step.get('commandsSucceeded', 0) for step in task['steps'] if step['name'] == '格式化新建卷为EXT4') == 1)
        task_digest = read('sha256sum /etc/quickstart/storage/tasks/' + task_id + '.json').split()[0]
        for _ in range(3):
            assert helper.api('sandbox/')['state'] == 'running'
        check('status reads keep the completed task bytes unchanged', read('sha256sum /etc/quickstart/storage/tasks/' + task_id + '.json').split()[0] == task_digest)
        inventory = helper.api('inventory/?refresh=1')
        others = [r for r in inventory['resources'] if r['id'] == fixture['otherResourceId']]
        check('other raw LV retains identity, capacity and no filesystem', len(others) == 1 and others[0]['capacity']['blockBytes'] == '67108864' and not others[0].get('filesystem') and not others[0].get('mounts'))
        other_path = others[0]['currentPath']
        assert re.fullmatch('/dev/dm-[0-9]+', other_path)
        other_hash = read('dd if=' + shlex.quote(other_path) + ' bs=1048576 count=1 2>/dev/null | sha256sum').split()[0]
        check('other raw LV still reads zero-filled data', other_hash == hashlib.sha256(bytes(1048576)).hexdigest())
        root_tasks = [t for t in helper.api('tasks/') if t['plan']['request']['action'] == 'root-sandbox-enable']
        check('exactly one new root task despite lost apply response', len(root_tasks) == 1 and root_tasks[0]['id'] == task_id)
        check('unverified root points and maintenance stay unavailable', bool(status['pointReason']) and bool(status['maintenanceReason']))
        report['task'] = {'id': task_id, 'state': task['state'], 'steps': task['steps'], 'sha256': task_digest}
        report['bootId'] = boot
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'bootId': boot}))


if __name__ == '__main__':
    main()
