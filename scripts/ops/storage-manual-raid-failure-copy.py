#!/usr/bin/env python3
"""Retain the complete failed manual R3 VM; continue only in new COW children."""
import argparse
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import stat
import subprocess
import time
from storage_native_readiness import native_fixture, await_new_boot


def sha(p):
    with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ['started','prepared','failed-task','private-helper','out']:p.add_argument('--'+k,type=Path,required=True)
    a=p.parse_args();v=json.loads(a.started.read_text());prepared=json.loads(a.prepared.read_text());failed=json.loads(a.failed_task.read_text());lab=native_fixture(v)
    assert v['round']==3 and v['deploymentKind']=='manual-payload' and v['fixtureRevision']==2
    assert Path(v['serialSocket'])==Path('/tmp/qs-storage-manual-20261205-r3/s') and (Path(v['serialSocket']).parent/'.qs-manual-console-owned').read_text()==str(lab)+'\n'
    assert prepared['status']=='passed-native-independent-data-preparation-only' and prepared['firstDockerInitializationFixture']
    failed_id=failed['id'];assert re.fullmatch('[a-f0-9]{64}',failed_id) and failed['state']=='failed' and failed['plan']['request']['action']=='raid/create'
    spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    a.out.mkdir(exist_ok=False);r={'status':'pending','SDKQualified':False,'storageApplyCount':0,'normalPoweroffRequests':0,'beforeBootId':prepared['bootId'],'oldPID':v['pid'],'checks':[]}
    def save():(a.out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
    def check(name,ok):
        assert ok,name
        r['checks'].append(name);save()
    names='/etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/tasks/*.json'
    try:
        check('exact current R3 boot and no root association',m.remote('cat /sys/class/dmi/id/product_serial; cat /proc/sys/kernel/random/boot_id').splitlines()==[v['dmi'],prepared['bootId']] and m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && echo absent').strip()=='absent')
        actual=m.api('task/?id='+failed_id)
        check('only explicitly identified failed RAID task is retained',actual['state']=='failed' and actual['plan']['request']==failed['plan']['request'] and actual['steps']==failed['steps'])
        tasks=m.api('tasks/');assert {x['id'] for x in tasks if x['state']=='failed'}=={failed_id} and all(x['state'] in ['succeeded','failed'] for x in tasks)
        r['taskStates']={x['id']:x['state'] for x in tasks};r['controlBefore']=m.remote('sha256sum '+names)
        check('no MD array or mounted data was created by failed operation',not any(re.match(r'^md[0-9]+\s*:',line) for line in m.remote('cat /proc/mdstat').splitlines()))
        snapshot=m.api('inventory/?refresh=1');assert snapshot['readState']=='fresh'
        serials={'serial:'+x['serial'] for x in v['manualRAIDMembers']}
        assert {x['identity']['key'] for x in actual['plan']['check']['resources']}==serials
        for member in v['manualRAIDMembers']:
            original=Path(member['retainedBlankSource']);assert original==lab/(member['name']+'-before-legacy-minimum.qcow2') and original.stat().st_mode&0o222==0 and sha(original)==member['retainedBlankSHA256']
            d=next(x for x in snapshot['resources'] if x['kind']=='disk' and x['identity']['key']=='serial:'+member['serial'])
            assert d['capacity']['blockBytes']=='1073741824' and not d['protected'] and not d['mounts'] and not d.get('filesystem')
            parts=[x for x in snapshot['resources'] if x['kind']=='partition' and d['id'] in x['parents']]
            assert len(parts)<=1 and all(not x['mounts'] and not x.get('filesystem') for x in parts)
        args=subprocess.check_output(['sudo','-n','cat','/proc/'+str(v['pid'])+'/cmdline']).decode().rstrip('\0').split('\0');assert args[0].endswith('qemu-system-x86_64') and '-daemonize' in args
        assert all(str(lab/(n+'.qcow2')) in ' '.join(args) for n in ['base','batch','ui','raida','raidb'])
        r['normalPoweroffRequests']=1;save();m.remote('(sleep 1; sync; poweroff) </dev/null >/tmp/qs-manual-before-raid-fix-poweroff.log 2>&1 &')
        deadline=time.monotonic()+120
        while Path('/proc/'+str(v['pid'])+'/fd').exists():
            text=subprocess.run(['sudo','-n','ls','-l','/proc/'+str(v['pid'])+'/fd'],text=True,capture_output=True).stdout
            if '.qcow2' not in text:break
            assert time.monotonic()<deadline,'normal poweroff pending; retain scene without forced stop'
            time.sleep(1)
        for port in [v['sshPort'],v['webPort']]:assert not subprocess.check_output(['ss','-H','-ltn','sport = :'+str(port)],text=True)
        frozen=lab/'raid-failure-scene-1';frozen.mkdir(mode=0o700,exist_ok=False);r['frozenImages']={}
        for name in ['base','batch','ui','raida','raidb']:
            leaf=lab/(name+'.qcow2');assert not leaf.is_symlink();target=frozen/leaf.name;leaf.rename(target);target.chmod(0o400);r['frozenImages'][name]={'path':str(target),'sha256':sha(target)}
            source=target;size=[]
            if name in ['raida','raidb']:
                member=next(x for x in v['manualRAIDMembers'] if x['name']==name);source=Path(member['retainedBlankSource']);size=['1G']
            subprocess.run(['qemu-img','create','-f','qcow2','-F','qcow2','-b',str(source),str(leaf),*size],check=True,capture_output=True)
            assert sha(target)==r['frozenImages'][name]['sha256']
        (frozen/'scene.json').write_text(json.dumps({'beforeBootId':r['beforeBootId'],'failedTaskID':failed_id,'images':r['frozenImages'],'originalStartedSHA256':sha(a.started)},indent=2)+'\n')
        check('entire failed VM frozen; only new children continue, RAID children start from prior virgin sources',True)
        pidfile=lab/'qemu-fixture-revision3.pid';assert not pidfile.exists();args[args.index('-pidfile')+1]=str(pidfile)
        sock=Path(v['serialSocket'])
        if sock.exists():
            assert stat.S_ISSOCK(sock.lstat().st_mode) and not subprocess.check_output(['ss','-H','-lx','src',str(sock)],text=True);sock.unlink()
        subprocess.run(['sudo','-n',*args],check=True,capture_output=True);pid=int(subprocess.check_output(['sudo','-n','cat',str(pidfile)],text=True))
        v.update(pid=pid,fixtureRevision=3,previousStartedProofSHA256=sha(a.started),expectedFailedTaskIDs=[failed_id],failureScenePath=str(frozen))
        (a.out/'started.json').write_text(json.dumps(v,indent=2)+'\n');r['newPID']=pid;save()
        boot=await_new_boot(m.remote,prepared['bootId'],v['dmi'],timeout=180);m.create(boot);r['bootId']=boot
        check('all five historical task bytes and control files retained in new boot',m.remote('sha256sum '+names)==r['controlBefore'] and {x['id']:x['state'] for x in m.api('tasks/')}==r['taskStates'])
        check('no root association or replay after normal cold start',m.remote('test ! -e /etc/quickstart/sandbox/root.json && echo absent').strip()=='absent')
        deadline=time.monotonic()+120
        while True:
            docker=m.api('docker/')
            if docker['ready']:break
            assert time.monotonic()<deadline,'native Docker startup pending; no manual start'
            time.sleep(1)
        check('same independent Docker source and target remain intact',docker['runtime']['path']==prepared['dockerAfter']['runtime']['path'] and docker['runtime']['containers']==0 and all(m.remote('sha256sum '+x+'/docker/qs-rootqual-preserved').split()[0]==prepared['sentinelBefore'] for x in [prepared['initialDockerVolume']['mountPoint'],prepared['targetVolume']['mountPoint']]))
        snapshot=m.api('inventory/?refresh=1');assert snapshot['readState']=='fresh'
        for member in v['manualRAIDMembers']:
            d=next(x for x in snapshot['resources'] if x['kind']=='disk' and x['identity']['key']=='serial:'+member['serial'])
            check(member['name']+' new child is actually blank at 1GiB',d['capacity']['blockBytes']=='1073741824' and not d.get('filesystem') and not d.get('partitionTable') and not any(x['kind']=='partition' and d['id'] in x['parents'] for x in snapshot['resources']))
        updated=copy.deepcopy(prepared);updated.update(bootId=boot,continuedFromPreparationSHA256=sha(a.prepared),continuationApplyCount=0,fixtureRevision=3)
        updated['tasks'].append({'id':failed_id,'state':'failed','steps':actual['steps'],'externalHistoricalTask':True})
        (a.out/'prepared.json').write_text(json.dumps(updated,ensure_ascii=False,indent=2)+'\n')
        r['status']='passed-complete-failed-scene-preservation-and-new-blank-children';save();print(json.dumps({'status':r['status'],'checks':len(r['checks']),'pid':pid,'bootId':boot}))
    except BaseException as e:r.update(status='stopped-preserve-failed-RAID-scene',error=str(e));save();raise


if __name__=='__main__':main()
