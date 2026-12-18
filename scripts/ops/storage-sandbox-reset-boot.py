#!/usr/bin/env python3
"""Read-only cold-boot fence for the new dedicated reset VM."""
import argparse,json,subprocess,time
from pathlib import Path
ROOT=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-reset-native-r1-20261201')
DMI='QS-M4-RESET-20261201'
# Exact observed serial, not a prefix match or invented long serial. QEMU's
# configured long NVMe serial was shortened by the actual device interface.
SERIAL='QS-M4-RESET-ROOT'
SSH=['ssh','-o','BatchMode=yes','-o','ConnectTimeout=3','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24672','root@127.0.0.1']
def main():
 global ROOT,SERIAL,DMI
 parser=argparse.ArgumentParser();parser.add_argument('--out',type=Path,required=True);parser.add_argument('--vm-round',type=int,choices=[1,2,3],required=True);parser.add_argument('--config-protection',action='store_true');parser.add_argument('--config-race',action='store_true');parser.add_argument('--partial-reset-test',action='store_true');parser.add_argument('--production-ui',action='store_true');parser.add_argument('--root-commit',action='store_true');parser.add_argument('--commit-revision',type=int,choices=[1,2],default=1);parser.add_argument('--root-commit-fault',choices=['base','clear']);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 ROOT=ROOT.parent/('m4-reset-native-r'+str(args.vm_round)+'-20261201')
 assert not args.config_race or args.config_protection
 assert not args.partial_reset_test or args.config_protection and not args.config_race
 if args.config_protection:
  ROOT=ROOT.parent/('m4-config-v4-r'+str(args.vm_round)+'-20261201');DMI='QS-M4-CONFIG-20261201';SERIAL='QS-M4-CONFIG-ROOT';SSH[SSH.index('-p')+1]='24872' if args.config_race else '24772'
 if args.partial_reset_test:ROOT=ROOT.parent/('m4-rf-r'+str(args.vm_round)+'-20261202');SSH[SSH.index('-p')+1]='24972'
 if args.production_ui:
  assert args.config_protection and not args.config_race and not args.partial_reset_test
  ROOT=ROOT.parent/('m4-c3-r'+str(args.vm_round)+'-20261202');SSH[SSH.index('-p')+1]={1:'25172',2:'25372',3:'25472'}[args.vm_round]
 if args.root_commit:
  assert not (args.config_protection or args.config_race or args.partial_reset_test or args.production_ui)
  assert args.commit_revision==1 or args.vm_round==3
  ROOT=ROOT.parent/(('m4-commit-v5b-r' if args.commit_revision==2 else 'm4-commit-v5-r')+str(args.vm_round)+'-20261202');DMI='QS-M4-COMMIT-20261201';SERIAL='QS-M4-COMMIT-ROOT';SSH[SSH.index('-p')+1]={1:'25572',2:'25672',3:'25772'}[args.vm_round]
 if args.root_commit_fault:
  assert args.root_commit and args.commit_revision==1
  ROOT=ROOT.parent/('m4-cf-'+args.root_commit_fault+'-r'+str(args.vm_round)+'-20261202');SSH[SSH.index('-p')+1]='26072' if args.root_commit_fault=='base' else '26172'
  assert (ROOT/'firmware-readback.json').is_file() and json.loads((ROOT/'firmware-readback.json').read_text()).get('testFirmwareOnly') is True
 assert (ROOT/('.qs-commit-fault-owned' if args.root_commit_fault else '.qs-commit-owned' if args.root_commit else '.qs-reset-owned')).read_text().strip()==('quickstart-root-commit-fault-v5-20261202' if args.root_commit_fault else 'quickstart-root-commit-v5-20261202' if args.root_commit else 'quickstart-root-reset-20261201')
 r={'status':'running','scope':'actual cold boot/no association only; no reset','checks':[]}
 def save():(out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n')
 def check(name,ok):
  if not ok:raise AssertionError(name)
  r['checks'].append(name);save()
 def run(cmd):
  p=subprocess.run(SSH+[cmd],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=30)
  if p.returncode:raise RuntimeError('fixed readback exit '+str(p.returncode)+': '+p.stderr[:200])
  return p.stdout.strip()
 try:
  start=time.monotonic()
  while True:
   p=subprocess.run(SSH+['cat /sys/class/dmi/id/product_serial'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=8)
   if p.returncode==0:break
   if 'Host key verification failed' in p.stderr:raise RuntimeError('host key mismatch; no trust override')
   if time.monotonic()-start>120:raise TimeoutError('SSH not ready')
   time.sleep(2)
  check('new dedicated VM DMI',p.stdout.strip()==DMI)
  r['bootId']=run('cat /proc/sys/kernel/random/boot_id');check('actual new boot',r['bootId'] not in ['55d915ce-7827-4d6e-ab0b-9630c20b3f8b','bc9395fd-18f2-4b83-8a4b-f853efda90ea'])
  audit=json.loads(run('/rom/usr/libexec/quickstart-storage-guard root-sandbox-audit'));expected=json.loads((ROOT/'firmware-readback.json').read_text())['firmwareId'];check('actual immutable firmware/kernel/dependencies audited',audit['firmwareId']==expected and audit['kernel']=='6.6.144');r['firmware']=audit
  check('immutable expected reset protocol manifest',json.loads(run('cat /rom/usr/share/quickstart/root-sandbox.json'))['version']==(5 if args.root_commit else 4 if args.config_protection else 3))
  check('new restore protocol executes from ROM',run('/rom/usr/libexec/quickstart-storage-guard root-sandbox-restore-version')=='quickstart-root-restore-copy-v1')
  check('no root association or restore intent',run('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent')=='absent')
  mounts=run('cat /proc/self/mountinfo');root=[l for l in mounts.splitlines() if l.split()[4]=='/'];check('actual base root with no external root',len(root)==1 and 'upperdir=/overlay/upper,' in root[0] and not any(l.split()[4]=='/ext_overlay' for l in mounts.splitlines()))
  check('base EXT4 UUID retained','UUID="aeff47af-c4e3-43a2-a78b-92f13cfe5655"' in run('block info /dev/sda3'))
  disks=json.loads(run('lsblk -J -b -o NAME,SIZE,SERIAL,FSTYPE,UUID /dev/nvme0n1'))['blockdevices'];r['observedRootSerial']=run('cat /sys/class/block/nvme0n1/device/serial')
  # This shorter NVMe identifier is padded to 20 bytes by the real interface.
  # Bind the exact observed raw field; sysfs readback above is strip-normalized.
  expected_lsblk_serial=SERIAL+(' '*(20-len(SERIAL)))
  r['observedLsblkSerial']=disks[0].get('serial') if len(disks)==1 else None
  check('exact actual target remains blank',len(disks)==1 and disks[0]['serial']==expected_lsblk_serial and r['observedRootSerial']==SERIAL and disks[0]['size']==8589934592 and not disks[0].get('fstype') and not disks[0].get('uuid') and not disks[0].get('children'))
  before=run('sha256sum /etc/config/fstab /etc/config/dockerd')
  check('no-association prepare returns 10',run('/rom/usr/libexec/quickstart-storage-guard root-sandbox-prepare; qs_status=$?; test "$qs_status" = 10 && echo no-association')=='no-association')
  check('probe preserves configs and no association',run('sha256sum /etc/config/fstab /etc/config/dockerd')==before and run('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent')=='absent')
  if args.root_commit:
   generation=json.loads(run('cat /overlay/upper/etc/quickstart/storage/root-base-generation.json'));check('v5 initial base generation retained from owned artifact',generation==json.loads((ROOT/'firmware-readback.json').read_text())['initialGeneration']);r['initialGeneration']=generation
  r['status']='passed-cold-boot-no-association';r['seconds']=round(time.monotonic()-start,2);save()
 except Exception as e:r['status']='failed';r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'bootId':r.get('bootId')}))
if __name__=='__main__':main()
