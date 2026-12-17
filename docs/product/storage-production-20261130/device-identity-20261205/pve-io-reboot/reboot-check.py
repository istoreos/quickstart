import datetime, hashlib, json, pathlib, subprocess, time

OUT=pathlib.Path('docs/product/storage-production-20261130/device-identity-20261205/pve-io-reboot')
OUT.mkdir(exist_ok=False)
R={'status':'preflight','rebootRequests':0,'storageApplyCount':0,'checks':[]}
def save():
    (OUT/'review.json').write_text(json.dumps(R,ensure_ascii=False,indent=2)+'\n')
def ssh(host,script,timeout=25,check=True):
    p=subprocess.run(['ssh','-o','BatchMode=yes','-o','ConnectTimeout=5','-o','ServerAliveInterval=5','-o','ServerAliveCountMax=2','root@'+host,'sh','-s'],input=script,text=True,capture_output=True,timeout=timeout)
    if check and p.returncode:raise RuntimeError('SSH '+host+' rc='+str(p.returncode)+' '+p.stderr[-1200:])
    return p
def host():
    raw=ssh('192.168.30.26','pvesh get /nodes/linkease-n100/qemu/201/status/current --output-format json',30).stdout
    x=json.loads(raw)
    return {'qmpstatus':x['qmpstatus'],'pid':x['pid'],'uptime':x['uptime'],'errors':{k:{n:v for n,v in d.items() if n.startswith('failed_')} for k,d in x['blockstat'].items()},'pool':ssh('192.168.30.26','dmsetup status pve-data-tpool; pvesm status').stdout}
def guest():
    commands={
        'bootId':'cat /proc/sys/kernel/random/boot_id',
        'version':'/usr/sbin/quickstart version --more',
        'mdstat':'cat /proc/mdstat; mdadm --detail --export /dev/md1; cat /sys/class/block/md1/md/sync_action; cat /sys/class/block/md1/md/degraded',
        'filesystemUUIDs':'blkid /dev/md1 /dev/sda1 /dev/sda3 /dev/sdd',
        'mounts':'cat /proc/mounts; df -h',
        'sentinel':'sha256sum /mnt/data_md1/qs-native-anonymous-raid',
        'configs':'sha256sum /etc/config/fstab /etc/config/network /etc/config/dockerd; if test -f /etc/mdadm.conf; then sha256sum /etc/mdadm.conf; fi',
        'tasks':'find /etc/quickstart/storage/tasks -maxdepth 1 -type f -name "*.json" -exec sha256sum {} \\; | sort',
        'kernelLog':'dmesg',
        'resources':'head -n 3 /proc/meminfo; cat /proc/loadavg; cat /proc/pressure/io',
    }
    return {k:ssh('192.168.30.7',v).stdout.strip() for k,v in commands.items()}
try:
    R['startedUTC']=datetime.datetime.now(datetime.timezone.utc).isoformat()
    R['hostBefore']=host()
    assert R['hostBefore']['qmpstatus']=='running'
    assert ' rw ' in R['hostBefore']['pool']
    R['guestBefore']=guest()
    old=R['guestBefore']['bootId']
    assert old=='f3429b87-f81b-4f98-92fa-38b52981b6de'
    assert '[UU]' in R['guestBefore']['mdstat']
    assert R['guestBefore']['sentinel'].split()[0]=='b3bf34cd7e5cd6d19c990adeef313bdc150253e617d0176042acae05037e25ad'
    R.update(status='reboot-request-recorded',rebootRequests=1)
    save()
    try:
        p=ssh('192.168.30.7','sync\nreboot\n',timeout=15,check=False)
        R['rebootCommand']={'returncode':p.returncode,'stderr':p.stderr[-600:]}
    except subprocess.TimeoutExpired:
        R['rebootCommand']={'timeout':True,'action':'observe only; never repeat reboot'}
    save()
    deadline=time.monotonic()+240
    while time.monotonic()<deadline:
        try:
            p=ssh('192.168.30.7','cat /proc/sys/kernel/random/boot_id',timeout=12,check=False)
            if p.returncode==0 and p.stdout.strip()!=old and len(p.stdout.strip())==36:
                R['newBootId']=p.stdout.strip()
                break
        except subprocess.TimeoutExpired:pass
        time.sleep(4)
    else:raise RuntimeError('new boot not observed within 240s; reboot not repeated')
    R['status']='new-boot-observed'
    save()
    print(json.dumps({'status':R['status'],'newBootId':R['newBootId']}),flush=True)
    time.sleep(20)
    R['guestAfter']=guest()
    for name in ('filesystemUUIDs','sentinel','configs','tasks','version'):
        assert R['guestAfter'][name]==R['guestBefore'][name],name+' changed'
        R['checks'].append(name+' preserved')
    assert '[UU]' in R['guestAfter']['mdstat']
    assert 'MD_UUID=12ed7cdc:22518a41:fcbf7927:4e250261' in R['guestAfter']['mdstat']
    assert R['guestAfter']['mdstat'].endswith('idle\n0')
    R['checks'].append('original RAID idle with two healthy members')
    R['hostAfterBoot']=host()
    assert R['hostAfterBoot']['qmpstatus']=='running'
    R['ioTests']=[]
    # Only owned temporary files, one MiB per mounted filesystem; no device writes.
    for base,uuid,device in [('/overlay','aeff47af-c4e3-43a2-a78b-92f13cfe5655','/dev/sda3'),('/mnt/vio5-0','f371c867-d169-436f-b560-58dc3f4f482d','/dev/sdd'),('/mnt/data_md1','f58f148d-7ae3-48c2-9056-c53257cefe63','/dev/md1')]:
        script='''set -eu
test "$(cat /proc/sys/kernel/random/boot_id)" = NEWBOOT
test "$(blkid -s UUID -o value DEVICE)" = UUID
awk '$2 == "BASE" && $4 ~ /^rw(,|$)/ {found=1} END {exit !found}' /proc/mounts
io_dir=$(mktemp -d BASE/.qs-io-reboot.XXXXXX)
dd if=/dev/urandom of="$io_dir/probe" bs=65536 count=16 conv=fsync
test "$(wc -c < "$io_dir/probe")" -eq 1048576
sha256sum "$io_dir/probe"
dd if="$io_dir/probe" of="$io_dir/readback" bs=65536 count=16 iflag=direct conv=fsync
test "$(wc -c < "$io_dir/readback")" -eq 1048576
sha256sum "$io_dir/readback"
cmp "$io_dir/probe" "$io_dir/readback"
rm "$io_dir/probe" "$io_dir/readback"
rmdir "$io_dir"
sync
'''.replace('NEWBOOT',R['newBootId']).replace('DEVICE',device).replace('UUID',uuid).replace('BASE',base)
        # Keep blkid's option name literal after substituting the expected UUID.
        script=script.replace('blkid -s '+uuid,'blkid -s UUID')
        p=ssh('192.168.30.7',script,timeout=40)
        lines=p.stdout.strip().splitlines()
        assert len(lines)==2 and lines[0].split()[0]==lines[1].split()[0]
        R['ioTests'].append({'mount':base,'bytesWritten':2097152,'directReadBytes':1048576,'sha256':lines[0].split()[0],'cleaned':True})
        save()
    time.sleep(15)
    R['hostFinal']=host()
    assert R['hostFinal']['qmpstatus']=='running'
    assert R['hostFinal']['pid']==R['hostAfterBoot']['pid']
    for disk,counts in R['hostFinal']['errors'].items():
        assert counts==R['hostAfterBoot']['errors'][disk],disk+' new I/O failure count'
    R['guestFinal']=guest()
    import re
    bad=re.compile(r'I/O error|Buffer I/O|EXT4-fs error|blk_update_request|critical medium|Out of memory|Aborting journal|Remounting filesystem read-only',re.I)
    R['newKernelIOErrors']=[line for line in R['guestFinal']['kernelLog'].splitlines() if bad.search(line)]
    assert not R['newKernelIOErrors'], 'new guest kernel I/O error'
    assert R['guestFinal']['sentinel']==R['guestBefore']['sentinel']
    R['status']='passed-normal-reboot-and-small-io'
    R['checks'].extend(['new boot verified','three filesystems fsync/direct read/hash/cleanup passed','host failure counters stable after boot','no guest kernel IO/EXT4 error'])
    print(json.dumps({'status':R['status'],'checks':len(R['checks']),'newBootId':R['newBootId']}),flush=True)
except BaseException as e:
    R.update(status='stopped',error=type(e).__name__+': '+str(e))
    raise
finally:
    R['finishedUTC']=datetime.datetime.now(datetime.timezone.utc).isoformat()
    save()
