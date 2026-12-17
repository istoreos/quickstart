const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript')
const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Map,Set,Number,Intl,Date});return m.exports}
const {homePoolDestination}=load('homePoolNavigation')
const r=(id,kind,parents=[],owner='system',details={})=>({id,kind,parents,owner,details,name:id,currentPath:'/dev/'+id,identity:{uuid:id},readState:'fresh',capacity:{},operations:[],consumers:[],mounts:[]})

test('home LVM member resolves one matching system pool without owning pool operations',()=>{
 const disk=r('sdc','disk'),part={...r('sdc2','partition',['sdc']),filesystem:'LVM2_member'},vg=r('vg','vg',['sdc2'],'system'),pool=r('pool','thin-pool',['vg'],'system',{vgUUID:'vg'})
 assert.deepEqual({...homePoolDestination(part,[disk,part,vg,pool])},{poolId:'pool',source:'/dev/sdc2'})
 assert.equal(homePoolDestination({...part,filesystem:'ext4'},[disk,{...part,filesystem:'ext4'}]),undefined)
})

test('ambiguous pools keep the source handoff but do not guess a pool',()=>{
 const part={...r('sdb2','partition',['sdb']),filesystem:'LVM2_member'},vg=r('vg','vg',['sdb2'],'incus'),a=r('a','thin-pool',['vg'],'incus',{vgUUID:'vg'}),b=r('b','thin-pool',['vg'],'incus',{vgUUID:'vg'})
 assert.deepEqual({...homePoolDestination(part,[part,vg,a,b])},{poolId:undefined,source:'/dev/sdb2'})
})
