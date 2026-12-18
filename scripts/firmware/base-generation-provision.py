#!/usr/bin/env python3
"""Private offline v5 provisioner for a NEW owned, unmounted EXT4 copy.

No runtime repair path, mount, fsck repair, format or existing-record overwrite.
The caller composes/verifies a new disk image and preserves its source.
"""
import json
import hashlib
import os
from pathlib import Path
import re
import stat
import subprocess

MARKER = 'quickstart-root-commit-v5-20261202'
RECORD = '/upper/etc/quickstart/storage/root-base-generation.json'


def closed(paths):
    # fuser is not available in this build container. Compare inode identities
    # of actual open descriptors as root, without reading command lines/data.
    code = r'''import errno,glob,os,re,sys
targets={(os.stat(p).st_dev,os.stat(p).st_ino) for p in sys.argv[1:]}
for directory in glob.glob('/proc/[0-9]*/fd'):
 try: names=os.listdir(directory)
 except FileNotFoundError: continue
 for name in names:
  try: s=os.stat(directory+'/'+name)
  except OSError as e:
   if e.errno in (errno.ENOENT,errno.ESRCH,errno.EBADF): continue
   if e.errno == errno.ESTALE:
    # Deleted AUFS descriptors may be stale and omit ino in fdinfo. Only
    # a DIFFERENT kernel inode or filesystem device can exclude them.
    try:
     with open(directory.replace('/fd','/fdinfo')+'/'+name) as f: info=f.read(4096)
    except FileNotFoundError: continue
    ino=re.search(r'^ino:\s+(\d+)$',info,re.M)
    if ino and int(ino[1]) not in {x[1] for x in targets}: continue
    mid=re.search(r'^mnt_id:\s+(\d+)$',info,re.M)
    try:
     with open(directory.rsplit('/fd',1)[0]+'/mountinfo') as f: mounts=[x.split() for x in f]
    except FileNotFoundError: continue
    matching=[x for x in mounts if mid and len(x)>5 and x[0]==mid[1]]
    devices={str(os.major(x[0]))+':'+str(os.minor(x[0])) for x in targets}
    if len(matching)==1 and matching[0][2] not in devices: continue
   raise
  if (s.st_dev,s.st_ino) in targets: raise SystemExit('offline input has an open descriptor')
'''
    subprocess.run(['sudo', '-n', 'python3', '-c', code, *map(str, paths)], check=True, capture_output=True)


def debug(partition, command, write=False):
    args = ['debugfs', *(['-w'] if write else []), '-R', command, str(partition)]
    result = subprocess.run(args, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    return result.stdout.decode()


def exists(partition, path):
    return re.search(r'^Inode:\s+\d+', debug(partition, 'stat ' + path), re.M) is not None


def geometry(partition):
    text = subprocess.check_output(['dumpe2fs', '-h', str(partition)], stderr=subprocess.DEVNULL, text=True)
    uuid = re.search(r'^Filesystem UUID:\s+(\S+)', text, re.M)
    state = re.search(r'^Filesystem state:\s+(.+)', text, re.M)
    if uuid is None or state is None or state[1].strip() != 'clean':
        raise ValueError('only a clean, identified new EXT4 copy may be provisioned')
    return uuid[1]


def seed_partition(partition, firmware_id, base_uuid):
    partition = Path(partition)
    if partition.is_symlink() or partition.resolve() != partition or not stat.S_ISREG(partition.stat().st_mode) or partition.stat().st_nlink != 1:
        raise ValueError('new regular offline partition copy required')
    owner = partition.parent / '.qs-firmware-owned'
    if owner.is_symlink() or not owner.is_file() or owner.read_text() != MARKER + '\n':
        raise ValueError('new v5 artifact ownership marker required')
    if not re.fullmatch('[a-f0-9]{64}', firmware_id) or not re.fullmatch('[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}', base_uuid):
        raise ValueError('exact v5 firmware/base identity required')
    closed([partition])
    if geometry(partition) != base_uuid:
        raise ValueError('base filesystem UUID changed')
    # Superblock clean alone does not exclude pending journal/orphan state.
    # Refuse BEFORE debugfs writes; recovery belongs to normal kernel mounting
    # of a separate owned copy, never automatic fsck repair here.
    subprocess.run(['e2fsck', '-fn', str(partition)], check=True, capture_output=True)
    # An old association or any existing generation must never be relabelled.
    for path in [RECORD, '/upper/etc/quickstart/sandbox/root.json', *('/upper/etc/quickstart/storage/' + n for n in ['root-maintenance.json', 'root-restore.json', 'root-points.json'])]:
        if exists(partition, path):
            raise ValueError('existing storage authority is preserved; do not seed this copy')
    # Generic volume registration is NOT a root recovery basis. Preserve its
    # exact trusted inode/data; adding a base generation grants no volume use.
    registry_path = '/upper/etc/quickstart/storage/system-volumes.json'
    registry = None
    if exists(partition, registry_path):
        info = debug(partition, 'stat ' + registry_path)
        raw = debug(partition, 'cat ' + registry_path)
        value = json.loads(raw)
        if re.search(r'Type:\s+regular\s+Mode:\s+0600\b', info) is None or re.search(r'User:\s+0\b', info) is None or len(raw.encode()) > 512 * 1024 or not isinstance(value, dict) or set(value) != {'version', 'pools', 'volumes'} or value['version'] != 1 or not isinstance(value['pools'], list) or not isinstance(value['volumes'], list) or not all(isinstance(v, dict) for v in value['pools'] + value['volumes']):
            raise ValueError('generic registry is not a trusted preserved record')
        registry = info, hashlib.sha256(raw.encode()).hexdigest()
    record = {'version': 1, 'kind': 'initial', 'firmwareId': firmware_id, 'baseUuid': base_uuid, 'taskId': firmware_id}
    payload = partition.parent / 'base-generation-initial.json'
    with payload.open('x') as f:
        os.fchmod(f.fileno(), 0o600)
        f.write(json.dumps(record, separators=(',', ':')))
        f.flush()
        os.fsync(f.fileno())
    # Fixed paths only. Existing directory attributes remain unchanged; all
    # created control parents are private and rechecked through debugfs.
    for path in ['/upper', '/upper/etc', '/upper/etc/quickstart', '/upper/etc/quickstart/storage']:
        if not exists(partition, path):
            debug(partition, 'mkdir ' + path, write=True)
            debug(partition, 'set_inode_field ' + path + ' mode 040700', write=True)
            debug(partition, 'set_inode_field ' + path + ' uid 0', write=True)
            debug(partition, 'set_inode_field ' + path + ' gid 0', write=True)
        text = debug(partition, 'stat ' + path)
        mode, uid = re.search(r'Type:\s+directory\s+Mode:\s+([0-7]+)', text), re.search(r'User:\s+(\d+)', text)
        if mode is None or uid is None or int(mode[1], 8) & 0o022 or int(uid[1]) != 0:
            raise ValueError('base control directory is untrusted')
    # debugfs interprets quotes in commands; owned build paths are bounded.
    if not re.fullmatch(r'/[A-Za-z0-9_./-]+', str(payload)):
        raise ValueError('unsupported owned build path')
    debug(partition, 'write ' + str(payload) + ' ' + RECORD, write=True)
    debug(partition, 'set_inode_field ' + RECORD + ' mode 0100600', write=True)
    debug(partition, 'set_inode_field ' + RECORD + ' uid 0', write=True)
    debug(partition, 'set_inode_field ' + RECORD + ' gid 0', write=True)
    text = debug(partition, 'stat ' + RECORD)
    if re.search(r'Type:\s+regular\s+Mode:\s+0600\b', text) is None or json.loads(debug(partition, 'cat ' + RECORD)) != record or geometry(partition) != base_uuid:
        raise ValueError('initial generation readback failed; preserve failed copy')
    subprocess.run(['e2fsck', '-fn', str(partition)], check=True, capture_output=True)
    if registry is not None and registry != (debug(partition, 'stat ' + registry_path), hashlib.sha256(debug(partition, 'cat ' + registry_path).encode()).hexdigest()):
        raise ValueError('generic registry changed; preserve failed copy')
    with partition.open('rb') as f:
        os.fsync(f.fileno())
    return record
