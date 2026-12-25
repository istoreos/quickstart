#!/usr/bin/env python3
"""Actual VM view cancellation/crash; only fixed registered M10 fixtures."""
import argparse
import json
import re
import shlex
import subprocess
import time
import urllib.parse
import urllib.request
from pathlib import Path

parser=argparse.ArgumentParser();parser.add_argument('--case',choices=('cancel','crash'),required=True);parser.add_argument('--output',required=True);args=parser.parse_args()
if not __debug__:parser.error('qualification requires assertions')
out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
base='http://127.0.0.1:15189/cgi-bin/luci/istore/storage/v1/'
tools='/etc/quickstart/storage/m10-3d0a-tools';binary=tools+'/quickstart-storage-protection-lab-guest-final'
workspace='/mnt/quickstart-m07-3d0a/m10-3d0a/api-workspace-1'

def remote(*argv,timeout=30):return subprocess.check_output(['ssh','root@192.168.30.7',shlex.join(argv)],timeout=timeout)
def save(name,value):(out/(name+'.json')).write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n')
def probe(mode):return json.loads(remote(binary,mode,timeout=100))
def request(path,body=None):
    data=None if body is None else json.dumps(body,ensure_ascii=False).encode()
    req=urllib.request.Request(base+path,data,{'Content-Type':'application/json','X-Quickstart-Storage-Lab':'3d0a'})
    response=json.load(urllib.request.urlopen(req,timeout=100));assert response.get('success')==0,response;return response['result']
def task_get(task):return request('task/?'+urllib.parse.urlencode({'id':task}))
def proc_stat(pid):return remote('cat','/proc/'+pid+'/stat').decode().rsplit(') ',1)[1].split()
def command(pid):return remote('cat','/proc/'+pid+'/cmdline').decode().split('\0')[:2]

environment=json.loads(remote('cat',tools+'/vm-environment.json'))['environment']

def views():
    directory=workspace+'/.quickstart-recovery-views/'
    names=remote('sh','-c','for f in '+directory+'*.json; do if [ -f "$f" ]; then printf "%s\n" "$f"; fi; done').decode().splitlines()
    rows=[]
    for name in names:
        assert re.fullmatch(re.escape(directory)+r'[a-f0-9]{32}\.json',name),name
        row=json.loads(remote('cat',name))
        if row['source']['id']==environment:rows.append(row)
    return rows

key='m10-3d0a-vm-'+args.case+'-view-v1'
previous=request('task-by-key/?'+urllib.parse.urlencode({'key':key}))
assert previous['state']=='not-found','original task exists; inspect saved evidence, do not replay'
assert not views(),'unresolved VM view exists'
status=request('backups/')
original=next(j for j in status['state']['jobs'] if j['parameters']['source']['id']==environment and j['state']=='succeeded')
p=original['parameters']
draft={'owner':'lighthost','sourceId':environment,'pointId':p['point']['id'],'workspace':{'resourceId':p['workspace']['resourceId'],'path':workspace},'repository':{'resourceId':p['repository']['resourceId'],'path':p['repository']['path']},'roots':['data'],'initialize':False}
review=request('backups/plans/',draft);save('review',review)
save('gate-armed',probe('fault-gate-arm-backup'))
body={'plan':review['plan'],'idempotencyKey':key,'confirmation':review['confirmation'],'acknowledged':True}
task=request('backups/apply/',body);assert request('backups/apply/',body)['id']==task['id'];save('accepted',task)
deadline=time.monotonic()+180
while time.monotonic()<deadline:
    result=subprocess.run(['ssh','root@192.168.30.7','cat '+tools+'/engine-gate.entered'],capture_output=True,timeout=10)
    if result.returncode==0:
        gate=dict(line.split('=',1) for line in result.stdout.decode().splitlines())
        if gate.get('writer')=='qs-'+task['id'][:32]:break
    current=task_get(task['id'])
    assert current['state'] in ('queued','running'),{k:current.get(k) for k in ('id','state','error','response')}
    time.sleep(.5)
else:raise RuntimeError('engine did not reach live leased boundary')
assert proc_stat(gate['pid'])[19]==gate['startTicks'] and task_get(task['id'])['state']=='running'
save('gate-entered',gate);proof=probe('vm-view-proof');save('readonly-view-proof',proof)
private=proof['record']['temporaryInstance'];assert private=='qv-'+proof['record']['id']
if args.case=='cancel':
    save('cancel-response',request('backups/cancel/',{'id':task['id']}))
    deadline=time.monotonic()+120
    while time.monotonic()<deadline:
        task=task_get(task['id'])
        if task['state'] not in ('queued','running'):break
        time.sleep(.5)
    save('task',task)
    status=request('backups/');save('backups-status',status)
    job=next(j for j in status['state']['jobs'] if j['id']==task['id'])
    assert task['state']=='failed' and job['state']=='cancelled'
    remaining=views();save('remaining-views',remaining);assert not remaining
    copies=json.loads(remote('/usr/bin/incus','list',private,'--format','json'));assert not any(c['name']==private for c in copies)
    save('summary',{'status':'passed','task':task['id'],'jobState':'cancelled','privateCopyRemoved':True,'viewRecordsRemoved':True,'actualKernelReadonly':True,'originalPoint':p['point']['id']})
    print('PASS VM cancellation removed the readonly loop view, private image and private VM copy')
else:
    api=remote('cat',tools+'/api-guest.pid').decode().strip();assert api.isdecimal() and command(api)==[binary,'serve']
    ticks=proc_stat(api)[19]
    remote('sh','-c','test "$(awk \'{print $22}\' /proc/'+api+'/stat)" = '+ticks+' && kill -KILL '+api)
    lock=subprocess.run(['ssh','root@192.168.30.7','flock -n /etc/quickstart/storage/tasks/writer.lock true'],capture_output=True,timeout=10);assert lock.returncode==1
    save('active-reader-protected',{'task':task['id'],'hostLockRetained':True,'workerPID':api,'readerPID':gate['pid']})
    assert len(views())==1
    remote('sh','-c','start-stop-daemon -S -b -m -p '+tools+'/api-guest.pid -x '+binary+' -- serve > '+tools+'/api-guest.stdout 2> '+tools+'/api-guest.stderr')
    time.sleep(2);assert len(views())==1
    state=proc_stat(gate['pid']);assert state[19]==gate['startTicks'] and state[2]==gate['pid']
    remote('sh','-c','test "$(awk \'{print $22}\' /proc/'+gate['pid']+'/stat)" = '+gate['startTicks']+' && kill -KILL -'+gate['pid'])
    time.sleep(1)
    orphan=views();save('orphan-before-boot',orphan);assert len(orphan)==1
    save('task-before-boot',task_get(task['id']))
    save('summary',{'status':'passed-awaiting-boot-collection','task':task['id'],'submissionKey':key,'liveReaderLeasePreserved':True,'serviceRestartDidNotRemoveLiveView':True,'readerStoppedByExactPIDStartTimeAndGroup':True,'temporaryInstance':private,'originalPoint':p['point']['id'],'expiresAt':orphan[0]['expiresAt'],'oldBoot':orphan[0]['bootId']})
    print('PASS VM worker crash and active lease protection; unexpired orphan retained for boot GC')
