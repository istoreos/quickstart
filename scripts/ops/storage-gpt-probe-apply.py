#!/usr/bin/env python3
"""Production two-operation regression on owned probe slot 3; no task replay."""
import argparse,hashlib,importlib.util,json,time
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--attempt',type=int,choices=[1,2],default=1);p.add_argument('--previous',type=Path);p.add_argument('--fixture',type=Path,required=True);p.add_argument('--deployment',type=Path,required=True);p.add_argument('--private-helper',type=Path,required=True);p.add_argument('--out',type=Path,required=True);a=p.parse_args()
 f=json.loads(a.fixture.read_text());d=json.loads(a.deployment.read_text());assert f['status']=='prepared-unmounted-old-EXT4-probe' and f['slot']==3 and d['sshPort']==26572
 spec=importlib.util.spec_from_file_location('m',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);assert m.SSH[m.SSH.index('-p')+1]=='26572'
 a.out.mkdir(exist_ok=False);r={'status':'checking-owned-probe','checks':[],'layoutApplyCount':0,'rebootRequests':0}
 def save():(a.out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
 def check(name,ok):assert ok,name;r['checks'].append(name);save()
 try:
  assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',d['bootId']]
  s=m.api('inventory/?refresh=1');disk=next(v for v in s['resources'] if v['kind']=='disk' and v['identity']['key']=='serial:QS-M5-GPT-PROBE');assert disk['capacity']['blockBytes']=='268435456'
  parts=[v for v in s['resources'] if v['kind']=='partition' and disk['id'] in v['parents']];assert len(parts)==3
  part=next(v for v in parts if v['currentPath']==f['partition']);fs=next(v for v in s['resources'] if v['kind']=='filesystem' and part['id'] in v['parents']);assert fs['identity']['uuid']==f['fsUUID'] and not fs['mounts']
  preserved={v['id']:(v['identity']['uuid'],v['details']['filesystemUUID'],v['mounts']) for v in parts if v['id']!=part['id']}
  control=m.remote('sha256sum /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
  ready=m.api('editor/inspect/',{'diskId':disk['id'],'rangeId':part['id']});check('existing mounted probe neighbor remains outside explicit replacement range',ready.get('ready') is not None and not ready.get('unmount'))
  drafts=[{'id':'remove','kind':'delete','resourceId':part['id']},{'id':'replace','kind':'create','startSector':part['extent']['startSector'],'bytes':part['capacity']['blockBytes'],'alignmentMiB':4,'noMount':True,'partitionName':'M5 遗留签名对照'}]
  plan=m.api('editor/plans/',{'ready':ready['ready'],'operations':drafts});check('reviewed two operations retain two neighbors and bind original UUID',len(plan['operations'])==2 and len(plan['preserved'])==2 and f['fsUUID'] in plan['operations'][0]['oldUUIDs'])
  if a.attempt==2:
   previous=json.loads(a.previous.read_text());original=m.api('task-by-key/?key='+previous['key'])
   assert original['state']=='found' and original['task']['state']=='failed' and all(not v.get('commandsSucceeded') for v in original['task']['steps'])
   r['priorFailedTaskPreserved']=original['task']['id']
  key='m5-extra1-probe-replace-3'+('b' if a.attempt==2 else '');assert m.api('task-by-key/?key='+key)['state']=='not-found'
  r.update(key=key,taskId=hashlib.sha256(json.dumps(key).encode()).hexdigest(),layoutApplyCount=1,status='acceptance-unknown-query-original-key',plannedFSUUID=plan['operations'][1]['fsUUID']);save()
  task=m.api('layout/apply/',{'plan':plan['plan'],'idempotencyKey':key,'confirmation':plan['confirmation'],'acknowledged':True});assert task['id']==r['taskId']
  deadline=time.monotonic()+600
  while task['state'] in ['queued','running']:
   assert time.monotonic()<deadline,'query original key only';time.sleep(2);task=m.api('task-by-key/?key='+key)['task']
  r['task']={k:task.get(k) for k in ['id','state','error','steps']};save();check('original production replacement task succeeds without early-hook scope change',task['state']=='succeeded')
  s=m.api('inventory/?refresh=1');parts=[v for v in s['resources'] if v['kind']=='partition' and disk['id'] in v['parents']]
  for old,expected in preserved.items():
   current=next(v for v in parts if v['id']==old);assert (current['identity']['uuid'],current['details']['filesystemUUID'],current['mounts'])==expected
  check('both unrelated partition/filesystem UUIDs and mount choices retained',True)
  part=next(v for v in parts if v['details']['partitionNumber']=='3');fs=next(v for v in s['resources'] if v['kind']=='filesystem' and part['id'] in v['parents'])
  check('exact signed new EXT4 UUID name range and NoMount result',fs['identity']['uuid']==r['plannedFSUUID'] and fs['identity']['uuid']!=f['fsUUID'] and not fs['mounts'] and part['details']['partitionName']=='M5 遗留签名对照' and part['capacity']['blockBytes']=='16777216')
  check('Docker registry base generation and root association preserved',control==m.remote('sha256sum /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json') and m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip()=='absent')
  r['status']='passed-native-production-old-signature-replacement';save()
 except BaseException as e:r.update(status='stopped-preserve-owned-probe-and-original-task',error=str(e));save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'layoutApplyCount':r['layoutApplyCount'],'rebootRequests':0},ensure_ascii=False))
if __name__=='__main__':main()
