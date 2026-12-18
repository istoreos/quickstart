const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript'),path=require('node:path')
function load(name){const cache=new Map();function module(file){file=path.resolve(file);if(cache.has(file))return cache.get(file);const m={exports:{}};cache.set(file,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:id=>module(path.resolve(path.dirname(file),id+'.ts')),BigInt,Set,Map,JSON});return m.exports}return module('web/src/storage/'+name+'.ts')}
const capacity={blockBytes:'33554432',filesystemBytes:null,usedBytes:null,availableBytes:null,metadataUsedPercent:null,dataUsedPercent:null,vgFreeBytes:null,source:'test',sampledAt:'2026-01-01T00:00:00Z'}
const resource=(id,kind,start,owner='system',extra={})=>({id,kind,name:id,parents:kind==='disk'?[]:['disk'],owner,currentPath:'/dev/'+id,identity:{key:id,reliable:true},revision:'1',readState:'fresh',capacity,extent:start===undefined?null:{startSector:String(start),lengthSectors:'65536',logicalSectorBytes:'512'},consumers:[],operations:[],protected:false,readOnly:false,mounts:[],details:{},...extra})

test('whole disk readiness requires explicit per-filesystem unmount and preserves managed ownership',()=>{
 const {wholeDiskReadiness}=load('wholeDiskPlanning'),part=resource('sda1','partition',8192),filesystem={...resource('fs','filesystem',undefined),parents:['sda1'],mounts:['/mnt/data']}
 assert.deepEqual(JSON.parse(JSON.stringify(wholeDiskReadiness(part,[part,filesystem]))),{state:'mounted',mounts:['/mnt/data'],message:'需要先手动卸载文件系统',action:'unmount'})
 const managed={...part,filesystem:'LVM2_member'}
 assert.equal(wholeDiskReadiness(managed,[managed]).action,'owner')
 assert.equal(wholeDiskReadiness({...part,protected:true},[part]).state,'protected')
})

test('whole disk future layout defaults to preserved and release is reversible with dependent creates',()=>{
 const {wholeDiskLayout,releaseWholeDiskPartition,restoreWholeDiskPartition}=load('wholeDiskPlanning'),one=resource('sda1','partition',8192),two=resource('sda2','partition',73728),parts=[one,two]
 let drafts=releaseWholeDiskPartition([],one,'delete-one');drafts.push({id:'new',kind:'create',startSector:'8192',bytes:'33554432',alignmentMiB:4,purpose:'files'})
 assert.deepEqual(Array.from(wholeDiskLayout(parts,drafts,512n),item=>[item.id,item.state]),[['draft:new','created'],['resource:sda2','preserved']])
 drafts=restoreWholeDiskPartition(drafts,one,parts,512n)
 assert.deepEqual(Array.from(drafts),[])
 assert.deepEqual(Array.from(wholeDiskLayout(parts,drafts,512n),item=>item.state),['preserved','preserved'])
})

test('released adjacent partitions merge into one planning range while separated partitions remain distinct',()=>{
 const {plannedFree}=load('diskEditorDraft'),disk=resource('disk','disk',undefined),one=resource('sda1','partition',8192),two=resource('sda2','partition',73728),three=resource('sda3','partition',139264)
 disk.capacity={...capacity,blockBytes:String(256n*1048576n)};disk.details={logicalSectorBytes:'512'}
 const adjacent=plannedFree(disk,[one,two,three],undefined,[{id:'d1',kind:'delete',resourceId:'sda1'},{id:'d2',kind:'delete',resourceId:'sda2'}],4)
 assert.equal(adjacent.filter(range=>range.released).length,1)
 const separated=plannedFree(disk,[one,two,three],undefined,[{id:'d1',kind:'delete',resourceId:'sda1'},{id:'d3',kind:'delete',resourceId:'sda3'}],4)
 assert.equal(separated.filter(range=>range.released).length,2)
})
