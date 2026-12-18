#!/usr/bin/env python3
"""Read only the original accepted enable, never resubmit or reformat."""
import argparse,importlib.util,json,re,time
from pathlib import Path

def main():
 parser=argparse.ArgumentParser();parser.add_argument('--private-helper',required=True);parser.add_argument('--out',type=Path,required=True);parser.add_argument('--request',type=Path,default=Path('docs/product/storage-production-20261130/M4/points/restore-v2-enable-r1/review.json'));parser.add_argument('--lab',choices=['restore-v2','interrupt','maintenance','reset','config','partial','c3','commit'],default='restore-v2');args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 spec=importlib.util.spec_from_file_location('private',args.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 request=json.loads(args.request.read_text());taskId=request['expectedTaskId'];volume=request['rootVolume'];pool=request['pool']
 dmi='QS-M4-INTERRUPT-20261201' if args.lab=='interrupt' else 'QS-M4-RESTORE-V2-20261201';serial='QS-M4-INTERRUPT-ROOT' if args.lab=='interrupt' else 'QS-M4-RESTORE-V2-ROO'
 if args.lab=='maintenance':dmi,serial='QS-M4-MAINT-20261201','QS-M4-MAINT-ROOT    '
 if args.lab=='reset':dmi,serial='QS-M4-RESET-20261201','QS-M4-RESET-ROOT    '
 if args.lab in ['config','partial','c3','commit']:dmi,serial='QS-M4-CONFIG-20261201','QS-M4-CONFIG-ROOT   '
 if args.lab=='commit':dmi,serial='QS-M4-COMMIT-20261201','QS-M4-COMMIT-ROOT   '
 r={'status':'running','scope':'actual v2 root enable only; no restore','checks':[],'taskId':taskId}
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
   if time.monotonic()-start>180:raise TimeoutError('new boot not observed; query original task, no apply replay')
   time.sleep(2)
  r['bootId']=boot;check('actual new kernel boot',boot!=request['beforeBootId'])
  check('fixed new DMI/actual serial',m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines()==[dmi,serial])
  audit=json.loads(m.remote('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'));check('same immutable firmware',audit['firmwareId']==request['firmwareId'])
  root=json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'));check('original task and volume identity retained',root['taskId']==taskId and root['pool']==pool and root['volume']==volume and root['beforeBootId']==request['beforeBootId'])
  mounts=m.remote('cat /proc/self/mountinfo');(out/'mountinfo.txt').write_text(mounts)
  roots=[l.split() for l in mounts.splitlines() if l.split()[4]=='/'];backing=[l.split() for l in mounts.splitlines() if l.split()[4]=='/ext_overlay']
  check('actual managed root upper/work',len(roots)==1 and 'upperdir=/ext_overlay/upper' in roots[0][-1].split(',') and 'workdir=/ext_overlay/work' in roots[0][-1].split(','))
  check('complete writable EXT4 backing',len(backing)==1 and backing[0][3]=='/' and backing[0][backing[0].index('-')+1]=='ext4' and 'rw' in backing[0][5].split(','))
  device=backing[0][2];assert re.fullmatch('[0-9]+:[0-9]+',device)
  names=re.findall(r'^DEVNAME=(dm-[0-9]+)$',m.remote('cat /sys/dev/block/'+device+'/uevent'),re.M);assert len(names)==1
  check('actual mounted filesystem UUID retained','UUID="'+volume['fsUUID']+'"' in m.remote('block info /dev/'+names[0]))
  check('anchor content/mode/owner preserved',m.remote('sha256sum /root/qs-f3-v2-anchor').split()[0]==request['anchorSHA256'] and m.remote('stat -c %a:%u:%g /root/qs-f3-v2-anchor').strip()=='640:0:0')
  check('native root directory permissions',m.remote('stat -c %a / /ext_overlay/upper').splitlines()==['755','755'])
  controls=m.remote('stat -Lc %d:%i /etc/quickstart/storage /overlay/upper/etc/quickstart/storage').splitlines();check('control remains outside root volume',len(controls)==2 and controls[0]==controls[1])
  marker=json.loads(m.remote('cat /ext_overlay/.quickstart-root.json'));check('marker binds original LV/VG/FS',marker['lvUuid']==volume['uuid'] and marker['vgUuid']==pool['vgUUID'] and marker['fsUuid']==volume['fsUUID'])
  for _ in range(90):
   task=json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/tasks/'+taskId+'.json'))
   if task['state'] in ['succeeded','failed']:break
   time.sleep(1)
  check('backend reconciles original enable success',task['state']=='succeeded')
  check('persisted actual boot/root result',task['response']['bootId']==boot and task['response']['lvUuid']==volume['uuid'] and task['response']['fsUuid']==volume['fsUUID'])
  root=json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'));check('actual active root boot recorded',root['phase']=='active' and root['observedBootId']==boot)
  r['root']=root;r['originalEnableTaskSHA256']=m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'+taskId+'.json').split()[0]
  check('no restore intent manufactured during enable',m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent').strip()=='absent')
  r['status']='passed-actual-v5-root-enable' if args.lab=='commit' else 'passed-actual-v4-root-enable' if args.lab in ['config','partial','c3','commit'] else 'passed-actual-v3-root-enable' if args.lab=='reset' else 'passed-actual-v2-root-enable';r['scope']='actual v5 root enable only; no base commit' if args.lab=='commit' else 'actual v4 root enable only; no reset' if args.lab in ['config','partial','c3','commit'] else 'actual v3 root enable only; no reset' if args.lab=='reset' else r['scope'];save()
 except Exception as e:r['status']='failed';r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'bootId':r['bootId']}))
if __name__=='__main__':main()
