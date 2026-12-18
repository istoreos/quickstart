#!/usr/bin/env python3
"""Read back fixed M10 fixtures after the explicitly initiated normal VM reboot."""
import datetime
import hashlib
import json
import shlex
import subprocess
import time
from pathlib import Path

if not __debug__:
    raise RuntimeError('qualification requires assertions')
out=Path('docs/archive/evidence/storage-production/M10/vm-ext4/boot');out.mkdir(parents=True,exist_ok=True)
crash=json.loads(Path('docs/archive/evidence/storage-production/M10/vm-ext4/crash/summary.json').read_text())
tools='/etc/quickstart/storage/m10-3d0a-tools';binary=tools+'/quickstart-storage-protection-lab-guest-final'
workspace='/mnt/quickstart-m07-3d0a/m10-3d0a/api-workspace-1'
def remote(*argv,timeout=30):
    return subprocess.check_output(['ssh','-o','BatchMode=yes','-o','ConnectTimeout=4','root@192.168.30.7',shlex.join(argv)],timeout=timeout)
def save(name,value):(out/(name+'.json')).write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n')
def api(path,body=None):
    command=['curl','--silent','--show-error','--max-time','100','-H','X-Quickstart-Storage-Lab:3d0a']
    if body is not None:command+=['-H','Content-Type: application/json','--data',json.dumps(body,ensure_ascii=False)]
    value=json.loads(remote(*command,'http://127.0.0.1:9199/cgi-bin/luci/istore/storage/v1/'+path,timeout=105))
    assert value['success']==0,value
    return value['result']
deadline=time.monotonic()+300
while time.monotonic()<deadline:
    try:
        boot=remote('cat','/proc/sys/kernel/random/boot_id',timeout=8).decode().strip()
        if boot!=crash['oldBoot']:
            if remote('/usr/bin/incus','list','--format','json',timeout=12):break
    except (subprocess.SubprocessError,OSError):pass
    time.sleep(2)
else:raise RuntimeError('VM/Incus did not return with a new boot ID')
print('VM returned; verify old view collection',flush=True)
save('session-created',json.loads(remote(binary,'session')))
remote('sh','-c','if ! test -s '+tools+'/api-guest.pid || ! kill -0 "$(cat '+tools+'/api-guest.pid)" 2>/dev/null; then start-stop-daemon -S -b -m -p '+tools+'/api-guest.pid -x '+binary+' -- serve > '+tools+'/api-guest.stdout 2> '+tools+'/api-guest.stderr; fi')
time.sleep(2)
record=workspace+'/.quickstart-recovery-views/'+crash['temporaryInstance'][3:]+'.json'
deadline=time.monotonic()+70
while time.monotonic()<deadline:
    exists=subprocess.run(['ssh','root@192.168.30.7',shlex.join(['test','-e',record])],capture_output=True,timeout=10)
    assert exists.returncode in (0,1),exists.stderr.decode()
    if exists.returncode==1:break
    time.sleep(1)
else:raise RuntimeError('old boot view record not collected')
collected=remote('date','-u','+%Y-%m-%dT%H:%M:%SZ').decode().strip()
receipt=out/'collection-observed.json'
if receipt.exists():collected=json.loads(receipt.read_text())['observedAt']
else:save('collection-observed',{'observedAt':collected,'boot':boot,'viewRecordAbsent':True})
copies=json.loads(remote('/usr/bin/incus','list','--format','json'));save('incus-instances',copies)
assert all(c['name']!=crash['temporaryInstance'] for c in copies)
images=json.loads(remote('/usr/bin/incus','image','list','--format','json'));save('incus-images',images)
assert all(i.get('properties',{}).get('user.quickstart.view')!=crash['temporaryInstance'][3:] for i in images)
mounts=remote('cat','/proc/self/mountinfo').decode()
assert workspace+'/.quickstart-recovery-views/' not in mounts
task=api('task/?id='+crash['task'])
assert task['id']==crash['task'] and task['state'] in ('running','interrupted')
if task['state']=='running':
    save('task-before-explicit-reconcile',task)
    reconciled=api('task/reconcile/',{'id':task['id'],'acknowledged':True});save('explicit-reconcile',reconciled)
else:assert (out/'explicit-reconcile.json').exists(),'cannot infer who reconciled original task'
task=api('task/?id='+crash['task']);save('task',task);assert task['state']=='interrupted'
backups=api('backups/');save('backups',backups)
job=next(j for j in backups['state']['jobs'] if j['id']==task['id']);assert job['state']=='interrupted'
recovery=api('recovery/');save('recovery',recovery)
assert any(p['id']==crash['originalPoint'] and p['state']=='available' for p in recovery['points'])
hashes=remote('sha256sum','/mnt/quickstart-m07-3d0a/m10-3d0a/vm-image/guest.raw','/mnt/quickstart-m07-3d0a/m10-3d0a/vm-image/disk.qcow2','/mnt/quickstart-m07-3d0a/m10-3d0a/api-restore-vm-v3/data/sentinel').decode()
assert '5d45abf75501a3d496fd7d6c2f28c4f3f803d2a957ee8269f4c63afdd891d44f' in hashes
assert '493895a5bfdf7b75723ca40cc36f9e3d9ca7f3c3d72bad252baa01cbc2c51697' in hashes
assert '0fe376326a0158c7010c10bb89970eb5e78f4818d78bf1d80472b6e6c9b5b7b6' in hashes
save('guest-file-hashes',{'sha256sum':hashes})
expected=b'quickstart-m06-3d0a-container-retained\n'
for name in ['lh-01a20529bd297ff0a52e2ee036c1812b','lh-01a2074526c176a382821c9274c1776a']:
    instance=next(c for c in copies if c['name']==name);assert instance['status']=='Running'
    for path in ['/root-sentinel','/data/volume-sentinel']:
        assert remote('/usr/bin/incus','file','pull',name+path,'-')==expected
docker=remote('sh','-c','docker cp quickstart-m06-3d0a-sample:/data/volume-sentinel - | tar -xO')
assert docker==expected
md=remote('cat','/proc/mdstat').decode();assert md.count('[UU]')==2;save('md',{'procMdstat':md})
for number,uuid in [('101','fc001faf:a704d753:314b657d:4378f9da'),('102','6d42f25c:ab75dc8e:137a0fc8:725a88a3')]:
    assert uuid in remote('mdadm','--detail','/dev/md'+number).decode()
vm=next(c for c in copies if c['name']=='lh-01a207c79f607b12894949ba7829090d')
assert vm['status']=='Stopped' and vm['config']['boot.autostart']=='false'
assert remote('uci','-q','get','lighthost.@lighthost[0].vm_workflow_enabled').decode().strip()=='0'
save('summary',{'status':'passed','bootBefore':crash['oldBoot'],'bootAfter':boot,'collectedAt':collected,'originalExpiresAt':crash['expiresAt'],'collectedBeforeExpiry':datetime.datetime.fromisoformat(collected.replace('Z','+00:00'))<datetime.datetime.fromisoformat(crash['expiresAt'].replace('Z','+00:00')),'privateCopyAndImageRemoved':True,'viewRecordAndMountRemoved':True,'originalRawAndQCOWUnchanged':True,'restoredFileHashMatches':True,'crashTaskExplicitlyReconciledWithoutReplay':True,'backupInterruptedPreserved':True,'originalPointAvailable':True,'IncusSourceCloneDockerCanariesMatch':hashlib.sha256(expected).hexdigest(),'mdUUIDsAndUUUnchanged':True,'vmProductFlag':0,'fixtureVMStarted':False})
print('PASS normal VM reboot GC, exact old task reconciliation, original point/data and RAID canaries',flush=True)
