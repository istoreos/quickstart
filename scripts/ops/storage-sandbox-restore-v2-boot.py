#!/usr/bin/env python3
"""Read-only cold-boot fence for the new dedicated v2 VM."""
import argparse,json,subprocess,time
from pathlib import Path
ROOT=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-restore-v2-20261201')
DMI='QS-M4-RESTORE-V2-20261201'
# Exact observed serial, not a prefix match or invented long serial. QEMU's
# configured long NVMe serial was shortened by the actual device interface.
SERIAL='QS-M4-RESTORE-V2-ROO'
SSH=['ssh','-o','BatchMode=yes','-o','ConnectTimeout=3','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24372','root@127.0.0.1']
def main():
 global ROOT,SERIAL,DMI
 parser=argparse.ArgumentParser();parser.add_argument('--out',type=Path,required=True);parser.add_argument('--lab',choices=['restore-v2','interrupt','maintenance'],default='restore-v2');parser.add_argument('--artifact-round',type=int,choices=[1,2,3],default=2);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 if args.lab=='maintenance':
  ROOT=ROOT.parent/('m4-maintenance-r'+str(args.artifact_round)+'-20261201');SERIAL='QS-M4-MAINT-ROOT';DMI='QS-M4-MAINT-20261201';SSH[SSH.index('-p')+1]='24572'
  assert (ROOT/'.qs-maintenance-owned').read_text().strip()=='quickstart-root-maintenance-20261201'
 if args.lab=='interrupt':
  ROOT=ROOT.parent/('m4-interrupt-20261201' if args.artifact_round==1 else 'm4-interrupt-r'+str(args.artifact_round)+'-20261201');SERIAL='QS-M4-INTERRUPT-ROOT';DMI='QS-M4-INTERRUPT-20261201';SSH[SSH.index('-p')+1]='24472'
  assert (ROOT/'.qs-firmware-owned').read_text().strip()=='quickstart-root-interrupt-20261201'
 r={'status':'running','scope':'actual cold boot/no association only; no root restore','checks':[]}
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
  check('immutable version-2 manifest',json.loads(run('cat /rom/usr/share/quickstart/root-sandbox.json'))['version']==2)
  check('new restore protocol executes from ROM',run('/rom/usr/libexec/quickstart-storage-guard root-sandbox-restore-version')=='quickstart-root-restore-copy-v1')
  check('no root association or restore intent',run('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent')=='absent')
  mounts=run('cat /proc/self/mountinfo');root=[l for l in mounts.splitlines() if l.split()[4]=='/'];check('actual base root with no external root',len(root)==1 and 'upperdir=/overlay/upper,' in root[0] and not any(l.split()[4]=='/ext_overlay' for l in mounts.splitlines()))
  check('base EXT4 UUID retained','UUID="aeff47af-c4e3-43a2-a78b-92f13cfe5655"' in run('block info /dev/sda3'))
  disks=json.loads(run('lsblk -J -b -o NAME,SIZE,SERIAL,FSTYPE,UUID /dev/nvme0n1'))['blockdevices'];r['observedRootSerial']=run('cat /sys/class/block/nvme0n1/device/serial')
  # This shorter NVMe identifier is padded to 20 bytes by the real interface.
  # Bind the exact observed raw field; sysfs readback above is strip-normalized.
  expected_lsblk_serial=SERIAL+'    ' if args.lab=='maintenance' else SERIAL
  r['observedLsblkSerial']=disks[0].get('serial') if len(disks)==1 else None
  check('exact actual target remains blank',len(disks)==1 and disks[0]['serial']==expected_lsblk_serial and r['observedRootSerial']==SERIAL and disks[0]['size']==8589934592 and not disks[0].get('fstype') and not disks[0].get('uuid') and not disks[0].get('children'))
  before=run('sha256sum /etc/config/fstab /etc/config/dockerd')
  check('no-association prepare returns 10',run('/rom/usr/libexec/quickstart-storage-guard root-sandbox-prepare; qs_status=$?; test "$qs_status" = 10 && echo no-association')=='no-association')
  check('probe preserves configs and no association',run('sha256sum /etc/config/fstab /etc/config/dockerd')==before and run('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent')=='absent')
  r['status']='passed-cold-boot-no-association';r['seconds']=round(time.monotonic()-start,2);save()
 except Exception as e:r['status']='failed';r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'checks':len(r['checks']),'bootId':r.get('bootId')}))
if __name__=='__main__':main()
