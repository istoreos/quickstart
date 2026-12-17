#!/usr/bin/env python3
"""Exactly one production enable submission in the fresh v2 VM; no retries."""
import argparse,hashlib,importlib.util,json,time,os
from pathlib import Path

def main():
 parser=argparse.ArgumentParser();parser.add_argument('--private-helper',required=True);parser.add_argument('--out',type=Path,required=True);parser.add_argument('--fixture',type=Path,default=Path('docs/product/storage-production-20261130/M4/points/restore-v2-raw-prepare-r1/fixture.json'));parser.add_argument('--lab',choices=['restore-v2','interrupt','maintenance','reset','config','partial','c3','commit'],default='restore-v2');parser.add_argument('--attempt',type=int,choices=[1,2,3],default=1);parser.add_argument('--fixture-tag',choices=['base-fault','clear-fault']);parser.add_argument('--candidate',type=Path);args=parser.parse_args();out=args.out;out.mkdir(exist_ok=False)
 spec=importlib.util.spec_from_file_location('private',args.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 fixture=json.loads(args.fixture.read_text());boot=fixture['boot']
 assert not args.fixture_tag or args.lab=='commit'
 assert fixture.get('fixtureTag')==args.fixture_tag
 if args.fixture_tag:
  ssh_port,http_port=(26072,26080) if args.fixture_tag=='base-fault' else (26172,26180)
  assert m.SSH[m.SSH.index('-p')+1]==str(ssh_port) and 'http://127.0.0.1:'+str(http_port)+'/' in Path(args.private_helper).read_text()
  assert m.remote('grep -Fq qs_interrupt_commit_fixture /rom/usr/sbin/mount_root && echo test-firmware').strip()=='test-firmware'
 assert fixture.get('status')=='passed' and fixture.get('rootResourceId') and fixture.get('rootVolumeId'),'raw fixture not finished; no enable work started'
 dmi='QS-M4-INTERRUPT-20261201' if args.lab=='interrupt' else 'QS-M4-RESTORE-V2-20261201';serial='QS-M4-INTERRUPT-ROOT' if args.lab=='interrupt' else 'QS-M4-RESTORE-V2-ROO'
 if args.lab=='maintenance':dmi,serial='QS-M4-MAINT-20261201','QS-M4-MAINT-ROOT'
 if args.lab=='reset':dmi,serial='QS-M4-RESET-20261201','QS-M4-RESET-ROOT'
 if args.lab in ['config','partial','c3','commit']:dmi,serial='QS-M4-CONFIG-20261201','QS-M4-CONFIG-ROOT'
 if args.lab=='commit':dmi,serial='QS-M4-COMMIT-20261201','QS-M4-COMMIT-ROOT'
 assert m.remote('cat /sys/class/dmi/id/product_serial').strip()==dmi
 assert m.remote('cat /proc/sys/kernel/random/boot_id').strip()==boot
 assert m.remote('cat /sys/class/block/nvme0n1/device/serial').strip()==serial
 if args.lab in ['maintenance','reset','config','partial','c3','commit']:
  candidate_file='docs/product/storage-production-20261130/M4/maintenance/candidate-artifacts-r1.json' if args.lab=='maintenance' else 'docs/product/storage-production-20261130/M4/maintenance-reset/c2/candidate-artifacts-r2.json'
  if args.lab in ['reset','config','partial','c3','commit'] and args.candidate:candidate_file=args.candidate
  candidate=json.loads(Path(candidate_file).read_text())
  assert [line.split()[0] for line in m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js').splitlines()]==[candidate['backendSHA256'],candidate['guardSHA256'],candidate['indexSHA256']],'candidate not fully deployed; no enable work'
 assert m.remote('if test ! -e /root/qs-f3-v2-anchor; then printf %s f3-v2-anchor-preserved > /root/qs-f3-v2-anchor && chmod 640 /root/qs-f3-v2-anchor; fi; test ! -L /root/qs-f3-v2-anchor && test "$(stat -c %a:%u:%g /root/qs-f3-v2-anchor)" = 640:0:0 && sha256sum /root/qs-f3-v2-anchor').split()[0]==hashlib.sha256(b'f3-v2-anchor-preserved').hexdigest()
 preview=m.api('sandbox/plans/',{'kind':'enable','resourceId':fixture['rootResourceId']});p=preview['plan']['request']['parameters']
 assert preview['resourceId']==fixture['rootResourceId'] and preview['kind']=='enable' and preview['willFormat'] and p['allowFormat'] and p['beforeBootId']==boot and p['pool']['source']['key']=='serial:'+serial and p['volume']['id']==fixture['rootVolumeId'] and p['volume']['purpose']=='generic' and p['volume']['initialization']=='raw'
 key='f3h-root-enable-20261201-r'+str(args.attempt) if args.lab=='interrupt' else 'f3v2-root-enable-20261201-r1'
 if args.lab=='maintenance':key='f4a-root-enable-20261201-r'+str(args.attempt)
 if args.lab=='reset':key='f4c-root-enable-20261201-r'+str(args.attempt)
 if args.lab=='config':key='f4c-config-root-enable-20261201-r'+str(args.attempt)
 if args.lab=='partial':key='f4c-partial-root-enable-20261202-r'+str(args.attempt)
 if args.lab=='c3':key='f4c-c3-root-enable-20261202-r'+str(args.attempt)
 if args.lab=='commit':key='f4d-commit-root-enable-20261202-r'+str(args.attempt)
 if args.fixture_tag:key='f4d-commit-'+args.fixture_tag+'-root-enable-20261202-r'+str(args.attempt)
 expected=hashlib.sha256(json.dumps(key,separators=(',',':')).encode()).hexdigest()
 assert m.api('task-by-key/?key='+key)['state']=='not-found'
 r={'status':'submission-pending','key':key,'expectedTaskId':expected,'beforeBootId':boot,'rootVolume':p['volume'],'pool':p['pool'],'firmwareId':p['firmwareId'],'anchorSHA256':hashlib.sha256(b'f3-v2-anchor-preserved').hexdigest(),'applyCount':0,'scope':'fresh v2 actual enable only; not restore'}
 save=lambda:(out/'review.json').write_text(json.dumps(r,ensure_ascii=False,indent=2)+'\n');save()
 private=Path(('/tmp/qs-f3h-root-enable-plan-private.json' if args.attempt==1 else '/tmp/qs-f3h-root-enable-r'+str(args.attempt)+'-plan-private.json') if args.lab=='interrupt' else '/tmp/qs-v2-root-enable-plan-private.json')
 if args.lab=='maintenance':private=Path('/tmp/qs-f4a-root-enable-r'+str(args.attempt)+'-plan-private.json')
 if args.lab=='reset':private=Path('/tmp/qs-f4c-root-enable-r'+str(args.attempt)+'-plan-private.json')
 if args.lab=='reset':r['scope']='fresh v3 actual enable only; not reset'
 if args.lab=='config':private=Path('/tmp/qs-f4c-config-root-enable-r'+str(args.attempt)+'-plan-private.json');r['scope']='fresh v4 actual enable only; not reset'
 if args.lab=='partial':private=Path('/tmp/qs-f4c-partial-root-enable-r'+str(args.attempt)+'-plan-private.json');r['scope']='fresh v4 test-firmware enable only; not reset'
 if args.lab=='c3':private=Path('/tmp/qs-f4c-c3-root-enable-r'+str(args.attempt)+'-plan-private.json');r['scope']='fresh C3 normal v4 actual enable only; not reset'
 if args.lab=='commit':private=Path('/tmp/qs-f4d-commit-root-enable-r'+str(args.attempt)+'-plan-private.json');r['scope']='fresh v5 actual enable only; not base commit'
 if args.fixture_tag:private=Path('/tmp/qs-f4d-commit-'+args.fixture_tag+'-root-enable-r'+str(args.attempt)+'-plan-private.json');r['fixtureTag']=args.fixture_tag;r['scope']='new test-firmware actual root enable only; no commit injection yet'
 fd=os.open(private,os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o600)
 with os.fdopen(fd,'w') as f:json.dump(preview,f,ensure_ascii=False);f.flush();os.fsync(f.fileno())
 # Receipt is durable locally before the one apply. A missing response never
 # re-enters this function; only task-by-key/SSH readback may continue it.
 r['applyCount']=1;r['status']='acceptance-unknown';save()
 try:
  task=m.api('sandbox/apply/',{'plan':preview['plan'],'idempotencyKey':key,'confirmation':preview['confirmation'],'acknowledged':True});assert task['id']==expected;r['taskId']=task['id'];r['acceptedState']=task['state'];r['status']='accepted-awaiting-actual-new-boot';save()
 except Exception as e:r['error']=str(e);save();raise
 print(json.dumps({'status':r['status'],'taskId':r['taskId'],'applyCount':1}))
if __name__=='__main__':main()
