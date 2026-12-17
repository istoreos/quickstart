#!/usr/bin/env python3
"""Verify the partition-FD variant on a separately owned Loop image."""
import pathlib,os
# Share the signed-protocol helpers, never its main device workflow.
helpers=pathlib.Path('scripts/ops/storage-uuid-mount-live.py').read_text().split('try:\n # No supplied pathname')[0]
exec(compile(helpers,'storage-uuid-mount-live-helpers','exec'))
root_loop=None
try:
 root_loop=remote('test ! -e '+q(image)+' && dd if=/dev/zero of='+q(image)+' bs=1M count=64 2>/dev/null && losetup -f --show '+q(image));owned(root_loop,image)
 remote('parted -s '+q(root_loop)+' mklabel gpt mkpart primary ext4 1MiB 63MiB')
 loop=root_loop+'p1'
 for _ in range(40):
  if remote('test -b '+q(loop)+' && echo yes || true')=='yes':break
  time.sleep(.2)
 assert remote('test -b '+q(loop)+' && echo yes')=='yes'
 owned(root_loop,image);remote('mkfs.ext4 -q -F -U '+q(fs_uuid)+' -L QS_UUID_PART '+q(loop))
 def source():
  s=inventory();f=next(r for r in s['resources'] if r['kind']=='filesystem' and r['identity'].get('uuid')==fs_uuid and r['currentPath']==loop)
  b=next(r for r in s['resources'] if r['id']==f['parents'][0]);parent=next(r for r in s['resources'] if r['id']==b['parents'][0])
  assert b['kind']=='partition' and not b['identity']['reliable'] and parent['currentPath']==root_loop and parent['details']['diskSequence']
  return b,f
 def tables():return [remote('dd if='+q(root_loop)+' bs=512 count=2048 2>/dev/null | sha256sum').split()[0],remote('dd if='+q(root_loop)+' bs=512 skip=129024 count=2048 2>/dev/null | sha256sum').split()[0]]
 before=tables();report["gptBefore"]=before;b,f=source();report['initial']={'block':b,'filesystem':f};report['device']=loop
 apply_plan(preview('mount-existing-ext4'),'mount');remote('printf '+q('sentinel-'+case)+' > '+q(mount+'/sentinel.txt')+'; sync');sentinel=remote('sha256sum '+q(mount+'/sentinel.txt')).split()[0];config=fstab()
 apply_plan(preview('unmount'),'unmount');assert not mounted() and tables()==before and fstab()==config
 apply_plan(preview('mount-existing-ext4'),'remount');assert remote('sha256sum '+q(mount+'/sentinel.txt')).split()[0]==sentinel
 apply_plan(preview('unmount'),'final-unmount');assert tables()==before
 report['checks']=['partition FD validates parent diskseq and native UUID','mount/unmount/remount preserve file hash and exact fstab bytes','primary and backup GPT byte regions unchanged']
 report['gptBeforeAndAfter']=before
 clean_config();detach(root_loop,image);remote('rm -f '+q(image)+'; rmdir '+q(mount));report['status']='passed';report['cleanup']='owned partition, Loop, image, UUID config and directory removed'
except Exception as e:report['status']='failed';report['failure']=str(e);raise
finally:
 (out/'review.json').write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n');print(json.dumps({'status':report['status'],'checks':len(report['checks'])}))
