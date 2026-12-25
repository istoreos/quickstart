#!/usr/bin/env python3
"""VM acceptance on owned anonymous Loop images only; never applies to user disks."""
import hashlib,json,os,pathlib,shlex,subprocess,time,urllib.request,urllib.error,uuid
HOST='root@192.168.30.7'
BASE='http://192.168.30.7/cgi-bin/luci/istore/storage/v1/'
out=pathlib.Path(os.environ['UUID_MOUNT_OUT']);out.mkdir(parents=True,exist_ok=True)
sid=pathlib.Path(os.environ['UUID_MOUNT_SESSION_FILE']).read_text().strip()
prior=json.loads(pathlib.Path(os.environ['UUID_MOUNT_RESUME']).read_text()) if os.environ.get('UUID_MOUNT_RESUME') else None
case=prior['case'] if prior else uuid.uuid4().hex[:12];fs_uuid=prior['uuid'] if prior else str(uuid.uuid4());image='/tmp/qs-uuid-'+case+'.img';clone=image+'.clone';mount='/mnt/qs-uuid-'+case
report={'status':'running','case':case,'uuid':fs_uuid,'checks':[],'tasks':list(prior.get('tasks',[])) if prior else []}
def remote(script):return subprocess.check_output(['ssh','-o','BatchMode=yes',HOST,'sh -c '+shlex.quote(script)],text=True).strip()
def api(endpoint,body=None,fail=True):
 req=urllib.request.Request(BASE+endpoint,data=json.dumps(body,ensure_ascii=False,separators=(',',':')).encode() if body is not None else None,headers={'Cookie':'sysauth_http='+sid,'Content-Type':'application/json'})
 try:wire=json.load(urllib.request.urlopen(req,timeout=65))
 except urllib.error.HTTPError as e:wire=json.load(e)
 if fail:assert wire.get('success')==0,wire.get('error')
 return wire
q=shlex.quote
loop=prior.get('device') if prior else None

def owned(path,backing):
 assert path and path.startswith('/dev/loop') and path[9:].isdigit(),path
 assert remote('losetup -n -O BACK-FILE '+q(path))==backing,'loop backing changed'
def inventory():return api('inventory/?refresh=1')['result']
def source():
 s=inventory();fs=[r for r in s['resources'] if r['kind']=='filesystem' and r['identity'].get('uuid')==fs_uuid and r['currentPath']==loop];assert len(fs)==1
 block=next(r for r in s['resources'] if r['id']==fs[0]['parents'][0]);assert block['currentPath']==loop and block['identity']['reliable'] is False
 assert block['details'].get('diskSequence') and block['details'].get('bootID');return block,fs[0]
def preview(kind):
 block,_=source();return api('plans/',{'operations':[{'kind':kind,'resourceId':block['id'],'mountPoint':mount}]})['result']
def apply_plan(preview,name,expect='succeeded'):
 report.setdefault('previews',[]).append(preview)
 body={'plan':preview['plan'],'idempotencyKey':'uuid-mount-'+case+'-'+name,'confirmation':preview['confirmation'],'acknowledged':True}
 # A terminal task can be published just before its deferred lock release.
 # Retry only the explicit pre-creation lock rejection, with the same key.
 for attempt in range(10):
  wire=api('plans/apply/',body,False)
  if wire.get('success')==0:break
  if not wire.get('error','').startswith('STORAGE_BUSY:'):break
  time.sleep(.5)
 assert wire.get('success')==0,wire.get('error')
 result=wire['result'];task_id=result['id']
 for _ in range(100):
  task=api('task/?id='+task_id)['result']
  if task['state'] not in ['queued','running']:break
  time.sleep(.3)
 report['tasks'].append(task);assert task['state']==expect,(name,task['state'],task.get('error'));return task

def fstab():return remote('sha256sum /etc/config/fstab').split()[0]
def header():return remote('dd if='+q(loop)+' bs=512 count=1 2>/dev/null | sha256sum').split()[0]
def mounted():return remote('awk '+q('$5=="'+mount+'" {print $0}')+' /proc/self/mountinfo')!=''
def detach(path,backing):owned(path,backing);remote('losetup -d '+q(path))
def disable_test_boot():
 # Isolate clone experiments from OpenWrt's own UUID automounter. Only this
 # random test UUID is changed, after proving ordinary unmount preserved fstab.
 for line in remote('uci -q show fstab').splitlines():
  if line.endswith(".uuid='"+fs_uuid+"'"):
   section=line.split('.',2)[1];assert section.replace('_','').isalnum()
   remote('uci set '+q('fstab.'+section+'.enabled=0')+' && uci commit fstab')

def clean_config():
 # Read selectors into memory only; never log potentially private fstab options.
 raw=remote('uci -q show fstab')
 for line in raw.splitlines():
  if line.endswith(".uuid='"+fs_uuid+"'"):
   section=line.split('.',2)[1]
   assert section.replace('_','').isalnum()
   remote('test "$(uci -q get '+q('fstab.'+section+'.uuid')+')" = '+q(fs_uuid)+' && uci delete '+q('fstab.'+section)+' && uci commit fstab')

try:
 # No supplied pathname or pre-existing device is ever formatted.
 setup='test ! -e '+q(image)+' && dd if=/dev/zero of='+q(image)+' bs=1M count=32 2>/dev/null'+' && losetup -f --show '+q(image)
 if not loop:
  loop=remote(setup);owned(loop,image)
  remote('mkfs.ext4 -q -F -U '+q(fs_uuid)+' -L QS_UUID_CASE '+q(loop))
 owned(loop,image);report['device']=loop
 original_header=header();report['originalHeader']=original_header;block,fs=source();report['initial']={'block':block,'filesystem':fs}
 if os.environ.get('UUID_MOUNT_REVIEW_UI') and not mounted():
  env={**os.environ,'UUID_MOUNT_UI_OUT':str(out/'web-plan'),'UUID_MOUNT_RESOURCE':block['id'],'UUID_MOUNT_PATH':mount}
  subprocess.run(['/var/cache/build-cache/run.sh','--','node','scripts/ops/storage-uuid-mount-ui.cjs'],env=env,check=True)
 s=inventory();user=next(r for r in s['resources'] if r['kind']=='disk' and r['currentPath']=='/dev/sdc')
 denied=api('plans/',{'operations':[{'kind':'unmount','resourceId':user['id']}]},False)
 assert denied.get('success')!=0 and 'IDENTITY_REQUIRED' not in denied.get('error','') and 'APPLICATION_BUSY' in denied.get('error',''),denied
 name=api('editor/mount-point/',{'resourceId':user['id']});assert name['result']['mountPoint'].startswith('/mnt/');report['userDiskRecommendedMount']=name;report['userDiskPreflight']=denied;report['checks'].append('sdc identity rejection replaced by retained Samba application protection; no apply')
 if not report['tasks']:
  apply_plan(preview('mount-existing-ext4'),'mount')
  assert mounted();remote('printf '+q('sentinel-'+case)+' > '+q(mount+'/sentinel.txt')+'; sync')
 assert mounted()
 sentinel=remote('sha256sum '+q(mount+'/sentinel.txt')).split()[0];assert sentinel==hashlib.sha256(('sentinel-'+case).encode()).hexdigest()
 configured=fstab();report['fstabHashAfterMount']=configured
 pidfile='/tmp/qs-uuid-'+case+'.pid'
 if not any(t['state']=='failed' for t in report['tasks']):
  remote('sh -c '+q('cd '+q(mount)+' && exec sleep 120')+' </dev/null >/dev/null 2>&1 & echo $! > '+q(pidfile))
  busy_pid=remote('cat '+q(pidfile));assert busy_pid.isdigit() and remote('readlink /proc/'+busy_pid+'/cwd')==mount
  task=apply_plan(preview('unmount'),'busy','failed')
 else:task=next(t for t in report['tasks'] if t['state']=='failed')
 assert any('busy' in step.get('error','').lower() for step in task['steps']),task
 assert mounted() and fstab()==configured
 assert not any(step['state']=='succeeded' and '核实实际卸载' in step['name'] for step in task['steps'])
 busy_pid=remote('cat '+q(pidfile));assert busy_pid.isdigit()
 remote('if [ "$(readlink /proc/'+busy_pid+'/cwd 2>/dev/null)" = '+q(mount)+' ]; then kill '+busy_pid+'; fi')
 report['checks'].append('busy normal unmount fails, leaves mount and boot configuration, and stops subsequent steps')
 apply_plan(preview('unmount'),'unmount');assert not mounted() and fstab()==configured and header()==original_header
 report['checks'].append('unmount preserves UUID, header and exact fstab bytes')
 if os.environ.get('UUID_MOUNT_REVIEW_UI'):
  block,_=source();env={**os.environ,'UUID_MOUNT_UI_OUT':str(out/'web-plan'),'UUID_MOUNT_RESOURCE':block['id'],'UUID_MOUNT_PATH':mount}
  subprocess.run(['/var/cache/build-cache/run.sh','--','node','scripts/ops/storage-uuid-mount-ui.cjs'],env=env,check=True)
 # Clone UUID rejection, including an already-signed plan.
 disable_test_boot()
 old=preview('mount-existing-ext4');remote('cp '+q(image)+' '+q(clone));clone_loop=remote('losetup -f --show '+q(clone));owned(clone_loop,clone)
 duplicate=api('plans/',{'operations':[{'kind':'mount-existing-ext4','resourceId':block['id'],'mountPoint':mount}]},False)
 assert duplicate.get('success')!=0 and ('AMBIGUOUS' in duplicate.get('error','') or '重复' in duplicate.get('error','')),duplicate
 rejected=api('plans/apply/',{'plan':old['plan'],'idempotencyKey':'uuid-mount-'+case+'-clone','confirmation':old['confirmation'],'acknowledged':True},False)
 assert rejected.get('success')!=0 and 'AMBIGUOUS' in rejected.get('error','') and not mounted(),rejected;report['cloneRejection']=rejected
 detach(clone_loop,clone);report['checks'].append('duplicate UUID rejects new and signed plans without mounting')
 # Reuse the same kernel name with the same UUID but a different disk instance.
 old=preview('mount-existing-ext4');old_sequence=source()[0]['details']['diskSequence'];detach(loop,image)
 remote('losetup '+q(loop)+' '+q(clone));owned(loop,clone)
 assert source()[0]['details']['diskSequence']!=old_sequence
 replaced=api('plans/apply/',{'plan':old['plan'],'idempotencyKey':'uuid-mount-'+case+'-replaced','confirmation':old['confirmation'],'acknowledged':True},False)
 assert replaced.get('success')!=0 and 'SOURCE_CHANGED' in replaced.get('error','') and not mounted(),replaced;report['replacementRejection']=replaced
 detach(loop,clone);remote('losetup '+q(loop)+' '+q(image));owned(loop,image)
 report['checks'].append('same pathname and UUID on a new diskseq invalidates old plan')
 apply_plan(preview('mount-existing-ext4'),'remount');assert mounted() and remote('sha256sum '+q(mount+'/sentinel.txt')).split()[0]==sentinel
 apply_plan(preview('unmount'),'final-unmount');assert not mounted() and header()==original_header
 report['checks'].append('fresh plan remounts original files; final normal unmount succeeds')
 clean_config();detach(loop,image);remote('rm -f '+q(image)+' '+q(clone)+' '+q(pidfile)+'; rmdir '+q(mount))
 report['status']='passed';report['cleanup']='owned loop/images, UUID-only config entry, directory and process removed'
except Exception as e:
 report['status']='failed';report['failure']=str(e);raise
finally:
 (out/'review.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
 print(json.dumps({'status':report['status'],'checks':len(report['checks']),'case':case},ensure_ascii=False))
