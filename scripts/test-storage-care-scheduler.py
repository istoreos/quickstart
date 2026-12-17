#!/usr/bin/env python3
"""Native M08 scheduler proof on the enrolled M08 MD fixture only; no browser."""
import argparse, datetime, json, pathlib, shlex, subprocess, time, urllib.request

p = argparse.ArgumentParser(); p.add_argument('--output', required=True); args = p.parse_args()
out = pathlib.Path(args.output); out.mkdir(parents=True, exist_ok=False)
remote = ['ssh', '-o', 'BatchMode=yes', 'root@192.168.30.7']
base = 'http://127.0.0.1:15188/cgi-bin/luci/istore/storage/v1/'
def request(path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base+path, data=data, headers={'Content-Type':'application/json', 'X-Quickstart-Storage-Lab':'3d0a'})
    with urllib.request.urlopen(req, timeout=30) as response: value = json.load(response)
    assert value.get('success') == 0, value
    return value['result']
def ssh(command):
    return subprocess.run(remote+[command], check=True, capture_output=True, timeout=30).stdout
def save(name, value): (out/name).write_text(json.dumps(value, ensure_ascii=False, indent=2)+'\n')
def wait(predicate, seconds=145):
    deadline=time.monotonic()+seconds
    while time.monotonic()<deadline:
        value=predicate()
        if value:return value
        time.sleep(2)
    raise AssertionError('scheduler evidence timeout')
uuid='fc001fafa704d753314b657d4378f9da'
inventory=request('inventory/')
array=next(r for r in inventory['resources'] if r['kind']=='md' and r['identity']['uuid'].replace('-','').replace(':','')==uuid)
assert array['currentPath']=='/dev/md101' and array['details']['mdSyncAction']=='idle'
assert not request('maintenance/')['active']
marker='/etc/quickstart/storage/m08-3d0a-tools/io-load-running'
ssh('test ! -e '+shlex.quote(marker)+' && touch '+shlex.quote(marker))
command='while test -f '+shlex.quote(marker)+'; do dd if=/dev/md101 of=/dev/null bs=1M iflag=direct 2>/dev/null || exit; done'
load=subprocess.Popen(remote+[command], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
entry=None
try:
    time.sleep(2)
    body={'id':'','binding':{'id':array['id'],'identity':array['identity']['key'],'physical':[]},'action':'check','intervalHours':24,'nextAt':datetime.datetime.now(datetime.timezone.utc).isoformat(),'enabled':True}
    state=request('maintenance/schedules/',body);entry=next(s for s in state['schedules'] if s['binding']['id']==array['id'] and s['action']=='check');save('scheduled.json',entry)
    def deferred():
        state=request('maintenance/');found=next(s for s in state['schedules'] if s['id']==entry['id'])
        return state if found.get('deferred') else None
    state=wait(deferred);save('deferred.json',state)
    found=next(s for s in state['schedules'] if s['id']==entry['id']);assert not found.get('lastTask');assert 'I/O' in found['deferred'] or '繁忙' in found['deferred'], found
    ssh('rm '+shlex.quote(marker));load.wait(timeout=15);assert load.returncode==0
    def completed():
        state=request('maintenance/');found=next(s for s in state['schedules'] if s['id']==entry['id'])
        if not found.get('lastTask'):return None
        task=request('task/?id='+found['lastTask'])
        return (state,task) if task['state'] in ['succeeded','failed'] else None
    state,task=wait(completed,240);save('completed.json',{'state':state,'task':task});assert task['state']=='succeeded',task
    entry=next(s for s in state['schedules'] if s['id']==entry['id']);assert not entry.get('deferred')
    original=entry['lastTask'];entry['enabled']=False
    state=request('maintenance/schedules/',entry)
    assert next(s for s in state['schedules'] if s['id']==entry['id'])['lastTask']==original
    save('summary.json',{'status':'passed','noBrowser':True,'actualSameSourceIODeferral':True,'nativeMaintenanceTask':original,'disabledAfterTest':True,'scope':'enrolled M08 RAID1 only; real server minute loop and MD check'})
finally:
    ssh('rm -f '+shlex.quote(marker))
    if load.poll() is None:load.wait(timeout=15)
    if entry:
        current=next(s for s in request('maintenance/')['schedules'] if s['id']==entry['id']);current['enabled']=False
        current['nextAt']=(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=24)).isoformat()
        request('maintenance/schedules/',current)
