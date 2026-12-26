const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),ts=require('typescript');
const baseline=require('../../docs/contracts/storage-raid-baseline.json');
function load(name){const module={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync(path.join(__dirname,'../src/storage',name+'.ts'),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Date,Error,Set,JSON,require:name=>load(name.slice(2))});return module.exports}
const rules=load('raidRules'),domain=load('raidController');
const plain=x=>JSON.parse(JSON.stringify(x));
test('shared RAID controls keep all six levels, original defaults, thresholds and disabled rules',()=>{
 assert.equal(rules.defaultRaidLevel,baseline.defaultLevel);assert.equal(rules.raidRefreshMilliseconds,5000);
 assert.deepEqual(plain(rules.raidLevels.map(({value,minimumMembers})=>({value,minimumMembers}))),baseline.levels);
 for(const sample of baseline.disabledMemberEdits)assert.equal(!!rules.memberEditReason(sample),sample.disabled);
 for(const level of baseline.levels){const draft=domain.newRaidDraft('create');draft.level=level.value;draft.selected=Array.from({length:level.minimumMembers-1},(_,i)=>'/dev/test'+i);assert.throws(()=>domain.buildRaidBody(draft));draft.selected.push('/dev/extra');assert.deepEqual(plain(domain.buildRaidBody(draft)),{level:level.value,devicePaths:draft.selected});}
});
test('both production RAID entries render the same shared controller and drawer',()=>{
 for(const file of ['pages/storage/index.vue','pages/raid/index/index.vue'])assert.match(fs.readFileSync(path.join(__dirname,'../src',file),'utf8'),/<StorageRaidWorkspace/);
 const component=fs.readFileSync(path.join(__dirname,'../src/storage/StorageRaidWorkspace.vue'),'utf8');assert.match(component,/createRaidController\(request.Raid,state\)/);
});
test('candidate GET remains authoritative, failures preserve records and disposed reads do not update',async()=>{
 const members=[{path:'/dev/usb',model:'USB'},{path:'/dev/system',model:'protected'},{path:'/dev/free',model:'free'}];
 let failed=false,resolve;const state=domain.createRaidState();const api={List:{GET:async()=>{if(failed)throw Error('scan failed');return {data:{success:0,result:{disks:[{path:'/dev/md0',status:'clean',level:'raid1',members:[]}]}}}}},CreateList:{GET:async()=>({data:{success:0,result:{members}}})}};
 const controls=domain.createRaidController(api,state);await controls.candidates();assert.deepEqual(plain(state.candidates),members);await controls.refresh();failed=true;await controls.refresh();assert.equal(state.arrays.length,1);assert.equal(state.listError,'scan failed');
 api.CreateList.GET=()=>new Promise(r=>resolve=r);const inFlight=controls.candidates();controls.dispose();resolve({data:{success:0,result:{members:[]}}});await inFlight;assert.equal(state.candidates.length,3);
});
test('shared writes call original clients once with unchanged bodies and separate confirmation headers',async()=>{
 const calls=[];const api={};for(const op of ['Create','Add','Remove','Recover','Delete','Autofix'])api[op]={POST:async(...args)=>{calls.push({op,args});return {data:{success:0}}}};
 const controls=domain.createRaidController(api,domain.createRaidState());
 for(const sample of baseline.requests.filter(r=>r.method==='POST'&&r.client!=='Detail')){await controls.submit(sample.name,sample.body||{},'ticket','stable-key');const call=calls.at(-1);assert.equal(call.op,sample.client);const headers=call.args.at(-1);assert.deepEqual(plain(headers),{'X-Storage-Confirmation':'ticket','Idempotency-Key':'stable-key'});if(sample.body)assert.deepEqual(plain(call.args[0]),sample.body);}
 assert.equal(calls.length,6);
});
test('delete requires unmounted filesystems while existing unmounted files remain eligible',()=>{
 const array={path:'/dev/md0',members:['/dev/a1','/dev/b1'],childrens:[{path:'/dev/md0',mountPoint:'',filesystem:'ext4'}],level:'raid1',status:'clean'};
 const draft=domain.newRaidDraft('delete',array);assert.deepEqual(plain(domain.buildRaidBody(draft)),{path:'/dev/md0',members:array.members});array.childrens[0].mountPoint='/mnt/data';assert.throws(()=>domain.buildRaidBody(draft));
});
test('recovery optional reuse field and member removal keep original semantics',()=>{
 const array={path:'/dev/md0',members:['/dev/a1'],childrens:[],level:'raid1',status:'clean'};
 const recover=domain.newRaidDraft('recover',array);recover.member='/dev/new';recover.checkRaidPartition=true;assert.deepEqual(plain(domain.buildRaidBody(recover)),{path:'/dev/md0',memberPath:'/dev/new',checkRaidPartition:true});
 const remove=domain.newRaidDraft('remove',array);remove.member='/dev/not-member';assert.throws(()=>domain.buildRaidBody(remove));remove.member='/dev/a1';assert.deepEqual(plain(domain.buildRaidBody(remove)),{path:'/dev/md0',memberPath:'/dev/a1'});
});

test('known kernel RAID remains visible without becoming a mutation or candidate source',()=>{const known={id:'known-array',kind:'md',name:'md99',currentPath:'/dev/md99',parents:['part'],capacity:{blockBytes:'100663296'}};const records=domain.retainedRaidRecords([], [known,{id:'part',currentPath:'/dev/exact-parent'}]);assert.equal(records.length,1);assert.equal(records[0].status,'');assert.deepEqual(plain(records[0].members),['/dev/exact-parent']);const actual={path:'/dev/md99',status:'clean'};assert.equal(domain.retainedRaidRecords([actual],[known]).length,1);assert.equal(domain.retainedRaidRecords([actual],[known])[0],actual)});

test('RAID review invalidates changed layout, status, members and mounts but not progress text',()=>{
 const original={name:'md1',path:'/dev/md1',level:'raid5',status:'clean',members:['/dev/a1','/dev/b1','/dev/c1'],childrens:[{path:'/dev/md1',uuid:'u',filesystem:'ext4',mountPoint:''}],sizeInt:'100'};
 const key=domain.raidArrayReviewKey(original);
 for(const change of [{status:'clean, degraded'},{level:'raid1'},{members:['/dev/a1','/dev/b1']},{childrens:[{...original.childrens[0],mountPoint:'/mnt/changed'}]}])assert.notEqual(domain.raidArrayReviewKey({...original,...change}),key);
 assert.equal(domain.raidArrayReviewKey({...original,rebuildStatus:'36%'}),key);
 const degraded=domain.raidArrayReviewKey({...original,status:'clean, degraded '});
 assert.equal(domain.raidArrayReviewKey({...original,status:'active, degraded '}),degraded);
 assert.notEqual(domain.raidArrayReviewKey({...original,status:'clean, degraded, recovering'}),degraded);
});
test('RAID approval reuses complete storage resource validation before rendering',()=>{
 const resource=JSON.parse(fs.readFileSync(path.join(__dirname,'../../docs/archive/evidence/storage-production/M01/vm-inventory-initial.json'),'utf8')).resources.find(r=>r.kind==='disk');
 resource.identity.reliable=true;
 const approval={ticket:'a'.repeat(64),effect:'raid/delete',expiresAt:new Date(Date.now()+10000).toISOString(),check:{resources:[resource]}};
 assert.equal(domain.decodeRaidApproval(approval).ticket,approval.ticket);
 for(const patch of [{mounts:'/mnt/data'},{model:{}},{capacity:{...resource.capacity,blockBytes:123}},{identity:{...resource.identity,serial:{}}}])assert.throws(()=>domain.decodeRaidApproval({...approval,check:{resources:[{...resource,...patch}]}}));
});

test('native legacy wire omission of success and unmounted mountPoint stays compatible',async()=>{
 const native=JSON.parse(fs.readFileSync(path.join(__dirname,'../../docs/archive/evidence/storage-production/M08/initial/vm-legacy-list.json'),'utf8'));
 assert.equal(native.success,undefined);assert.equal(native.result.disks[0].childrens[0].mountPoint,undefined);
 const state=domain.createRaidState(),api={List:{GET:async()=>({data:native})},CreateList:{GET:async()=>({data:{result:{members:[]}}})},Create:{POST:async()=>({data:{result:{path:'/dev/md0',filesystem:'ext4',mountPoint:'/mnt/files',uuid:'uuid'}}})},Detail:{POST:async()=>({data:{result:{detail:'native MD detail'}}})}};
 const controls=domain.createRaidController(api,state);await controls.refresh();assert.equal(state.listError,'');assert.equal(state.arrays.length,native.result.disks.length);await controls.candidates();assert.equal(state.candidateError,'');assert.equal(await controls.detail('/dev/md0'),'native MD detail');assert.equal((await controls.submit('create',{},'ticket','key')).data.success,0);
 api.List.GET=async()=>({data:{error:'read failed',result:native.result}});await controls.refresh();assert.equal(state.listError,'read failed');assert.equal(state.arrays.length,native.result.disks.length);
 api.List.GET=async()=>({data:{success:null,result:native.result}});await controls.refresh();assert.notEqual(state.listError,'');
});

test('known RAID rejection clears its receipt only after atomic server cancellation',async()=>{
 const key='a'.repeat(32),taskId='b'.repeat(64),calls=[];
 const transport=async(url,init)=>{calls.push({url,init});return {ok:true,json:async()=>({success:0,result:{id:taskId,plan:{request:{action:'cancelled-submission'}}}})}};
 assert.deepEqual(plain(await domain.settleRejectedRaidSubmission(key,transport)),{cancelled:true,taskId});
 assert.equal(calls.length,1);assert.equal(JSON.parse(calls[0].init.body).key,key);
 const accepted=await domain.settleRejectedRaidSubmission(key,async()=>({ok:true,json:async()=>({success:0,result:{id:taskId,plan:{request:{action:'raid/create'}}}})}));
 assert.deepEqual(plain(accepted),{cancelled:false,taskId});
 await assert.rejects(domain.settleRejectedRaidSubmission(key,async()=>({ok:false,json:async()=>({success:-1000,error:'no decision'})})),/no decision/);
 await assert.rejects(domain.settleRejectedRaidSubmission('invalid',transport),/提交标识无效/);
 assert.equal(calls.length,1);
});

test('RAID success is terminal while missing replies keep the original submission key',()=>{
 const key='a'.repeat(32),context={key,action:'delete',target:'/dev/md1'};
 assert.deepEqual(plain(domain.parseRaidPendingReceipt(JSON.stringify(context))),context);
 assert.deepEqual(plain(domain.parseRaidPendingReceipt(key)),{key});
 assert.equal(domain.parseRaidPendingReceipt('{broken'),undefined);
 assert.equal(domain.raidSubmissionOutcome({data:{success:0}}),'succeeded');
 assert.equal(domain.raidSubmissionOutcome({data:{success:1,error:'failed'}}),'rejected');
 assert.equal(domain.raidSubmissionOutcome({data:{detail:'incomplete'}}),'unknown');
 assert.equal(domain.raidSubmissionOutcome(undefined),'unknown');
});

test('actual mounted native RAID resolves files from shared inventory despite missing legacy mountPoint',()=>{
 const snapshot=JSON.parse(fs.readFileSync(path.join(__dirname,'../../docs/product/storage-production-20261130/M5/manual-20261205/r3/raid-ui-r3-observe-r3/native-file-storage.json'),'utf8'));
 const array={path:'/dev/md1',childrens:[{path:'/dev/md1',filesystem:'ext4'}]};
 assert.deepEqual(plain(domain.raidFileStorage(array,snapshot)),{known:true,mounts:[{path:'/dev/md1',mountPoint:'/mnt/data_md1',filesystem:'ext4'}]});
 for(const state of ['stale','unavailable']){const copy=structuredClone(snapshot);copy.readState=state;assert.equal(domain.raidFileStorage(array,copy).known,false)}
 const stale=structuredClone(snapshot);stale.resources.find(r=>r.kind==='filesystem').readState='stale';assert.equal(domain.raidFileStorage(array,stale).known,false);
 const foreign=structuredClone(snapshot);foreign.resources.find(r=>r.kind==='filesystem').parents=['another-md'];assert.deepEqual(plain(domain.raidFileStorage(array,foreign)),{known:true,mounts:[]});
 assert.equal(domain.raidFileStorage({path:'/dev/md10'},snapshot).known,false);
 const unmounted=structuredClone(snapshot);unmounted.resources.find(r=>r.kind==='filesystem').mounts=[];assert.deepEqual(plain(domain.raidFileStorage(array,unmounted)),{known:true,mounts:[]});
});
