#!/usr/bin/env python3
"""Request exactly one native-owner restore/reboot on the fixed v2 COW VM."""
import argparse,hashlib,importlib.util,json,shlex,subprocess
from pathlib import Path

def main():
 parser=argparse.ArgumentParser();parser.add_argument('--private-helper',required=True);parser.add_argument('--out',type=Path,required=True);parser.add_argument('--continue-from',type=Path);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 spec=importlib.util.spec_from_file_location('private',args.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 prepared=json.loads(Path('docs/product/storage-production-20261130/M4/points/restore-v2-points-r2/review.json').read_text());assert prepared['status']=='passed-two-production-points-and-peer'
 assert m.remote('cat /sys/class/dmi/id/product_serial').strip()=='QS-M4-RESTORE-V2-20261201'
 assert m.remote('cat /proc/sys/kernel/random/boot_id').strip()==prepared['bootId']
 prior=json.loads((args.continue_from/'review.json').read_text()) if args.continue_from else None
 if prior:assert prior['status']=='failed-before-acceptance' and prior['originalTaskAbsent'] and prior['restoreIntentAbsent'] and prior['bootAndVersionUnchanged'] and prior['pointJournalUnchanged']
 roundName='r2' if prior else 'r1'
 root=json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'));assert root==prepared['root']
 assert m.remote('cat /root/qs-f3-v2-version').strip()=='version-c'
 assert m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent').strip()=='absent'
 assert m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json').split()[0]==prepared['pointJournalSHA256']
 binary=Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/bin/m4/root-restore-v2-r2.test' if prior else '/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/bin/m4/root-restore-v2.test');sha=hashlib.sha256(binary.read_bytes()).hexdigest()
 remoteDir='/tmp/qs-f3-v2-native-'+roundName
 m.remote('test ! -e '+remoteDir+' && mkdir -m 700 '+remoteDir)
 subprocess.run(['scp','-o','BatchMode=yes','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-P','24372',str(binary),'root@127.0.0.1:'+remoteDir+'/restore.test'],check=True,stdout=subprocess.DEVNULL)
 assert m.remote('chmod 700 '+remoteDir+'/restore.test && sha256sum '+remoteDir+'/restore.test').split()[0]==sha
 key='native-root-restore-v2-20261201-r1';taskId=hashlib.sha256(json.dumps(key,separators=(',',':')).encode()).hexdigest()
 r={'status':'launching','scope':'native owner/real reboot; public restore HTTP still disabled','beforeBootId':prepared['bootId'],'taskId':taskId,'key':key,'pointId':prepared['pointA']['id'],'binarySHA256':sha,'root':root,'pointJournalBeforeSHA256':prepared['pointJournalSHA256'],'invocations':1}
 save=lambda:(out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n');save()
 command='QS_NATIVE_ROOT_RESTORE=new-v2-root-20261201-r1 QS_NATIVE_ROOT_RESTORE_POINT='+shlex.quote(r['pointId'])+' '+remoteDir+'/restore.test -test.run '+shlex.quote('^TestNativeRootRestoreTask$')+' -test.v'
 # Even SSH loss can follow real acceptance/reboot; only original-task and boot
 # observation may continue from here, never another invocation.
 with (out/'native-launch.log').open('w') as f:completed=subprocess.run(m.SSH+[command],stdout=f,stderr=subprocess.STDOUT,timeout=180)
 r['launchExitCode']=completed.returncode;r['status']='awaiting-original-task-and-boot-readback';save();print(json.dumps({'status':r['status'],'taskId':taskId,'launchExitCode':completed.returncode}))
if __name__=='__main__':main()
