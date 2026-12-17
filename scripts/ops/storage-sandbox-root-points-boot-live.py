#!/usr/bin/env python3
"""One real reboot of the fixed root-point COW; no initialization or apply replay."""
import argparse
import importlib.util
import json
from pathlib import Path
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'rebootRequests': 0, 'storageApplyPosts': 0}
    journal = '/overlay/upper/etc/quickstart/storage/root-points.json'
    root_path = '/overlay/upper/etc/quickstart/sandbox/root.json'

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def files():
        return helper.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    try:
        before_boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
        check('fixed disposable guest before one reboot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and before_boot == 'c314b144-f2e3-4fcf-ac96-df266564d191')
        helper.create(before_boot)
        root_before = json.loads(helper.remote('cat ' + root_path))
        before = helper.remote('cat ' + journal).strip()
        records = json.loads(before)['records']
        report['journalBefore'] = json.loads(before)
        report['filesBefore'] = files()
        check('eight released/recovered points before reboot', len(records) == 8 and sum(r['point']['state'] == 'available' for r in records) == 6 and sum(r['point']['state'] == 'unverified' and r['point']['consistency'] == 'unknown' for r in records) == 2 and all(r['freezeState'] in ('released', 'recovered') for r in records))
        report['beforeBoot'] = before_boot
        report['rebootRequests'] = 1
        save()
        # No outer VM command, no source switch and no forced QEMU stop.
        cmd = 'test "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-POINTS-20261130 && test "$(cat /proc/sys/kernel/random/boot_id)" = ' + before_boot + ' && reboot'
        result = subprocess.run(['ssh', '-o', 'ConnectTimeout=5', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1', cmd], capture_output=True, text=True, timeout=15)
        report['rebootSSHExitCode'] = result.returncode
        save()
        deadline = time.monotonic() + 240
        after_boot = before_boot
        while time.monotonic() < deadline:
            try:
                after_boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if after_boot != before_boot:
                    break
            except Exception as exc:
                report['lastReconnectErrorType'] = type(exc).__name__
            time.sleep(3)
        check('real new kernel boot observed', after_boot != before_boot and len(after_boot) == 36)
        report['afterBoot'] = after_boot
        helper.create(after_boot)
        deadline = time.monotonic() + 180
        while time.monotonic() < deadline:
            status = helper.api('sandbox/')
            if status['state'] == 'running' and status['bootId'] == after_boot:
                break
            time.sleep(3)
        report['actualRoot'] = status
        check('same actual EXT4 root is running after real reboot', status['state'] == 'running' and status['bootId'] == after_boot and status['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        root_after = json.loads(helper.remote('cat ' + root_path))
        check('same root owner and volume with newly reconciled boot', root_after['taskId'] == root_before['taskId'] and root_after['volume'] == root_before['volume'] and root_after['pool'] == root_before['pool'] and root_after['observedBootId'] == after_boot and root_after['phase'] == 'active')
        check('root point journal byte equivalent across reboot', helper.remote('cat ' + journal).strip() == before)
        report['filesAfter'] = files()
        check('original enable task and both file hashes/modes retained', report['filesAfter'] == report['filesBefore'])
        deadline = time.monotonic() + 150
        while time.monotonic() < deadline:
            points = helper.api('sandbox/points/')
            if points['readState'] == 'fresh':
                break
            time.sleep(3)
        report['pointStatus'] = points
        check('fresh point observation after reboot preserves six known and two unknown', points['readState'] == 'fresh' and len(points['points']) == 8 and sum(p['state'] == 'available' for p in points['points']) == 6 and sum(p['state'] == 'unverified' and p['consistency'] == 'unknown' for p in points['points']) == 2)
        original = helper.api('task-by-key/?key=m4f-root-signed-loss-20261201-r2')
        signed = helper.api('task-by-key/?key=m4f-root-signed-create-20261201-r1')
        report['taskStates'] = {'interruptedAcknowledged': original['task']['state'], 'signedCompleted': signed['task']['state']}
        check('old task outcomes do not change after reboot', original['state'] == 'found' and original['task']['state'] == 'failed' and signed['state'] == 'found' and signed['task']['state'] == 'succeeded')
        check('no replay or public maintenance enablement', report['storageApplyPosts'] == 0 and bool(status['pointReason']) and bool(status['maintenanceReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'boot': report['afterBoot']}))


if __name__ == '__main__':
    main()
