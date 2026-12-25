#!/usr/bin/env python3
"""Add only two sentinel files to the new owned VM7's legacy mounted fixture."""
import argparse, hashlib, importlib.util, json, re, shlex, subprocess
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 for name in ['private-helper','deployment','out']:p.add_argument('--'+name,type=Path,required=True)
 a=p.parse_args();d=json.loads(a.deployment.read_text())
 assert d['status']=='passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort'] in [26872,26972]
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(d['sshPort'])
 assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',d['bootId']]
 assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip()=='absent'
 s=m.api('inventory/?refresh=1');disk=next(v for v in s['resources'] if v['id']==d['batchDisk']['id']);assert disk['identity']['key']=='serial:QS-M5-GPT-BATCH' and disk['identity']['reliable'] and not disk['protected']
 path=disk['currentPath'];assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+',path)
 parts=sorted([v for v in s['resources'] if v['kind']=='partition' and disk['id'] in v['parents']],key=lambda v:int(v['details']['partitionNumber']));assert len(parts)==128
 fs=[next(v for v in s['resources'] if v['kind']=='filesystem' and v['parents']==[part['id']]) for part in parts]
 assert all(v['filesystem']=='ext4' and v['identity']['reliable'] and len(v['mounts'])==1 and v['mounts'][0].startswith('/mnt/') for v in fs)
 assert len({v['mounts'][0] for v in fs})==128
 a.out.mkdir(exist_ok=False)
 r={'status':'owned-sentinel-preparation','bootId':d['bootId'],'diskId':disk['id'],'sshPort':d['sshPort'],'webPort':d['webPort'],'storageApplyCount':0,'layoutWriteCount':0,'sentinels':[],'partitions':[{'id':v['id'],'path':v['currentPath'],'partUUID':v['identity']['uuid'],'fsId':f['id'],'fsUUID':f['identity']['uuid'],'mount':f['mounts'][0]} for v,f in zip(parts,fs)]}
 def save():(a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 save()
 r['configurationProof']=m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
 sector=int(disk['details']['logicalSectorBytes']);total=int(disk['capacity']['blockBytes'])//sector
 def edge():
  values=[]
  for start in [0,total-34]:values.append(subprocess.run(m.SSH+['dd if='+path+' bs='+str(sector)+' skip='+str(start)+' count=34'],capture_output=True,check=True,timeout=30).stdout)
  assert all(len(v)==34*sector for v in values)
  return hashlib.sha256(b''.join(values)).hexdigest()
 r['gptEdgeSHA256']=edge()
 for number in [0,127]:
  current=fs[number];target=current['mounts'][0];file=target+'/.qs-m5-unmount-retain-r1';link=file+'-hardlink'
  data='quickstart-unmount-128-retained-'+str(number+1)
  m.remote('set -eu\ntest ! -e '+shlex.quote(file)+'\ntest ! -e '+shlex.quote(link)+'\numask 027\nprintf %s '+shlex.quote(data)+' > '+shlex.quote(file)+'\nln '+shlex.quote(file)+' '+shlex.quote(link)+'\nsync')
  r['sentinels'].append({'fsId':current['id'],'uuid':current['identity']['uuid'],'mount':target,'file':file,'link':link,'sha256':m.remote('sha256sum '+shlex.quote(file)).split()[0],'stat':m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(file)).strip()});save()
 assert edge()==r['gptEdgeSHA256']
 assert m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')==r['configurationProof']
 r['status']='passed-owned-128-mounted-fixture-and-two-sentinels';save();print(json.dumps({'status':r['status'],'mounted':128,'sentinels':2,'layoutWrites':0}))
if __name__=='__main__':main()
