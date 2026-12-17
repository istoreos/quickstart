#!/usr/bin/env python3
"""Install missing real LVM tools from the retained, verified manual VM payload.

No opkg upgrade/prerm, disk command, format or root qualification is performed.
"""
import hashlib
import json
from pathlib import Path
import shlex
import subprocess

ROOT = Path('bin/storage-manual-20261205/artifact-r3/tree')
OUT = Path('docs/product/storage-production-20261130/device-identity-20261205/lvm-tools')
SSH = ['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7']
BOOT = 'c32b39b6-bba2-4e52-b2ee-7f2b0f2c5c16'
STAGE = '/tmp/qs-identity-native-lvm-tools'


def remote(command):
    r = subprocess.run(SSH + [command], text=True, capture_output=True, timeout=60)
    assert r.returncode == 0, r.stderr[-500:]
    return r.stdout


def sha(path):
    return hashlib.file_digest(path.open('rb'), 'sha256').hexdigest()


def main():
    OUT.mkdir(exist_ok=False)
    assert remote('cat /proc/sys/kernel/random/boot_id; uname -r').splitlines() == [BOOT, '6.6.144']
    assert remote('test ! -e /etc/quickstart/sandbox/root.json && echo absent').strip() == 'absent'
    blocks = json.loads(remote('lsblk -J -o NAME,TYPE,FSTYPE'))['blockdevices']
    def has_lvm(nodes):
        return any(x.get('fstype') == 'LVM2_member' or x.get('type') == 'lvm' or has_lvm(x.get('children', [])) for x in nodes)
    assert blocks and not has_lvm(blocks), 'preserve any existing LVM owner before installing startup tools'
    # The preceding array gate must finish. Do not install probes mid workflow.
    raid = json.loads((OUT.parent / 'raid-resume-r2/review.json').read_text())
    assert raid['status'] == 'passed-native-anonymous-raid-resume' and raid['bootId'] == BOOT
    assert 'active' not in remote('cat /proc/mdstat').lower()
    names = ['sbin/lvm', 'sbin/dmsetup', 'usr/sbin/thin_check', 'etc/lvm/lvm.conf',
             'etc/init.d/lvm2', 'lib/preinit/80_lvm2', 'etc/hotplug.d/block/20-lvm2', 'etc/modules.d/31-dm-thin']
    names += ['lib/modules/6.6.144/' + x + '.ko' for x in ['dm-bio-prison', 'dm-bufio', 'dm-persistent-data', 'dm-thin-pool']]
    aliases = {'sbin/' + p.name: 'lvm' for p in (ROOT / 'sbin').iterdir() if p.is_symlink() and str(p.readlink()) == 'lvm'}
    aliases['usr/sbin/thin_metadata_size'] = 'thin_check'
    assert len(aliases) > 20
    # Pin the previously accepted native LVM and real thin toolbox, not mocks.
    assert sha(ROOT / 'sbin/lvm') == '328d05e41d77c91cab41ffb52cd20642174b09d39eb24a025c375d40a54b3d67'
    assert sha(ROOT / 'usr/sbin/thin_check') == '46b83be75d9665383ffd70cb96e38683a090da0cf0371c817bec702f1cd67e6e'
    assert all((ROOT / p).is_file() and not (ROOT / p).is_symlink() for p in names)
    for path in names + list(aliases):
        assert remote('test ! -e ' + shlex.quote('/' + path) + ' && test ! -L ' + shlex.quote('/' + path) + ' && echo absent').strip() == 'absent', 'preserve existing ' + path
    r = {'status': 'preflight', 'bootId': BOOT, 'SDKQualified': False, 'formatCount': 0, 'diskCommandCount': 0, 'rebootRequests': 0,
         'source': str(ROOT), 'files': {p: sha(ROOT / p) for p in names}, 'aliases': aliases, 'checks': []}
    proof = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/quickstart/storage/tasks/*.json; lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT'
    before = remote(proof)

    def save():
        (OUT / 'review.json').write_text(json.dumps(r, indent=2) + '\n')

    try:
        save()
        remote('set -eu\numask 077\nmkdir ' + STAGE)
        for i, path in enumerate(names):
            subprocess.run(['scp', '-O', '-o', 'BatchMode=yes', str(ROOT / path), 'root@192.168.30.7:' + STAGE + '/' + str(i)], check=True, capture_output=True)
        # Execute the staged actual binary read-only first, proving host ABI.
        remote('chmod 755 ' + STAGE + '/0 ' + STAGE + '/1\nln -s 0 ' + STAGE + '/lvm\n' + STAGE + '/lvm version')
        assert remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        remote('mkdir -m 755 /etc/lvm')
        for i, path in enumerate(names):
            mode = '644' if path.endswith('.ko') or path.startswith('etc/modules.d/') else '600' if path == 'etc/lvm/lvm.conf' else '755'
            remote('set -eu\ntest ! -e /' + path + '\ncp ' + STAGE + '/' + str(i) + ' /' + path + '\nchmod ' + mode + ' /' + path)
        for path, target in aliases.items():
            remote('ln -s ' + shlex.quote(target) + ' /' + path)
        # Kernel checks vermagic/symbol compatibility; never force-load modules.
        for module in ['dm-bio-prison', 'dm-bufio', 'dm-persistent-data', 'dm-thin-pool']:
            remote('insmod /lib/modules/6.6.144/' + module + '.ko')
        remote('/etc/init.d/lvm2 enable')
        r['actualVersions'] = remote('lvm version; dmsetup version; thin_check --version')
        r['thinTargets'] = remote('dmsetup targets')
        assert 'thin-pool' in r['thinTargets'] and 'thin ' in r['thinTargets']
        for path, digest in r['files'].items():
            assert remote('sha256sum /' + path).split()[0] == digest
        assert remote(proof) == before
        r.update(status='passed-real-native-LVM-toolchain-install-only',
                 checks=['original native payload hashes and real staged LVM ABI verified', 'kernel accepts matching thin modules without force',
                         'real LVM/dmsetup/thin tools respond; no metadata/storage command executed',
                         'all task/configuration bytes, block layouts, UUIDs and mounts preserved'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-native-LVM-tool-install', error=type(e).__name__ + ': ' + str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks'])}))


if __name__ == '__main__':
    main()
