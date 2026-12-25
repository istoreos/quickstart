#!/usr/bin/env python3
"""Reproduce native fstab-stop effects once in a new disposable rootpkg VM only."""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    a = p.parse_args()
    v = json.loads(a.started.read_text())
    assert v['round'] in [1, 2, 3] and v['dmi'] == 'QS-M5-ROOTPKG-20261203'
    lab = WORK / ('m5-rootpkg-r' + str(v['round']) + '-20261203')
    assert v['labPath'] == str(lab)
    assert (lab / '.qs-rootpkg-owned').read_text() == 'quickstart-rootpkg-acceptance-20261203\n'
    assert v['sshPort'] == 27772 + (v['round'] - 1) * 100
    fds = subprocess.check_output(['sudo', '-n', 'ls', '-l', '/proc/' + str(v['pid']) + '/fd'], text=True)
    assert all(str(lab / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    receipt = lab / 'native-fstab-stop-request.json'
    assert not receipt.exists() and not receipt.is_symlink(), 'one probe per disposable VM; never repeat'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'new-rootpkg-probe-pending', 'checks': [], 'nativeFstabStopRequests': 0,
         'packageInstallRequests': 0, 'storageApplyCount': 0, 'rebootRequests': 0, 'rootRuntimeQualified': False}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, condition):
        assert condition, name
        r['checks'].append(name)
        save()

    def fence(boot):
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        # IDE serial is not exposed by this pinned kernel. The base is fenced
        # by its host QEMU FD above and actual 8:3 root mount/UUID below.
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert [s.strip() for s in serials] == [v['batchSerial'], v['uiSerial']]
        assert m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    def capture():
        return {'mountinfo': m.remote('cat /proc/self/mountinfo'),
                'overlayEntry': m.remote('if test -d /overlay; then stat -c %F:%a:%u:%g:%d:%i /overlay; else echo overlay-absent; fi'),
                'rootUUID': m.remote('blkid -s UUID -o value /dev/sda3').strip(),
                'controlHashes': m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/docker.json').strip()}

    try:
        deadline = time.monotonic() + 120
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot):
                    break
            except RuntimeError:
                pass
            assert time.monotonic() < deadline, 'SSH readiness timeout; never stop another guest'
            time.sleep(2)
        r['bootId'] = boot
        fence(boot)
        check('owned new VM host base FD and exact two NVMe serials without root association', True)
        blank = m.remote('lsblk -nr -o NAME,FSTYPE /dev/nvme0n1 /dev/nvme1n1').splitlines()
        check('two disposable data disks still blank and unpartitioned', sorted(s.split() for s in blank) == [['nvme0n1'], ['nvme1n1']])
        r['before'] = capture()
        records = [line.split() for line in r['before']['mountinfo'].splitlines()]
        check('actual base root backing is visible at overlay before native stop',
              any(fields[2:5] == ['8:3', '/', '/overlay'] for fields in records)
              and r['before']['overlayEntry'].startswith('directory:')
              and re.fullmatch('[a-f0-9-]{36}', r['before']['rootUUID'])
              and 'upperdir=/overlay/upper,workdir=/overlay/work' in r['before']['mountinfo'])
        r['nativeInputs'] = {name: m.remote(command) for name, command in {
            'fstabInit': 'cat /etc/init.d/fstab',
            'blockMountPrerm': 'cat /usr/lib/opkg/info/block-mount.prerm',
            'fstabRootSelectors': "uci -q show fstab | awk '/\\.(uuid|target|enabled)=/'"}.items()}
        fence(boot)
        r.update(status='one-native-stop-request-acceptance-unknown-never-repeat', nativeFstabStopRequests=1)
        with receipt.open('x') as stream:
            json.dump({'dmi': v['dmi'], 'bootId': boot, 'requests': 1}, stream)
        save()
        m.remote('/etc/init.d/fstab stop')
        fence(boot)
        r['after'] = capture()
        check('native stop detaches overlay while leaving root overlay running',
              ' / /overlay ' not in r['after']['mountinfo'] and ' - overlay overlayfs:/overlay ' in r['after']['mountinfo'])
        check('native stop removes the overlay directory', r['after']['overlayEntry'].strip() == 'overlay-absent')
        check('base UUID and logical control file bytes remain exact',
              r['after']['rootUUID'] == r['before']['rootUUID'] and r['after']['controlHashes'] == r['before']['controlHashes'])
        r['status'] = 'passed-native-stop-root-backing-loss-reproduced-not-qualification'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-rootpkg-probe', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'nativeFstabStopRequests': r['nativeFstabStopRequests'], 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
