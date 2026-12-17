#!/usr/bin/env python3
"""M07 VM-only owner journey with a network-free, explicitly catalogued image."""
import argparse,hashlib,json,pathlib,re,shlex,subprocess,time
parser=argparse.ArgumentParser();parser.add_argument('--output',required=True);args=parser.parse_args();out=pathlib.Path(args.output);out.mkdir(parents=True,exist_ok=False)
remote=['ssh','-o','BatchMode=yes','-o','ConnectTimeout=5','root@192.168.30.7']
def ssh(argv,data=None,timeout=45):
 r=subprocess.run(remote+[shlex.join(argv)],input=data,capture_output=True,timeout=timeout)
 if r.returncode:
  try:detail=json.loads(r.stdout).get('error',{});detail={k:detail[k] for k in ['code','message'] if k in detail}
  except Exception:detail={}
  raise RuntimeError('VM command failed: '+r.stderr.decode(errors='replace')[:1000]+' '+json.dumps(detail))
 return r.stdout
sid=ssh(['cat','/etc/quickstart/storage/m07-3d0a-tools/session']).decode().strip()
def owner(method,path,body=None,key=None):
 config='header='+json.dumps('Cookie: linkease_openwrt_sid='+sid)+'\nheader="Content-Type: application/json"\nheader="X-LightHost-CSRF: 1"\nrequest='+json.dumps(method)+'\n'
 if key:config+='header='+json.dumps('Idempotency-Key: '+key)+'\n'
 if body is not None:config+='data='+json.dumps(json.dumps(body,separators=(',',':')))+'\n'
 raw=ssh(['curl','--fail-with-body','--silent','--show-error','--max-time','20','--unix-socket','/var/run/lighthost/http.sock','--config','-','http://localhost/apps/lighthost/api/v1'+path],config.encode())
 return json.loads(raw)
def save(name,value):(out/name).write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n')
try:
 setup=owner('GET','/setup');save('setup.json',setup);assert setup['state']=='ready'
 images=owner('GET','/images');save('images.json',images)
 request={'displayName':'QuickStart M07 local sample','kind':'system_container','source':'image','imageId':'00000000-0000-7000-8000-000000000707','desiredState':'running','requestedResources':{'cpu':1,'memoryBytes':268435456}};save('request.json',request)
 accepted=owner('POST','/environments',request,'quickstart-m07-3d0a-owner-sample');save('accepted.json',accepted);operation=accepted['operationId'];env=accepted['targetId'];assert re.fullmatch(r'[a-f0-9-]{36}',operation);assert re.fullmatch(r'[a-f0-9-]{36}',env)
 deadline=time.monotonic()+120
 while time.monotonic()<deadline:
  state=owner('GET','/operations/'+operation);save('operation.json',state)
  if state['state']=='succeeded':break
  if state['state'] in ['failed','cancelled']:raise RuntimeError('owner operation '+state['state'])
  time.sleep(1)
 else:raise RuntimeError('owner operation still pending; do not repeat creation')
 view=owner('GET','/environments/'+env);save('environment.json',view)
 instances=json.loads(ssh(['/usr/bin/incus','list','--format','json']));sample=next(x for x in instances if x['config'].get('user.lighthost.environment_id')==env);save('incus-instance.json',sample);assert sample['status']=='Running'
 hashes={}
 for path in ['/root-sentinel','/data/volume-sentinel']:
  data=ssh(['/usr/bin/incus','file','pull',sample['name']+path,'-']);assert data==b'quickstart-m06-3d0a-container-retained\n';hashes[path]=hashlib.sha256(data).hexdigest()
 heartbeat=ssh(['/usr/bin/incus','file','pull',sample['name']+'/data/heartbeat','-']);assert heartbeat.strip().isdigit()
 save('summary.json',{'status':'passed','environmentID':env,'operationID':operation,'instance':sample['name'],'imageID':request['imageId'],'imageScope':'local Go PID1 fixture; not an Ubuntu/VM image qualification','hashes':hashes,'scope':'real installed LightHost API and worker creates/runs enrolled Incus LVM guest; no physical hardware claim'})
 print('PASS owner environment '+env+' running with retained fixture files')
except Exception as e:
 save('failure.json',{'error':str(e),'scope':'real owner journey; accepted request is retained if present; no automatic recreation'})
 raise
