const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function loader(extra={}){const cache=new Map();return function load(name){if(cache.has(name))return cache.get(name);const module={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Error,Set,Date,...extra,require:p=>load(p.replace('./',''))});cache.set(name,module.exports);return module.exports}}
const client=loader()('sandboxMaintenanceClient'),before='11111111-1111-4111-8111-111111111111',after='22222222-2222-4222-8222-222222222222',fsUUID='33333333-3333-4333-8333-333333333333',base='44444444-4444-4444-8444-444444444444';
function fixture(action='exit'){
 const binding={action,resourceId:'lv:original-root',sourceId:'root',rootTaskId:'a'.repeat(64),beforeBootId:before,...(action==='release'?{exitTaskId:'9'.repeat(64)}:{})},volume={id:'root',uuid:'original-root',name:'vol_root',purpose:'generic',initialization:'raw',fsUUID,reservationBytes:'4294967296'},root={taskId:binding.rootTaskId,volume,pool:{id:'pool'},firmwareId:'b'.repeat(64),beforeBootId:base,observedBootId:before,baseUuid:base,phase:action==='exit'||action==='reset'||action==='commit'?'active':'exited'},parameters={action,root,beforeBootId:before,controlDigest:'c'.repeat(64),registryDigest:'d'.repeat(64),maintenanceDigest:'e'.repeat(64),pointHistoryDigest:'f'.repeat(64),...(action==='release'?{exitTaskId:binding.exitTaskId,startupDigest:'8'.repeat(64)}:{})},plan={signature:'fixture-only',expiresAt:'2026-12-02T00:00:00Z',request:{action:'root-sandbox-'+action,targets:[{id:binding.resourceId,mode:'maintain'}],parameters},check:{resources:[]}},preview={action,resourceId:binding.resourceId,name:volume.name,bytes:volume.reservationBytes,confirmation:client.maintenanceConfirmation(action),impact:'保留原卷与文件',plan},task={id:'1'.repeat(64),state:'awaiting-reboot',createdAt:'2026-12-01T00:00:00Z',updatedAt:'2026-12-01T00:00:00Z',steps:[],plan};if(action==='reset'){parameters.reset={base:{version:1,firmwareId:root.firmwareId,baseUuid:base,digest:'1'.repeat(64),objects:1,bytes:'0'},runtime:{protocol:'quickstart-root-runtime-v1',backendSHA256:'2'.repeat(64),guardSHA256:'3'.repeat(64),serviceSHA256:'4'.repeat(64),webSHA256:'5'.repeat(64)},mountConfig:{version:1,sha256:'6'.repeat(64)}};preview.impact='清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。'}if(action==='commit'){parameters.commit={base:{version:1,firmwareId:root.firmwareId,baseUuid:base,digest:'1'.repeat(64),objects:1,bytes:'0'},runtime:{protocol:'quickstart-root-runtime-v1',backendSHA256:'2'.repeat(64),guardSHA256:'3'.repeat(64),serviceSHA256:'4'.repeat(64),webSHA256:'5'.repeat(64)},currentFstabSHA256:'6'.repeat(64)};preview.impact='将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。'}return{binding,preview,task};
}
test('maintenance signed review and original task retain root identity, action and before boot',()=>{
 for(const action of ['exit','reenter','release','reset','commit']){const {binding,preview,task}=fixture(action),raw=JSON.stringify(preview.plan);assert.equal(client.decodeMaintenancePreview(preview,binding),preview);assert.equal(client.decodeMaintenanceTask(task,binding).id,task.id);assert.equal(JSON.stringify(preview.plan),raw);
 for(const change of ['action','task','root','source','boot','mode','format','phase','filesystem','digest','extra-target','claim']){
  const copy=JSON.parse(JSON.stringify(preview)),p=copy.plan.request.parameters;
  if(change==='action')copy.plan.request.action='root-sandbox-'+(action==='reset'?'exit':'reset');if(change==='task')p.root.taskId='2'.repeat(64);if(change==='root')p.root.volume.uuid='other';if(change==='source')p.root.volume.id='other';if(change==='boot')p.beforeBootId=after;if(change==='mode')copy.plan.request.targets[0].mode='erase';if(change==='format')p.root.volume.initialization='format';if(change==='phase')p.root.phase=action==='exit'||action==='reset'||action==='commit'?'exited':'active';if(change==='filesystem')p.root.volume.fsUUID='bad';if(change==='digest')p.pointHistoryDigest='bad';if(change==='extra-target')copy.plan.request.targets.push(copy.plan.request.targets[0]);if(change==='claim')copy.plan.request.rootSandboxClaim={volumeId:'root',taskId:binding.rootTaskId};
  assert.throws(()=>client.decodeMaintenancePreview(copy,binding),undefined,change);assert.throws(()=>client.decodeMaintenanceTask({...task,plan:copy.plan},binding),undefined,change);
 }
 }
});
test('maintenance receipt storage failure prevents acceptance and reload retains original boot and root',()=>{
 const values=new Map(),storage={getItem:k=>values.get(k)||null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)},pending=loader({sessionStorage:storage})('sandboxMaintenancePending'),{binding}=fixture(),record={...binding,key:'2'.repeat(32)};
 pending.saveMaintenancePending(record);assert.equal(JSON.stringify(pending.readMaintenancePending()),JSON.stringify(record));assert.throws(()=>pending.saveMaintenancePending({...record,action:'erase'}));storage.setItem=()=>{throw Error('disabled')};assert.throws(()=>pending.saveMaintenancePending({...record,key:'3'.repeat(32)}));assert.equal(pending.readMaintenancePending().key,record.key);
});
test('maintenance success requires verified actual new boot and exact original association',()=>{
 for(const action of ['exit','reenter','reset']){const {binding,task}=fixture(action);task.state='succeeded';task.response={action,rootTaskId:binding.rootTaskId,resourceId:binding.resourceId,fsUuid:fsUUID,bootId:after,state:action==='exit'?'stopped':'running'};
  const status={state:task.response.state,readState:'fresh',bootId:after,association:{taskId:binding.rootTaskId,resourceId:binding.resourceId,volumeId:binding.sourceId},maintenance:{...binding,taskId:task.id,phase:'done',taskState:'succeeded'},current:{kind:action==='exit'?'base':'managed-lv',resourceId:action==='exit'?'base':binding.resourceId,uuid:action==='exit'?base:fsUUID}};
  assert.equal(client.decodeMaintenanceTask(task,binding).response.bootId,after);assert.equal(client.maintenanceObserved(task,binding,status),true);
  assert.equal(client.maintenanceObserved(task,binding,{...status,readState:'stale'}),false);assert.equal(client.maintenanceObserved(task,binding,{...status,bootId:before}),false);assert.equal(client.maintenanceObserved(task,binding,{...status,maintenance:{...status.maintenance,taskId:'9'.repeat(64)}}),false);assert.equal(client.maintenanceObserved(task,binding,{...status,association:{...status.association,taskId:'9'.repeat(64)}}),false);assert.equal(client.maintenanceObserved({...task,response:undefined},binding,status),false);
  for(const response of [{...task.response,bootId:before},{...task.response,fsUuid:base},{...task.response,rootTaskId:'9'.repeat(64)},{...task.response,state:'failed'}])assert.throws(()=>client.decodeMaintenanceTask({...task,response},binding));
 }
});

test('release binds the verified original exit and startup config, retaining unknown acceptance on reload',()=>{
 const {binding,preview,task}=fixture('release');assert.equal(preview.confirmation,'解除关联');
 for(const mutation of ['missing-exit','foreign-exit','startup']){const p=JSON.parse(JSON.stringify(preview));if(mutation==='missing-exit')delete p.plan.request.parameters.exitTaskId;if(mutation==='foreign-exit')p.plan.request.parameters.exitTaskId='7'.repeat(64);if(mutation==='startup')p.plan.request.parameters.startupDigest='bad';assert.throws(()=>client.decodeMaintenancePreview(p,binding),undefined,mutation)}
 assert.equal(client.validMaintenanceBinding({...binding,exitTaskId:undefined}),false);
 const values=new Map(),pending=loader({sessionStorage:{getItem:k=>values.get(k)||null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)}})('sandboxMaintenancePending');
 pending.saveMaintenancePending({...binding,key:'3'.repeat(32),taskId:task.id});assert.equal(pending.readMaintenancePending().exitTaskId,binding.exitTaskId);
});
test('release success uses actual base and absent association without requiring or requesting a new boot',()=>{
 const {binding,task}=fixture('release');task.state='succeeded';task.response={action:'release',rootTaskId:binding.rootTaskId,resourceId:binding.resourceId,fsUuid:fsUUID,bootId:before,state:'off'};
 const status={state:'off',readState:'fresh',bootId:before,association:null,current:{kind:'base',uuid:base},maintenance:{...binding,taskId:task.id,phase:'done',taskState:'succeeded'}};
 assert.equal(client.decodeMaintenanceTask(task,binding).response.bootId,before);assert.equal(client.maintenanceObserved(task,binding,status),true);assert.equal(client.maintenanceObserved(task,binding,{...status,bootId:after}),true);
 for(const change of [{association:{taskId:binding.rootTaskId}},{current:{kind:'managed-lv',uuid:fsUUID}},{readState:'stale'},{state:'unknown'},{maintenance:{...status.maintenance,exitTaskId:'8'.repeat(64)}},{maintenance:{...status.maintenance,phase:'armed'}}])assert.equal(client.maintenanceObserved(task,binding,{...status,...change}),false);
 assert.throws(()=>client.decodeMaintenanceTask({...task,response:{...task.response,state:'stopped'}},binding));
});

test('reset review requires complete base runtime and signed mount configuration proof, with no format or alternate scope',()=>{
 const {binding,preview,task}=fixture('reset');assert.equal(preview.confirmation,'重置沙箱并重启');
 for(const mutation of [p=>delete p.reset,p=>delete p.reset.mountConfig,p=>p.reset.mountConfig.version=2,p=>p.reset.mountConfig.sha256='bad',p=>p.reset.base.firmwareId='7'.repeat(64),p=>p.reset.base.baseUuid=after,p=>p.reset.base.bytes='4294967297',p=>p.reset.base.objects=65537,p=>p.reset.runtime.protocol='other',p=>delete p.reset.runtime.webSHA256,p=>p.allowFormat=true,p=>p.operations=[]]){
  const copy=JSON.parse(JSON.stringify(preview));mutation(copy.plan.request.parameters);assert.throws(()=>client.decodeMaintenancePreview(copy,binding));assert.throws(()=>client.decodeMaintenanceTask({...task,plan:copy.plan},binding));
 }
 assert.throws(()=>client.decodeMaintenancePreview({...preview,impact:'格式化卷'},binding));
 const other=fixture('exit');other.preview.plan.request.parameters.reset=preview.plan.request.parameters.reset;assert.throws(()=>client.decodeMaintenancePreview(other.preview,other.binding));
});
test('reset receipts survive reload and only same source completed history may clear after a later ordinary boot',()=>{
 const {binding,task}=fixture('reset');task.state='succeeded';task.response={action:'reset',rootTaskId:binding.rootTaskId,resourceId:binding.resourceId,fsUuid:fsUUID,bootId:after,state:'running'};
 const status={state:'running',readState:'fresh',bootId:base,association:{taskId:binding.rootTaskId,resourceId:binding.resourceId,volumeId:binding.sourceId},maintenance:{...binding,taskId:task.id,phase:'done',taskState:'succeeded'},current:{kind:'managed-lv',resourceId:binding.resourceId,uuid:fsUUID}};
 assert.equal(client.maintenanceObserved(task,binding,status),true);
 for(const patch of [{current:{kind:'base',uuid:base}},{maintenance:{...status.maintenance,action:'reenter'}},{maintenance:{...status.maintenance,rootTaskId:'7'.repeat(64)}},{maintenance:{...status.maintenance,phase:'failed'}},{association:{...status.association,resourceId:'lv:other'}}])assert.equal(client.maintenanceObserved(task,binding,{...status,...patch}),false);
 const values=new Map(),pending=loader({sessionStorage:{getItem:k=>values.get(k)||null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)}})('sandboxMaintenancePending');pending.saveMaintenancePending({...binding,key:'7'.repeat(32),taskId:task.id});assert.equal(pending.readMaintenancePending().action,'reset');assert.equal(pending.readMaintenancePending().rootTaskId,binding.rootTaskId);
});

test('commit signed review requires original base runtime current fstab without reset or formatting scope',()=>{
 const {binding,preview,task}=fixture('commit');assert.equal(preview.confirmation,'回写基础系统并重启');
 for(const mutate of [p=>delete p.commit,p=>p.commit.base.firmwareId='7'.repeat(64),p=>p.commit.base.baseUuid=after,p=>p.commit.base.bytes='4294967297',p=>p.commit.base.objects=65537,p=>p.commit.runtime.protocol='other',p=>delete p.commit.runtime.webSHA256,p=>p.commit.currentFstabSHA256='bad',p=>p.reset={},p=>p.allowFormat=true,p=>p.operations=[]]){
  const copy=JSON.parse(JSON.stringify(preview));mutate(copy.plan.request.parameters);assert.throws(()=>client.decodeMaintenancePreview(copy,binding));assert.throws(()=>client.decodeMaintenanceTask({...task,plan:copy.plan},binding));
 }
 assert.throws(()=>client.decodeMaintenancePreview({...preview,impact:'清理恢复点'},binding));
 const other=fixture('exit');other.preview.plan.request.parameters.commit=preview.plan.request.parameters.commit;assert.throws(()=>client.decodeMaintenancePreview(other.preview,other.binding));
});
test('commit receipt completes only for new basis actual root and original completed history including later ordinary boot',()=>{
 const {binding,task}=fixture('commit');task.state='succeeded';task.response={action:'commit',rootTaskId:binding.rootTaskId,resourceId:binding.resourceId,fsUuid:fsUUID,bootId:after,state:'running',baseDigest:'7'.repeat(64)};
 const status={state:'running',readState:'fresh',bootId:base,association:{taskId:binding.rootTaskId,resourceId:binding.resourceId,volumeId:binding.sourceId},maintenance:{...binding,taskId:task.id,phase:'done',taskState:'succeeded',commitPhase:'prepared',baseVerified:true},current:{kind:'managed-lv',resourceId:binding.resourceId,uuid:fsUUID}};
 assert.equal(client.decodeMaintenanceTask(task,binding).id,task.id);assert.equal(client.maintenanceObserved(task,binding,status),true);
 for(const response of [{...task.response,baseDigest:undefined},{...task.response,baseDigest:'1'.repeat(64)},{...task.response,bootId:before}]){assert.throws(()=>client.decodeMaintenanceTask({...task,response},binding));assert.equal(client.maintenanceObserved({...task,response},binding,{...status,bootId:after}),false)}
 for(const patch of [{current:{kind:'base',uuid:base}},{maintenance:{...status.maintenance,baseVerified:false}},{maintenance:{...status.maintenance,commitPhase:'clearing'}},{maintenance:{...status.maintenance,phase:'failed'}},{association:{...status.association,taskId:'9'.repeat(64)}}])assert.equal(client.maintenanceObserved(task,binding,{...status,...patch}),false);
});

test('only explicit failed plans classify a source block; transport success decode and apply errors never do',async()=>{
 const binding=fixture('commit').binding;
 for(const code of ['ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED','ROOT_COMMIT_SPECIAL_FILE_UNSUPPORTED']){
  const c=loader({fetch:async()=>({ok:true,json:async()=>({success:1,detail:code+': 原目录保留'})})})('sandboxMaintenanceClient');
  await assert.rejects(c.preflightMaintenance(binding),e=>{const block=c.commitPreflightBlock(e);return !!block&&block.retainedDockerSource===(code==='ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED')&&block.reason==='原目录保留'});
  const f=fixture('commit');await assert.rejects(c.applyMaintenance(f.preview,f.binding,'2'.repeat(32)),e=>c.commitPreflightBlock(e)===undefined);
 }
 for(const fetch of [async()=>{throw Error('ROOT_COMMIT_SPECIAL_FILE_UNSUPPORTED: transport')},async()=>({ok:false,json:async()=>({detail:'ROOT_COMMIT_SPECIAL_FILE_UNSUPPORTED: missing envelope'})}),async()=>({ok:true,json:async()=>({success:0,result:{}})})]){
  const c=loader({fetch})('sandboxMaintenanceClient');await assert.rejects(c.preflightMaintenance(binding),e=>c.commitPreflightBlock(e)===undefined);
 }
 assert.equal(client.commitPreflightBlock(new client.MaintenancePreflightError('ROOT_COMMIT_TREE_UNVERIFIED: 未核实')),undefined);
});
