#!/usr/bin/env python3
"""Prepare four disposable mounted MBR data partitions in a NEW M5.2 VM only."""
import argparse,hashlib,importlib.util,json,re,shlex,subprocess,uuid
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 for key in ['private-helper','deployment','started','fat-image','out']:p.add_argument('--'+key,type=Path,required=True)
 a=p.parse_args();d,v,f=[json.loads(x.read_text()) for x in [a.deployment,a.started,a.fat_image]]
 assert d['status']=='passed-owned-gpt-cold-boot-and-paired-deployment' and v['round'] in [9,10,11] and d['sshPort']==v['sshPort'] and d['webPort']==v['webPort']
 assert v['purpose']=='new disposable ordinary MBR fixtures only; old GPT and sandbox VMs unchanged' and not v.get('frozenSource')
 assert f['status']=='passed-standard-fat16-owned-VM-fixture-image' and f['bytes']==33554432
 image=Path(f['path']);assert image.parent==Path(v['labPath']) and not image.is_symlink() and hashlib.file_digest(image.open('rb'),'sha256').hexdigest()==f['sha256']
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(d['sshPort'])
 def fence():
  assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',d['bootId']]
  assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip()=='absent'
 fence();s=m.api('inventory/?refresh=1');disks=[]
 for label,serial,size,sector in [('batch','QS-M5-GPT-BATCH','8589934592','512'),('ui','QS-M5-GPT-UI','2147483648','4096')]:
  disk=next(r for r in s['resources'] if r['kind']=='disk' and r['identity']['key']=='serial:'+serial)
  assert disk['id']==d[label+'Disk']['id'] and disk['identity']['reliable'] and disk['capacity']['blockBytes']==size and disk['details']['logicalSectorBytes']==sector and not disk['protected'] and not disk['readOnly'] and not disk.get('filesystem') and not disk.get('partitionTable')
  assert not any(disk['id'] in r['parents'] and r['kind']=='partition' for r in s['resources'])
  assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+',disk['currentPath'])
  disks.append((label,disk))
 a.out.mkdir(exist_ok=False);r={'status':'fixture-preparation-not-product-acceptance','bootId':d['bootId'],'sshPort':d['sshPort'],'webPort':d['webPort'],'storageApplyCount':0,'fixtureTableWrites':[],'fixtureFilesystems':[],'sourceDisks':[],'serviceStopped':False}
 def save():(a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 def control():return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
 r['beforeConfiguration']=control();save()
 try:
  fence();m.remote('/etc/init.d/quickstart stop');r['serviceStopped']=True;save()
  scp=['scp','-O',*m.SSH[1:]];scp[scp.index('-p')]='-P';scp.pop();subprocess.run([*scp,str(image),'root@127.0.0.1:/tmp/qs-m5-mbr-fat-fixture.img'],capture_output=True,check=True)
  entries=[]
  for label,disk in disks:
   for number in [1,2]:
    filesystem='vfat' if label=='batch' and number==1 else 'ext4';fsuuid=f['uuid'] if filesystem=='vfat' else str(uuid.uuid4());target='/mnt/qs-m5-mbr-c'+str(v['round']-8)+'-'+label+'-'+str(number)
    item={'diskId':disk['id'],'diskKey':disk['identity']['key'],'number':number,'path':disk['currentPath']+'p'+str(number),'filesystem':filesystem,'uuid':fsuuid,'mount':target,'section':'qs_m5_mbr_'+label+'_'+str(number)}
    entries.append(item)
  r['fixtureFilesystems']=entries;save()
  commands=['set -eu']
  for item in entries:
   prefix='fstab.'+item['section'];commands.extend(['test ! -e '+shlex.quote(item['mount']),'uci set '+prefix+'=mount'])
   for key,value in {'uuid':item['uuid'],'target':item['mount'],'fstype':item['filesystem'],'enabled':'0','options':'rw,noatime','fixture_note':'retain-original-directory-and-options'}.items():commands.append('uci set '+prefix+'.'+key+'='+shlex.quote(value))
  commands.append('uci commit fstab');fence();m.remote('\n'.join(commands))
  for label,disk in disks:
   fence();path=disk['currentPath'];sector=int(disk['details']['logicalSectorBytes'])
   r['fixtureTableWrites'].append({'diskId':disk['id'],'phase':'acceptance-unknown','purpose':'explicit disposable fixture creation'});save()
   commands=['set -eu','parted --script '+path+' mklabel msdos']
   for number,start in [(1,4),(2,40)]:
    kind='fat16' if label=='batch' and number==1 else 'ext4';first=start*1048576//sector;last=(start+32)*1048576//sector-1
    commands.append('parted --script --align none '+path+' unit s mkpart primary '+kind+' '+str(first)+'s '+str(last)+'s')
   m.remote('\n'.join(commands));r['fixtureTableWrites'][-1]['phase']='returned-success';save()
   for item in [x for x in entries if x['diskId']==disk['id']]:
    fence();m.remote('test -b '+item['path'])
    if item['filesystem']=='vfat':m.remote('dd if=/tmp/qs-m5-mbr-fat-fixture.img of='+item['path']+' bs=1048576 conv=fsync')
    else:m.remote('mkfs.ext4 -F -b 4096 -U '+item['uuid']+' -E nodiscard,lazy_itable_init=1 '+item['path'])
    actual=dict(line.split('=',1) for line in m.remote('blkid -p -o export '+item['path']).splitlines() if '=' in line)
    assert actual['TYPE']==item['filesystem'] and actual['UUID'].lower()==item['uuid'].lower()
    mount=shlex.quote(item['mount']);file=item['mount']+'/mbr-retained-marker';data='quickstart-mbr-owned-c'+str(v['round']-8)+'-'+label+'-'+str(item['number'])
    commands=['set -eu','mkdir '+mount,'mount -t '+item['filesystem']+' -o rw,noatime '+item['path']+' '+mount,'umask 027','printf %s '+shlex.quote(data)+' > '+shlex.quote(file)]
    if item['filesystem']=='ext4':commands.append('ln '+shlex.quote(file)+' '+shlex.quote(file+'-hardlink'))
    commands.extend(['sync','uci set fstab.'+item['section']+'.enabled=1','uci commit fstab']);m.remote('\n'.join(commands))
    item.update(file=file,sha256=m.remote('sha256sum '+shlex.quote(file)).split()[0],stat=m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(file)).strip())
    if item['filesystem']=='ext4':item['link']=file+'-hardlink'
    save()
  fence();m.remote('/etc/init.d/quickstart start');r['serviceStopped']=False;save()
  s=m.api('inventory/?refresh=1')
  for label,initial in disks:
   disk=next(x for x in s['resources'] if x['id']==initial['id']);assert disk['partitionTable'] in ['dos','mbr','msdos'] and disk['identity']==initial['identity']
   parts=[x for x in s['resources'] if x['kind']=='partition' and x['parents']==[disk['id']]];assert len(parts)==2
   for item in [x for x in entries if x['diskId']==disk['id']]:
    part=next(x for x in parts if x['details']['partitionNumber']==str(item['number']));fs=next(x for x in s['resources'] if x['kind']=='filesystem' and x['parents']==[part['id']])
    assert fs['identity']['uuid'].lower()==item['uuid'].lower() and fs['filesystem']==item['filesystem'] and fs['mounts']==[item['mount']] and part['details']['kernelRangeState']=='fresh'
    item.update(partId=part['id'],partUUID=part['identity']['uuid'],fsId=fs['id'],extent=part['extent'])
   raw=subprocess.run(m.SSH+['dd if='+disk['currentPath']+' bs='+disk['details']['logicalSectorBytes']+' count=1'],capture_output=True,check=True).stdout
   r['sourceDisks'].append({'label':label,'disk':disk,'mbrSectorSHA256':hashlib.sha256(raw).hexdigest(),'partitionCount':2})
  r['configurationProof']=control();assert r['configurationProof'].splitlines()[1:]==r['beforeConfiguration'].splitlines()[1:]
  r.update(status='passed-new-owned-mounted-mbr-fixture-only',filesystemCount=4);save();print(json.dumps({'status':r['status'],'filesystems':4,'fixtureDisks':2,'productApplyCount':0}))
 except Exception as e:r['status']='failed-preserve-fixture-never-replay';r['failure']=str(e);save();raise
 finally:
  if r['serviceStopped']:
   fence();m.remote('/etc/init.d/quickstart start');r['serviceStopped']=False;save()
if __name__=='__main__':main()
