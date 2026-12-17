#!/usr/bin/env python3
"""Independent READ ONLY GPT/EXT4/config/task readback after one MBR UI apply."""
import argparse,hashlib,importlib.util,json,re,struct,subprocess,uuid,zlib
from pathlib import Path

def main():
 p=argparse.ArgumentParser(description=__doc__)
 for key in ['private-helper','fixture','browser','out']:p.add_argument('--'+key,type=Path,required=True)
 p.add_argument('--prior-result',type=Path);a=p.parse_args();f,b=[json.loads(x.read_text()) for x in [a.fixture,a.browser]]
 assert f['status']=='passed-new-owned-mounted-mbr-fixture-only' and b['status']=='passed-scoped-native-MBR-production-A' and b['layoutApplyCount']==1 and b['unmountApplyCount']==1 and b['otherWriteCount']==0
 source=next(x for x in f['sourceDisks'] if x['label']==b['label']);disk=source['disk'];old=[x for x in f['fixtureFilesystems'] if x['diskId']==disk['id']]
 spec=importlib.util.spec_from_file_location('private',a.private_helper);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 assert m.SSH[m.SSH.index('-p')+1]==str(f['sshPort']) and m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()==['QS-M5-GPT-20261202',f['bootId']]
 assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+',disk['currentPath'])
 a.out.mkdir(exist_ok=False);r={'status':'checking-independent-native-result','label':b['label'],'bootId':f['bootId'],'diskId':disk['id'],'storageApplyCount':0,'rebootCount':0,'checks':[],'tasks':[]}
 def save():(a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
 def check(name,ok):assert ok,name;r['checks'].append(name);save()
 s=m.api('inventory/?refresh=1');actual=next(x for x in s['resources'] if x['id']==disk['id'])
 check('same reliable physical source now reports actual GPT',actual['identity']==disk['identity'] and actual['partitionTable']=='gpt' and not actual['protected'])
 sector=int(disk['details']['logicalSectorBytes']);total=int(disk['capacity']['blockBytes'])//sector
 def read(lba,count):
  assert 0<=lba<total and 0<count<=1024 and count<=total-lba
  raw=subprocess.run(m.SSH+['dd if='+disk['currentPath']+' bs='+str(sector)+' skip='+str(lba)+' count='+str(count)],capture_output=True,check=True,timeout=30).stdout
  assert len(raw)==count*sector;return raw
 protective=read(0,1);check('raw MBR is protective GPT only',protective[510:512]==b'\x55\xaa' and sum(protective[450+16*i]==0xee for i in range(4))==1 and all(protective[450+16*i] in [0,0xee] for i in range(4)))
 headers=[read(1,1),read(total-1,1)];arrays=[]
 for i,h in enumerate(headers):
  assert h[:8]==b'EFI PART';size,crc=struct.unpack_from('<II',h,12);assert 92<=size<=sector
  clean=bytearray(h[:size]);clean[16:20]=b'\0'*4;assert zlib.crc32(clean)==crc
  assert struct.unpack_from('<QQ',h,24)==((1,total-1) if i==0 else (total-1,1))
  entry_lba,count,stride,entry_crc=struct.unpack_from('<QIII',h,72);assert count==128 and stride==128
  entries=read(entry_lba,(count*stride+sector-1)//sector)[:count*stride];assert zlib.crc32(entries)==entry_crc;arrays.append(entries)
 check('independent primary backup GPT headers and entry CRCs agree',arrays[0]==arrays[1] and headers[0][56:72]==headers[1][56:72])
 expected={int(x['path'].rsplit('p',1)[1]):x for x in b['filesystems']};seen=[]
 for i in range(128):
  raw=arrays[0][i*128:(i+1)*128]
  if raw[:16]==bytes(16):continue
  part=expected[i+1];start,end=struct.unpack_from('<QQ',raw,32);partuuid=str(uuid.UUID(bytes_le=raw[16:32]));name=raw[56:128].decode('utf-16le').split('\0',1)[0]
  assert partuuid.lower()==part['partUUID'].lower() and start==int(part['extent']['startSector']) and end-start+1==int(part['extent']['lengthSectors']) and (end-start+1)*sector==int(part['bytes']) and name==part['name']
  assert start>=4*1048576//sector and end<total-4*1048576//sector and start*sector%(4*1048576)==0 and int(part['bytes'])%(4*1048576)==0
  assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+p[0-9]+',part['path'])
  sb=subprocess.run(m.SSH+['dd if='+part['path']+' bs=1024 skip=1 count=1'],capture_output=True,check=True,timeout=30).stdout
  assert len(sb)==1024 and sb[0x38:0x3a]==b'\x53\xef' and str(uuid.UUID(bytes=sb[0x68:0x78])).lower()==part['uuid'].lower()
  fs=next(x for x in s['resources'] if x['id']==part['fsId']);assert fs['filesystem']=='ext4' and fs['identity']['uuid']==part['uuid'] and not fs['mounts']
  seen.append((start,end))
 check('all expected native ranges names PARTUUIDs and raw EXT4 UUIDs match and remain unmounted',len(seen)==len(expected) and all(seen[i-1][1]<seen[i][0] for i in range(1,len(seen))))
 for item in old:
  assert re.fullmatch('qs_m5_mbr_(batch|ui)_[12]',item['section']);prefix='fstab.'+item['section']
  values=m.remote('\n'.join('uci -q get '+prefix+'.'+key for key in ['uuid','fstype','enabled','target','options','fixture_note'])).splitlines()
  assert values==[item['uuid'],item['filesystem'],'0',item['mount'],'rw,noatime','retain-original-directory-and-options']
 check('old UUID disable retains real fstype manual directory options and custom fields',True)
 for item in b['filesystems']:
  section='quickstart_storage_'+item['uuid'].lower().replace('-','');values=m.remote('\n'.join('uci -q get fstab.'+section+'.'+key for key in ['uuid','fstype','enabled','target'])).splitlines()
  assert values[:3]==[item['uuid'],'ext4','0'] and values[3].startswith('/mnt/')
 check('every new UUID has an actual disabled EXT4 policy with backend-selected mount directory',True)
 for receipt in b['submissions']:
  found=m.api('task-by-key/?key='+receipt['key']);task=found['task'];assert found['state']=='found' and task['id']==receipt['taskId'] and task['state']=='succeeded'
  taskid=task['id'];assert re.fullmatch('[a-f0-9]{64}',taskid);store='/overlay/upper/etc/quickstart/storage/tasks/'+taskid+'.json';size=int(m.remote('stat -c %s '+store).strip());sha=m.remote('sha256sum '+store).split()[0]
  assert size<512*1024 and len(task['steps'])<512 and receipt['bytes']<512*1024
  if receipt['kind']=='layout':assert sum(step.get('commandsSucceeded',0) for step in task['steps'] if step['name']=='应用已确认MBR清空及GPT重建')==3
  r['tasks'].append({'kind':receipt['kind'],'id':taskid,'state':task['state'],'bytes':size,'sha256':sha,'journalRecords':len(task['steps']),'applyBytes':receipt['bytes']})
 check('original keys resolve succeeded bounded durable tasks with two MBR deletes then one GPT effect',True)
 control=m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json').strip();check('configuration matches browser outcome and Docker registry generation remain unchanged',control==b['configurationProof'] and control.splitlines()[1:]==b['beforeConfiguration'].splitlines()[1:])
 check('no root sandbox association introduced',m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip()=='absent')
 if a.prior_result:
  prior=json.loads(a.prior_result.read_text());assert prior['status']=='passed-independent-native-MBR-GPT-EXT4-readback'
  for fs in prior['filesystems']:
   current=next(x for x in s['resources'] if x['id']==fs['fsId']);assert current['identity']['uuid']==fs['uuid']
  for task in prior['tasks']:assert m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'+task['id']+'.json').split()[0]==task['sha256']
  check('previous disk result UUIDs and original task bytes untouched',True)
 else:
  for item in f['fixtureFilesystems']:
   if item['diskId']==disk['id']:continue
   current=next(x for x in s['resources'] if x['id']==item['fsId']);assert current['identity']['uuid']==item['uuid'] and current['mounts']==[item['mount']]
   assert m.remote('sha256sum '+shlex_quote(item['file'])).split()[0]==item['sha256']
  check('other original MBR disk files UUIDs and mounted directories preserved',True)
 r.update(status='passed-independent-native-MBR-GPT-EXT4-readback',configurationProof=control,filesystems=b['filesystems'],gptEntriesSHA256=hashlib.sha256(arrays[0]).hexdigest());save();print(json.dumps({'status':r['status'],'checks':len(r['checks']),'label':b['label']}))

def shlex_quote(value):
 import shlex
 return shlex.quote(value)
if __name__=='__main__':main()
