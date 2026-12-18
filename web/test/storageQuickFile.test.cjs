const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Map,Set,Number,Intl,Date});return m.exports}
const {quickFileBudget,quickFileIssue,quickFileResult,quickFileRemaining}=load('quickFile');
const disk={id:'disk',kind:'disk',currentPath:'/dev/sdb',readState:'fresh',identity:{key:'boot:disk',reliable:true},capacity:{blockBytes:'134217728'},parents:[],mounts:[],operations:[],details:{logicalSectorBytes:'512'},partitionTable:'gpt'};
const free={id:'free',kind:'unallocated-range',parents:['disk'],readState:'fresh',capacity:{blockBytes:'125829120'},extent:{startSector:'8192',lengthSectors:'245760',logicalSectorBytes:'512'},mounts:[],operations:[{name:'create-range',allowed:true,reasons:[]}],details:{}};
test('quick file capacity reuses aligned scoped budgets and rejects unrelated or tiny extents',()=>{
 const rows=[disk,free],range=quickFileBudget(disk,free,rows);assert.equal(String(range.start),'8192');assert.equal(String((range.end-range.start+1n)*512n),'125829120');
 assert.equal(quickFileIssue(disk,free,rows,{fresh:true,canManage:true,blocked:false}),'');
 assert.equal(quickFileBudget(disk,{...free,parents:['other']},rows),undefined);
 assert.equal(quickFileBudget({...disk,details:{logicalSectorBytes:'unknown'}},free,rows),undefined);
 const tiny={...free,extent:{...free.extent,lengthSectors:'100'}};assert.equal(quickFileBudget(disk,tiny,[disk,tiny]),undefined);
 assert.notEqual(quickFileIssue(disk,free,rows,{fresh:false,canManage:true,blocked:false}),'');
 assert.notEqual(quickFileIssue(disk,{...free,owner:'incus'},rows,{fresh:true,canManage:true,blocked:false}),'');
 assert.notEqual(quickFileIssue(disk,free,[disk],{fresh:true,canManage:true,blocked:false}),'');
});
test('quick file result requires exact signed range, UUID, mounted path and boot policy',()=>{
 const op={id:'new',kind:'create',expectedPath:'/dev/sdb1',bytes:'16777216',bounds:{start:'8192',end:'40959'},fsUUID:'new-fs',filesystem:'ext4',ext4Journal:true,mountPoint:'/mnt/files'},preview={operations:[op]};
 const block={id:'part',kind:'partition',parents:['disk'],readState:'fresh',identity:{key:'part',reliable:true},capacity:{blockBytes:'16777216'},currentPath:'/dev/sdb1',extent:{startSector:'8192',lengthSectors:'32768',logicalSectorBytes:'512'}};
 const fs={id:'fs',kind:'filesystem',parents:['part'],readState:'fresh',filesystem:'ext4',identity:{uuid:'new-fs',reliable:true},mounts:['/mnt/files'],details:{configuredMount:'/mnt/files',automaticMount:'false'}};
 const rows=[disk,block,fs];assert.equal(quickFileResult(preview,rows,false,disk).block.id,'part');assert.equal(quickFileResult(preview,rows,true,disk),undefined);
 for(const change of [{...fs,mounts:[]},{...fs,readState:'stale'},{...fs,identity:{...fs.identity,reliable:false}},{...fs,details:{...fs.details,fstabState:'ambiguous'}},{...fs,details:{}}])assert.equal(quickFileResult(preview,[disk,block,change],false,disk),undefined);
 assert.equal(quickFileResult(preview,[disk,{...block,extent:{...block.extent,startSector:'8193'}},fs],false,disk),undefined);
 assert.equal(quickFileResult(preview,[{...disk,identity:{key:'replacement'}},block,fs],false,disk),undefined);
 assert.equal(quickFileResult(preview,[{...disk,identity:{...disk.identity,serial:'changed'}},block,fs],false,disk),undefined);
 assert.equal(quickFileResult(preview,[...rows,{...fs,id:'duplicate'}],false,disk),undefined);
});

test('actual remaining capacity counts only fresh free ranges inside the original scope',()=>{
 const tail={...free,id:'tail',extent:{...free.extent,startSector:'40960',lengthSectors:'212992'}};
 assert.equal(quickFileRemaining(disk,free,[disk,tail]),'109051904');
 assert.equal(quickFileRemaining(disk,free,[disk,{...tail,readState:'stale'}]),undefined);
 assert.equal(quickFileRemaining(disk,free,[disk,{...tail,parents:['other']}]),'0');
});
test('RAID partition completion reads back the MD parent and refuses a degraded array',()=>{
 const md={...disk,id:'md',kind:'md',currentPath:'/dev/md1',identity:{key:'md:array',uuid:'array',reliable:true},details:{...disk.details,mdActivityState:'fresh',mdDegraded:'0',mdArrayState:'clean',mdSyncAction:'idle'}};
 const range={...free,parents:['md']};
 assert.equal(quickFileIssue(md,range,[md,range],{fresh:true,canManage:true,blocked:false}),'');
 assert.notEqual(quickFileIssue({...md,details:{...md.details,mdDegraded:'1'}},range,[md,range],{fresh:true,canManage:true,blocked:false}),'');
 const op={id:'new',kind:'create',expectedPath:'/dev/md1p1',bytes:'16777216',bounds:{start:'8192',end:'40959'},fsUUID:'new-fs',filesystem:'ext4',mountPoint:'/mnt/files'};
 const block={id:'md-part',kind:'partition',parents:['md'],readState:'fresh',identity:{key:'md-part',reliable:true},capacity:{blockBytes:'16777216'},currentPath:'/dev/md1p1',extent:{startSector:'8192',lengthSectors:'32768',logicalSectorBytes:'512'}};
 const filesystem={id:'md-fs',kind:'filesystem',parents:['md-part'],readState:'fresh',filesystem:'ext4',identity:{uuid:'new-fs',reliable:true},mounts:['/mnt/files'],details:{configuredMount:'/mnt/files',automaticMount:'false'}};
 assert.equal(quickFileResult({operations:[op]},[md,block,filesystem],false,md)?.block.id,'md-part');
});
