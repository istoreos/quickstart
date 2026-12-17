#!/usr/bin/env python3
"""Read-only outcome gate for the fixed, disposable M4 root-LV fixture."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import time

BEFORE = '02f1a888-39c0-4a20-988f-c286bb453008'
TASK = '8603256d767a0087be2a9949a2a6c5bc752339058556c405081b44a6c0af7158'
LV = 'Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7'
VG = 'pn85MN-8Cht-FGld-VPCN-Geju-wYSg-VuuSee'
FS = '27842762-2031-43fa-86d8-03c2c07672fb'
BASE = 'aeff47af-c4e3-43a2-a78b-92f13cfe5655'
CONTROL = '/overlay/upper/etc/quickstart'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--task-id', default=TASK)
    parser.add_argument('--before-boot', default=BEFORE)
    args = parser.parse_args()
    task_id, before_boot = args.task_id, args.before_boot
    if not re.fullmatch('[a-f0-9]{64}', task_id) or not re.fullmatch('[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}', before_boot):
        raise ValueError('exact accepted task and prior boot required')
    args.out.mkdir(parents=True, exist_ok=True)
    report = {'kind': 'owned-M4-real-root-outcome', 'checks': [], 'rootLVEnabled': False}
    ssh = ['ssh', '-o', 'ConnectTimeout=4', '-o', 'ServerAliveInterval=5', '-o', 'ServerAliveCountMax=1',
           '-i', os.environ['QS_M4_SSH_KEY'], '-o', 'UserKnownHostsFile=' + os.environ['QS_M4_KNOWN_HOSTS'],
           '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1']

    def read(command):
        r = subprocess.run(ssh + [command], stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)
        if r.returncode:
            raise RuntimeError('fixed readback command refused: exit ' + str(r.returncode))
        return r.stdout.decode().strip()

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2))

    def check(name, condition):
        if not condition:
            raise AssertionError(name)
        report['checks'].append(name)
        save()

    try:
        deadline = time.monotonic() + 150
        while True:
            try:
                boot = read('cat /proc/sys/kernel/random/boot_id')
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != before_boot:
                    break
            except (RuntimeError, subprocess.TimeoutExpired):
                pass
            if time.monotonic() >= deadline:
                raise RuntimeError('new private guest boot not reachable within 150 seconds')
            time.sleep(2)
        report['bootId'] = boot
        check('new guest kernel boot', boot != before_boot)
        check('exclusive NVMe identity', read('cat /sys/class/block/nvme0n1/device/serial') == 'QS-M4-ROOT-20261130')
        root = json.loads(read('cat ' + CONTROL + '/sandbox/root.json'))
        report['association'] = root
        check('same accepted task and original LV/FS/VG association', root['taskId'] == task_id and
              root['beforeBootId'] == before_boot and root['baseUuid'] == BASE and root['volume']['uuid'] == LV and
              root['volume']['fsUUID'] == FS and root['pool']['vgUUID'] == VG and root['volume']['purpose'] == 'generic')
        mounts = read('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts + '\n')
        roots = [l.split() for l in mounts.splitlines() if l.split()[4] == '/']
        check('actual root upper/work uses managed sandbox', len(roots) == 1 and 'overlay' in roots[0] and
              'upperdir=/ext_overlay/upper' in roots[0][-1].split(',') and
              'workdir=/ext_overlay/work' in roots[0][-1].split(','))
        backing = [l.split() for l in mounts.splitlines() if l.split()[4] == '/ext_overlay']
        check('complete writable EXT4 root backing', len(backing) == 1 and backing[0][3] == '/' and
              backing[0][backing[0].index('-') + 1] == 'ext4' and 'rw' in backing[0][5].split(','))
        lvs = json.loads(read('lvs --reportformat json --units b --nosuffix -o lv_uuid,vg_uuid,lv_name,vg_name,lv_path,lv_size,lv_tags'))
        found = [v for group in lvs['report'] for v in group['lv'] if v['lv_uuid'].strip() == LV]
        check('original LV and VG UUID remain unique', len(found) == 1 and found[0]['vg_uuid'].strip() == VG and
              int(float(found[0]['lv_size'].strip())) == 4294967296)
        path = found[0]['lv_path'].strip()
        if not re.fullmatch('/dev/qs_[0-9a-f]{24}/vol_[0-9a-f]{24}', path):
            raise AssertionError('fixed owned LV path')
        device = backing[0][2]
        if not re.fullmatch('[0-9]+:[0-9]+', device):
            raise AssertionError('actual root backing device number')
        uevent = read('cat /sys/dev/block/' + device + '/uevent')
        names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', uevent, re.M)
        check('root backing resolves to one kernel block device', len(names) == 1)
        kernel_path = '/dev/' + names[0]
        numbers = read('stat -Lc "%t:%T" ' + path + ' ' + kernel_path).splitlines()
        major, minor = map(int, device.split(':'))
        check('LVM alias and kernel node match actual mounted device',
              numbers == [f'{major:x}:{minor:x}'] * 2)
        report['filesystemProbe'] = {'lvPath': path, 'kernelPath': kernel_path, 'device': device}
        # OpenWrt block info can silently skip LVM symlink arguments.
        # Probe only after both paths have been tied to the mounted device.
        info = read('block info ' + kernel_path)
        report['filesystemProbe']['info'] = info
        check('original future FS UUID initialized as EXT4', 'UUID="' + FS + '"' in info and 'TYPE="ext4"' in info)
        check('root and upper retain native startup permissions',
              read('stat -c "%a" / /ext_overlay/upper').splitlines() == ['755', '755'])
        check('base UUID retained', 'UUID="' + BASE + '"' in read('block info /dev/sda3'))
        inodes = read('stat -Lc "%d:%i" /etc/quickstart/storage ' + CONTROL + '/storage').splitlines()
        check('global control bound to external base directory', len(inodes) == 2 and inodes[0] == inodes[1])
        marker = json.loads(read('cat /ext_overlay/.quickstart-root.json'))
        check('volume marker keeps LV/VG/FS identity', marker['lvUuid'] == LV and marker['vgUuid'] == VG and marker['fsUuid'] == FS)
        deadline = time.monotonic() + 90
        while True:
            task = json.loads(read('cat ' + CONTROL + '/storage/tasks/' + task_id + '.json'))
            if task['state'] in ('succeeded', 'failed') or time.monotonic() >= deadline:
                break
            time.sleep(2)
        evidence_task = json.loads(json.dumps(task))
        evidence_task.get('plan', {}).pop('signature', None)
        (args.out / 'task.json').write_text(json.dumps(evidence_task, ensure_ascii=False, indent=2))
        check('owning backend reconciles original accepted task', task['state'] == 'succeeded')
        outcome = task['response']
        check('persisted result proves new boot and exact root identities', outcome['bootId'] == boot and
              outcome['lvUuid'] == LV and outcome['vgUuid'] == VG and outcome['fsUuid'] == FS and
              outcome['root']['upper'] == '/ext_overlay/upper' and outcome['root']['work'] == '/ext_overlay/work')
        root = json.loads(read('cat ' + CONTROL + '/sandbox/root.json'))
        check('active association names observed new boot', root['phase'] == 'active' and root['observedBootId'] == boot)
        report['configurationHashes'] = read('sha256sum /etc/config/fstab /etc/config/dockerd /etc/init.d/dockerd').splitlines()
        check('fstab, Docker configuration and native startup unchanged', report['configurationHashes'] == [
            'b5304e2fb6386434f492ea4867b208e1a228bd880d2795faaa4ece08dd36b001  /etc/config/fstab',
            '6588c5ee862598a36ab6f36a04a05adc0fe4d311da123a14e5bdc2c534966e0b  /etc/config/dockerd',
            '385e9f9ad76bcdec7ddfcf9462020124d101b8e763e77ac6c09bccdd78883f89  /etc/init.d/dockerd'])
        report['rootLVEnabled'] = True
        report['status'] = 'passed'
        save()
        print(json.dumps({'status': 'passed', 'checks': len(report['checks']), 'bootId': boot, 'rootLVEnabled': True}))
    except Exception as exc:
        report['status'] = 'failed'
        report['error'] = str(exc)
        save()
        print(json.dumps({'status': 'failed', 'checks': len(report['checks']), 'error': str(exc)}))
        raise SystemExit(1)


if __name__ == '__main__':
    main()
