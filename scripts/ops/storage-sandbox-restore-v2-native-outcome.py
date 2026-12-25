#!/usr/bin/env python3
"""Observe original native task and actual restored root; never replay."""
import argparse,importlib.util,json,re,time
from pathlib import Path

def main():
 parser=argparse.ArgumentParser();parser.add_argument('--private-helper',required=True);parser.add_argument('--request',type=Path,required=True);parser.add_argument('--out',type=Path,required=True);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 spec=importlib.util.spec_from_file_location('private',args.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 request=json.loads((args.request/'review.json').read_text());prepared=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-points-r2/review.json').read_text());enabled=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-enable-outcome-r1/review.json').read_text());root=prepared['root'];volume=root['volume']
 r={'status':'running','scope':'native copy/actual new root only; no production HTTP or task completion','checks':[],'taskId':request['taskId']}
 def save():(out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
 def check(name,ok):
  if not ok:raise AssertionError(name)
  r['checks'].append(name);save()
 try:
  start=time.monotonic()
  while True:
   try:
    boot=m.remote('cat /proc/sys/kernel/random/boot_id').strip()
    if re.fullmatch('[a-f0-9-]{36}',boot) and boot!=request['beforeBootId']:break
   except Exception:pass
   if time.monotonic()-start>240:raise TimeoutError('new boot unavailable; original task only, no replay')
   time.sleep(2)
  r['bootId']=boot;check('new kernel boot after one accepted restore',boot!=request['beforeBootId'])
  check('same dedicated DMI/actual source',m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines()==['QS-M4-RESTORE-V2-20261201','QS-M4-RESTORE-V2-ROO'])
  intent=json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'));r['intent']=intent;save()
  check('external intent names original task/point/before boot',intent['taskId']==request['taskId'] and intent['pointId']==request['pointId'] and intent['beforeBootId']==request['beforeBootId'] and intent['root']==root)
  check('durable synchronized full-copy result',intent['phase']=='copied' and intent['writeBootId']==boot and intent['verifiedBytes']==int(volume['reservationBytes']) and intent['writtenBytes']==intent['changedBytes'] and re.fullmatch('[a-f0-9]{64}',intent['sourceSHA256']))
  mounts=m.remote('cat /proc/self/mountinfo');(out/'mountinfo.txt').write_text(mounts);roots=[l.split() for l in mounts.splitlines() if l.split()[4]=='/'];backing=[l.split() for l in mounts.splitlines() if l.split()[4]=='/ext_overlay']
  check('actual restored root upper/work',len(roots)==1 and 'upperdir=/ext_overlay/upper' in roots[0][-1].split(',') and 'workdir=/ext_overlay/work' in roots[0][-1].split(','))
  check('original complete writable EXT4 backing',len(backing)==1 and backing[0][3]=='/' and 'rw' in backing[0][5].split(','))
  current=json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'));r['currentRoot']=current;check('immutable verifier acknowledges actual new root',current['phase']=='active' and current['observedBootId']==boot and current['volume']==volume and current['pool']==root['pool'] and current['taskId']==root['taskId'])
  check('selected A content actually restored',m.remote('cat /root/qs-f3-v2-version').strip()=='version-a' and m.remote('test ! -e /root/qs-f3-v2-second && test ! -e /root/qs-f3-v2-third && echo absent').strip()=='absent')
  enableRequest=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-enable-r1/review.json').read_text());check('anchor content and attributes retained',m.remote('sha256sum /root/qs-f3-v2-anchor').split()[0]==enableRequest['anchorSHA256'] and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-anchor').strip()=='640:0:0' and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-version').strip()=='640:0:0')
  check('original enable history not restored backwards or rewritten',m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'+root['taskId']+'.json').split()[0]==enabled['originalEnableTaskSHA256'])
  check('point journal retained unchanged',m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json').split()[0]==prepared['pointJournalSHA256'])
  after=json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid '+root['pool']['vgName']));r['nativeMetadata']=after
  def identities(doc):return {v['lv_uuid']:{k:v[k] for k in ['lv_name','origin','origin_uuid','thin_id','lv_size','vg_uuid']} for group in doc['report'] for v in group['lv']}
  check('all original LV UUID/thin IDs and sibling origins retained',identities(after)==identities(prepared['nativeMetadata']))
  points=[v for group in after['report'] for v in group['lv'] if v['lv_name'].startswith('qs_point_')];check('both source snapshots still read only and same origin',len(points)==2 and all(v['lv_attr'][1]=='r' and v['origin']==volume['name'] and v['origin_uuid']==volume['uuid'] for v in points))
  check('independent mounted data retained latest content and attributes',m.remote('sha256sum /mnt/f3-v2-independent/f3-independent').split()[0]==prepared['peerFileSHA256'] and m.remote('stat -c %a:%u:%g /mnt/f3-v2-independent/f3-independent').strip()=='640:0:0')
  device=backing[0][2];assert re.fullmatch('[0-9]+:[0-9]+',device);names=re.findall(r'^DEVNAME=(dm-[0-9]+)$',m.remote('cat /sys/dev/block/'+device+'/uevent'),re.M);assert len(names)==1
  check('actual root EXT4 UUID retained','UUID="'+volume['fsUUID']+'"' in m.remote('block info /dev/'+names[0]))
  task=json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/tasks/'+request['taskId']+'.json'));r['originalTaskState']=task['state'];check('native gate does not fake backend restore completion',task['state']=='awaiting-reboot' and task['plan']['request']['action']=='recovery-restore')
  r['status']='passed-native-copy-and-actual-root-only';r['productionRestoreAcceptance']=False;save()
 except Exception as e:r['status']='failed';r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'bootId':r['bootId'],'originalTaskState':r['originalTaskState']}))
if __name__=='__main__':main()
