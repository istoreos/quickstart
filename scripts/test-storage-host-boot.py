#!/usr/bin/env python3
"""Real M07 VM boot cases. Fixtures only reconnect enrolled images/inject failures."""
raise SystemExit("RETIRED: 此历史测试依赖已移除的第三方 init 守卫，不能证明原生启动缺盘保护。不得继续自动重启或注入故障；需另行确认原生保护方案。")

import argparse,json,pathlib,shlex,subprocess,time
parser=argparse.ArgumentParser();parser.add_argument('--case',required=True,choices=['normal','missing-management','missing-host','delayed-management','delayed-host','wrong-uuid','readonly','overlay-empty']);parser.add_argument('--output',required=True);args=parser.parse_args();out=pathlib.Path(args.output);out.mkdir(parents=True,exist_ok=False)
remote=['ssh','-o','BatchMode=yes','-o','ConnectTimeout=4','root@192.168.30.7'];lab='/etc/quickstart/storage/m07-3d0a-tools/quickstart-storage-host-lab'
def ssh(argv,data=None,check=True,timeout=45):
 cmd=argv if isinstance(argv,str) else shlex.join(argv)
 r=subprocess.run(remote+[cmd],input=data,capture_output=True,timeout=timeout)
 if check and r.returncode:raise RuntimeError(r.stderr.decode(errors='replace')[:1000])
 return r

def session():
 r=ssh(['ubus','call','session','create','{"timeout":86400}']);sid=json.loads(r.stdout)['ubus_rpc_session'];payload=json.dumps({'ubus_rpc_session':sid,'values':{'username':'root'}}).encode();ssh('ubus call session set "$(cat)" >/dev/null',payload);ssh('umask 077; cat > /etc/quickstart/storage/m07-3d0a-tools/session',(sid+'\n').encode())
def inspect(name):
 r=ssh([lab,'inspect']);(out/(name+'.json')).write_bytes(r.stdout);(out/(name+'.stderr')).write_bytes(r.stderr);return json.loads(r.stdout)['result']
def hashes():return ssh('sha256sum /etc/quickstart/storage/lighthost.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/system-volumes.json /etc/config/lighthost /etc/config/dockerd /etc/config/fstab /etc/config/mdadm /etc/lvm/lvm.conf /etc/init.d/lighthost /etc/init.d/lighthost-incus /etc/quickstart/storage/tasks/*.json').stdout

def running(name,instance):
 value=json.loads(ssh(['ubus','call','service','list',json.dumps({'name':name})]).stdout);return bool(value.get(name,{}).get('instances',{}).get(instance,{}).get('running',False))
try:
 before=inspect('before');assert before['status']['ready'];state=before['status']['state'];assert state['management']['uuid']=='937f5bb8-9827-4809-ba8f-17a605c73175';assert state['pool']['vgUUID']=='OJ8QoQ-E10k-bSE7-023X-ZOWn-iszN-hWBVj0'
 oldboot=ssh(['cat','/proc/sys/kernel/random/boot_id']).stdout.decode().strip();baseline=hashes();(out/'before-hashes.txt').write_bytes(baseline)
 ssh('cat > /etc/quickstart/storage/m07-3d0a-tools/boot-mode',(args.case+'\n').encode());print('Rebooting VM for LightHost '+args.case,flush=True);ssh(['reboot'],check=False,timeout=10)
 deadline=time.monotonic()+260;newboot=''
 while time.monotonic()<deadline:
  time.sleep(2)
  try:r=ssh(['cat','/proc/sys/kernel/random/boot_id'],check=False,timeout=8)
  except subprocess.TimeoutExpired:continue
  value=r.stdout.decode().strip()
  if r.returncode==0 and value and value!=oldboot:newboot=value;break
 assert newboot,'VM did not return with new boot ID';session();print('VM returned; waiting for guarded owner startup',flush=True)
 positive=args.case in ['normal','delayed-management','delayed-host'];after=None
 while time.monotonic()<deadline:
  uptime=float(ssh(['cat','/proc/uptime']).stdout.split()[0])
  if uptime<(70 if positive else 105):time.sleep(3);continue
  after=inspect('after')
  if positive and not after['status']['ready']:time.sleep(3);continue
  break
 assert after is not None;assert after['status']['ready'] is positive,after['status']['reason'];assert after['status']['state']['phase']=='active';assert running('lighthost','control') is positive;assert running('lighthost-incus','incusd') is positive
 current=hashes();(out/'after-hashes.txt').write_bytes(current);assert current==baseline,'boot changed terminal tasks/registrations/config; possible replay'
 restored=json.loads(ssh(['cat','/etc/quickstart/storage/m07-3d0a-tools/restore.stdout']).stdout);injected=json.loads(ssh(['cat','/etc/quickstart/storage/m07-3d0a-tools/inject.stdout']).stdout);(out/'restore.json').write_text(json.dumps(restored,indent=2)+'\n');(out/'inject.json').write_text(json.dumps(injected,indent=2)+'\n');assert restored['error']=='' and injected['error']=='';assert restored['result']['mode']==args.case and injected['result']['mode']==args.case
 if args.case=='wrong-uuid':assert injected['result']['overmountedDifferentFilesystem']
 if args.case=='readonly':assert injected['result']['mountedReadonly'];assert any(r['id']==state['management']['resourceId'] and r['readOnly'] for r in after['inventory']['resources'])
 if args.case=='overlay-empty':
  assert injected['result']['overlayOnlyEmptyDirectory'];assert not ssh('find /etc/quickstart/storage/m07-3d0a-tools/empty-overlay -mindepth 1 -print').stdout.strip(),'owner wrote into overlay fallback'
 if args.case in ['missing-management','missing-host']:
  missing=state['management']['resourceId'] if args.case=='missing-management' else state['pool']['sourceId'];assert not any(r['id']==missing for r in after['inventory']['resources'])
 if args.case.startswith('delayed-'):
  arrival_raw=ssh(['cat','/etc/quickstart/storage/m07-3d0a-tools/delayed-result.json']).stdout;(out/'delayed-raw.stdout').write_bytes(arrival_raw);arrival=json.loads(arrival_raw);(out/'delayed.json').write_text(json.dumps(arrival,indent=2)+'\n');assert arrival['error']=='' and arrival['result']['guardWasWaitingBeforeArrival']
 if positive:
  instances=json.loads(ssh(['/usr/bin/incus','list','--format','json']).stdout);sample=next(x for x in instances if x['config'].get('user.lighthost.environment_id')=='01a20529-bd29-7ff0-a52e-2ee036c1812b');assert sample['status']=='Running'
  for path in ['/root-sentinel','/data/volume-sentinel']:assert ssh(['/usr/bin/incus','file','pull',sample['name']+path,'-']).stdout==b'quickstart-m06-3d0a-container-retained\n'
  (out/'instance.json').write_text(json.dumps(sample,indent=2)+'\n')
 summary={'status':'passed','case':args.case,'bootBefore':oldboot,'bootAfter':newboot,'ownerStarted':positive,'sameGuestAndData':positive,'noTaskOrConfigReplay':True,'scope':'real VM reboot; enrolled image/bridge/failure fixtures; production guard, owner init and actual Incus guest; no physical hardware claim'};(out/'summary.json').write_text(json.dumps(summary,ensure_ascii=False,indent=2)+'\n');print(json.dumps(summary,ensure_ascii=False),flush=True)
except Exception as e:
 (out/'failure.json').write_text(json.dumps({'error':str(e),'case':args.case},ensure_ascii=False,indent=2)+'\n');raise
