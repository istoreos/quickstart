#!/usr/bin/env python3
"""Actual server-only notifications and enrolled MD fault/recovery; no browser."""
import argparse, datetime, json, pathlib, shlex, subprocess, time, urllib.request
p=argparse.ArgumentParser();p.add_argument('--output',required=True);args=p.parse_args();out=pathlib.Path(args.output);out.mkdir(parents=True,exist_ok=False)
remote=['ssh','-o','BatchMode=yes','root@192.168.30.7'];base='http://127.0.0.1:15189/cgi-bin/luci/istore/storage/v1/';tools='/etc/quickstart/storage/m09-3d0a-tools';lab=tools+'/quickstart-storage-attention-lab'
def ssh(command,timeout=40):
 r=subprocess.run(remote+[command if isinstance(command,str) else shlex.join(command)],capture_output=True,timeout=timeout)
 if r.returncode:raise RuntimeError(r.stderr.decode(errors='replace')+' '+r.stdout.decode(errors='replace'))
 return r.stdout
def request(path,body=None):
 data=None if body is None else json.dumps(body).encode();req=urllib.request.Request(base+path,data=data,headers={'Content-Type':'application/json','X-Quickstart-Storage-Lab':'3d0a'})
 with urllib.request.urlopen(req,timeout=40)as response:value=json.load(response)
 assert value.get('success')==0,value
 return value['result']
def save(name,value):(out/name).write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n')
def wait(predicate,seconds=240):
 deadline=time.monotonic()+seconds
 while time.monotonic()<deadline:
  value=predicate()
  if value:return value
  time.sleep(2)
 raise AssertionError('native attention evidence timed out')
def state():return request('attention/')
faulted=False;configured=False
try:
 before=state();save('before.json',before);assert not before['channel']['enabled'],'existing channel must not be overwritten'
 ssh(['touch',tools+'/reject'])
 request('attention/channel/',{'enabled':True,'url':'http://192.168.30.7:9219/m09-3d0a/events','secret':'','clearSecret':True})
 configured=True
 test=request('attention/test/',{})['id'];save('test-queued.json',{'id':test})
 def rejected():
  s=state();d=next(d for d in s['deliveries']if d['id']==test)
  return s if d['attempts']>=1 and d['state']=='pending' else None
 save('test-rejected.json',wait(rejected,60))
 result=json.loads(ssh([lab,'fail']));faulted=True;save('native-member-failed.json',result)
 def degraded():
  s=state();events=[e for e in s['events']if e['kind']=='md-degraded' and e['active'] and e['binding']['identity']=='md:fc001faf-a704-d753-314b-657d4378f9da']
  if not events:return None
  deliveries=[d for d in s['deliveries']if d['eventId']==events[0]['id']and d['transition']=='active']
  return (s,events[0],deliveries[0]) if deliveries and deliveries[0]['attempts']>=1 else None
 s,event,delivery=wait(degraded,90);save('degraded-rejected.json',s)
 request('attention/read/',{'id':event['id']});s=state();assert next(e for e in s['events']if e['id']==event['id'])['active'];assert next(e for e in s['events']if e['id']==event['id'])['read']
 ssh(['rm',tools+'/reject'])
 def accepted():
  s=state();wanted=[d for d in s['deliveries']if d['id']in[test,delivery['id']]]
  return s if len(wanted)==2 and all(d['state']=='accepted' for d in wanted) else None
 save('both-accepted.json',wait(accepted,260))
 result=json.loads(ssh([lab,'recover']));save('native-member-readded.json',result)
 def recovered():
  s=state();e=next(e for e in s['events']if e['id']==event['id']);return s if not e['active']and e.get('recoveredAt') else None
 save('recovered.json',wait(recovered,90));faulted=False
 inventory=request('inventory/');disk=next(r for r in inventory['resources']if r['id']==result['member']);binding={'id':disk['id'],'identity':disk['identity']['key']}
 request('attention/alias/',{'binding':binding,'name':'M09 原生测试盘'});save('alias.json',state())
 diagnostic=request('diagnostics/');save('diagnostics.json',diagnostic);raw=json.dumps(diagnostic);assert disk['identity']['key']not in raw and disk['currentPath']not in raw and 'M09 原生测试盘'not in raw and '9219'not in raw
 lines=[json.loads(line)for line in ssh(['cat',tools+'/receiver.jsonl']).splitlines()];save('receiver.json',lines)
 for id in [test,delivery['id']]:
  attempts=[r for r in lines if r['payload']['deliveryId']==id];assert any(r['status']==503 for r in attempts)and any(r['status']==204 for r in attempts);assert all(r['idempotencyKey']==id for r in attempts)
 request('attention/channel/',{'enabled':False,'url':'','secret':'','clearSecret':False})
 save('summary.json',{'status':'passed','noBrowser':True,'actualMDDegradationAndRecovery':True,'readDoesNotResolve':True,'testAndRealEvent503Retry204':True,'stableDeliveryIDs':[test,delivery['id']],'aliasBinding':binding,'channelDisabledAfterProof':True,'scope':'real native source, server loop and LAN receiver; exact enrolled M08 MD only; loopback fixture substitutes login, not a full LuCI claim'})
except Exception as e:
 save('failure.json',{'error':str(e)});raise
finally:
 ssh(['rm','-f',tools+'/reject'])
 if faulted:
  try:save('cleanup-readd.json',json.loads(ssh([lab,'recover'])))
  except Exception as e:save('cleanup-failure.json',{'error':str(e)})
 if configured:
  request('attention/channel/',{'enabled':False,'url':'','secret':'','clearSecret':False})
