const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Map,Set,Number,Intl,Date});return m.exports}
const view=load('poolView');
const r=(id,kind,parents=[],details={})=>({id,kind,parents,details,name:id,owner:'system',currentPath:'/dev/'+id,identity:{uuid:id},readState:'fresh',capacity:{},operations:[],consumers:[],mounts:[]});
test('pool choices count thin pools once, retain orphans, and isolate sibling volumes',()=>{
 const rows=[r('sdb','disk'),r('sdb2','partition',['sdb']),r('vg','vg',['sdb2']),r('a','thin-pool',['vg'],{vgUUID:'vg'}),r('b','thin-pool',['vg'],{vgUUID:'vg'}),r('v','lv',['b'],{vgUUID:'vg',pool_lv:'b'}),r('orphan','thin-pool',['missing']),r('empty-vg','vg',['sdb'])];
 const entries=view.poolEntries(rows);assert.equal(entries.length,3);assert.equal(entries.filter(x=>x.group?.id==='vg').length,2);assert.equal(entries.find(x=>x.resource.id==='orphan').group,undefined);
 assert.equal(view.poolSource(entries.find(x=>x.resource.id==='a'),rows),'SDB2');assert.equal(view.poolVolumes(rows[3],rows).length,0);assert.deepEqual(Array.from(view.poolVolumes(rows[4],rows),x=>x.id),['v']);
});
test('ambiguous owners and guest usage are not inferred; readiness remains distinct from reference',()=>{
 const rows=[r('a','vg'),r('b','vg'),r('p','thin-pool',['a','b'])];assert.equal(view.poolEntries(rows)[0].group,undefined);
 const volume=r('v','lv',[],{systemOwnershipState:'verified',systemVolumeState:'application-referenced'}),fsr=r('f','filesystem',['v']);fsr.capacity.usedBytes='10';
 assert.equal(view.volumeUsed(volume,[volume,fsr]),'10');volume.owner='incus';assert.equal(view.volumeUsed(volume,[volume,fsr]),null);volume.owner='system';assert.match(view.volumeState(volume),/就绪待核实/);
 assert.equal(view.operationIssue(volume,'grow-system-volume',true),'此对象暂不支持该操作。');volume.operations=[{name:'grow-system-volume',allowed:false,reasons:[{message:'EXT4_CHECK_REQUIRED: 需要检查'}]}];assert.equal(view.operationIssue(volume,'grow-system-volume',true),'需要检查');assert.notEqual(view.operationIssue(volume,'grow-system-volume',false),'');
});
test('growth follows the incomplete filesystem and capacity units preserve exact integer bytes',()=>{
 const volume=r('v','lv',[],{systemVolumeState:'growing'});assert.equal(view.growAction(volume),'grow-system-filesystem');
 assert.equal(view.volumeBytes('0.0625','GiB'),'67108864');assert.equal(view.volumeBytes('68','MiB'),'71303168');assert.equal(view.volumeBytes('9007199254740992','GiB'),'9671406556917033397649408');
 for(const [value,unit] of [['0','GiB'],['17','MiB'],['NaN','MiB'],['1.00000001','GiB'],['1e3','MiB']])assert.throws(()=>view.volumeBytes(value,unit));
});

test('generic volume primary actions separate raw filesystem mount and consumer facts',()=>{
 const volume={...r('v','lv',[],{systemOwnershipState:'verified',systemVolumePurpose:'generic',systemVolumeState:'unformatted'}),identity:{uuid:'lv-uuid',reliable:true},consumers:[],mounts:[]};
 assert.equal(view.volumePrimaryAction(volume,[volume]),'initialize-system-volume');
 const fsr={...r('f','filesystem',['v']),identity:{uuid:'fs-uuid',reliable:true},filesystem:'ext4',consumers:[],mounts:[]};
 volume.details.systemVolumeState='formatted';assert.equal(view.volumePrimaryAction(volume,[volume,fsr]),'mount-system-volume');
 fsr.mounts=['/mnt/my-volume'];volume.details.systemVolumeState='mounted';assert.equal(view.volumePrimaryAction(volume,[volume,fsr]),'open-files');assert.match(view.volumeFileURL(volume,[volume,fsr]),/path=%2Fmy-volume/);
 fsr.consumers=[{id:'app:dockerd:data'}];assert.equal(view.volumeConsumer(volume,[volume,fsr]),'Docker');
 volume.protected=true;assert.equal(view.volumeFileURL(volume,[volume,fsr]),'');assert.equal(view.volumePrimaryAction(volume,[volume,fsr]),'view');volume.protected=false;
 fsr.identity.reliable=false;assert.equal(view.volumeFileURL(volume,[volume,fsr]),'');volume.owner='incus';assert.equal(view.volumePrimaryAction(volume,[volume,fsr]),'view');
});

test('sandbox reservation replaces ordinary file operations before root is mounted',()=>{
 const volume={...r('root','lv',[],{systemVolumePurpose:'generic',systemVolumeState:'application-referenced',rootSandboxClaim:'volume',rootSandboxPhase:'initializing'}),identity:{uuid:'lv-root',reliable:true},consumers:[{id:'app:sandbox:volume'}]};
 const f={...r('fs-root','filesystem',['root']),filesystem:'ext4',identity:{uuid:'fs-root',reliable:true},mounts:['/mnt/.quickstart-sandbox-private']};
 const rows=[volume,f];assert.equal(view.volumePrimaryAction(volume,rows),'manage-sandbox');assert.equal(view.volumePrimaryLabel('manage-sandbox'),'管理沙箱');assert.equal(view.volumeConsumer(volume,rows),'系统沙箱');assert.equal(view.volumeFileURL(volume,rows),'');assert.equal(view.volumeMountLocation(volume,rows),'系统管理 · 准备中');
 volume.protected=true;f.mounts=['/ext_overlay'];assert.equal(view.volumePrimaryAction(volume,rows),'manage-sandbox');assert.equal(view.volumeMountLocation(volume,rows),'系统管理 · /ext_overlay');
 volume.protected=false;f.mounts=[];volume.details.rootSandboxPhase='boot-requested';assert.equal(view.volumeMountLocation(volume,rows),'系统管理 · 等待重启核实');
 volume.owner='incus';assert.equal(view.volumePrimaryAction(volume,rows),'view');
});

test('verified internal root points stay in recovery, while unverified and foreign volumes remain visible',()=>{
 const vg=r('vg','vg'),pool=r('p','thin-pool',['vg'],{vgUUID:'vg'});
 const volume=r('v','lv',['p'],{vgUUID:'vg',pool_lv:'p',systemOwnershipState:'verified'});
 const point=r('point','lv',['p'],{vgUUID:'vg',pool_lv:'p',systemOwnershipState:'verified',rootRecoveryPoint:'a'.repeat(32)});
 const rows=[vg,pool,volume,point];
 assert.deepEqual(Array.from(view.poolVolumes(pool,rows),x=>x.id),['v']);
 point.details.systemOwnershipState='unknown';assert.deepEqual(Array.from(view.poolVolumes(pool,rows),x=>x.id),['v','point']);
 point.details.systemOwnershipState='verified';point.owner='foreign';assert.deepEqual(Array.from(view.poolVolumes(pool,rows),x=>x.id),['v','point']);
 point.owner='system';point.details.rootRecoveryPoint='malformed';assert.deepEqual(Array.from(view.poolVolumes(pool,rows),x=>x.id),['v','point']);
 delete point.details.rootRecoveryPoint;point.details.lv_role='public,snapshot,thinsnapshot';assert.deepEqual(Array.from(view.poolVolumes(pool,rows),x=>x.id),['v','point']);
});

test('legacy owner labels do not grant verified pool and volume actions',()=>{
 const vg=r('vg','vg'),pool=r('pool','thin-pool',['vg']);
 const volume={...r('volume','lv',['pool'],{systemVolumePurpose:'generic',systemVolumeState:'unformatted'}),identity:{uuid:'lv',reliable:true}};
 assert.equal(view.poolName({resource:pool,group:vg}),'归属待核实');
 assert.equal(view.volumePurpose(volume),'用途待核实');
 assert.equal(view.volumeState(volume),'归属待核实');
 assert.equal(view.volumePrimaryAction(volume,[vg,pool,volume]),'view');
 vg.details.systemOwnershipState='verified';volume.details.systemOwnershipState='verified';
 assert.equal(view.poolName({resource:pool,group:vg}),'应用存储');
 assert.equal(view.volumePrimaryAction(volume,[vg,pool,volume]),'initialize-system-volume');
});
