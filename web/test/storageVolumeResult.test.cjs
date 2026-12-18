const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function load(name){const m={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Map,Set,Number,Intl,Date});return m.exports}
const {verifiedVolumeResult:verified,verifiedVolumeDeletion:deleted}=load('volumeResult');
const resource=(id,kind,parents=[])=>({id,kind,parents,details:{},readState:'fresh',owner:'system',identity:{uuid:id,reliable:true},capacity:{blockBytes:'67108864'},mounts:[],consumers:[]});
function fixture(){const lv=resource('lv','lv'),f=resource('fs','filesystem',['lv']);lv.details={systemVolumeID:'created',systemVolumeState:'mounted'};f.filesystem='ext4';f.mounts=['/mnt/volume-created'];return {lv,f,summary:{id:'created',name:'存储卷',bytes:'67108864',initialization:'mount',mountPoint:'/mnt/volume-created',fsUUID:'',autoMount:true,filesystemReady:false}}}
test('new filesystem has no review UUID; actual owner state and mount must be verified',()=>{
 const {lv,f,summary}=fixture(),check=()=>verified(summary,'create-system-volume',[lv,f],true,'succeeded');
 assert.equal(check(),true);lv.details.systemVolumeState='preparing';assert.equal(check(),false);lv.details.systemVolumeState='mounted';f.mounts=['/mnt/wrong'];assert.equal(check(),false);f.mounts=[summary.mountPoint];f.identity.uuid='';assert.equal(check(),false);
});
test('existing filesystem result requires the same UUID and never trusts task success alone',()=>{
 const {lv,f,summary}=fixture();summary.fsUUID='fs';assert.equal(verified(summary,'mount-system-volume',[lv,f],true,'succeeded'),true);
 f.identity.uuid='replacement';assert.equal(verified(summary,'mount-system-volume',[lv,f],true,'succeeded'),false);f.identity.uuid='fs';
 assert.equal(verified(summary,'mount-system-volume',[lv,f],false,'succeeded'),false);assert.equal(verified(summary,'mount-system-volume',[lv,f],true,'failed'),false);assert.equal(verified(summary,'mount-system-volume',[lv,{...lv,id:'duplicate'},f],true,'succeeded'),false);
});
test('raw format-only and unmount results reflect actual filesystem and mounts',()=>{
 const {lv,f,summary}=fixture();summary.initialization='raw';lv.details.systemVolumeState='unformatted';assert.equal(verified(summary,'create-system-volume',[lv],true,'succeeded'),true);assert.equal(verified(summary,'create-system-volume',[lv,f],true,'succeeded'),false);
 summary.initialization='format';lv.details.systemVolumeState='formatted';f.mounts=[];assert.equal(verified(summary,'create-system-volume',[lv,f],true,'succeeded'),true);summary.initialization='mount';summary.fsUUID='fs';assert.equal(verified(summary,'unmount-system-volume',[lv,f],true,'succeeded'),true);f.mounts=[summary.mountPoint];assert.equal(verified(summary,'unmount-system-volume',[lv,f],true,'succeeded'),false);
});
test('mount policy release requires fresh UUID and absent configured mount',()=>{
 const {lv,f,summary}=fixture();summary.fsUUID='fs';f.mounts=[];lv.details.systemVolumeState='formatted';
 f.details.configuredMount='/mnt/old';
 assert.equal(verified(summary,'release-system-volume-mount',[lv,f],true,'succeeded'),false);
 delete f.details.configuredMount;
 assert.equal(verified(summary,'release-system-volume-mount',[lv,f],true,'succeeded'),true);
 f.identity.uuid='replacement';
 assert.equal(verified(summary,'release-system-volume-mount',[lv,f],true,'succeeded'),false);
});

test('partial growth cannot be reported complete from LV size and task success alone',()=>{
 const {lv,f,summary}=fixture();summary.bytes=lv.capacity.blockBytes='268435456';summary.fsUUID='fs';f.capacity.filesystemBytes='134217728';
 for(const action of ['grow-system-volume','grow-system-filesystem']){
  assert.equal(verified(summary,action,[lv,f],true,'succeeded'),false);
  f.capacity.filesystemBytes='268435456';assert.equal(verified(summary,action,[lv,f],true,'succeeded'),true);
  f.identity.uuid='replacement';assert.equal(verified(summary,action,[lv,f],true,'succeeded'),false);
  f.identity.uuid='fs';assert.equal(verified(summary,action,[lv,f],false,'succeeded'),false);
  f.capacity.filesystemBytes='134217728';
 }
});
test('deletion requires a succeeded task and fresh inventory without the original volume',()=>{
 const {lv}=fixture();
 assert.equal(deleted('created',[lv],true,'succeeded'),false);
 assert.equal(deleted('created',[],false,'succeeded'),false);
 assert.equal(deleted('created',[],true,'failed'),false);
 assert.equal(deleted(undefined,[],true,'succeeded'),false);
 assert.equal(deleted('created',[],true,'succeeded'),true);
});
