#!/usr/bin/env python3
"""Release only the copied owned fixture through existing <=16-item API tasks."""
import argparse,hashlib,importlib.util,json,time
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 p.add_argument('--resume',type=Path);p.add_argument('--private-helper',type=Path,required=True);p.add_argument('--deployment',type=Path,required=True);p.add_argument('--out',type=Path,required=True);a=p.parse_args()
 d=json.loads(a.deployment.read_text());assert d['status']=='passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort'] in [26472,26572,26672,26772]
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(d['sshPort'])
 a.out.mkdir(exist_ok=False)
 r={'status':'checking-owned-copy','checks':[],'acceptances':[],'storageLayoutApplyCount':0,'productWhole128PreparationQualified':False}
 def save(): (a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 def fence():
  assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',d['bootId']]
  assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip()=='absent'
 try:
  fence();s=m.api('inventory/?refresh=1');parts=[v for v in s['resources'] if v['kind']=='partition' and d['batchDisk']['id'] in v['parents']];assert len(parts)==128
  old=sorted((v['id'],v['identity']['uuid'],v['details']['filesystemUUID']) for v in parts)
  files=[v for v in s['resources'] if v['kind']=='filesystem' and any(p['id'] in v['parents'] for p in parts) and v['mounts']]
  offset=0
  if a.resume:
   previous=json.loads(a.resume.read_text());assert previous['error'].startswith('STORAGE_BUSY:')
   for entry in previous['acceptances']:
    found=m.api('task-by-key/?key='+entry['key'])
    if entry['state']=='succeeded':
     assert found['state']=='found' and found['task']['id']==entry['taskId'] and found['task']['state']=='succeeded'
     r['acceptances'].append(entry);offset+=1
    else:
     assert found['state']=='not-found'
     r.setdefault('rejectedBeforeResume',[]).append({'key':entry['key'],'state':'not-accepted-busy','lookup':'not-found'})
  assert len(files)==128-16*offset and len(files)%16==0
  r['resumedCompletedBatches']=offset
  r['checks'].append('all 128 copied legacy-mounted filesystems identified before release');save()
  for i in range(0,len(files),16):
   fence();preview=m.api('plans/',{'operations':[{'kind':'unmount','resourceId':v['id']} for v in files[i:i+16]]})
   key=('m5-cow-unmount16-extra1-' if d['sshPort']==26572 else 'm5-cow-unmount16-r'+str((d['sshPort']-26272)//100+1)+'-' if d['sshPort']>=26672 else 'm5-cow-unmount16-20261202-r2-')+str(offset+i//16);assert m.api('task-by-key/?key='+key)['state']=='not-found'
   receipt={'key':key,'taskId':hashlib.sha256(json.dumps(key).encode()).hexdigest(),'state':'acceptance-unknown'};r['acceptances'].append(receipt);save()
   for attempt in range(3):
    try:
     task=m.api('plans/apply/',{'plan':preview['plan'],'confirmation':preview['confirmation'],'acknowledged':True,'idempotencyKey':key})
     break
    except RuntimeError as error:
     if not str(error).startswith('STORAGE_BUSY:'):raise
     found=m.api('task-by-key/?key='+key)
     if found['state']=='found':task=found['task'];break
     assert found['state']=='not-found'
     r.setdefault('busyRejections',[]).append({'key':key,'attempt':attempt+1,'lookup':'not-found'});save()
     if attempt==2:receipt['state']='not-accepted-busy';save();raise
     time.sleep(3*(attempt+1));fence()
     preview=m.api('plans/',{'operations':[{'kind':'unmount','resourceId':v['id']} for v in files[i:i+16]]})
   assert task['id']==receipt['taskId']
   deadline=time.monotonic()+300
   while task['state'] in ['queued','running']:
    assert time.monotonic()<deadline,'query original task only';time.sleep(2);task=m.api('task-by-key/?key='+key)['task']
   receipt.update(state=task['state'],error=task.get('error'));save();assert task['state']=='succeeded',task.get('error')
   print(json.dumps({'released':offset*16+i+16,'state':task['state']}),flush=True)
  fence();s=m.api('inventory/?refresh=1');parts=[v for v in s['resources'] if v['kind']=='partition' and d['batchDisk']['id'] in v['parents']]
  assert sorted((v['id'],v['identity']['uuid'],v['details']['filesystemUUID']) for v in parts)==old and all(not v['mounts'] for v in parts)
  r['checks'].append('all 128 actually unmounted with every partition/filesystem UUID unchanged')
  r['status']='passed-copied-fixture-release-through-eight-existing-tasks';save()
 except BaseException as e:
  r.update(status='stopped-preserve-copy-and-original-tasks',error=str(e));save();raise
if __name__=='__main__': main()
