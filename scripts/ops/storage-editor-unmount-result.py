#!/usr/bin/env python3
"""Verify the original 128-unmount task, then preserve-file mount two sentinels."""
import argparse,hashlib,importlib.util,json,re,shlex,subprocess,time
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 for name in ['private-helper','deployment','fixture','browser','out']:p.add_argument('--'+name,type=Path,required=True)
 a=p.parse_args();d,f,b=[json.loads(v.read_text()) for v in [a.deployment,a.fixture,a.browser]]
 assert d['status']=='passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort'] in [26872,26972]
 assert f['status']=='passed-owned-128-mounted-fixture-and-two-sentinels' and b['status']=='passed' and len(b['submissions'])==1 and b['layoutApplyCount']==0 and b['otherWriteCount']==0
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(d['sshPort'])
 assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',f['bootId']]
 a.out.mkdir(exist_ok=False);r={'status':'checking-original-preparation','checks':[],'acceptances':[],'layoutApplyCount':0,'formatCount':0,'rebootCount':0}
 def save():(a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 def check(name,ok):assert ok,name;r['checks'].append(name);save()
 def control():return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
 def history():return m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'+b['taskId']+'.json /overlay/upper/etc/quickstart/storage/tasks/205eb254b86dcab5f5f5e5b350630c2352544c568fa7127500dfec8296bf61ee.json')
 def snapshot():
  s=m.api('inventory/?refresh=1');disk=next(v for v in s['resources'] if v['id']==f['diskId']);assert disk['identity']['key']=='serial:QS-M5-GPT-BATCH'
  for old in f['partitions']:
   part=next(v for v in s['resources'] if v['id']==old['id']);fs=next(v for v in s['resources'] if v['kind']=='filesystem' and v['parents']==[part['id']]);assert part['identity']['uuid']==old['partUUID'] and fs['identity']['uuid']==old['fsUUID']
  return s
 key=b['submissions'][0]['key'];found=m.api('task-by-key/?key='+key);task=found['task']
 check('same original key has one succeeded task',found['state']=='found' and task['id']==b['taskId'] and task['state']=='succeeded')
 allowed={'核对整盘卸载准备范围','读取执行后实际状态','卸载实际文件系统'}|{'卸载第 '+str(i+1)+'–'+str(min(i+16,128))+' 项并核实结果' for i in range(0,128,16)}
 check('128 journaled actual unmounts; no table filesystem or fstab effect',sum(v.get('commandsSucceeded',0) for v in task['steps'] if v['name']=='卸载实际文件系统')==128 and all(v['name'] in allowed and v['state']=='succeeded' for v in task['steps']))
 s=snapshot();check('all 128 partition and filesystem UUIDs remain and mounts are released',all(not next(v for v in s['resources'] if v['id']==old['fsId'])['mounts'] for old in f['partitions']))
 check('complete fstab Docker registry and base generation unchanged by preparation',control()==f['configurationProof'])
 disk=d['batchDisk'];path=disk['currentPath'];assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+',path)
 sector=int(disk['details']['logicalSectorBytes']);total=int(disk['capacity']['blockBytes'])//sector;edges=[]
 for start in [0,total-34]:edges.append(subprocess.run(m.SSH+['dd if='+path+' bs='+str(sector)+' skip='+str(start)+' count=34'],capture_output=True,check=True,timeout=30).stdout)
 check('actual GPT primary and backup edge bytes unchanged',all(len(v)==34*sector for v in edges) and hashlib.sha256(b''.join(edges)).hexdigest()==f['gptEdgeSHA256'])
 old_history=history();bytes=int(m.remote('stat -c %s /overlay/upper/etc/quickstart/storage/tasks/'+task['id']+'.json').strip());check('single durable task respects unchanged record and byte budgets',len(task['steps'])<512 and bytes<512*1024 and b['submissions'][0]['bytes']<512*1024)
 r.update(taskId=task['id'],taskSHA256=old_history.split()[0],journalRecords=len(task['steps']),durableBytes=bytes,applyPayloadBytes=b['submissions'][0]['bytes']);save()
 ready=m.api('editor/inspect/',{'diskId':f['diskId']});check('actual unmount result grants read-only planning readiness',ready.get('ready') is not None and not ready.get('unmount'))
 for i,item in enumerate(f['sentinels']):
  s=snapshot();fs=next(v for v in s['resources'] if v['id']==item['fsId']);assert not fs['mounts']
  preview=m.api('plans/',{'operations':[{'kind':'mount-existing-ext4','resourceId':fs['id'],'mountPoint':'/mnt/qs-m5-preparation-retained-'+str(i+1)}]});assert not preview['plan']['request']['parameters'].get('editorPreparation')
  mount_key='m5-editor-prep-retain-'+str(i)+'-r1';assert m.api('task-by-key/?key='+mount_key)['state']=='not-found'
  receipt={'key':mount_key,'label':'explicit preserve-file remount','state':'acceptance-unknown'};r['acceptances'].append(receipt);save()
  result=m.api('plans/apply/',{'plan':preview['plan'],'confirmation':preview['confirmation'],'acknowledged':True,'idempotencyKey':mount_key});receipt['taskId']=result['id'];save();deadline=time.monotonic()+300
  while result['state'] in ['queued','running']:
   assert time.monotonic()<deadline,'query original mount; never replay';time.sleep(2);result=m.api('task-by-key/?key='+mount_key)['task']
  receipt['state']=result['state'];save();assert result['state']=='succeeded'
  target='/mnt/qs-m5-preparation-retained-'+str(i+1);file=target+'/'+Path(item['file']).name;link=target+'/'+Path(item['link']).name
  check('sentinel '+str(i+1)+' file hardlink inode mode owner and UUID preserved by original mount flow',m.remote('sha256sum '+shlex.quote(file)).split()[0]==item['sha256'] and m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(file)).strip()==item['stat'] and m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(link)).strip()==item['stat'])
 s=snapshot();mounted={v['identity']['uuid'] for v in s['resources'] if v['kind']=='filesystem' and v['mounts'] and v['id'] in {p['fsId'] for p in f['partitions']}}
 check('only the two explicitly requested sentinel filesystems remounted',mounted=={v['uuid'] for v in f['sentinels']})
 check('original preparation and preexisting source history bytes preserved',history()==old_history)
 r.update(status='passed-one-native-128-unmount-and-preserved-files',configurationAfterExplicitRemounts=control());save();print(json.dumps({'status':r['status'],'checks':len(r['checks']),'remountApplies':len(r['acceptances']),'layoutApplies':0,'formats':0}))
if __name__=='__main__':main()
