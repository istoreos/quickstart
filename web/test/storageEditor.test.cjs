const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript'),path=require('node:path');
function load(name,fetcher=fetch){const cache=new Map();function module(file){file=path.resolve(file);if(cache.has(file))return cache.get(file);const m={exports:{}};cache.set(file,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:id=>module(path.resolve(path.dirname(file),id+'.ts')),fetch:fetcher,Error,Date,BigInt,JSON,Set,Map,crypto:{getRandomValues:require("node:crypto").webcrypto.getRandomValues.bind(require("node:crypto").webcrypto)}});return m.exports}return module('web/src/storage/'+name+'.ts')}
const disk={id:'disk',details:{logicalSectorBytes:'512'},capacity:{blockBytes:String(256n*1048576n)}};
const part={id:'old',kind:'partition',extent:{startSector:'2048',lengthSectors:String(64n*2048n),logicalSectorBytes:'512'}};
test('numeric input events are parsed exactly and never reuse the previous capacity',()=>{const{gibBytes}=load('diskEditorDraft');assert.equal(gibBytes(32),34359738368n);assert.equal(gibBytes(16),17179869184n);assert.equal(gibBytes('0.015625'),16777216n);for(const value of['',null,undefined,NaN,Infinity,'-1','1e6',{}])assert.equal(gibBytes(value),0n)});
test('same-disk preview keeps integer extents and removes only actual occupied ranges',()=>{const{plannedFree}=load('diskEditorDraft');const drafts=[{id:'del',kind:'delete',resourceId:'old'},{id:'a',kind:'create',startSector:'2048',bytes:String(32n*1048576n)},{id:'b',kind:'create',startSector:'67584',bytes:String(16n*1048576n)}];const free=plannedFree(disk,[part],undefined,drafts);assert.equal(free[0].start,100352n);assert.equal(free[0].released,true);assert.equal(free[0].end%2048n,2047n);const scoped=plannedFree(disk,[part],part,drafts);assert.equal((scoped[0].end-scoped[0].start+1n)*512n,16n*1048576n)});
test('protected system disk offers a large independent gap but not a tiny alignment remainder',()=>{const{quickFileBudget}=load('quickFile'),parent={...disk,kind:'disk',parents:[],protected:true,details:{logicalSectorBytes:'512'}},at=128n*2048n,range=(id,mib)=>({id,kind:'unallocated-range',parents:[parent.id],extent:{startSector:String(at),lengthSectors:String(BigInt(mib)*2048n),logicalSectorBytes:'512'},capacity:{blockBytes:String(BigInt(mib)*1048576n)}}),small=range('small',4),large=range('large',64);assert.equal(quickFileBudget(parent,small,[parent,small]),undefined);assert.ok(quickFileBudget(parent,large,[parent,large]))});
test('GPT anomaly blocks quick create and preview rejects incomplete repair evidence',async()=>{
 const {quickFileIssue}=load('quickFile'),parent={...disk,kind:'disk',partitionTable:'gpt',readState:'fresh',details:{logicalSectorBytes:'512',gptHealth:'repairable-relocation'}},free={id:'free',kind:'unallocated-range',parents:['disk'],readState:'fresh'};
 assert.match(quickFileIssue(parent,free,[parent,free],{fresh:true,canManage:true,blocked:false}),/检查修复方案/);
 const client=load('gptRepairClient',async()=>new Response(JSON.stringify({success:0,result:{plan:{signature:'test',expiresAt:'2099-01-01T00:00:00Z',request:{action:'gpt-metadata-repair',gptRepair:{diskId:'disk'}}},health:{state:'repairable-relocation'},disk:parent}})));
 await assert.rejects(()=>client.previewGPTRepair('disk'),/证据不完整/);
});
test('undoing a deletion removes creates that consume its bytes and keeps an independent range',()=>{const{undoDraft}=load('diskEditorDraft');const drafts=[{id:'del',kind:'delete',resourceId:'old'},{id:'dependent',kind:'create',startSector:'2048',bytes:String(16n*1048576n)},{id:'other',kind:'create',startSector:String(128n*2048n),bytes:String(16n*1048576n)}];assert.deepEqual(Array.from(undoDraft(drafts,'del',[part],512n),d=>d.id),['other'])});
test('a selected third partition preserves both siblings while its released extent is divided into editable drafts',()=>{
 const {plannedFree,undoDraft}=load('diskEditorDraft'),{wholeDiskLayout}=load('wholeDiskPlanning');
 const parts=[0,1,2].map(i=>({id:'sdd'+(i+1),kind:'partition',extent:{startSector:String(BigInt(i)*64n*2048n),lengthSectors:String(64n*2048n),logicalSectorBytes:'512'}}));
 const disk={id:'sdd',details:{logicalSectorBytes:'512'},capacity:{blockBytes:String(192n*1048576n)}};
 const deletion={id:'delete-sdd3',kind:'delete',resourceId:'sdd3'},ranges=plannedFree(disk,parts,parts[2],[deletion]);
 assert.equal(ranges.length,1);assert.equal(ranges[0].start,128n*2048n);assert.equal(ranges[0].end,192n*2048n-1n);
 const drafts=[deletion,{id:'new-a',kind:'create',startSector:String(128n*2048n),bytes:String(32n*1048576n)},{id:'new-b',kind:'create',startSector:String(160n*2048n),bytes:String(32n*1048576n)}],layout=wholeDiskLayout(parts,drafts,512n);
 assert.deepEqual(Array.from(layout.filter(item=>item.state==='preserved'),item=>item.resourceId),['sdd1','sdd2']);
 assert.deepEqual(Array.from(layout.filter(item=>item.state==='created'),item=>item.draftId),['new-a','new-b']);
 assert.deepEqual(Array.from(undoDraft(drafts,deletion.id,parts,512n),item=>item.id),[]);
});
test('silent live usage/timestamps do not invalidate a draft but mount and identity changes do',()=>{const{editorInventoryKey}=load('diskEditorDraft');const r={...disk,kind:'disk',parents:[],revision:'table1',identity:{key:'original'},readState:'fresh',readOnly:false,protected:false,mounts:[],consumers:[]},resources=[r];const original=editorInventoryKey(r,resources,'usage1');r.capacity.usedBytes='100';r.capacity.sampledAt=new Date().toISOString();assert.equal(editorInventoryKey(r,resources,'usage1'),original);r.mounts=['/mnt/returned'];assert.notEqual(editorInventoryKey(r,resources,'usage1'),original);r.mounts=[];r.identity.key='replacement';assert.notEqual(editorInventoryKey(r,resources,'usage1'),original)});
test('client refuses obsolete real-backend previews before offering apply',async()=>{
 const raw=JSON.parse(fs.readFileSync('docs/product/ui-design/storage-editor-production-20261126/DS03/vm-apply.json','utf8')),drafts=raw.preview.operations.map(o=>({id:o.id,kind:o.kind}));
 const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:raw.preview})));
 await assert.rejects(()=>client.previewDisk(raw.ready,drafts),/调整范围或操作数据不完整/);
});
test('client submits the exact reviewed four-MiB plan once',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},plan={signature:'unit-plan',expiresAt:ready.expiresAt};
 const draft={id:'new',kind:'create',startSector:'8192',bytes:'33554432',alignmentMiB:4,noMount:true};
 const review={plan,confirmation:'unit-disk',initializeGPT:false,preserved:[],steps:[],operations:[{...draft,bounds:{start:'8192',end:'73727'},number:1,expectedPath:'/dev/unit1',oldUUIDs:[],dependsOn:[],purpose:'files',filesystem:'ext4',ext4Journal:true}]};let posted,applies=0;
 const client=load('diskEditorClient',async(url,init)=>{posted={url,body:JSON.parse(init.body)};if(url.endsWith('layout/apply/'))applies++;return new Response(JSON.stringify({success:0,result:url.endsWith('editor/plans/')?review:{id:'a'.repeat(64)}}))});
 const preview=await client.previewDisk(ready,[draft]);assert.equal(await client.submitDisk(preview,'same-key',preview.confirmation,true),'a'.repeat(64));assert.deepEqual(posted.body.plan,plan);assert.equal(applies,1);
});
test('host reservation preview requires a blank, unowned partition',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},draft={id:'reserve',kind:'create',purpose:'host-reserve',startSector:'8192',bytes:'33554432',alignmentMiB:4};
 const operation={...draft,bounds:{start:'8192',end:'73727'},number:1,expectedPath:'/dev/unit1',oldUUIDs:[],dependsOn:[],partitionName:'LightHost reserved',ext4Journal:true};
 let response={plan:{signature:'unit-plan',expiresAt:ready.expiresAt},confirmation:'',initializeGPT:false,preserved:[],steps:[],operations:[operation]};
 const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:response})));
 assert.equal((await client.previewDisk(ready,[draft])).operations[0].purpose,'host-reserve');
 for(const change of [op=>op.owner={purpose:'host'},op=>op.filesystem='ext4',op=>op.partitionName='other',op=>op.oldUUIDs=['old']]){
  const invalid={...operation,oldUUIDs:[],dependsOn:[]};change(invalid);response={...response,operations:[invalid]};
  await assert.rejects(()=>client.previewDisk(ready,[draft]),/预留分区响应不完整/);
 }
});
test('file, app and existing-format previews accept backend-omitted optional fields',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},plan={signature:'unit-plan',expiresAt:ready.expiresAt};
 const base={bounds:{start:'8192',end:'532479'},bytes:'268435456',number:1,expectedPath:'/dev/unit1',oldUUIDs:[],dependsOn:[],ext4Journal:true};
 const cases=[
  {draft:{id:'file',kind:'create',purpose:'files',startSector:'8192',bytes:base.bytes,alignmentMiB:4,noMount:true,filesystem:'ext4'},operation:{...base,id:'file',kind:'create',purpose:'files',alignmentMiB:4,noMount:true,filesystem:'ext4',fsUUID:'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee'}},
  {draft:{id:'app',kind:'create',purpose:'apps',startSector:'8192',bytes:base.bytes,alignmentMiB:4},operation:{...base,id:'app',kind:'create',purpose:'apps',alignmentMiB:4,filesystem:'ext4',owner:{purpose:'apps',capabilities:['lvm','thin'],payload:{}}}},
  {draft:{id:'format',kind:'format',purpose:'files',resourceId:'part',noMount:true,filesystem:'ext4'},operation:{...base,id:'format',kind:'format',purpose:'files',noMount:true,filesystem:'ext4',fsUUID:'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee',original:{id:'part',kind:'partition'}}},
 ];
 for(const item of cases){const review={plan,confirmation:'unit',initializeGPT:false,preserved:[],steps:[],operations:[item.operation]};const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:review})));assert.equal((await client.previewDisk(ready,[item.draft])).operations[0].purpose,item.operation.purpose)}
});
test('direct LightHost draft cannot be silently changed into a reservation',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},draft={id:'host',kind:'create',purpose:'host',startSector:'8192',bytes:'33554432',alignmentMiB:4};
 const operation={...draft,bounds:{start:'8192',end:'73727'},number:1,expectedPath:'/dev/unit1',oldUUIDs:[],dependsOn:[],filesystem:'ext4',ext4Journal:true,owner:{purpose:'host',capabilities:['lvm'],payload:{}}};
 let response={plan:{signature:'unit-plan',expiresAt:ready.expiresAt},confirmation:'',initializeGPT:false,preserved:[],steps:[],operations:[operation]};
 const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:response})));
 assert.equal((await client.previewDisk(ready,[draft])).operations[0].owner.purpose,'host');
 response={...response,operations:[{...operation,purpose:'host-reserve',owner:undefined,partitionName:'LightHost reserved'}]};
 await assert.rejects(()=>client.previewDisk(ready,[draft]),/接入方案与所选用途不一致/);
});
test('client preserves only bounded reviewed EXT4 or Btrfs residuals',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},draft={id:'new',kind:'create',startSector:'8192',bytes:'33554432',alignmentMiB:4,noMount:true},uuid='aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee';
 const operation={...draft,bounds:{start:'8192',end:'73727'},number:1,expectedPath:'/dev/unit1',oldUUIDs:[uuid],dependsOn:[],purpose:'files',filesystem:'ext4',ext4Journal:true,residual:{bounds:{start:'8192',end:'73727'},filesystem:'ext4',uuid}},result={plan:{signature:'unit-plan',expiresAt:ready.expiresAt},confirmation:'unit-disk',initializeGPT:false,preserved:[],steps:[],operations:[operation]};
 const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result})));
 assert.equal((await client.previewDisk(ready,[draft])).operations[0].residual.uuid,uuid);
 const btrfs=structuredClone(result);btrfs.operations[0].residual.filesystem='btrfs';
 const accepted=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:btrfs})));
 assert.equal((await accepted.previewDisk(ready,[draft])).operations[0].residual.filesystem,'btrfs');
 for(const mutate of[r=>r.operations[0].residual.filesystem='ntfs',r=>r.operations[0].residual.bounds.end='73726',r=>r.operations[0].oldUUIDs=[]]){const copy=structuredClone(result);mutate(copy);const invalid=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result:copy})));await assert.rejects(()=>invalid.previewDisk(ready,[draft]),/调整范围或操作数据不完整/)}
});
test('filesystem choices keep EXT4 first and gate each format by its own components',()=>{
 const {availableFileFilesystems}=load('storageFilesystems'),cap=(feature,state='ready')=>({feature,state});
 const missing=availableFileFilesystems([],true);
 assert.deepEqual(Array.from(missing,x=>x.value),['ext4','btrfs','exfat','ntfs']);
 assert.ok(missing.every(x=>x.disabled));
 const ready=[cap('ext4'),cap('ext4-mount'),cap('format:btrfs'),cap('mount:btrfs'),cap('format:exfat'),cap('editor-format:exfat'),cap('format:ntfs'),cap('editor-format:ntfs'),cap('mount:ntfs')];
 const mounted=availableFileFilesystems(ready,true);
 assert.deepEqual(Array.from(mounted,x=>[x.value,!!x.disabled]),[['ext4',false],['btrfs',false],['exfat',true],['ntfs',false]]);
 assert.equal(availableFileFilesystems(ready,false).find(x=>x.value==='exfat').disabled,false);
 const withoutNTFSEditor=availableFileFilesystems(ready.filter(x=>x.feature!=='editor-format:ntfs'),true).find(x=>x.value==='ntfs');
 assert.equal(withoutNTFSEditor.disabled,true);
 assert.match(withoutNTFSEditor.reason,/安全执行与读回/);
});

test('terminal completion uses an explicit close disposition instead of a boolean flag',()=>{
 const {restoreStorageOrigin}=load('storageClose');assert.equal(restoreStorageOrigin(),true);assert.equal(restoreStorageOrigin('restore-origin'),true);assert.equal(restoreStorageOrigin('dismiss-origin'),false);
 const editor=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),requestClose=editor.slice(editor.indexOf('function requestClose('),editor.indexOf('\nasync function locate('));
 assert.match(requestClose,/emit\('close','dismiss-origin'\)/);
 const quick=fs.readFileSync('web/src/storage/StorageFilePartition.vue','utf8');assert.match(quick,/\$emit\('close','dismiss-origin'\)[^\n]*>完成</);
 const page=fs.readFileSync('web/src/pages/storage/index.vue','utf8');assert.match(page,/function closeQuickFile\(disposition:[^=]+='restore-origin'\)[^{]*\{[^}]*if\(!restoreStorageOrigin\(disposition\)\)\{closeResource\(\);return\}/);
});

test('residual overwrite remains explicit while EXT4 stays the recommended default',()=>{
 const quick=fs.readFileSync('web/src/storage/StorageFilePartition.vue','utf8'),editor=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),planner=fs.readFileSync('web/src/storage/StoragePartitionPlanner.vue','utf8');
 assert.match(quick,/filesystemLabel\(preview\.operations\[0\]\.residual\?\.filesystem/);assert.match(editor,/residualFilesystems\+' 文件系统/);
 for(const source of[quick,editor])assert.match(source,/Quickstart 会自动清理，无需手动操作/);
 assert.match(quick,/hasResidual\.value&&typed\.value!==preview\.value\.confirmation/);assert.doesNotMatch(quick,/residualAck/);
 assert.match(editor,/destructive&&typed!==review\.confirmation\|\|!residualOnly&&!backupAck/);assert.match(editor,/v-if="!residualOnly" class="de-check"/);
 assert.match(quick,/EXT4 日志（推荐）/);assert.match(editor,/fileFilesystem\.value='ext4'/);assert.match(planner,/filesystemLabel\(d\.filesystem\|\|'ext4'\)/);assert.match(planner,/启用 EXT4 日志（推荐）/);assert.match(planner,/新建分区数量快捷选择/);assert.match(planner,/v-for="n in \[1,2,3\]"/);assert.match(planner,/quickCount\(n\)/);
});

test('old home adapter keeps physical identity and capacity while unknown usage stays unknown',()=>{const{legacyHomeDisk}=load('legacyHomeDisk');const d={...disk,kind:'disk',name:'sda',currentPath:'/dev/sda',parents:[],model:'Actual disk',readState:'fresh',identity:{key:'d'},mounts:[],consumers:[],details:{logicalSectorBytes:'512'}},p={...part,currentPath:'/dev/sda1',name:'sda1',parents:['disk'],filesystem:'ext4',mounts:['/mnt/a'],readOnly:false,protected:false,capacity:{blockBytes:'67108864'}},f={id:'fs',kind:'filesystem',parents:['old'],filesystem:'ext4',identity:{uuid:'real-fs'},mounts:['/mnt/a'],capacity:{filesystemBytes:'64000000',usedBytes:null}};const row=legacyHomeDisk(d,[d,p,f]);assert.match(row.name,/sda【256 MiB】\(Actual disk\)/);assert.equal(row.native,false);assert.equal(row.model.usage,undefined);assert.equal(row.model.used,undefined);assert.equal(row.state,'用量待读取')});

test('mounted ordinary EXT4 is offered manual unmount while real owners remain protected',()=>{
 const {wholeDiskReadiness}=load('wholeDiskPlanning'),base={kind:'partition',owner:'system',filesystem:'ext4',protected:false,mounts:[],consumers:[],parents:[]};
 const mounted={...base,id:'part-mounted',mounts:['/mnt/data']},mountedFS={...base,id:'fs-mounted',kind:'filesystem',parents:[mounted.id],mounts:['/mnt/data'],consumers:[{id:'mount:/mnt/data',purpose:'挂载于 /mnt/data'}]};
 assert.deepEqual(JSON.parse(JSON.stringify(wholeDiskReadiness(mounted,[mounted,mountedFS]))),{state:'mounted',mounts:['/mnt/data'],message:'需要先手动卸载文件系统',action:'unmount'});
 const app={...base,id:'part-app'},appFS={...base,id:'fs-app',kind:'filesystem',parents:[app.id],consumers:[{id:'app:samba:/mnt/data',purpose:'文件共享使用'}]};
 assert.equal(wholeDiskReadiness(app,[app,appFS]).action,'owner');
 const holder={...base,id:'part-holder',consumers:[{id:'holder:dm-0',purpose:'块设备映射'}]};
 assert.equal(wholeDiskReadiness(holder,[holder]).action,'owner');
 const discovered={...base,id:'partition:sda1',owner:'unknown',readState:'fresh',mounts:['/mnt/data']},discoveredFS={...mountedFS,id:'filesystem:sda1',parents:[discovered.id],owner:'system',readState:'fresh'};
 assert.equal(wholeDiskReadiness(discovered,[discovered,discoveredFS]).action,'unmount','an ordinary discovered partition must follow the native unmount inspection');
 assert.equal(wholeDiskReadiness({...discovered,id:'partition:sda2',mounts:[]},[{...discovered,id:'partition:sda2',mounts:[]},{...discoveredFS,parents:['partition:sda2'],mounts:[],consumers:[]}]).state,'ready','an unmounted ordinary discovered partition must reach native preparation');
 assert.equal(wholeDiskReadiness(discovered,[discovered]).action,'owner','unknown ownership without a verified ordinary filesystem stays blocked');
 assert.equal(wholeDiskReadiness({...discovered,readState:'stale'},[{...discovered,readState:'stale'},discoveredFS]).action,'owner','stale discovery cannot enable unmount preparation');
 assert.equal(wholeDiskReadiness(discovered,[discovered,{...discoveredFS,readState:'stale'}]).action,'owner','stale filesystem ownership cannot enable unmount preparation');
 assert.equal(wholeDiskReadiness(discovered,[discovered,discoveredFS,{...discoveredFS,id:'filesystem:extra'}]).action,'owner','ambiguous child filesystems cannot enable unmount preparation');
 assert.equal(wholeDiskReadiness({...discovered,owner:'foreign'},[{...discovered,owner:'foreign'},discoveredFS]).action,'owner');
});

test('production es2015 bundle parses fractional GiB with BigInt without Math.pow coercion',()=>{const compiled=require('esbuild').transformSync(fs.readFileSync('web/src/storage/diskEditorDraft.ts','utf8'),{loader:'ts',target:'es2015',format:'cjs',logLevel:'silent'}).code,m={exports:{}};vm.runInNewContext(compiled,{module:m,exports:m.exports,BigInt});assert.equal(m.exports.gibBytes('0.03125'),33554432n);assert.equal(m.exports.gibBytes('0.015625'),16777216n)});
test('HTTP LAN idempotency keys use cryptographic random values without randomUUID',()=>{const{storageRandomID}=load('randomID');const keys=new Set(Array.from({length:64},()=>storageRandomID()));assert.equal(keys.size,64);for(const k of keys)assert.match(k,/^[a-f0-9]{32}$/)});

test('A allocation conserves exact sectors across 512/4096, counts and adjacent resizing',()=>{
 const {divideRange,resizeCreate,packCreates,allocationSummary}=load('diskAllocation');let id=0;
 for(const sector of[512n,4096n])for(const count of[1,2,3,7]){
  const range={start:1048576n/sector,end:257n*1048576n/sector-1n,released:false},d=divideRange(range,count,sector,()=>String(++id));
  assert.equal(allocationSummary(range,d,sector).free,0n);assert.equal(allocationSummary(range,d,sector).reserved,4n*1048576n);assert.equal(d.length,count);assert.equal(d.reduce((s,p)=>s+BigInt(p.bytes),0n),252n*1048576n);
  for(let i=0;i<d.length;i++){assert.equal(BigInt(d[i].startSector)%(4n*1048576n/sector),0n);assert.equal(BigInt(d[i].bytes)%(4n*1048576n),0n);assert.equal(d[i].noMount,true);if(i)assert.equal(BigInt(d[i].startSector),BigInt(d[i-1].startSector)+BigInt(d[i-1].bytes)/sector)}
  if(count>1){const next=resizeCreate(d,d[0].id,16n*1048576n,4,range,sector);assert.equal(BigInt(next[0].bytes)+BigInt(next[1].bytes),BigInt(d[0].bytes)+BigInt(d[1].bytes));assert.equal(next[1].id,d[1].id)}
  const packed=packCreates(d.slice(1),range,sector);if(packed.length)assert.equal(packed[0].startSector,d[0].startSector);
  assert.throws(()=>resizeCreate(d,d[0].id,512n*1048576n,4,range,sector));
 }
});
test('GPT names count UTF16 units, retain Unicode and reject controls without truncation',()=>{const{partitionNameIssue}=load('diskAllocation');assert.equal(partitionNameIssue('照片 与下载'), '');assert.equal(partitionNameIssue('🗂'.repeat(18)), '');for(const value of['a'.repeat(37),'🗂'.repeat(19),'a\nb','\ud800','a\u0085b'])assert.ok(partitionNameIssue(value))});

test('production allocation rejects superseded one-MiB draft alignment',()=>{
 const {alignedRange,resizeCreate,packCreates,divideRange}=load('diskAllocation'),range={start:2048n,end:524287n,released:false};let id=0;
 const drafts=divideRange(range,2,512n,()=>String(++id));
 assert.throws(()=>alignedRange(range,512n,1),/4 MiB/);
 assert.throws(()=>resizeCreate(drafts,drafts[0].id,17n*1048576n,1,range,512n),/4 MiB/);
 assert.throws(()=>packCreates([{...drafts[0],alignmentMiB:1}],range,512n),/4 MiB/);
});

test('128-partition budget counts retained partitions and reviewed deletions across ranges',()=>{
 const {remainingPartitionSlots,editorOperationLimit}=load('diskEditorDraft'),{divideRange}=load('diskAllocation');
 const parts=Array.from({length:128},(_,i)=>({id:'old-'+i,kind:'partition'}));
 assert.equal(editorOperationLimit,256);assert.equal(remainingPartitionSlots(parts,[]),0);
 const deleted=parts.map(p=>({id:'delete-'+p.id,kind:'delete',resourceId:p.id}));assert.equal(remainingPartitionSlots(parts,deleted),128);
 let id=0;for(const sector of[512n,4096n]){const range={start:1n*1048576n/sector,end:4096n*1048576n/sector-1n,released:false},creates=divideRange(range,128,sector,()=>String(++id));assert.equal(creates.length,128);assert.equal(remainingPartitionSlots(parts,[...deleted,...creates]),0);assert.equal(remainingPartitionSlots(parts.slice(0,127),creates.slice(0,1)),0);assert.throws(()=>divideRange(range,129,sector,()=>String(++id)),/数量无效/);for(const d of creates){assert.equal(BigInt(d.startSector)%(4n*1048576n/sector),0n);assert.equal(BigInt(d.bytes)%(4n*1048576n),0n)}}
});

test('whole disk editor never batches unmount and retains the original accepted layout task',async()=>{
 const source=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),method=source.slice(source.indexOf('async function accepted('),source.indexOf('\nfunction cancelSubmission('));
 assert.doesNotMatch(source,/applyEXT4\(current\.unmount/);assert.match(source,/StorageMountFlow/);assert.match(source,/全部文件系统手动卸载后/);
 const error={value:'previous'},submissionKey={value:'original-key'},taskId={value:''},calls=[],polls=[];
 const context={error,submissionKey,taskId,savePending:(...args)=>calls.push(args),poll:()=>polls.push(taskId.value)};
 const accepted=vm.runInNewContext(ts.transpileModule(method,{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText+';accepted',context);
 await accepted('original-task');assert.equal(taskId.value,'original-task');assert.equal(error.value,'');assert.equal(submissionKey.value,'');assert.deepEqual(JSON.parse(JSON.stringify(calls)),[['',[]]]);assert.deepEqual(polls,['original-task']);
});

test('MBR planning requires every explicit deletion and one GPT draft with four-MiB edges',()=>{
 const {rebuildPlanningRanges}=load('diskEditorDraft');
 for(const sector of[512n,4096n]){
  const d={...disk,details:{logicalSectorBytes:String(sector)}},parts=[{id:'one',kind:'partition'},{id:'two',kind:'partition'}],deletes=parts.map(p=>({id:'delete-'+p.id,kind:'delete',resourceId:p.id}));
  assert.equal(rebuildPlanningRanges(d,parts,[]).length,0);assert.equal(rebuildPlanningRanges(d,parts,deletes).length,0);assert.equal(rebuildPlanningRanges(d,parts,[deletes[0],{id:'gpt',kind:'gpt'}]).length,0);
  const ranges=rebuildPlanningRanges(d,parts,[...deletes,{id:'gpt',kind:'gpt'}]);assert.equal(ranges.length,1);assert.equal(ranges[0].start*sector,4n*1048576n);assert.equal((ranges[0].end+1n)*sector,252n*1048576n);assert.equal(ranges[0].released,true);
 }
});
test('undoing an MBR deletion or GPT draft drops dependent future GPT creates',()=>{
 const {undoDraft}=load('diskEditorDraft'),drafts=[{id:'d1',kind:'delete',resourceId:'one'},{id:'d2',kind:'delete',resourceId:'two'},{id:'gpt',kind:'gpt'},{id:'new',kind:'create',startSector:'8192',bytes:'33554432'}];
 assert.deepEqual(Array.from(undoDraft(drafts,'d1',[],512n),d=>d.id),['d2']);assert.deepEqual(Array.from(undoDraft(drafts,'gpt',[],512n),d=>d.id),['d1','d2']);
});
test('MBR inspection refuses a response for a different intent or range',async()=>{
 const scope={diskId:'disk',rebuildGPT:true},ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},result={scope:{...scope,baseline:'a'.repeat(64)},resources:[],preparation:[],ready};let posted;
 const client=load('diskEditorClient',async(url,init)=>{posted=JSON.parse(init.body);return new Response(JSON.stringify({success:0,result}))});
 assert.equal((await client.inspectDisk(scope)).scope.rebuildGPT,true);assert.deepEqual(posted,scope);
 result.scope.rebuildGPT=false;await assert.rejects(()=>client.inspectDisk(scope),/调整准备响应不完整/);result.scope.rebuildGPT=true;result.scope.rangeId='other';await assert.rejects(()=>client.inspectDisk(scope),/调整准备响应不完整/);
 result.scope.rangeId=undefined;result.preparation=[{resourceId:'missing',state:'ready'}];await assert.rejects(()=>client.inspectDisk(scope),/调整准备动作与预检结果不一致/);
 result.preparation=[];assert.equal((await client.inspectDisk(scope)).preparation.length,0);
});
test('client preserves the explicit GPT draft and refuses an ordinary-looking rebuild response',async()=>{
 const ready={signature:'unit-ready',expiresAt:'2099-01-01T00:00:00Z'},plan={signature:'unit-plan',expiresAt:ready.expiresAt},draft={id:'gpt',kind:'gpt'},result={plan,confirmation:'',initializeGPT:true,rebuildGPT:true,preserved:[],steps:[],operations:[{id:'gpt',kind:'gpt',bounds:{start:'8192',end:'516095'},bytes:'260046848',number:0,expectedPath:'/dev/mbr',oldUUIDs:[],dependsOn:[]}]};
 const client=load('diskEditorClient',async()=>new Response(JSON.stringify({success:0,result})));
 assert.equal((await client.previewDisk(ready,[draft])).operations[0].kind,'gpt');result.rebuildGPT=false;await assert.rejects(()=>client.previewDisk(ready,[draft]),/调整方案响应不完整/);result.rebuildGPT=true;result.operations[0].number=1;await assert.rejects(()=>client.previewDisk(ready,[draft]),/调整范围或操作数据不完整/);
});
test('legacy whole-device client keeps migration intent and explicit release before a real partition',async()=>{
 const scope={diskId:'disk',legacyWholeDevice:true},ready={signature:'legacy-ready',expiresAt:'2099-01-01T00:00:00Z'},plan={signature:'legacy-plan',expiresAt:ready.expiresAt};
 const release={id:'release',kind:'release-whole'},create={id:'create',kind:'create',startSector:'8192',bytes:'33554432',alignmentMiB:4,noMount:true,filesystem:'ext4',ext4Journal:true};
 const result={plan,confirmation:'SDB',initializeGPT:true,preserved:[],steps:[],operations:[{id:'release',kind:'release-whole',original:{id:'disk',kind:'disk'},bounds:{start:'34',end:'262110'},bytes:'134183424',number:0,expectedPath:'/dev/sdb',oldUUIDs:['old-uuid'],dependsOn:[],filesystem:'',ext4Journal:false},{...create,bounds:{start:'8192',end:'73727'},number:1,expectedPath:'/dev/sdb1',oldUUIDs:[],dependsOn:['release'],purpose:'files'}]};let requestBody;
 const client=load('diskEditorClient',async(url,init)=>{requestBody=JSON.parse(init.body);return new Response(JSON.stringify({success:0,result:url.endsWith('inspect/')?{scope:{...scope,baseline:'a'.repeat(64)},resources:[],ready}:result}))});
 assert.equal((await client.inspectDisk(scope)).scope.legacyWholeDevice,true);assert.deepEqual(requestBody,scope);
 const preview=await client.previewDisk(ready,[release,create]);assert.equal(preview.operations[0].kind,'release-whole');assert.equal(preview.operations[1].expectedPath,'/dev/sdb1');
 result.operations[0].original.kind='md';result.operations[0].expectedPath='/dev/md1';result.operations[1].expectedPath='/dev/md1p1';
 assert.equal((await client.previewDisk(ready,[release,create])).operations[1].expectedPath,'/dev/md1p1');
 result.operations[0].number=1;await assert.rejects(()=>client.previewDisk(ready,[release,create]),/调整范围或操作数据不完整/);
});
test('legacy whole-device editor uses one virtual region and the existing unified partition planner',()=>{
 const editor=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),planner=fs.readFileSync('web/src/storage/StoragePartitionPlanner.vue','utf8'),prototype=fs.readFileSync('web/src/design/StorageDiskManagerPrototype.vue','utf8');
 assert.match(editor,/现有整盘文件系统/);assert.match(editor,/legacyWholeDevice/);assert.match(editor,/legacyReadiness/);assert.match(editor,/release-whole/);assert.match(editor,/兼容旧布局/);assert.match(editor,/StoragePartitionPlanner/);
 assert.match(planner,/legacyWholeDevice/);assert.match(planner,/转换为标准分区布局/);
 assert.match(prototype,/释放旧布局/);assert.doesNotMatch(prototype,/暂不支持转换为分区布局/);
 assert.match(prototype,/data-editor-target="editorTargetLabel"/);assert.match(prototype,/data-editor-parent="drive\.id\.toUpperCase\(\)"/);assert.match(prototype,/本次仅调整 <strong>\{\{scopeTitle\}\}<\/strong>/);
});
test('real partition editor keeps the selected partition as the visible and review scope',()=>{
 const editor=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),css=fs.readFileSync('web/src/storage/diskEditor.css','utf8');
 assert.match(editor,/:data-editor-target="editorTargetLabel"/);
 assert.match(editor,/:data-editor-parent="deviceName\(disk\)\.toUpperCase\(\)"/);
 assert.match(editor,/调整此分区 · 所在硬盘/);
 assert.match(editor,/本次仅调整 <strong>\{\{editorTargetLabel\}\}<\/strong>/);
 assert.match(editor,/同盘其他分区与文件保持不变/);
 assert.match(editor,/\{\{inlineUnmountTarget\?'需要先卸载':'检查'\}\} \{\{editorTargetLabel\}\}/);
 assert.match(editor,/reviewTargetLabel/);
 assert.match(editor,/rangeId:scopeId\.value/);
 assert.match(editor,/v-else-if="showReadinessList" class="de-readiness"/);
 assert.match(editor,/showReadinessList=computed\(\(\)=>!scopedMode\.value\|\|preparationBlocking\.value\)/);
 assert.doesNotMatch(css,/\.de-preparation>\.primary\{width:100%;min-height/);
 assert.match(css,/@media\(max-width:600px\)\{\.disk-manager\{width:100%\}\.de-preparation>\.primary\{width:100%\}/);
 assert.match(css,/\.dm-shade \.disk-manager>\.dm-header>button\{border:1px solid var\(--c-line\)/);
});
test('mobile GPT preparation focuses the first manual readiness action before planning',async()=>{
 const source=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),method=source.slice(source.indexOf('async function prepareGPT('),source.indexOf('\nasync function stageGPT(')),calls=[];
 const action={focus:()=>calls.push('focus-readiness')},row={scrollIntoView:()=>calls.push('scroll-real-target')},context={preparationBlocking:{value:true},ready:{value:null},nextTick:async()=>{},body:{value:{querySelector:selector=>selector==='.de-readiness button'?action:row}},prepare:async()=>{calls.push('prepare');context.ready.value={}}};
 const prepareGPT=vm.runInNewContext(ts.transpileModule(method,{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText+';prepareGPT',context);
 await prepareGPT();assert.deepEqual(calls,['focus-readiness']);context.preparationBlocking.value=false;await prepareGPT();assert.deepEqual(calls,['focus-readiness','prepare','scroll-real-target']);
});


test('terminal editor task waits for actual resource refresh before presenting final layout',async()=>{
 const source=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),method=source.slice(source.indexOf('async function poll('),source.indexOf('\nfunction operationText('));
 for(const state of ['succeeded','failed']){
  let resolveRefresh;const finished={value:false},task={value:null},context={disposed:false,taskId:{value:'original-task'},task,finished,error:{value:'previous refresh unavailable'},storageTask:async()=>({id:'original-task',state}),props:{refresh:()=>new Promise(resolve=>resolveRefresh=resolve)},message:e=>e.message,setTimeout:()=>{throw Error('unexpected replay or poll')},pollTimer:undefined};
  const poll=vm.runInNewContext(ts.transpileModule(method,{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText+';poll',context),running=poll();await new Promise(setImmediate);assert.equal(finished.value,false,'cached original layout must not be labelled actual result');assert.equal(task.value.state,state);resolveRefresh();await running;assert.equal(finished.value,true);assert.equal(context.error.value,'');
 }
});


test('unverified terminal layout keeps the original task and schedules only another read',async()=>{
 const source=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8'),method=source.slice(source.indexOf('async function poll('),source.indexOf('\nfunction operationText(')),timers=[];
 const context={disposed:false,taskId:{value:'original-task'},task:{value:null},finished:{value:false},error:{value:''},storageTask:async id=>{assert.equal(id,'original-task');return{id,state:'failed'}},props:{refresh:async()=>{throw Error('actual inventory unavailable')}},message:e=>e.message,setTimeout:(fn,ms)=>{timers.push(ms);return 1},pollTimer:undefined};
 const poll=vm.runInNewContext(ts.transpileModule(method,{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText+';poll',context);await poll();assert.equal(context.finished.value,false);assert.equal(context.taskId.value,'original-task');assert.match(context.error.value,/actual inventory unavailable/);assert.deepEqual(timers,[2000]);
});
