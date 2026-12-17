#!/usr/bin/env python3
"""Read-only file/volume proof AFTER product unmount; never restore RW mounts."""
import argparse,importlib.util,json,re,shlex
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 for key in ['private-helper','fixture','out']:p.add_argument('--'+key,type=Path,required=True)
 p.add_argument('--label',choices=['batch','ui'],required=True);p.add_argument('--expected-control',type=Path);a=p.parse_args();f=json.loads(a.fixture.read_text())
 assert f['status']=='passed-new-owned-mounted-mbr-fixture-only' and f['sshPort'] in [27072,27172,27272]
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(f['sshPort']) and m.remote('cat /proc/sys/kernel/random/boot_id').strip()==f['bootId']
 disk=next(x['disk'] for x in f['sourceDisks'] if x['label']==a.label);items=[x for x in f['fixtureFilesystems'] if x['diskId']==disk['id']];assert len(items)==2
 s=m.api('inventory/?refresh=1');assert next(x for x in s['resources'] if x['id']==disk['id'])['identity']==disk['identity']
 for item in items:
  assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+p[1-2]',item['path'])
  part=next(x for x in s['resources'] if x['id']==item['partId']);fs=next(x for x in s['resources'] if x['id']==item['fsId']);assert part['identity']['uuid']==item['partUUID'] and fs['identity']['uuid'].lower()==item['uuid'].lower() and not fs['mounts'] and not part['mounts']
 a.out.mkdir(exist_ok=False);r={'status':'checking-readonly-retention','label':a.label,'storageApplyCount':0,'formatCount':0,'fsckCount':0,'checks':[],'volumes':[]}
 def save():(a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 control=m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json').strip();expected=json.loads(a.expected_control.read_text())['configurationProof'] if a.expected_control else f['configurationProof'];assert control==expected.strip();r['beforeConfiguration']=control;save()
 for item in items:
  assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',f['bootId']]
  rawBefore=m.remote('sha256sum '+item['path']).split()[0];probe='/mnt/qs-m5-mbr-ro-'+a.label+'-'+str(item['number']);options='ro,noload,noatime' if item['filesystem']=='ext4' else 'ro,noatime'
  m.remote('set -eu\ntest ! -e '+probe+'\nmkdir '+probe+'\nmount -t '+item['filesystem']+' -o '+options+' '+item['path']+' '+probe)
  file=probe+'/'+Path(item['file']).name
  assert m.remote('sha256sum '+shlex.quote(file)).split()[0]==item['sha256']
  if item.get('link'):
   assert m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(file)).strip()==item['stat']
   assert m.remote('stat -c %i:%h:%a:%u:%g '+shlex.quote(probe+'/'+Path(item['link']).name)).strip()==item['stat']
  m.remote('set -eu\numount '+probe+'\nrmdir '+probe)
  rawAfter=m.remote('sha256sum '+item['path']).split()[0];assert rawBefore==rawAfter
  r['volumes'].append({'partId':item['partId'],'uuid':item['uuid'],'fileSHA256':item['sha256'],'rawFilesystemSHA256Before':rawBefore,'rawFilesystemSHA256After':rawAfter,'readOnlyMountOptions':options});r['checks'].append('original '+item['filesystem']+' file'+(' and hardlink/inode/mode/owner' if item.get('link') else '')+' retained; full raw filesystem bytes unchanged by readonly probe');save()
 s=m.api('inventory/?refresh=1')
 assert all(not next(x for x in s['resources'] if x['id']==item['fsId'])['mounts'] for item in items)
 assert m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json').strip()==control
 r['checks'].append('all selected filesystems returned to unmounted; complete configuration unchanged');r['status']='passed-readonly-original-MBR-files-and-volume-bytes';save();print(json.dumps({'status':r['status'],'checks':len(r['checks']),'label':a.label}))
if __name__=='__main__':main()
