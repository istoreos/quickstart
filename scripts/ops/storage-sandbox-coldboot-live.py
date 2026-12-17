#!/usr/bin/env python3
"""Read-only before/after gate for M4c's owned cold boot and native Docker."""
import argparse
import datetime
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import time

ROOT_TASK = '537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf'
ROOT_FS = '27842762-2031-43fa-86d8-03c2c07672fb'
PEER_FS = '3b49616a-1c7b-4258-b919-1fd57477c826'
CONTAINER = '45feed936ce31b553b0cfdec939a15cf1489a39577e398d492ad35afe6fbbd0b'
IMAGE = 'sha256:f64d8f9225098700e50fe3d430b5eb16b6e5f616f55f8a547a6b9542ceae323e'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--before', type=Path)
    p.add_argument('--expected-cpus', type=int, choices=(1, 2), default=1)
    p.add_argument('--guest-dmi', choices=('QS-M4-EXTRA1-FINAL-20261130', 'QS-M4-LATERBOOT-20261130'), default='QS-M4-EXTRA1-FINAL-20261130')
    p.add_argument('--root-task', default=ROOT_TASK)
    p.add_argument('--native-dockerd-sha256', default='8625536c9de3939309c770895cf305a3e8af5b946c5700ce05694533f0d160fd')
    args = p.parse_args()
    if not re.fullmatch('[0-9a-f]{64}', args.native_dockerd_sha256):
        p.error('exact native dockerd SHA256 required')
    if not re.fullmatch('[0-9a-f]{64}', args.root_task):
        p.error('exact accepted root task required')
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'checks': []}
    ssh = ['ssh', '-o', 'ConnectTimeout=4', '-i', os.environ['QS_M4_SSH_KEY'], '-o',
           'UserKnownHostsFile=' + os.environ['QS_M4_KNOWN_HOSTS'], '-o', 'StrictHostKeyChecking=yes',
           '-p', '24072', 'root@127.0.0.1']

    def read(cmd):
        return subprocess.check_output(ssh + [cmd], timeout=25, stderr=subprocess.DEVNULL).decode().strip()

    def check(name, valid):
        if not valid:
            raise AssertionError(name)
        report['checks'].append(name)

    try:
        before = json.loads(args.before.read_text()) if args.before else None
        deadline = time.monotonic() + 150
        while True:
            try:
                boot = read('cat /proc/sys/kernel/random/boot_id')
                # Avoid repeatedly loading the large Docker Go CLI while this
                # small guest is still starting containerd. Query its native
                # Unix API with a bounded lightweight client instead.
                actual = json.loads(read('curl -qsf --noproxy "*" --max-time 10 --unix-socket /var/run/docker.sock http://localhost/containers/qs-m4c-continuous/json'))
                if actual['State']['Running'] and (not before or boot != before['bootId']):
                    break
            except (subprocess.SubprocessError, OSError, ValueError, KeyError):
                pass
            if time.monotonic() >= deadline:
                raise RuntimeError('new boot and native container not ready within 150 seconds')
            time.sleep(2)
        report['bootId'] = boot
        report['cpuCount'] = int(read("awk '/^processor/{n++}END{print n}' /proc/cpuinfo"))
        report['memTotalKiB'] = int(read("awk '$1==\"MemTotal:\" {print $2}' /proc/meminfo"))
        check('explicit CPU profile and unchanged 512 MiB memory allocation', report['cpuCount'] == args.expected_cpus and 400*1024 < report['memTotalKiB'] < 512*1024)
        check('same explicitly owned guest, native container ready', read('cat /sys/class/dmi/id/product_serial') == args.guest_dmi and
              read('cat /sys/class/block/nvme0n1/device/serial') == 'QS-M4-ROOT-20261130')
        root = json.loads(read('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        report['association'] = root
        check('actual boot verified by immutable root owner', root['taskId'] == args.root_task and root['phase'] == 'active' and root['observedBootId'] == boot and root['volume']['fsUUID'] == ROOT_FS)
        mounts = read('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts + '\n')
        system = [l.split() for l in mounts.splitlines() if l.split()[4] == '/']
        check('actual root still uses standard managed upper/work', len(system) == 1 and 'upperdir=/ext_overlay/upper' in system[0][-1].split(',') and 'workdir=/ext_overlay/work' in system[0][-1].split(','))
        report['rootMarker'] = read('sha256sum /ext_overlay/.quickstart-root.json')
        check('original root marker and usable root modes retained', report['rootMarker'].split()[0] == 'ee24f9afe2a5dd1cbb480884863424c5d8704560971564dbbd57ba6003349dbb' and
              read('stat -c "%a" / /ext_overlay/upper').splitlines() == ['755', '755'])
        report['filesystems'] = {}
        for mount, uuid in [('/ext_overlay', ROOT_FS), ('/mnt/m4c-data', PEER_FS)]:
            found = [l.split() for l in mounts.splitlines() if l.split()[4] == mount]
            check('unique writable complete filesystem: ' + mount, len(found) == 1 and found[0][3] == '/' and 'rw' in found[0][5].split(',') and found[0][found[0].index('-') + 1] == 'ext4')
            device = found[0][2]
            if not re.fullmatch('[0-9]+:[0-9]+', device):
                raise AssertionError('kernel device number')
            names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', read('cat /sys/dev/block/' + device + '/uevent'), re.M)
            check('unique kernel device: ' + mount, len(names) == 1)
            info = read('block info /dev/' + names[0])
            check('original filesystem UUID: ' + mount, 'UUID="' + uuid + '"' in info and 'TYPE="ext4"' in info and 'MOUNT="' + mount + '"' in info)
            report['filesystems'][mount] = {'device': device, 'info': info}
        lv_report = json.loads(read('lvs --reportformat json --units b --nosuffix -o lv_uuid,vg_uuid,lv_size'))
        volumes = [v for group in lv_report['report'] for v in group['lv']]
        report['volumeIdentities'] = {}
        for uuid, size in [('Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7', 4294967296), ('kLCoPp-2WvI-9jf2-MwUa-gw1H-sYmh-8BbSVk', 134217728)]:
            found = [v for v in volumes if v['lv_uuid'].strip() == uuid]
            check('original LV/VG UUID and size: ' + uuid, len(found) == 1 and found[0]['vg_uuid'].strip() == 'pn85MN-8Cht-FGld-VPCN-Geju-wYSg-VuuSee' and int(float(found[0]['lv_size'])) == size)
            report['volumeIdentities'][uuid] = found[0]
        controls = read('stat -Lc "%d:%i" /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines()
        check('global control remains outside root sandbox', len(controls) == 2 and controls[0] == controls[1])
        task = json.loads(read('cat /etc/quickstart/storage/tasks/' + args.root_task + '.json'))
        report['originalTask'] = {'id': task['id'], 'state': task['state'], 'response': task.get('response')}
        check('historical enable result retained without replay', task['state'] == 'succeeded')
        report['sentinel'] = read('sha256sum /mnt/m4c-data/m4c-sentinel; stat -c "%a %u %g" /mnt/m4c-data/m4c-sentinel')
        report['configurationHashes'] = read('sha256sum /etc/config/fstab /etc/config/dockerd /etc/init.d/dockerd /etc/quickstart/storage/docker.json').splitlines()
        check('native Docker init script unchanged', report['configurationHashes'][2] == '385e9f9ad76bcdec7ddfcf9462020124d101b8e763e77ac6c09bccdd78883f89  /etc/init.d/dockerd')
        report['nativeBinaryHashes'] = read('sha256sum /usr/bin/dockerd /rom/usr/bin/dockerd /usr/bin/containerd').splitlines()
        check('exact native candidate, original ROM and containerd retained', report['nativeBinaryHashes'] == [
            args.native_dockerd_sha256 + '  /usr/bin/dockerd',
            '8625536c9de3939309c770895cf305a3e8af5b946c5700ce05694533f0d160fd  /rom/usr/bin/dockerd',
            'ab29313d8012092c930910216325127542b9f7ebb117de2b5c6560711f4eaa5a  /usr/bin/containerd'])
        info = json.loads(read('curl -qsf --noproxy "*" --max-time 10 --unix-socket /var/run/docker.sock http://localhost/info'))
        report['nativeInfo'] = {key: info.get(key) for key in ('ID', 'DockerRootDir', 'Driver', 'SecurityOptions', 'ServerVersion', 'Architecture', 'OSType', 'KernelVersion', 'LiveRestoreEnabled')}
        check('native storage driver and security capabilities retained', report['nativeInfo']['Driver'] == 'overlay2' and
              report['nativeInfo']['SecurityOptions'] == ['name=seccomp,profile=builtin', 'name=cgroupns'])
        container = read('docker inspect --format "{{.Id}}|{{.Image}}|{{.State.Running}}|{{.State.StartedAt}}|{{.GraphDriver.Data.UpperDir}}|{{.HostConfig.RestartPolicy.Name}}" qs-m4c-continuous').split('|')
        check('same persistent container and image running on independent data', len(container) == 6 and container[0] == CONTAINER and container[1] == IMAGE and container[2] == 'true' and container[4].startswith('/mnt/m4c-data/docker/overlay2/') and container[5] == 'always')
        btime = int(read("awk '$1==\"btime\" {print $2}' /proc/stat"))
        started = datetime.datetime.fromisoformat(container[3].replace('Z', '+00:00')).timestamp()
        check('container started in this kernel boot', started >= btime)
        logs = read('docker logs --since ' + shlex.quote(container[3]) + ' --tail 2 qs-m4c-continuous')
        check('current container verifies contents, hardlinks, mode, owner and xattr', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in logs)
        report['container'] = {'id': container[0], 'image': container[1], 'startedAt': container[3], 'upper': container[4], 'verification': logs}
        report['nativeDataRoot'] = read('docker info --format "{{.DockerRootDir}}"')
        check('native data-root and service startup enabled', report['nativeDataRoot'] == '/mnt/m4c-data/docker' and read('/etc/init.d/dockerd enabled && echo enabled') == 'enabled')
        if before:
            check('new kernel boot with same container identity and later start', boot != before['bootId'] and container[3] != before['container']['startedAt'])
            check('independent data and native configuration preserved', report['sentinel'] == before['sentinel'] and report['configurationHashes'] == before['configurationHashes'])
            check('root enable historical task unchanged', report['originalTask'] == before['originalTask'])
            check('native binary and native daemon identity retained', report['nativeBinaryHashes'] == before['nativeBinaryHashes'] and report['nativeInfo'] == before['nativeInfo'])
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'bootId': boot}))


if __name__ == '__main__':
    main()
