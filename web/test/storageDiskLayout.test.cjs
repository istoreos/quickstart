const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Map,Set,Number,Intl,Date});return m.exports}
const {projectStorage}=load('projection'),{diskRegions,regionUse,usagePercent}=load('diskLayout');
const snapshot=JSON.parse(fs.readFileSync('web/src/design/storageCurrentReadOnlyFixture.json')).inventory;
test('captured inventory keeps all data and shares one natural disk order with home',()=>{
 const original=JSON.stringify(snapshot.resources),projection=projectStorage(snapshot);
 assert.deepEqual(Array.from(projection.physicalDisks,r=>r.currentPath),['/dev/sda','/dev/sdb','/dev/sdc','/dev/sdd']);
 assert.equal(projection.drives.length,42);assert.equal(projection.pools.length,10);
 assert.deepEqual(Array.from(projection.drives.slice(12,16),r=>r.currentPath),['/dev/loop8','/dev/loop9','/dev/loop10','/dev/loop11']);
 assert.equal(JSON.stringify(snapshot.resources),original);
});
test('physical system disk comes first while RAID, data disks and loops retain their default order',()=>{
 const resources=[
  {id:'array',kind:'md',currentPath:'/dev/md1',parents:[],protected:false},
  {id:'data-b',kind:'disk',currentPath:'/dev/sdb',parents:[],protected:false,details:{blockType:'disk'}},
  {id:'system',kind:'disk',currentPath:'/dev/sdc',parents:[],protected:true,details:{blockType:'disk'}},
  {id:'data-a',kind:'disk',currentPath:'/dev/sda',parents:[],protected:false,details:{blockType:'disk'}},
  {id:'loop',kind:'disk',currentPath:'/dev/loop0',parents:[],protected:true,details:{blockType:'loop'}},
 ];
 const original=JSON.stringify(resources),view=projectStorage({resources});
 assert.deepEqual(Array.from(view.drives,r=>r.id),['system','data-a','data-b','loop']);
 assert.deepEqual(Array.from(view.manageableDevices,r=>r.id),['system','array','data-a','data-b']);
 assert.equal(JSON.stringify(resources),original);
});
test('captured geometry is ordered by sectors, with whole-device EXT4 visible',()=>{
 const sda=snapshot.resources.find(r=>r.currentPath==='/dev/sda'&&r.kind==='disk'),parts=diskRegions(sda,snapshot.resources);
 assert.ok(parts.length>1);for(let i=1;i<parts.length;i++)if(parts[i-1].extent&&parts[i].extent)assert.ok(BigInt(parts[i-1].extent.startSector)<=BigInt(parts[i].extent.startSector));
 const sdc=snapshot.resources.find(r=>r.currentPath==='/dev/sdc'&&r.kind==='disk');assert.equal(diskRegions(sdc,snapshot.resources)[0].id,sdc.id);assert.equal(regionUse(sdc,snapshot.resources),'files');
});
test('unknown ownership and missing capacity cannot become healthy application storage or zero usage',()=>{
 const base={id:'disk',kind:'disk',parents:[],protected:false,filesystem:'LVM2_member',capacity:{},owner:'unknown'};
 assert.equal(regionUse(base,[base,{id:'vg',kind:'vg',parents:['disk'],owner:'foreign'}]),'raw');
 assert.equal(regionUse(base,[base,{id:'vg',kind:'vg',parents:['disk'],owner:'incus'}]),'hosts');
 assert.equal(regionUse(base,[base,{id:'vg',kind:'vg',parents:['disk'],owner:'system'}]),'apps');
 assert.equal(usagePercent(base,[base]),null);
 assert.equal(regionUse({...base,protected:true},[base]),'system');
 assert.equal(regionUse({...base,kind:'unallocated-range',protected:true},[base]),'free');
 assert.equal(regionUse({...base,filesystem:'linux_raid_member'},[base]),'raid');
});
test('whole-empty selection cannot hide a filesystem, protected disk or owned child',()=>{
 const {wholeUnallocated,filesystemBlock}=load('diskLayout');
 const disk={id:'disk',kind:'disk',protected:false,filesystem:'',partitionTable:'gpt',parents:[]};
 assert.equal(wholeUnallocated(disk,[disk,{id:'free',kind:'unallocated-range',parents:['disk'] }]),true);
 for(const change of [{...disk,filesystem:'ext4'},{...disk,protected:true},{...disk,partitionTable:'dos'}])assert.equal(wholeUnallocated(change,[change]),false);
 for(const kind of ['filesystem','vg','partition'])assert.equal(wholeUnallocated(disk,[disk,{id:'owned',kind,parents:['disk']}]),false);
 const fs={id:'fs',kind:'filesystem',parents:['disk']};assert.equal(filesystemBlock(fs,[disk,fs]).id,'disk');assert.equal(filesystemBlock(disk,[disk,fs]).id,'disk');
});
test('home summary hides only negligible alignment noise while retaining real storage facts',()=>{
 const {homeRegionVisible,homeMinimumActionableBytes}=load('diskLayout'),capacity=blockBytes=>({blockBytes:String(blockBytes)}),base={id:'tiny',kind:'partition',parents:['disk'],protected:false,owner:'unknown',mounts:[],filesystem:'',capacity:capacity(209715)};
 assert.equal(homeMinimumActionableBytes,16*1024*1024);assert.equal(homeRegionVisible(base,[base]),false);
 assert.equal(homeRegionVisible({...base,kind:'unallocated-range',capacity:capacity(Math.floor(3.7*1024*1024))},[base]),false);
 for(const fact of[{...base,protected:true},{...base,filesystem:'vfat'},{...base,mounts:['/boot']},{...base,capacity:capacity(16*1024*1024)}])assert.equal(homeRegionVisible(fact,[fact]),true);
});
test('array appears as a device while its physical members are hidden by default',()=>{
 const member={id:'member',kind:'disk',currentPath:'/dev/sdc',parents:[],details:{blockType:'disk'}};
 const memberPart={id:'member-part',kind:'partition',currentPath:'/dev/sdc1',parents:['member'],filesystem:'linux_raid_member'};
 const array={id:'array',kind:'md',currentPath:'/dev/md1',parents:['member-part'],identity:{key:'md:array',uuid:'array',reliable:true},details:{mdActivityState:'fresh',mdDegraded:'0',mdArrayState:'clean',mdSyncAction:'idle'},readState:'fresh',partitionTable:'gpt',protected:false,filesystem:''};
 const part={id:'array-part',kind:'partition',currentPath:'/dev/md1p1',parents:['array']};
 const rows=[member,memberPart,array,part],view=projectStorage({resources:rows});
 assert.deepEqual(Array.from(view.manageableDevices,r=>r.id),['array']);
 assert.equal(view.memberOwners.get('member').id,'array');
 assert.equal(diskRegions(array,rows)[0].id,'array-part');
 assert.equal(load('diskLayout').mdLayoutIssue(array),'');
 assert.notEqual(load('diskLayout').mdLayoutIssue({...array,details:{...array.details,mdDegraded:'1'}}),'');
 assert.notEqual(load('diskLayout').mdLayoutIssue({...array,readOnly:true}),'');
});
