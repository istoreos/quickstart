#!/usr/bin/env python3
"""Grow only virgin manual R3 RAID fixtures offline, retaining frozen originals."""
import argparse
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import subprocess
import time
from storage_native_readiness import native_fixture, await_new_boot


def sha(p):
    with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ['started','prepared','raid-stopped','private-helper','out']:p.add_argument('--'+k,type=Path,required=True)
    a=p.parse_args();v=json.loads(a.started.read_text());prepared=json.loads(a.prepared.read_text());stopped=json.loads(a.raid_stopped.read_text());lab=native_fixture(v)
    assert v['round']==3 and v['deploymentKind']=='manual-payload' and not v.get('fixtureRevision')
    assert Path(v['serialSocket'])==Path('/tmp/qs-storage-manual-20261205-r3/s')
    assert (Path(v['serialSocket']).parent/'.qs-manual-console-owned').read_text()==str(lab)+'\n'
    assert prepared['status']=='passed-native-independent-data-preparation-only' and prepared['firstDockerInitializationFixture']
    assert stopped['status']=='failed' and stopped['createRequests']==0
    assert all(x['bytes']=='536870912' for x in v['manualRAIDMembers']) and len(v['manualRAIDMembers'])==2
    spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p')+1]==str(v['sshPort'])
    a.out.mkdir(exist_ok=False);r={'status':'pending','SDKQualified':False,'storageApplyCount':0,'normalPoweroffRequests':0,'oldPID':v['pid'],'beforeBootId':prepared['bootId'],'checks':[]}
    def save():(a.out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
    def check(name,ok):
        assert ok,name
        r['checks'].append(name);save()
    def identity():return m.remote('cat /sys/class/dmi/id/product_serial; cat /proc/sys/kernel/random/boot_id').splitlines()
    names='/etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/root-base-generation.json /etc/quickstart/storage/tasks/*.json'
    try:
        check('exact original manual R3 boot before fixture-only shutdown',identity()==[v['dmi'],prepared['bootId']])
        check('root sandbox and maintenance never started',m.remote('test ! -e /etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/root-maintenance.json && echo absent').strip()=='absent')
        snapshot=m.api('inventory/?refresh=1');assert snapshot['readState']=='fresh'
        for member in v['manualRAIDMembers']:
            disks=[x for x in snapshot['resources'] if x['kind']=='disk' and x['identity']['key']=='serial:'+member['serial']]
            assert len(disks)==1;d=disks[0]
            check(member['name']+' remains virgin and unused',d['capacity']['blockBytes']=='536870912' and d['identity']['reliable'] and not d['protected'] and not d.get('filesystem') and not d.get('partitionTable') and not d['mounts'] and not any(x['kind']=='partition' and d['id'] in x['parents'] for x in snapshot['resources']))
        tasks=m.api('tasks/');assert all(t['state']=='succeeded' for t in tasks)
        r['taskStates']={t['id']:t['state'] for t in tasks};r['controlBefore']=m.remote('sha256sum '+names)
        args=subprocess.check_output(['sudo','-n','cat','/proc/'+str(v['pid'])+'/cmdline']).decode().rstrip('\0').split('\0')
        assert args[0].endswith('qemu-system-x86_64') and '-daemonize' in args
        assert all(str(lab/(x+'.qcow2')) in ' '.join(args) for x in ['base','batch','ui','raida','raidb'])
        r['normalPoweroffRequests']=1;save()
        m.remote('(sleep 1; sync; poweroff) </dev/null >/tmp/qs-manual-fixture-poweroff.log 2>&1 &')
        deadline=time.monotonic()+120
        while Path('/proc/'+str(v['pid'])+'/fd').exists():
            fds=subprocess.run(['sudo','-n','ls','-l','/proc/'+str(v['pid'])+'/fd'],text=True,capture_output=True).stdout
            if '.qcow2' not in fds:break
            assert time.monotonic()<deadline,'normal poweroff pending; never kill or resize an open image'
            time.sleep(1)
        for port in [v['sshPort'],v['webPort']]:assert not subprocess.check_output(['ss','-H','-ltn','sport = :'+str(port)],text=True)
        check('normal poweroff closes all original image descriptors and ports',True)
        r['retainedBlankSources']=[]
        for member in v['manualRAIDMembers']:
            original=Path(member['path']);assert original==lab/(member['name']+'.qcow2') and not original.is_symlink()
            frozen=lab/(member['name']+'-before-legacy-minimum.qcow2');assert not frozen.exists()
            digest=sha(original);original.rename(frozen);frozen.chmod(0o400)
            subprocess.run(['qemu-img','create','-f','qcow2','-F','qcow2','-b',str(frozen),str(original),'1G'],check=True,capture_output=True)
            assert sha(frozen)==digest
            r['retainedBlankSources'].append({'path':str(frozen),'sha256':digest,'originalBytes':member['bytes']})
            member.update(bytes='1073741824',retainedBlankSource=str(frozen),retainedBlankSHA256=digest)
        check('only virgin RAID members grow to 1GiB through new children of retained frozen images',True)
        pidfile=lab/'qemu-fixture-revision2.pid';assert not pidfile.exists();args[args.index('-pidfile')+1]=str(pidfile)
        socket=Path(v['serialSocket'])
        if socket.exists():
            assert stat.S_ISSOCK(socket.lstat().st_mode)
            assert not subprocess.check_output(['ss','-H','-lx','src',str(socket)],text=True)
            socket.unlink()
        subprocess.run(['sudo','-n',*args],check=True,capture_output=True)
        new_pid=int(subprocess.check_output(['sudo','-n','cat',str(pidfile)],text=True));assert new_pid!=v['pid']
        v.update(pid=new_pid,fixtureRevision=2,previousStartedProofSHA256=sha(a.started),purpose='same owned manual R3; only virgin RAID fixtures grew offline after normal shutdown')
        (a.out/'started.json').write_text(json.dumps(v,indent=2)+'\n');r['newPID']=new_pid;save()
        boot=await_new_boot(m.remote,prepared['bootId'],v['dmi'],timeout=180);r['bootId']=boot;m.create(boot)
        check('same guest starts one new kernel without root association',identity()==[v['dmi'],boot] and m.remote('test ! -e /etc/quickstart/sandbox/root.json && echo absent').strip()=='absent')
        check('all original config registry generation and task bytes unchanged',m.remote('sha256sum '+names)==r['controlBefore'])
        check('same four original tasks remain succeeded without replay',{t['id']:t['state'] for t in m.api('tasks/')}==r['taskStates'])
        deadline=time.monotonic()+120
        while True:
            docker=m.api('docker/')
            if docker['ready']:break
            assert time.monotonic()<deadline,'native Docker cold start pending; no manual start'
            time.sleep(1)
        check('native owner cold starts original independent Docker path',docker['runtime']['path']==prepared['dockerAfter']['runtime']['path'] and docker['handoff']['phase']=='active' and docker['runtime']['containers']==0)
        snapshot=m.api('inventory/?refresh=1');assert snapshot['readState']=='fresh'
        for member in v['manualRAIDMembers']:
            d=next(x for x in snapshot['resources'] if x['kind']=='disk' and x['identity']['key']=='serial:'+member['serial'])
            check(member['name']+' reads actual new capacity with no signatures',d['capacity']['blockBytes']==member['bytes'] and not d.get('filesystem') and not d.get('partitionTable'))
        for source in [prepared['initialDockerVolume']['mountPoint']+'/docker',docker['runtime']['path']]:
            assert m.remote('sha256sum '+source+'/qs-rootqual-preserved').split()[0]==prepared['sentinelBefore']
        check('original migration source and target sentinels retain exact content',True)
        updated=copy.deepcopy(prepared);updated.update(bootId=boot,continuedFromPreparationSHA256=sha(a.prepared),continuationApplyCount=0,continuationChecks=r['checks'],fixtureRevision=2)
        (a.out/'prepared.json').write_text(json.dumps(updated,ensure_ascii=False,indent=2)+'\n')
        r['status']='passed-offline-virgin-RAID-fixture-growth-and-native-cold-boot';save();print(json.dumps({'status':r['status'],'checks':len(r['checks']),'bootId':boot,'pid':new_pid}))
    except BaseException as e:r.update(status='stopped-preserve-fixture-growth',error=str(e));save();raise


if __name__=='__main__':main()
