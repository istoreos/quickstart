const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const vue=require('vue'),{parse,compileScript}=require('@vue/compiler-sfc');
const beforeBoot='11111111-1111-4111-8111-111111111111',original='a'.repeat(64),accepted='b'.repeat(64),resourceId='lv:root-volume';
const cache=new Map();
function client(file='sandboxClient'){
 if(cache.has(file))return cache.get(file);
 const module={exports:{}};
 vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+file+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Error,Set,Date,require:p=>client(p.replace('./',''))});
 cache.set(file,module.exports);return module.exports;
}
function status(adopted){return {state:adopted?'starting':'failed',readState:'fresh',bootId:beforeBoot,sampledAt:'2026-11-30T00:00:00Z',reason:'',enableReason:'已有原卷',resumeReason:'',pointReason:'尚未接入',maintenanceReason:'尚未接入',candidates:[],current:{identityReliable:true,kind:'base',name:'基础根',path:'/dev/sda3',filesystemId:'fs:base',resourceId:'part:base',uuid:beforeBoot,lvUuid:'',vgUuid:'',root:{upper:'/overlay/upper',work:'/overlay/work',lower:'/',mountPoint:'/overlay',device:'8:3',filesystem:'ext4'},capacity:{blockBytes:'2147483648',filesystemBytes:'2147483648',usedBytes:null,availableBytes:null}},association:{resourceId,volumeId:'volume',name:'原卷',bytes:'4294967296',taskId:adopted?accepted:original,taskState:adopted?'running':'succeeded',phase:adopted?'initializing':'boot-failed',reason:'本次未启用，原卷保留'}}}
function task(state,foreign){return {id:accepted,state,createdAt:'2026-11-30T00:00:00Z',updatedAt:'2026-11-30T00:00:00Z',error:state==='failed'?'初始化意图保存前拒绝':undefined,steps:[],plan:{check:{resources:[]},request:{action:'root-sandbox-enable',parameters:{kind:'resume',allowFormat:false,beforeBootId:beforeBoot,previousTaskId:original,volume:{id:'volume',uuid:foreign?'another-volume':'root-volume',reservationBytes:'4294967296',purpose:'generic',initialization:'raw'}}}}}}
const source=fs.readFileSync(process.env.QS_SANDBOX_FLOW_SOURCE||'web/src/storage/StorageSandboxFlow.vue','utf8');
const compiled=ts.transpileModule(compileScript(parse(source).descriptor,{id:'sandbox-production-refresh'}).content,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText;
async function mount({state='failed',unavailable=false,foreign=false,adopted=false}={}){
 const mounted=[],disposed=[],saves=[];let pending={key:'c'.repeat(32),resourceId,kind:'resume',beforeBootId:beforeBoot,taskId:accepted},submissions=0,exposed;
 const module={exports:{}};
 const dependencies={
  vue:{...vue,onMounted:f=>mounted.push(f),onBeforeUnmount:f=>disposed.push(f)},
  './types':{capacityLabel:v=>v},
  './attentionClient':{resourceAlias:()=>'',useAttention:()=>({state:{state:{aliases:[]}}})},
  './sandboxClient':{...client(),readSandboxStatus:async()=>client().decodeSandboxStatus(status(adopted)),readSandboxTask:async(id,expected)=>{if(unavailable)throw Error('连接中断');assert.equal(id,accepted);return client().decodeSandboxTask(task(state,foreign),expected)},preflightSandbox:async()=>{submissions++;throw Error('unexpected submit')},applySandbox:async()=>{submissions++;throw Error('unexpected submit')}},
  './sandboxPending':{readSandboxPending:()=>pending,saveSandboxPending:v=>{saves.push(v);pending=v},sandboxSubmissionKey:()=>{throw Error('must not generate a new key')}},
  './rootPointPending':{readRootPointPending:()=>undefined},
  './StoragePendingSubmission.vue':{},
  './StorageSandboxPoints.vue':{},
  './StorageSandboxMaintenance.vue':{}
 };
 vm.runInNewContext(compiled,{module,exports:module.exports,require:name=>{assert.ok(name in dependencies,name);return dependencies[name]},Error,Set,Map,Date,AbortController,setTimeout:()=>1,clearTimeout:()=>{}});
 const bindings=module.exports.default.setup({resources:[],canManage:true},{expose:v=>{exposed=v},emit:()=>{}});
 mounted.forEach(f=>f());for(let i=0;i<3;i++)await new Promise(setImmediate);
 return {bindings,exposed,saves,pending:()=>pending,submissions:()=>submissions,dispose:()=>disposed.forEach(f=>f())};
}
test('accepted failure before replacing the original owner releases only the terminal browser receipt',async()=>{
 const c=await mount();try{assert.equal(c.pending(),undefined);assert.equal(c.exposed.actionDisabled.value,false);assert.equal(c.bindings.taskId.value,accepted);assert.match(c.bindings.message.value,/意图保存前拒绝/);assert.equal(c.submissions(),0);assert.equal(c.bindings.status.value.association.taskId,original)}finally{c.dispose()}
});
test('unknown, unrelated and still active tasks retain the original receipt and never resubmit',async()=>{
 for(const scenario of [{unavailable:true},{foreign:true},{state:'queued'},{state:'running'},{state:'awaiting-reboot'}]){const c=await mount(scenario);try{assert.equal(c.pending().taskId,accepted);assert.equal(c.pending().key,'c'.repeat(32));assert.equal(c.exposed.actionDisabled.value,true);assert.equal(c.saves.length,0);assert.equal(c.submissions(),0)}finally{c.dispose()}}
});
test('interrupted or completed previous acceptance can settle while the backend retains its current owner',async()=>{
 for(const state of ['interrupted','succeeded']){const c=await mount({state});try{assert.equal(c.pending(),undefined);assert.equal(c.bindings.status.value.association.taskId,original);assert.equal(c.bindings.taskId.value,accepted);assert.equal(c.submissions(),0)}finally{c.dispose()}}
});
test('a fresh backend association takes over progress after its acceptance is known',async()=>{
 const c=await mount({adopted:true,state:'running'});try{assert.equal(c.pending(),undefined);assert.equal(c.bindings.taskId.value,accepted);assert.equal(c.exposed.actionDisabled.value,true);assert.equal(c.bindings.status.value.state,'starting');assert.equal(c.submissions(),0)}finally{c.dispose()}
});
test('stopped point confirmation owns the footer before original-volume reentry',async()=>{
 const c=await mount();try{let deletes=0,reenters=0;c.bindings.status.value={...status(false),state:'stopped',association:{...status(false).association,phase:'exited'}};c.bindings.rootPoints.value={editing:true,actionLabel:'确认删除',actionDisabled:false,submit:async()=>{deletes++}};c.bindings.rootMaintenance.value={editing:false,queryOnly:false,canOpen:()=>true,open:async()=>{reenters++}};assert.equal(c.exposed.actionLabel.value,'确认删除');assert.equal(c.exposed.actionDisabled.value,false);await c.exposed.submit();assert.equal(deletes,1);assert.equal(reenters,0);c.bindings.rootPoints.value.editing=false;assert.equal(c.exposed.actionLabel.value,'重新开启');await c.exposed.submit();assert.equal(reenters,1);assert.equal(deletes,1)}finally{c.dispose()}
});
