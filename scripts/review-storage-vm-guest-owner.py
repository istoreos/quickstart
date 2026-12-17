#!/usr/bin/env python3
"""Create one stopped VM through the actual owner's local acceptance API."""
import argparse
import json
import re
import shlex
import subprocess
import time
from pathlib import Path

parser=argparse.ArgumentParser();parser.add_argument('--output',required=True);parser.add_argument('--run-id',choices=('v1','v2','v3'),default='v1');args=parser.parse_args()
if not __debug__:parser.error('qualification requires assertions')
out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
tools='/etc/quickstart/storage/m10-3d0a-tools'

def remote(*argv,data=None,timeout=45):
    result=subprocess.run(['ssh','root@192.168.30.7',shlex.join(argv)],input=data,capture_output=True,timeout=timeout)
    if result.returncode:raise RuntimeError('VM fixture command failed: '+result.stderr.decode(errors='replace')[:800])
    return result.stdout

def save(name,value):(out/(name+'.json')).write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n')

sid=remote('cat',tools+'/session').decode().strip()

def owner(method,path,body=None,key=None,private=False):
    config='header='+json.dumps('Cookie: linkease_openwrt_sid='+sid)+'\nheader="Content-Type: application/json"\nheader="X-LightHost-CSRF: 1"\nrequest='+json.dumps(method)+'\n'
    if key:config+='header='+json.dumps('Idempotency-Key: '+key)+'\n'
    if body is not None:config+='data='+json.dumps(json.dumps(body,separators=(',',':')))+'\n'
    socket='/var/run/lighthost/'+('vm-acceptance.sock' if private else 'http.sock')
    return json.loads(remote('curl','--silent','--show-error','--fail-with-body','--max-time','20','--unix-socket',socket,'--config','-','http://localhost/apps/lighthost/api/v1'+path,data=config.encode(),timeout=25))

image=json.loads(remote('cat',tools+'/vm-image.json'))
assert image['alias']=='quickstart-m10-3d0a-ext4-vm' and re.fullmatch('[a-f0-9]{64}',image['fingerprint'])
catalog='/usr/share/lighthost/images.x86_64-2410.lock.tsv'
before=remote('cat',catalog)
row='\t'.join([image['imageId'],'virtual_machine','QuickStart M10 EXT4 directory fixture','x86_64','images','quickstart/m10-local',image['alias'],image['fingerprint'],'QuickStart local fixture','2026-11-23T00:00:00Z','Linux','m10-ext4','published'])+'\n'
rows=[line for line in before.decode().splitlines() if line.startswith(image['imageId']+'\t')]
if rows:assert rows==[row.rstrip('\n')]
else:
    remote('sh','-c','test ! -e '+tools+'/image-catalog-before-guest && cp -p '+catalog+' '+tools+'/image-catalog-before-guest')
    remote('sh','-c','umask 022; set -C; cat > '+catalog+'.m10-guest',data=before.rstrip(b'\n')+b'\n'+row.encode())
    remote('mv',catalog+'.m10-guest',catalog)
    remote('/etc/init.d/lighthost','restart')

try:
    remote('uci','set','lighthost.@lighthost[0].vm_workflow_enabled=1')
    remote('uci','commit','lighthost')
    remote('/etc/init.d/lighthost','restart')
    deadline=time.monotonic()+30
    while time.monotonic()<deadline:
        try:
            host=owner('GET','/host',private=True);break
        except Exception:time.sleep(1)
    else:raise RuntimeError('local acceptance endpoint not ready')
    save('host-before-create',host)
    assert host['vmReadiness']['availability']=='available',host.get('vmReadiness')
    request={'displayName':'QuickStart M10 single GPT EXT4 VM fixture','kind':'virtual_machine','source':'image','imageId':image['imageId'],'desiredState':'stopped','requestedResources':{'cpu':1,'memoryBytes':805306368}}
    save('request',request)
    accepted=owner('POST','/environments',request,'m10-3d0a-guest-vm-create-'+args.run_id,private=True);save('accepted',accepted)
    operation=accepted['operationId'];environment=accepted['targetId'];assert re.fullmatch('[a-f0-9-]{36}',environment)
    deadline=time.monotonic()+180
    while time.monotonic()<deadline:
        result=owner('GET','/operations/'+operation,private=True);save('operation',result)
        if result['state']=='succeeded':break
        if result['state'] in ('failed','cancelled'):raise RuntimeError('owner VM operation failed; preserve original operation '+operation)
        time.sleep(1)
    else:raise RuntimeError('owner VM operation pending; do not create another key')
    actual=json.loads(remote('/usr/bin/incus','query','/1.0/instances/lh-'+environment.replace('-','')))
    assert actual['type']=='virtual-machine' and actual['status']=='Stopped'
    assert actual['config']['user.lighthost.environment_id']==environment
    assert len([d for d in actual['expanded_devices'].values() if d['type']=='disk'])==1
    save('incus-instance',actual)
    manifest={'marker':'quickstart-m10-3d0a-ext4-vm','environment':environment,'operation':operation,'imageFingerprint':image['fingerprint']}
    existing=subprocess.run(['ssh','root@192.168.30.7','cat '+tools+'/vm-environment.json'],capture_output=True,timeout=10)
    if existing.returncode==0:assert json.loads(existing.stdout)==manifest
    else:remote('sh','-c','umask 077; set -C; cat > '+tools+'/vm-environment.json',data=(json.dumps(manifest)+'\n').encode())
    save('environment',owner('GET','/environments/'+environment,private=True))
    save('summary',{'status':'passed','environment':environment,'operation':operation,'scope':'real owner acceptance API and native Incus GPT EXT4 VM; stopped disk/file-backup fixture, OS boot not qualified'})
    print('PASS actual owner created stopped EXT4 VM '+environment)
finally:
    # The workflow flag also enables preview. Restore it even on an incomplete
    # fixture; do not relax the product gate or retry a failed creation.
    remote('uci','set','lighthost.@lighthost[0].vm_workflow_enabled=0')
    remote('uci','commit','lighthost')
    remote('/etc/init.d/lighthost','restart')
