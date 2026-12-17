#!/usr/bin/env python3
"""Read-only current-boot/history assertions in the fixed M4d COW guest."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import time

HISTORY = '537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf'
HISTORY_SHA = '5756b77ba4a28ddc7a4670448cf0d8dc4aebef98e7d91699cd4b5b2fe2050a31'
ROOT_FS = '27842762-2031-43fa-86d8-03c2c07672fb'
ROOT_LV = 'Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--phase', choices=('missing', 'source-returned', 'restored'), required=True)
    parser.add_argument('--boot', required=True)
    parser.add_argument('--previous-boot', required=True)
    parser.add_argument('--task', default=HISTORY)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    if not all(re.fullmatch('[a-f0-9-]{36}', v) for v in (args.boot, args.previous_boot)) or args.boot == args.previous_boot or not re.fullmatch('[a-f0-9]{64}', args.task):
        parser.error('explicit distinct boot IDs and exact task required')
    helper_path = Path(os.environ['QS_M4_PRIVATE_HELPER'])
    if helper_path.stat().st_mode & 0o077:
        parser.error('private authentication helper permissions required')
    spec = importlib.util.spec_from_file_location('qs_private', helper_path)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'phase': args.phase, 'checks': []}

    def check(name, valid):
        if not valid:
            raise AssertionError(name)
        report['checks'].append(name)

    def read(cmd):
        return helper.remote(cmd).strip()

    try:
        check('explicit owned COW guest and kernel boot', read('cat /sys/class/dmi/id/product_serial') == 'QS-M4-LATERBOOT-20261130' and read('cat /proc/sys/kernel/random/boot_id') == args.boot)
        helper.create(expected_boot=args.boot)
        deadline = time.monotonic() + 120
        expected_state = 'running' if args.phase == 'restored' else 'failed'
        while True:
            status = helper.api('sandbox/')
            if status['state'] == expected_state and status['readState'] == 'fresh':
                break
            if time.monotonic() >= deadline:
                raise AssertionError('background current-boot outcome did not converge')
            time.sleep(2)
        report['sandbox'] = status
        check('current state is backed by actual boot and filesystem', status['bootId'] == args.boot and status['current']['kind'] == ('managed-lv' if args.phase == 'restored' else 'base') and status['current']['uuid'] == (ROOT_FS if args.phase == 'restored' else 'aeff47af-c4e3-43a2-a78b-92f13cfe5655'))
        root = json.loads(read('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('same original LV/VG/filesystem association retained', root['volume']['uuid'] == ROOT_LV and root['volume']['fsUUID'] == ROOT_FS and root['pool']['vgUUID'] == 'pn85MN-8Cht-FGld-VPCN-Geju-wYSg-VuuSee')
        check('current outcome persisted independently of historical task', root['taskId'] == args.task and root['phase'] == ('active' if args.phase == 'restored' else 'boot-failed') and root['observedBootId'] == args.boot)
        history_raw = helper.remote('cat /etc/quickstart/storage/tasks/' + HISTORY + '.json').encode()
        check('historical succeeded task bytes and response remain unchanged', hashlib.sha256(history_raw).hexdigest() == HISTORY_SHA and json.loads(history_raw)['state'] == 'succeeded')
        report['historicalTaskSHA256'] = hashlib.sha256(history_raw).hexdigest()
        check('public status retains the owning task and reserved volume', status['association']['taskId'] == args.task and status['association']['taskState'] == 'succeeded' and status['association']['resourceId'] == 'lv:' + ROOT_LV and not status['candidates'])
        controls = read('stat -Lc "%d:%i" /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines()
        report['controlDirectoryIdentities'] = controls
        if args.phase == 'restored':
            check('global control is bound outside the managed root', len(controls) == 2 and controls[0] == controls[1])
        else:
            # In a base boot /etc is the merged OverlayFS view of the same
            # base upper. Its virtual st_dev differs; the explicit bind used
            # inside a managed LV root is neither needed nor expected here.
            mounts = [line.split() for line in read('cat /proc/self/mountinfo').splitlines()]
            ancestors = ('/etc', '/etc/quickstart', '/etc/quickstart/storage', '/overlay/upper', '/overlay/upper/etc', '/overlay/upper/etc/quickstart', '/overlay/upper/etc/quickstart/storage')
            aliases = read('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + HISTORY + '.json').split()[0]
            base_device = read('stat -Lc "%d" /overlay')
            check('global control belongs to the actual base upper', status['current']['root']['upper'] == '/overlay/upper' and aliases == HISTORY_SHA and len(controls) == 2 and controls[1].split(':')[0] == base_device and not any(row[4] in ancestors for row in mounts))
        if args.phase == 'missing':
            check('root NVMe actually absent rather than a simulated API error', read('test ! -e /sys/class/block/nvme0n1 && echo absent') == 'absent')
            report['rootContents'] = 'not directly readable while source is absent; omitted COW image hash checked separately'
        else:
            check('same physical fixture identity present', read('cat /sys/class/block/nvme0n1/device/serial') == 'QS-M4-ROOT-20261130')
            if args.phase == 'source-returned':
                check('returned root volume is not mounted over the base root', read("awk '$5==\"/ext_overlay\"{n++}END{print n+0}' /proc/self/mountinfo") == '0')
                lv_data = json.loads(read('lvs --reportformat json -o lv_uuid,vg_uuid,lv_kernel_major,lv_kernel_minor'))
                found = [v for group in lv_data['report'] for v in group['lv'] if v['lv_uuid'].strip() == ROOT_LV]
                check('original LV and VG identities present', len(found) == 1 and found[0]['vg_uuid'].strip() == root['pool']['vgUUID'])
                major, minor = found[0]['lv_kernel_major'].strip(), found[0]['lv_kernel_minor'].strip()
                if not major.isdecimal() or not minor.isdecimal():
                    raise AssertionError('active kernel device numbers required')
                dev = re.findall(r'^DEVNAME=(dm-[0-9]+)$', read('cat /sys/dev/block/' + major + ':' + minor + '/uevent'), re.M)
                check('original unmounted EXT4 UUID present', len(dev) == 1 and 'UUID="' + ROOT_FS + '"' in read('block info /dev/' + dev[0]))
        if args.phase == 'restored':
            current_task = json.loads(read('cat /etc/quickstart/storage/tasks/' + args.task + '.json'))
            params = current_task['plan']['request']['parameters']
            if isinstance(params, str):
                params = json.loads(params)
            check('explicit new task reuses original filesystem without formatting', args.task != HISTORY and current_task['state'] == 'succeeded' and params['previousTaskId'] == HISTORY and params['allowFormat'] is False and params['beforeBootId'] == args.previous_boot and not any(s['name'] == '格式化新建卷为EXT4' and s['state'] != 'not-run' for s in current_task['steps']))
            report['newTask'] = {'id': args.task, 'state': current_task['state'], 'steps': [{'name': s['name'], 'state': s['state']} for s in current_task['steps']]}
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'bootId': args.boot}))


if __name__ == '__main__':
    main()
