const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const ts=require('typescript'),vue=require('vue'),{parse,compileScript}=require('@vue/compiler-sfc');
const source=fs.readFileSync('web/src/storage/StorageDockerHandoff.vue','utf8');
const compiled=ts.transpileModule(compileScript(parse(source).descriptor,{id:'docker-unknown-acceptance'}).content,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText;
class Rejected extends Error{}
const accepted='a'.repeat(64),pendingStore='quickstart.storage.docker.pending.v1';
const settle=async()=>{await vue.nextTick();await new Promise(setImmediate)};
async function mount({knownRejection=false,refreshFails=false,acknowledged=true,acceptedTask=false,taskResult,statusResult}={}){
 const storage=new Map(),mounted=[],disposed=[],submissions=[];let reads=0;
 const module={exports:{}},dependencies={
  vue:{...vue,onMounted:f=>mounted.push(f),onBeforeUnmount:f=>disposed.push(f)},
  '/@/plugins/i18n':{useGettext:()=>({$gettext:v=>v})},
  './useStorageQuery':{useStorageQuery:()=>({state:vue.reactive({readState:'fresh',snapshot:{resources:[{id:'target',kind:'filesystem',filesystem:'ext4',mounts:['/mnt/target'],identity:{uuid:'target'}}],capabilities:[{feature:'authorization',state:'ready'}]}})})},
  './types':{capacityLabel:v=>v,storageReviewKey:()=>''},
  './dockerTarget':{dockerTargetIssue:()=>''},
  './StoragePendingSubmission.vue':{},'./ext4Client':{Ext4RejectedError:Rejected},
  './dockerClient':{
   recommendedDockerMode:runtime=>runtime?.workloadKnown===true&&runtime.workloadEmpty===true?'switch':'copy',
   readDockerStatus:async()=>{if(++reads>1&&refreshFails)throw Error('status read unavailable');return statusResult||{canPlan:true,handoff:null,runtime:null,ready:false,reason:'',recovery:''}},
   planDocker:async()=>({plan:{},confirmation:'/mnt/target/docker'}),verifyDockerPreview:()=>{},readDockerTask:async()=>taskResult||({state:'running',targetPath:'/mnt/target/docker',steps:[{name:'复制Docker数据（保留原目录）',state:'running'}]}),
   applyDocker:async(preview,key,confirmation,acknowledged)=>{submissions.push({key,confirmation,acknowledged});if(acceptedTask)return accepted;throw knownRejection?new Rejected('DOCKER_SPACE_INSUFFICIENT'):new Error('Failed to fetch')}
  }
 };
 vm.runInNewContext(compiled,{module,exports:module.exports,require:name=>{assert.ok(name in dependencies,name);return dependencies[name]},Error,Date,AbortController,setTimeout,clearTimeout,window:{dispatchEvent:()=>{}},Event:class{},crypto:{getRandomValues:a=>a.fill(42)},sessionStorage:{getItem:k=>storage.get(k)||null,setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)}});
 const bindings=module.exports.default.setup({preferredResourceId:'target'}, {expose(){}});
 mounted.forEach(f=>f());await settle();
 bindings.begin();await bindings.preflight();bindings.acknowledged.value=acknowledged;
 await bindings.apply();await settle();
 return {bindings,storage,submissions,reads:()=>reads,dispose:()=>disposed.forEach(f=>f())};
}
test('the visible target and one acknowledgement are enough to submit the signed migration',async()=>{
 const c=await mount({acknowledged:false});try{
  assert.equal(c.bindings.preview.value?.confirmation,'/mnt/target/docker');
  assert.equal(c.submissions.length,0);
  c.bindings.acknowledged.value=true;
  await c.bindings.apply();
  assert.equal(c.submissions.length,1);
  assert.equal(c.submissions[0].confirmation,'/mnt/target/docker');
  assert.equal(c.submissions[0].acknowledged,true);
 }finally{c.dispose()}
});
test('Docker dialog selects path-only for proven empty data and copy for unknown data',async()=>{
 const status=known=>({canPlan:true,handoff:null,runtime:{path:'/mnt/old/docker',running:true,workloadKnown:known,workloadEmpty:known},ready:false,reason:'',recovery:''});
 const empty=await mount({statusResult:status(true)});
 try{assert.equal(empty.bindings.mode.value,'switch')}finally{empty.dispose()}
 const unknown=await mount({statusResult:status(false)});
 try{assert.equal(unknown.bindings.mode.value,'copy')}finally{unknown.dispose()}
});
test('an accepted migration with a failed execution step never reports completion',async()=>{
 const c=await mount({acceptedTask:true,taskResult:{state:'failed',targetPath:'/mnt/target/docker',steps:[{name:'准备并核对目标UUID挂载',state:'failed',error:'APP_VOLUME_TARGET_APPLICATION_BUSY'}]}});try{
  assert.equal(c.bindings.taskState.value,'failed');
  assert.equal(c.bindings.taskVerified.value,false);
  assert.match(c.bindings.progressIssue.value,/准备并核对目标UUID挂载.*旧任务使用了过时的目标校验/);
 }finally{c.dispose()}
});
test('a succeeded task needs the actual Docker root to match its target before reporting success',async()=>{
 const statusResult={canPlan:true,handoff:{phase:'active',parameters:{target:{path:'/mnt/old/docker'}}},runtime:{path:'/mnt/old/docker'},ready:true,reason:'',recovery:''};
 const c=await mount({acceptedTask:true,taskResult:{state:'succeeded',targetPath:'/mnt/target/docker',steps:[]},statusResult});try{
  assert.equal(c.bindings.taskVerified.value,false);
  assert.match(c.bindings.progressIssue.value,/实际目录尚未核实/);
 }finally{c.dispose()}
});
test('original task lookup clears obsolete submit error and pending without another apply',async()=>{
 const c=await mount();try{
  assert.equal(c.bindings.error.value,'提交结果待核实，请先查询原任务。');assert.equal(c.submissions.length,1);
  const key=c.storage.get(pendingStore);assert.match(key,/^[a-f0-9]{32}$/);assert.equal(key,c.submissions[0].key);
  c.bindings.found(accepted);await settle();
  assert.equal(c.bindings.taskRunning.value,true);assert.match(c.bindings.taskStep.value,/复制Docker数据/);
  assert.equal(c.bindings.error.value,'');assert.equal(c.bindings.taskId.value,accepted);
  assert.equal(c.bindings.pending.value,'');assert.equal(c.storage.has(pendingStore),false);
  assert.equal(c.submissions.length,1);assert.equal(c.reads(),2);
 }finally{c.dispose()}
});
test('explicit backend rejection retains its reason while clearing an unaccepted receipt',async()=>{
 const c=await mount({knownRejection:true});try{
  assert.equal(c.bindings.error.value,'DOCKER_SPACE_INSUFFICIENT');assert.equal(c.bindings.taskId.value,'');
  assert.equal(c.bindings.pending.value,'');assert.equal(c.storage.has(pendingStore),false);assert.equal(c.submissions.length,1);
 }finally{c.dispose()}
});
test('a later status read failure remains visible with the confirmed original task',async()=>{
 const c=await mount({refreshFails:true});try{
  c.bindings.found(accepted);await settle();
  assert.equal(c.bindings.error.value,'status read unavailable');assert.equal(c.bindings.taskId.value,accepted);
  assert.equal(c.bindings.pending.value,'');assert.equal(c.submissions.length,1);
 }finally{c.dispose()}
});
