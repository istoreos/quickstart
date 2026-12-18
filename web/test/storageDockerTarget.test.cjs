const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const m={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/dockerTarget.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,Set});const {dockerTargetIssue:issue}=m.exports;
function fixture(){const r=(id,kind,parents=[])=>({id,kind,parents,owner:'system',readState:'fresh',identity:{uuid:id,key:id,reliable:true},mounts:[],consumers:[],details:{}}),disk=r('disk','disk'),vg=r('vg','vg',['disk']),lv=r('lv','lv',['vg']),f=r('f','filesystem',['lv']);lv.details={systemOwnershipState:'verified',systemVolumePurpose:'generic',systemVolumeState:'mounted'};f.filesystem='ext4';f.mounts=['/mnt/data'];return {disk,vg,lv,f,rows:[disk,vg,lv,f]}}
test('Docker intake accepts mounted generic filesystems and keeps UUID/owner/state boundaries',()=>{
 const {f,lv,vg,rows}=fixture();assert.equal(issue(f,rows),'');f.mounts=[];assert.match(issue(f,rows),/挂载/);f.mounts=['/mnt/data'];lv.details.systemVolumeState='preparing';assert.notEqual(issue(f,rows),'');lv.details.systemVolumeState='mounted';vg.owner='incus';assert.match(issue(f,rows),/Incus/);vg.owner='system';f.consumers=[{id:'app:lighthost:management'}];assert.equal(issue(f,rows),'');f.consumers=[{id:'app:dockerd:data'}];assert.equal(issue(f,rows),'');lv.details.systemOwnershipState='unknown';assert.match(issue(f,rows),/归属/);
});
test('ordinary EXT4 and historical Docker LV remain eligible without changing types',()=>{
 const {f,lv,rows}=fixture();lv.details.systemVolumePurpose='docker';lv.details.systemVolumeState='unattached';f.mounts=[];assert.equal(issue(f,rows),'');lv.kind='partition';lv.details={};assert.equal(issue(f,rows),'');rows.push({...f,id:'clone'});assert.match(issue(f,rows),/UUID/);
});
test('application references on a filesystem do not hide Docker target directories',()=>{
 const {f,rows}=fixture();f.consumers=[{id:'app:samba4:/mnt/data',destination:'/mnt/data'}];assert.equal(issue(f,rows),'');
 f.consumers=[{id:'app:samba4:/mnt/data/docker',destination:'/mnt/data/docker'}];assert.equal(issue(f,rows),'');
 f.consumers=[{id:'app:aria2:/mnt/data',destination:'/mnt/data'}];assert.equal(issue(f,rows),'');
});
