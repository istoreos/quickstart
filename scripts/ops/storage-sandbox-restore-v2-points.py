#!/usr/bin/env python3
"""Real peer initialization and two root points in the fixed new v2 VM."""
import argparse,hashlib,importlib.util,json,time
from pathlib import Path

def main():
 parser=argparse.ArgumentParser();parser.add_argument('--private-helper',required=True);parser.add_argument('--out',type=Path,required=True);parser.add_argument('--continue-from',type=Path);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 spec=importlib.util.spec_from_file_location('private',args.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 enabled=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-enable-outcome-r1/review.json').read_text());fixture=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-raw-prepare-r1/fixture.json').read_text())
 assert enabled['status']=='passed-actual-v2-root-enable';boot=enabled['bootId'];root=enabled['root'];assert m.remote('cat /proc/sys/kernel/random/boot_id').strip()==boot;assert m.remote('cat /sys/class/dmi/id/product_serial').strip()=='QS-M4-RESTORE-V2-20261201';m.create(boot)
 prior=json.loads((args.continue_from/'review.json').read_text()) if args.continue_from else None
 if prior:
  observation=json.loads((args.continue_from/'acceptance-observation.json').read_text());assert prior['error'].startswith('STORAGE_BUSY:') and observation['lookupState']=='not-found' and observation['applyCount']==0 and observation['rootRestoreIntentAbsent']
  assert len(prior['tasks'])==1 and prior['tasks'][0]['key']=='f3v2-peer-initialize-20261201-r1'
 r={'status':'running','scope':'production create/peer data only; restore not yet requested','bootId':boot,'tasks':[],'checks':[],'root':root}
 def save():(out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
 def check(name,ok):
  if not ok:raise AssertionError(name)
  r['checks'].append(name);save()
 def action(path,applyPath,data,key):
  receipt={'key':key,'status':'preflight','applyCount':0};
  if prior and key==prior['tasks'][0]['key']:receipt['priorKnownRejection']='STORAGE_BUSY with original-key not-found observation; this round sends at most one new apply'
  r['tasks'].append(receipt);save()
  # Do not retry an apply. A separate observer must resolve lost acceptance.
  preview=m.api(path,data);receipt['status']='acceptance-unknown';receipt['applyCount']=1;save()
  try:task=m.api(applyPath,{'plan':preview['plan'],'idempotencyKey':key,'confirmation':preview['confirmation'],'acknowledged':True})
  except RuntimeError as e:
   if str(e).startswith('STORAGE_BUSY:'):receipt['status']='explicit-busy-rejection';save()
   raise
  receipt['taskId']=task['id'];save()
  for _ in range(120):
   task=m.api('task/?id='+task['id'])
   if task['state'] not in ['queued','running']:break
   time.sleep(1)
  receipt['status']=task['state'];receipt['steps']=task['steps'];save();assert task['state']=='succeeded',task.get('error');return task
 try:
  status=m.api('sandbox/');check('actual current root source',status['state']=='running' and status['current']['lvUuid']==root['volume']['uuid'])
  action('lvm/plans/','layout/apply/',{'operations':[{'kind':'initialize-system-volume','resourceId':fixture['otherResourceId'],'initialization':'mount','mountPoint':'/mnt/f3-v2-independent','autoMount':True}]},'f3v2-peer-initialize-20261201-r1')
  m.remote('test ! -e /mnt/f3-v2-independent/f3-independent && printf %s independent-latest > /mnt/f3-v2-independent/f3-independent && chmod 640 /mnt/f3-v2-independent/f3-independent && test ! -e /root/qs-f3-v2-version && printf %s version-a > /root/qs-f3-v2-version && chmod 640 /root/qs-f3-v2-version && sync')
  r['peerFileSHA256']=hashlib.sha256(b'independent-latest').hexdigest();r['originalEnableTaskSHA256']=enabled['originalEnableTaskSHA256'];save()
  for label in ['a','b']:
   if label=='b':m.remote('printf %s version-b > /root/qs-f3-v2-version && printf %s only-b > /root/qs-f3-v2-second && chmod 640 /root/qs-f3-v2-second && sync')
   task=action('sandbox/points/plans/','sandbox/points/apply/',{'owner':'system','sourceId':root['volume']['id'],'action':'create','name':'F3v2 恢复 '+label.upper()},'f3v2-root-point-'+label+'-20261201-r1')
   point=task['response']['point'];check('point '+label+' filesystem consistency',point['state']=='available' and point['consistency']=='filesystem' and point['scope']=='root_overlay');r['point'+label.upper()]=point;save()
  m.remote('printf %s version-c > /root/qs-f3-v2-version && printf %s only-c > /root/qs-f3-v2-third && chmod 640 /root/qs-f3-v2-third && sync')
  records=json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
  check('two distinct available points',len(records['records'])==2 and len({p['point']['id'] for p in records['records']})==2 and all(p['point']['state']=='available' for p in records['records']))
  r['pointRecords']=records;r['pointJournalSHA256']=m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json').split()[0]
  r['nativeMetadata']=json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid '+root['pool']['vgName']))
  check('original enable task remains unchanged',m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'+root['taskId']+'.json').split()[0]==enabled['originalEnableTaskSHA256'])
  check('independent file retains latest data',m.remote('sha256sum /mnt/f3-v2-independent/f3-independent').split()[0]==r['peerFileSHA256'] and m.remote('stat -c %a:%u:%g /mnt/f3-v2-independent/f3-independent').strip()=='640:0:0')
  r['status']='passed-two-production-points-and-peer';save()
 except Exception as e:r['status']='failed';r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'tasks':len(r['tasks']),'pointA':r['pointA']['id'],'pointB':r['pointB']['id']}))
if __name__=='__main__':main()
