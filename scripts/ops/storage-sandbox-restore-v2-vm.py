#!/usr/bin/env python3
"""Start only a new v2 lab VM on SSD; no existing VM/image is replaced."""
from pathlib import Path
import hashlib,json,subprocess,os
ROOT=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-restore-v2-20261201')
def run(cmd):return subprocess.check_output(cmd,text=True).strip()
def sha(path):
 h=hashlib.sha256()
 with path.open("rb") as f:
  for b in iter(lambda:f.read(4*1024*1024),b""):h.update(b)
 return h.hexdigest()
def main():
 assert ROOT.is_dir() and not ROOT.is_symlink() and ROOT.stat().st_mode&0o777==0o700
 assert (ROOT/'.qs-firmware-owned').read_text().strip()=='quickstart-root-restore-v2-20261201'
 evidence=json.loads((ROOT/'firmware-readback.json').read_text());assert evidence['status']=='passed-offline-artifact-only'
 assert not (ROOT/'qemu.pid').exists() and not (ROOT/'base.qcow2').exists() and not (ROOT/'nvme.qcow2').exists()
 for port in ['24372','24380']:assert not run(['ss','-H','-ltn','sport = :'+port])
 image=ROOT/'base-v2.raw';assert image.is_file() and not image.is_symlink()
 image.chmod(0o400)
 baseSHA=sha(image)
 run(['qemu-img','create','-f','qcow2','-F','raw','-b',str(image),str(ROOT/'base.qcow2')])
 run(['qemu-img','create','-f','qcow2',str(ROOT/'nvme.qcow2'),'8G'])
 kernel=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m4-restore-local-20261201/vmlinuz');assert kernel.is_file() and not kernel.is_symlink()
 dest=ROOT/'vmlinuz'
 with dest.open('xb') as f:f.write(kernel.read_bytes());f.flush();os.fsync(f.fileno())
 dest.chmod(0o400)
 cmd=['sudo','-n','qemu-system-x86_64','-enable-kvm','-m','512','-smp','2','-name','quickstart-m4-root-restore-v2','-smbios','type=1,serial=QS-M4-RESTORE-V2-20261201','-pidfile',str(ROOT/'qemu.pid'),'-kernel',str(dest),'-append','root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd','-drive','file='+str(ROOT/'base.qcow2')+',if=none,id=base,format=qcow2','-device','ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4-RESTORE-V2-BASE-20261201','-drive','file='+str(ROOT/'nvme.qcow2')+',if=none,id=root-target,format=qcow2','-device','nvme,drive=root-target,serial=QS-M4-RESTORE-V2-ROOT-20261201','-netdev','user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:24372-:22,hostfwd=tcp:127.0.0.1:24380-:80','-device','e1000,netdev=net0,mac=52:54:00:3d:0a:08','-chardev','socket,id=serial,path='+str(ROOT/'serial.sock')+',server=on,wait=off,logfile='+str(ROOT/'serial-private.log')+',logappend=on','-serial','chardev:serial','-display','none','-monitor','none','-daemonize']
 run(cmd)
 pid=int(run(['sudo','-n','cat',str(ROOT/'qemu.pid')]))
 exe=run(['sudo','-n','readlink','/proc/'+str(pid)+'/exe']);assert exe.endswith('/qemu-system-x86_64')
 fds=run(['sudo','-n','ls','-l','/proc/'+str(pid)+'/fd']);assert str(ROOT/'base.qcow2') in fds and str(ROOT/'nvme.qcow2') in fds
 report={'status':'started-awaiting-guest-readback','scope':'new owned VM only','pid':pid,'dmi':'QS-M4-RESTORE-V2-20261201','requestedRootSourceSerial':'QS-M4-RESTORE-V2-ROOT-20261201','sshPort':24372,'webPort':24380,'firmwareId':evidence['firmwareId'],'baseArtifactSHA256':baseSHA,'kernelSHA256':hashlib.sha256(dest.read_bytes()).hexdigest(),'parentsReadOnly':True,'qemuFDsChecked':True}
 (ROOT/'started.json').write_text(json.dumps(report,indent=2)+'\n');print(json.dumps(report))
if __name__=='__main__':main()
