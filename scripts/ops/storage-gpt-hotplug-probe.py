#!/usr/bin/env python3
"""Own a fresh small probe partition; exercise the real hotplug chain once."""
import argparse,hashlib,importlib.util,json,shlex,subprocess,time,uuid
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 p.add_argument('--prepare-only',action='store_true')
 p.add_argument('--disabled-policy',action='store_true')
 p.add_argument('--slot',type=int,choices=[1,2,3],required=True);p.add_argument('--deployment',type=Path,required=True);p.add_argument('--private-helper',type=Path,required=True);p.add_argument('--lab',type=Path,required=True);p.add_argument('--out',type=Path,required=True);a=p.parse_args()
 d=json.loads(a.deployment.read_text());assert d['status']=='passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort']==26572
 spec=importlib.util.spec_from_file_location('m',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);assert m.SSH[m.SSH.index('-p')+1]=='26572'
 a.out.mkdir(exist_ok=False);r={'status':'fencing-new-probe','slot':a.slot,'rootOrOldVMOperations':0}
 def save(): (a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 def fence():
  assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',d['bootId']]
  assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip()=='absent'
 def inventory():return m.api('inventory/?refresh=1')
 try:
  fence();s=inventory();disks=[v for v in s['resources'] if v['kind']=='disk' and v['identity']['key']=='serial:QS-M5-GPT-PROBE'];assert len(disks)==1
  disk=disks[0];assert disk['capacity']['blockBytes']=='268435456' and disk['identity']['reliable'] and not disk['protected'] and not disk['readOnly']
  device=disk['currentPath'];assert __import__('re').fullmatch('/dev/nvme[0-9]+n[0-9]+',device)
  parts=[v for v in s['resources'] if v['kind']=='partition' and disk['id'] in v['parents']]
  if a.slot==1:
   assert not parts and not disk.get('filesystem') and not disk.get('partitionTable')
   fence();m.remote('parted --script '+device+' mklabel gpt')
   for i,start in enumerate([4,24,44],1):m.remote('parted --script --align none '+device+' unit MiB mkpart qs-probe-'+str(i)+' ext4 '+str(start)+' '+str(start+16))
  s=inventory();parts=[v for v in s['resources'] if v['kind']=='partition' and disk['id'] in v['parents']];assert len(parts)==3
  part=next(v for v in parts if v['details']['partitionNumber']==str(a.slot));assert not part.get('filesystem') and not part['mounts'] and not part['protected']
  path=part['currentPath'];assert path==device+'p'+str(a.slot);fsuuid=str(uuid.uuid4());r.update(device=device,partition=path,fsUUID=fsuuid);save()
  fence();m.remote('mkfs.ext4 -F -U '+fsuuid+' -L qs-probe-'+str(a.slot)+' '+path)
  time.sleep(2);s=inventory();fs=next(v for v in s['resources'] if v['kind']=='filesystem' and v['identity'].get('uuid')==fsuuid)
  assert len(fs['mounts'])<=1
  target=fs['mounts'][0] if fs['mounts'] else '/mnt/qs-m5-probe-seed-'+str(a.slot)
  assert target.startswith('/mnt/')
  if not fs['mounts']:m.remote('mkdir '+shlex.quote(target)+' && mount -t ext4 '+path+' '+shlex.quote(target))
  marker='owned-m5-hotplug-probe-'+str(a.slot);m.remote('printf %s '+shlex.quote(marker)+' > '+shlex.quote(target+'/sentinel')+' && sync')
  r['sentinelSHA256']=m.remote('sha256sum '+shlex.quote(target+'/sentinel')).split()[0];save()
  fence();m.remote('umount '+shlex.quote(target));time.sleep(2)
  s=inventory();assert not next(v for v in s['resources'] if v['kind']=='filesystem' and v['identity'].get('uuid')==fsuuid)['mounts']
  if a.prepare_only:
   r['status']='prepared-unmounted-old-EXT4-probe';save();print(json.dumps({'status':r['status'],'partition':path,'fsUUID':fsuuid}));return
  remote='/tmp/qs-m5-hotplug-probe-lab';scp=['scp','-O',*m.SSH[1:]];scp[scp.index('-p')]='-P';scp.pop();subprocess.run([*scp,str(a.lab),'root@127.0.0.1:'+remote],capture_output=True,check=True)
  m.remote('chmod 755 '+remote);fence();started=time.monotonic();result=subprocess.run(m.SSH+[remote+' hotplug-probe '+str(a.slot)+(' disabled-policy' if a.disabled_policy else '')],capture_output=True,text=True,timeout=45)
  assert result.stdout.strip().startswith('{'),'lab must return bounded diagnostic JSON'
  r.update(probe=json.loads(result.stdout),labExit=result.returncode,elapsedSeconds=round(time.monotonic()-started,3),status='expected-unmounted' if result.returncode==0 else 'reproduced-unexpected-hotplug-mount');save()
  if r['probe']['mountsAfter']:
   r['sentinelAfterSHA256']=m.remote('sha256sum '+shlex.quote(r['probe']['mountsAfter'][0]+'/sentinel')).split()[0];assert r['sentinelAfterSHA256']==r['sentinelSHA256'];save()
 except BaseException as e:r.update(status='stopped-preserve-probe-fixture',error=str(e));save();raise
 print(json.dumps({'status':r['status'],'probe':r.get('probe'),'labExit':r.get('labExit')},ensure_ascii=False))
 if r['labExit']:raise SystemExit(1)
if __name__=='__main__':main()
