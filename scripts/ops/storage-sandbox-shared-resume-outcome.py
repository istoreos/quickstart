#!/usr/bin/env python3
"""Read-only failure/return/resume proof for the fixed M4e COW child."""
import argparse
import importlib.util
import json
from pathlib import Path
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--fixture', type=Path, required=True)
    p.add_argument('--first-outcome', type=Path, required=True)
    p.add_argument('--sentinel', type=Path, required=True)
    p.add_argument('--phase', choices=['missing', 'returned', 'restored'], required=True)
    p.add_argument('--browser-report', type=Path)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    fixture = json.loads(args.fixture.read_text())
    first = json.loads(args.first_outcome.read_text())
    sentinel = json.loads(args.sentinel.read_text())
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'phase': args.phase, 'checks': []}

    def read(cmd):
        return helper.remote(cmd).strip()

    def check(name, good):
        assert good, name
        report['checks'].append(name)

    try:
        browser = json.loads(args.browser_report.read_text()) if args.phase == 'restored' else None
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = read('cat /proc/sys/kernel/random/boot_id')
                if browser is None or boot != browser['beforeBootId']:
                    break
            except Exception:
                if browser is None:
                    raise
            assert time.monotonic() < deadline, 'explicit resume did not reach a new kernel boot'
            time.sleep(2)
        check('exact independent resume child', read('cat /sys/class/dmi/id/product_serial') == 'QS-M4-SHARED-RESUME-20261130')
        check('new kernel boot after the passed first enable', boot not in (first['bootId'], fixture['boot']))
        helper.create(boot)
        expected = 'running' if args.phase == 'restored' else 'failed'
        for _ in range(45):
            status = helper.api('sandbox/')
            if status['state'] == expected and status['readState'] == 'fresh':
                break
            time.sleep(2)
        report['sandbox'] = status
        check('worker records current actual root outcome', status['state'] == expected and status['bootId'] == boot and status['current']['kind'] == ('managed-lv' if args.phase == 'restored' else 'base'))
        root = json.loads(read('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('original LV and filesystem association retained', 'lv:' + root['volume']['uuid'] == fixture['rootResourceId'] and root['volume']['fsUUID'] == fixture['rootFSUUID'] and root['pool']['id'] == fixture['poolId'])
        check('current phase and boot persisted', root['phase'] == ('active' if args.phase == 'restored' else 'boot-failed') and root['observedBootId'] == boot)
        history = first['task']['id']
        check('historical succeeded task bytes never change', read('sha256sum /etc/quickstart/storage/tasks/' + history + '.json').split()[0] == first['task']['sha256'] and helper.api('task/?id=' + history)['state'] == 'succeeded')
        check('global task control retains the same history', read('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + history + '.json').split()[0] == first['task']['sha256'])
        if args.phase != 'restored':
            check('base root remains unmodified by automatic resume', status['current']['uuid'] == 'aeff47af-c4e3-43a2-a78b-92f13cfe5655' and status['current']['root']['upper'] == '/overlay/upper' and read("awk '$5==\"/ext_overlay\"{n++}END{print n+0}' /proc/self/mountinfo") == '0')
            check('public failure keeps the original successful task', status['association']['taskId'] == history and status['association']['taskState'] == 'succeeded' and '历史开启任务已成功' in status['association']['reason'])
        if args.phase == 'missing':
            check('actual NVMe absence blocks resume without inventing firmware failure', read('test ! -e /sys/class/block/nvme0n1 && echo absent') == 'absent' and bool(status['resumeReason']) and '固件' not in status['resumeReason'])
        else:
            check('same owned source serial returned', read('cat /sys/class/block/nvme0n1/device/serial') == 'QS-M4E-ROOT-20261130')
            inventory = helper.api('inventory/?refresh=1')
            fs = [r for r in inventory['resources'] if r['kind'] == 'filesystem' and r['identity'].get('uuid') == fixture['rootFSUUID']]
            check('same actual EXT4 UUID and exact parent LV', len(fs) == 1 and fs[0]['filesystem'] == 'ext4' and fs[0]['parents'] == [fixture['rootResourceId']])
            if args.phase == 'returned':
                check('resume becomes available only for the original existing filesystem', status['resumeReason'] == '' and not fs[0].get('mounts'))
            else:
                task = helper.api('task/?id=' + browser['acceptedTaskId'])
                params = task['plan']['request']['parameters']
                check('one new resume task preserves the old filesystem without formatting', task['state'] == 'succeeded' and task['id'] != history and params['kind'] == 'resume' and params['previousTaskId'] == history and params['allowFormat'] is False and not any(s['name'] == '格式化新建卷为EXT4' and s.get('commandsSucceeded', 0) for s in task['steps']))
                check('new task is the active public owner', status['association']['taskId'] == task['id'] and root['taskId'] == task['id'])
                check('root file bytes and attributes remain unchanged', read('sha256sum /root/qs-m4e-resume-preserved').split()[0] == sentinel['sha256'] and read('sha256sum /ext_overlay/upper/root/qs-m4e-resume-preserved').split()[0] == sentinel['sha256'] and read('stat -c "%a:%u:%g" /root/qs-m4e-resume-preserved') == '640:0:0')
                identities = read('stat -Lc "%d:%i" /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines()
                check('global task journal still binds outside restored root', len(identities) == 2 and identities[0] == identities[1])
                roots = [t for t in helper.api('tasks/') if t['plan']['request']['action'] == 'root-sandbox-enable']
                check('only original enable and single explicit resume tasks exist', len(roots) == 2 and {t['id'] for t in roots} == {history, task['id']})
                report['newTask'] = {'id': task['id'], 'state': task['state'], 'steps': task['steps']}
        report['bootId'] = boot
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'phase': args.phase, 'checks': len(report['checks']), 'bootId': boot}))


if __name__ == '__main__':
    main()
