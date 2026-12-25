#!/usr/bin/env python3
"""Copy only immutable passed parents to private SSD artifacts; create a new VM."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shlex
import subprocess

PREFIX = '/etc/quickstart/storage/'
CHAINS = {
    'base': ['m4-shared-resume-20261130/base.qcow2', 'm4-shared-entry-20261130/base.qcow2', 'm4-isolated-20261130/base.qcow2'],
    'nvme': ['m4-shared-resume-20261130/nvme.qcow2', 'm4-shared-entry-20261130/nvme.qcow2'],
}
OWNER = 'quickstart-sandbox-local-restore-20261201'
SSD = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def run(argv, **kwargs):
    result = subprocess.run(['rtk', 'proxy', *argv], capture_output=True, text=True, **kwargs)
    if result.returncode:
        raise RuntimeError('command failed: ' + argv[0] + ' exit ' + str(result.returncode))
    return result.stdout


def remote(command):
    return run(['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=5', 'root@192.168.30.7', command], timeout=120)


def digest(file):
    h = hashlib.sha256()
    with file.open('rb') as f:
        while block := f.read(4 << 20):
            h.update(block)
    return h.hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('action', choices=('prepare', 'start'))
    p.add_argument('--directory', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    directory = args.directory.absolute()
    if directory.parent != SSD or directory.name != 'm4-restore-local-20261201' or SSD.resolve() != SSD:
        raise RuntimeError('exact private SSD destination required')
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'action': args.action, 'checks': [], 'sourceWrites': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    try:
        check('same outer boot and root remains observation only', remote('cat /proc/sys/kernel/random/boot_id').strip() == '6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807')
        if args.action == 'prepare':
            check('new destination never existed', not directory.exists() and not directory.is_symlink())
            check('at least 30 GiB remain on SSD', os.statvfs(SSD).f_bavail * os.statvfs(SSD).f_frsize > 30 * (1 << 30))
            # The normal passed parent must be stopped. A stale/reused PID is
            # conservatively rejected; no remote stop/kill is ever attempted.
            probe = """test "$(cat /etc/quickstart/storage/m4-shared-resume-20261130/owner)" = quickstart-sandbox-shared-resume-20261130 || exit 92
for qs_parent in /etc/quickstart/storage/m4-shared-resume-20261130 /etc/quickstart/storage/m4-shared-entry-20261130 /etc/quickstart/storage/m4-isolated-20261130; do
 if test -f "$qs_parent/qemu.pid"; then
  qs_pid=$(cat "$qs_parent/qemu.pid")
  case "$qs_pid" in ''|*[!0-9]*) exit 93;; esac
  if test -r "/proc/$qs_pid/stat"; then test "$(awk '{print $3}' /proc/$qs_pid/stat)" = Z || exit 94; fi
 fi
done
sha256sum -c /etc/quickstart/storage/m4-points-20261130/passed-parent-sha256.txt"""
            report['passedParentProof'] = remote(probe)
            directory.mkdir(mode=0o700)
            (directory / 'owner').write_text(OWNER + '\n')
            report['copies'] = []
            for role, paths in CHAINS.items():
                chain = json.loads(remote('qemu-img info --backing-chain --output=json ' + shlex.quote(PREFIX + paths[0])))
                check('exact clean closed backing chain ' + role, [node['filename'] for node in chain] == [PREFIX + name for name in paths] and all(node['format'] == 'qcow2' and not node.get('dirty-flag') and not node.get('format-specific', {}).get('data', {}).get('corrupt') for node in chain))
                for index, name in enumerate(paths):
                    source = PREFIX + name
                    target = directory / (role + '-parent-' + str(index) + '.qcow2')
                    before = remote('sha256sum ' + shlex.quote(source)).split()[0]
                    run(['scp', '-O', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=5', 'root@192.168.30.7:' + source, str(target)], timeout=600)
                    target.chmod(0o600)
                    copied = digest(target)
                    after = remote('sha256sum ' + shlex.quote(source)).split()[0]
                    check('private copy and unchanged source checksum ' + name, before == copied == after)
                    report['copies'].append({'source': source, 'local': str(target), 'sha256': copied, 'bytes': target.stat().st_size})
                    save()
                # Only NEW local copies are rebased. Each new backing file was
                # just proven byte-identical to its original immutable source.
                for index in range(len(paths)-1):
                    run(['qemu-img', 'rebase', '-u', '-f', 'qcow2', '-F', 'qcow2', '-b', str(directory / (role + '-parent-' + str(index+1) + '.qcow2')), str(directory / (role + '-parent-' + str(index) + '.qcow2'))])
                run(['qemu-img', 'create', '-f', 'qcow2', '-F', 'qcow2', '-b', str(directory / (role + '-parent-0.qcow2')), str(directory / (role + '.qcow2'))])
                local = json.loads(run(['qemu-img', 'info', '--backing-chain', '--output=json', str(directory / (role + '.qcow2'))]))
                check('all local backing paths stay in private new directory ' + role, all(Path(node['filename']).parent == directory for node in local))
            kernel = PREFIX + 'm4-shared-resume-20261130/vmlinuz'
            before = remote('sha256sum ' + shlex.quote(kernel)).split()[0]
            run(['scp', '-O', '-o', 'BatchMode=yes', 'root@192.168.30.7:' + kernel, str(directory / 'vmlinuz')], timeout=120)
            check('kernel private copy and unchanged original', digest(directory / 'vmlinuz') == before == remote('sha256sum ' + shlex.quote(kernel)).split()[0])
            parent_hashes = {str(file): digest(file) for file in sorted(directory.glob('*-parent-*.qcow2'))}
            (directory / 'prepared.json').write_text(json.dumps({'owner': OWNER, 'kernelSHA256': before, 'parentCopies': report['copies'], 'localParentSHA256': parent_hashes}, indent=2) + '\n')
        else:
            check('exact owned private directory', directory.is_dir() and not directory.is_symlink() and directory.stat().st_uid == os.geteuid() and directory.stat().st_mode & 0o777 == 0o700 and (directory / 'owner').read_text().strip() == OWNER)
            check('VM has never started from this directory', not (directory / 'qemu.pid').exists() and not (directory / 'serial.sock').exists())
            prepared = json.loads((directory / 'prepared.json').read_text())
            check('same copied kernel', prepared['owner'] == OWNER and digest(directory / 'vmlinuz') == prepared['kernelSHA256'])
            check('unchanged private copied parents', all(Path(name).parent == directory and not Path(name).is_symlink() and digest(Path(name)) == value for name, value in prepared['localParentSHA256'].items()))
            for role in CHAINS:
                info = json.loads(run(['qemu-img', 'info', '--backing-chain', '--output=json', str(directory / (role + '.qcow2'))]))
                check('private backing chain before start ' + role, all(Path(node['filename']).parent == directory for node in info))
            data = directory / 'merge-probe.raw'
            fd = os.open(data, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
            os.ftruncate(fd, 256 << 20)
            os.close(fd)
            report['disposableDisk'] = {'file': str(data), 'bytes': 256 << 20, 'serial': 'QS-M4F-MERGE-20261201'}
            serial = directory / 'serial-private.log'
            fd = os.open(serial, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            os.close(fd)
            command = ['sudo', '-n', 'qemu-system-x86_64', '-enable-kvm', '-m', '512', '-smp', '2', '-name', 'quickstart-m4-local-restore', '-smbios', 'type=1,serial=QS-M4-RESTORE-20261201', '-pidfile', str(directory / 'qemu.pid'), '-kernel', str(directory / 'vmlinuz'), '-append', 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd', '-drive', 'file='+str(directory/'base.qcow2')+',if=none,id=base,format=qcow2', '-device', 'ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4E-BASE-20261130', '-drive', 'file='+str(directory/'nvme.qcow2')+',if=none,id=root-target,format=qcow2', '-device', 'nvme,drive=root-target,serial=QS-M4E-ROOT-20261130', '-drive', 'file='+str(data)+',if=none,id=merge-probe,format=raw', '-device', 'ide-hd,drive=merge-probe,bus=ide.0,unit=1,serial=QS-M4F-MERGE-20261201', '-netdev', 'user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:24272-:22,hostfwd=tcp:127.0.0.1:24280-:80', '-device', 'e1000,netdev=net0,mac=52:54:00:3d:0a:08', '-chardev', 'socket,id=serial,path='+str(directory/'serial.sock')+',server=on,wait=off,logfile='+str(serial)+',logappend=on', '-serial', 'chardev:serial', '-display', 'none', '-monitor', 'none', '-daemonize']
            run(command, timeout=30)
            report['pid'] = int(run(['sudo', '-n', 'cat', str(directory / 'qemu.pid')]).strip())
            report['dmiSerial'] = 'QS-M4-RESTORE-20261201'
            report['sshPort'], report['webPort'] = 24272, 24280
            report['coldBootVerified'] = False
            pass
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'action': args.action, 'checks': len(report['checks'])}))


if __name__ == '__main__':
    main()
