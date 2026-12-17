#!/usr/bin/env python3
"""M08 native reboot proof; only reconnect enrolled task images at boot."""
import argparse,hashlib,io,json,pathlib,shlex,subprocess,tarfile,time
parser=argparse.ArgumentParser();parser.add_argument('--output',required=True);parser.add_argument('--attention',action='store_true');args=parser.parse_args();out=pathlib.Path(args.output);out.mkdir(parents=True,exist_ok=False)
remote=['ssh','-o','BatchMode=yes','-o','ConnectTimeout=4','root@192.168.30.7'];lab='/etc/quickstart/storage/m08-3d0a-tools/quickstart-storage-care-lab'
def ssh(command,check=True,timeout=45):
 result=subprocess.run(remote+[command if isinstance(command,str) else shlex.join(command)],capture_output=True,timeout=timeout)
 if check and result.returncode:
  (out/'failure-command.stdout').write_bytes(result.stdout);(out/'failure-command.stderr').write_bytes(result.stderr)
  raise RuntimeError(result.stderr.decode(errors='replace')[:1000])
 return result
def hashes():return ssh('sha256sum /etc/quickstart/storage/lighthost.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/maintenance.json /etc/config/lighthost /etc/config/dockerd /etc/config/fstab /etc/config/mdadm /etc/smartd.conf /etc/quickstart/storage/tasks/*.json').stdout
def attention_state():
 result=json.loads(ssh(['curl','--fail','--max-time','5','-sS','http://127.0.0.1:9199/cgi-bin/luci/istore/storage/v1/attention/']).stdout);assert result.get('success')==0;return result['result']
def attention_identity_digest():
 # The protected channel/secret/salt are hashed in memory, never written to evidence.
 private=json.loads(ssh(['cat','/etc/quickstart/storage/attention.json']).stdout)
 return hashlib.sha256(json.dumps({'channel':private['channel'],'salt':private['salt']},sort_keys=True).encode()).hexdigest()
try:
 before=ssh(['cat','/proc/sys/kernel/random/boot_id']).stdout.decode().strip();baseline=hashes();(out/'before-hashes.txt').write_bytes(baseline)
 if args.attention:
  attention_before=attention_state();assert not attention_before['channel']['enabled'];identity_before=attention_identity_digest();receiver_before=ssh(['sha256sum','/etc/quickstart/storage/m09-3d0a-tools/receiver.jsonl']).stdout
  (out/'attention-before.json').write_text(json.dumps(attention_before,ensure_ascii=False,indent=2)+'\n')
 for suffix in ['', '-4kn']:
  r=ssh([lab,'inspect'+suffix]);(out/('before'+suffix+'.json')).write_bytes(r.stdout)
 print('Rebooting VM for M08 native assembly and persisted maintenance history',flush=True);ssh(['reboot'],check=False,timeout=10);deadline=time.monotonic()+280;after=''
 while time.monotonic()<deadline:
  time.sleep(2)
  try:r=ssh(['cat','/proc/sys/kernel/random/boot_id'],check=False,timeout=8)
  except subprocess.TimeoutExpired:continue
  value=r.stdout.decode().strip()
  if r.returncode==0 and value and value!=before:after=value;break
 assert after,'VM did not return with new boot ID';print('VM returned; waiting for native owners and care service',flush=True)
 while time.monotonic()<deadline:
  ready_path='http://127.0.0.1:9199/cgi-bin/luci/istore/storage/v1/attention/' if args.attention else 'http://127.0.0.1:9198/cgi-bin/luci/istore/storage/v1/maintenance/'
  ready=ssh(['curl','--fail','--max-time','5','-sS',ready_path],check=False)
  docker=ssh(['docker','inspect','--format','{{.State.Running}}','quickstart-m06-3d0a-sample'],check=False)
  instances=ssh(['/usr/bin/incus','list','--format','json'],check=False)
  if ready.returncode==docker.returncode==instances.returncode==0 and docker.stdout.strip()==b'true' and json.loads(ready.stdout).get('success')==0:
   rows=json.loads(instances.stdout);sample=next((r for r in rows if r['config'].get('user.lighthost.environment_id')=='01a20529-bd29-7ff0-a52e-2ee036c1812b'),None)
   if sample and sample['status']=='Running':break
  time.sleep(3)
 else:raise AssertionError('owners/service did not become ready')
 for suffix in ['', '-4kn']:
  r=ssh([lab,'verify'+suffix]);(out/('verify'+suffix+'.json')).write_bytes(r.stdout);value=json.loads(r.stdout);assert value['status']=='passed';assert value['result']['hash']=='417bba816d34f92a6ef4557845814a11f3d22c6d1c5ee3dfab689bccbce69dfb'
  array=value['result']['array'];assert array['details']['mdSyncAction']=='idle' and array['details']['mdDegraded']=='0'
 expected='618a1597d1e211efb652dd6db1f416b551e6ba31ee7760d0422109469f66309e'
 for path in ['/root-sentinel','/data/volume-sentinel']:
  raw=ssh(['docker','cp','quickstart-m06-3d0a-sample:'+path,'-']).stdout
  with tarfile.open(fileobj=io.BytesIO(raw)) as archive:
   member=next(m for m in archive.getmembers() if m.isfile());data=archive.extractfile(member).read();assert hashlib.sha256(data).hexdigest()==expected
  raw=ssh(['/usr/bin/incus','file','pull',sample['name']+path,'-']).stdout;assert hashlib.sha256(raw).hexdigest()==expected
 current=hashes();(out/'after-hashes.txt').write_bytes(current);assert current==baseline,'config/task/registration/history changed across idle boot'
 if args.attention:
  attention_after=attention_state();assert attention_after['aliases']==attention_before['aliases'];assert attention_after['channel']==attention_before['channel'];assert attention_identity_digest()==identity_before
  events={event['id']:event for event in attention_after['events']};deliveries={delivery['id']:delivery for delivery in attention_after['deliveries']}
  for old in attention_before['events']:
   new=events[old['id']];assert new['binding']==old['binding'] and new['firstAt']==old['firstAt'] and new['occurrence']>=old['occurrence']
   if new['occurrence']==old['occurrence']:assert new['read']==old['read']
  for old in attention_before['deliveries']:
   new=deliveries[old['id']];assert new['state']==old['state'] and new['attempts']==old['attempts']
  assert ssh(['sha256sum','/etc/quickstart/storage/m09-3d0a-tools/receiver.jsonl']).stdout==receiver_before,'disabled notification channel replayed delivery'
  (out/'attention-after.json').write_text(json.dumps(attention_after,ensure_ascii=False,indent=2)+'\n')
  (out/'attention-identity-digest.txt').write_text(identity_before+'\n')
 (out/'maintenance.json').write_bytes(ready.stdout);(out/'instance.json').write_text(json.dumps(sample,indent=2)+'\n')
 summary={'status':'passed','bootBefore':before,'bootAfter':after,'md512And4KnNativeAssembly':True,'persistedHistoryAndConfigUnchanged':True,'noTaskReplay':True,'sameDockerAndIncusFiles':True,'scope':'real VM reboot, enrolled loop arrival fixtures and loopback care service; production guard, mdadm boot, scheduler/state and real owners; no physical media or whole QuickStart host integration claim'}
 if args.attention:summary.update({'attentionRecordsAndAliasesPreserved':True,'channelAndPrivateIdentityPreserved':True,'disabledChannelNotReplayed':True,'scope':'real VM reboot, native observer/receiver loop and actual MD/Docker/Incus; existing alert identities/read states and deliveries retained; actual sampled transitions may update state; not full LuCI integration'})
 (out/'summary.json').write_text(json.dumps(summary,ensure_ascii=False,indent=2)+'\n');print(json.dumps(summary,ensure_ascii=False),flush=True)
except Exception as error:
 (out/'failure.json').write_text(json.dumps({'error':str(error)},ensure_ascii=False,indent=2)+'\n');raise
