const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function loader(extra={}){const cache=new Map();return function load(name){if(cache.has(name))return cache.get(name);const module={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Error,Set,Date,RegExp,...extra,require:p=>load(p.replace('./',''))});cache.set(name,module.exports);return module.exports}}
const load=loader(),client=load('rootPointClient');
const owner={sourceId:'root',resourceId:'lv:original-root',rootTaskId:'a'.repeat(64),bootId:'11111111-1111-4111-8111-111111111111'};
function review(action='create'){const source={owner:'system',id:owner.sourceId,resourceId:owner.resourceId,kind:'root_overlay',name:'系统沙箱',consistency:'filesystem',generation:1,coverage:[],exclusions:[]},point={id:'b'.repeat(32),sourceId:'root',owner:'system',scope:'root_overlay',name:'旧点',state:action==='cleanup'?'used':'available',consistency:'filesystem',createdAt:'2026-12-01T00:00:00Z'},binding=client.rootPointBinding(owner,{action,pointId:action==='create'?undefined:point.id,restoreTaskId:action==='cleanup'?'e'.repeat(64):undefined});return {binding,raw:{source,point:action==='create'?undefined:point,impact:'固定范围',confirmation:{create:'确认创建恢复点',delete:'确认删除恢复点',inspect:'确认核对原恢复点',restore:'确认使用恢复点',cleanup:'确认清理'}[action],plan:{signature:'fixture-only',request:{action:'recovery-'+action,targets:[{id:owner.resourceId,mode:'maintain'}],parameters:{rootTaskId:owner.rootTaskId,rootBootId:owner.bootId,...(['restore','cleanup'].includes(action)?{rootSnapshotUuid:'snapshot-one',rootBase:{version:1,firmwareId:'f'.repeat(64),baseUuid:'33333333-3333-4333-8333-333333333333',digest:'a'.repeat(64),objects:12,bytes:'1024'},...(action==='cleanup'?{rootRestoreTaskId:'e'.repeat(64)}:{})}:{}),source,draft:{owner:'system',sourceId:'root',action,...(action==='create'?{name:'系统改动恢复点'}:{pointId:point.id})},...(action==='create'?{}:{point})}},check:{resources:[]}}}}}
function task(raw){return {id:'c'.repeat(64),state:'running',createdAt:'2026-12-01T00:00:00Z',updatedAt:'2026-12-01T00:00:00Z',steps:[],plan:raw.plan}}
test('root point review preserves signed JSON and binds the original root, boot, point and action',()=>{
 for(const action of ['create','delete','inspect']){const {raw,binding}=review(action),before=JSON.stringify(raw.plan);assert.equal(client.decodeRootPointReview(raw,binding),raw);assert.equal(JSON.stringify(raw.plan),before);assert.equal(client.decodeRootPointTask(task(raw),binding).id,'c'.repeat(64));
 for(const change of ['root task','boot','source','target','mode','action','point scope']){const copy=JSON.parse(JSON.stringify(raw));if(change==='point scope'&&action==='create')continue;const p=copy.plan.request.parameters;if(change==='root task')p.rootTaskId='d'.repeat(64);if(change==='boot')p.rootBootId='22222222-2222-4222-8222-222222222222';if(change==='source')p.source.kind='system_ext4';if(change==='target')copy.plan.request.targets[0].id='lv:another';if(change==='mode')copy.plan.request.targets[0].mode='erase';if(change==='action')p.draft.action='restore';if(change==='point scope')p.point.scope='offline_ext4';assert.throws(()=>client.decodeRootPointReview(copy,binding),undefined,change);assert.throws(()=>client.decodeRootPointTask(task(copy),binding),undefined,change)}}
});
test('root status rejects ordinary EXT4, Incus and duplicate rows while keeping unknown consistency',()=>{const {raw}=review('delete'),status={sources:[raw.source],points:[{...raw.point,state:'unverified',consistency:'unknown'}],partial:false,retention:'手动保留',readState:'fresh',sampledAt:'2026-12-01T00:00:00Z'};assert.equal(client.decodeRootPointStatus(status).points[0].consistency,'unknown');for(const change of ['ordinary','incus','duplicate','missing sample']){const copy=JSON.parse(JSON.stringify(status));if(change==='ordinary')copy.points[0].scope='offline_ext4';if(change==='incus')copy.sources[0].owner='lighthost';if(change==='duplicate')copy.points.push(copy.points[0]);if(change==='missing sample')copy.sampledAt='';assert.throws(()=>client.decodeRootPointStatus(copy),undefined,change)}});
test('optional name defaults to A and stays within 48 Unicode characters',()=>{assert.equal(client.rootPointBinding(owner,{action:'create',name:'  '}).name,'系统改动恢复点');assert.equal(client.rootPointBinding(owner,{action:'create',name:'名'.repeat(48)}).name.length,48);for(const name of ['名'.repeat(49),'one\ntwo','bad\0name'])assert.throws(()=>client.rootPointBinding(owner,{action:'create',name}));assert.throws(()=>client.rootPointBinding(owner,{action:'delete',pointId:'other'}))});
test('stopped deletion preserves exact exit and snapshot binding across response loss without granting restore',()=>{
 const {raw,binding}=review('delete'),p=raw.plan.request.parameters;p.rootExitTaskId='e'.repeat(64);p.rootSnapshotUuid='stopped-snapshot';p.point.state='unknown';p.point.reason='ROOT_STOPPED_RETAINED: retained';const signed=JSON.stringify(raw.plan),bound=client.bindRootPointReview(client.decodeRootPointReview(raw,binding),binding);assert.equal(bound.rootExitTaskId,p.rootExitTaskId);assert.equal(bound.rootSnapshotUuid,p.rootSnapshotUuid);assert.equal(JSON.stringify(raw.plan),signed);
 for(const mode of ['exit','snapshot','origin','create']){const copy=JSON.parse(JSON.stringify(raw)),v=copy.plan.request.parameters;if(mode==='exit')v.rootExitTaskId='f'.repeat(64);if(mode==='snapshot')v.rootSnapshotUuid='foreign-point';if(mode==='origin')v.rootSnapshotUuid=owner.resourceId.slice(3);if(mode==='create')v.draft.action='create';assert.throws(()=>client.decodeRootPointTask(task(copy),bound),undefined,mode)}
 const values=new Map(),store={getItem:k=>values.get(k)||null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)},pending=loader({sessionStorage:store})('rootPointPending');pending.saveRootPointPending({...bound,key:'d'.repeat(32)});assert.equal(pending.readRootPointPending().rootExitTaskId,p.rootExitTaskId);assert.equal(pending.readRootPointPending().rootSnapshotUuid,p.rootSnapshotUuid);assert.throws(()=>pending.saveRootPointPending({...bound,rootSnapshotUuid:undefined,key:'f'.repeat(32)}));
});
test('reload retains exact unknown-acceptance binding; failed storage prevents apply',()=>{const data=new Map(),storage={getItem:k=>data.get(k)||null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)},pending=loader({sessionStorage:storage})('rootPointPending'),{binding}=review('delete'),receipt={...binding,key:'d'.repeat(32)};pending.saveRootPointPending(receipt);assert.equal(JSON.stringify(pending.readRootPointPending()),JSON.stringify(receipt));storage.setItem=()=>{throw Error('disabled')};assert.throws(()=>pending.saveRootPointPending({...receipt,key:'e'.repeat(32)}));assert.equal(pending.readRootPointPending().key,receipt.key);pending.saveRootPointPending(undefined);assert.equal(pending.readRootPointPending(),undefined)});

test('task success alone cannot settle creation or deletion against a cached or unavailable list',()=>{for(const action of ['create','delete']){const {binding,raw}=review(action),point={id:'b'.repeat(32),sourceId:'root',owner:'system',scope:'root_overlay',name:'系统改动恢复点',state:action==='create'?'available':'deleted',consistency:'filesystem',createdAt:'2026-12-01T00:00:00Z'},done={...task(raw),state:'succeeded',response:{point}},status={sources:[raw.source],points:[point],partial:false,retention:'保留',readState:'fresh',sampledAt:'2026-12-01T00:00:00Z'};assert.equal(client.rootPointObserved(done,binding,status),true);assert.equal(client.rootPointObserved(done,binding,{...status,readState:'stale'}),false);assert.equal(client.rootPointObserved(done,binding,{...status,points:[]}),false);assert.equal(client.rootPointObserved({...done,response:undefined},binding,status),false);assert.equal(client.rootPointObserved(done,binding,{...status,points:[{...point,id:'e'.repeat(32)}]}),false)}});

test('creation can settle a retained filesystem point whose runtime is unqualified without granting restoration',()=>{
 const {binding,raw}=review('create'),point={id:'b'.repeat(32),sourceId:'root',owner:'system',scope:'root_overlay',name:'系统改动恢复点',state:'available',consistency:'filesystem',createdAt:'2026-12-01T00:00:00Z'},done={...task(raw),state:'succeeded',response:{point}},current={...point,state:'unknown',reason:'ROOT_RECOVERY_RUNTIME_UNVERIFIED: 保留原点'},status={sources:[raw.source],points:[current],partial:false,retention:'保留',readState:'fresh',sampledAt:'2026-12-01T00:00:00Z'};
 assert.equal(client.rootPointObserved(done,binding,status),true);
 assert.equal(client.rootPointObserved(done,binding,{...status,points:[{...current,reason:'UNKNOWN: 无法核实快照'}]}),false);
 assert.equal(client.rootPointObserved(done,binding,{...status,readState:'stale'}),false);
 assert.equal(current.state,'unknown');
});

test('restore and cleanup retain exact snapshot/base/parent proof without altering signed JSON',()=>{
 for(const action of ['restore','cleanup']){
  const {raw,binding}=review(action),before=JSON.stringify(raw.plan),decoded=client.decodeRootPointReview(raw,binding),bound=client.bindRootPointReview(decoded,binding);
  assert.equal(bound.rootSnapshotUuid,'snapshot-one');assert.equal(bound.rootBase.digest,'a'.repeat(64));assert.equal(JSON.stringify(raw.plan),before);
  for(const change of ['snapshot','base','consistency','state','parent','source-snapshot']){
   const copy=JSON.parse(JSON.stringify(raw)),p=copy.plan.request.parameters;
   if(change==='snapshot')p.rootSnapshotUuid='other-snapshot';
   if(change==='base')p.rootBase.digest='b'.repeat(64);
   if(change==='consistency')p.point.consistency='unknown';
   if(change==='state')p.point.state=action==='restore'?'used':'available';
   if(change==='parent')p.rootRestoreTaskId='d'.repeat(64);
   if(change==='source-snapshot')p.rootSnapshotUuid=owner.resourceId.slice(3);
   assert.throws(()=>client.decodeRootPointTask(task(copy),bound),undefined,action+' '+change);
  }
 }
});

test('root restore base proof follows actual production decimal-string wire format',()=>{
 const intent=JSON.parse(fs.readFileSync('docs/product/storage-production-20261130/M4/points/root-restore-http-outcome-r1/review.json','utf8')).intent;
 const {raw}=review('restore'),root=intent.root,source={...raw.source,id:root.volume.id,resourceId:'lv:'+root.volume.uuid},point={...raw.point,id:intent.pointId,sourceId:root.volume.id};
 raw.source=source;raw.point=point;raw.plan.request.targets[0].id=source.resourceId;
 Object.assign(raw.plan.request.parameters,{rootTaskId:root.taskId,rootBootId:intent.beforeBootId,rootSnapshotUuid:intent.snapshotUuid,rootBase:intent.base,source,point,draft:{owner:'system',sourceId:root.volume.id,action:'restore',pointId:intent.pointId}});
 const binding=client.rootPointBinding({sourceId:root.volume.id,resourceId:source.resourceId,rootTaskId:root.taskId,bootId:intent.beforeBootId},{action:'restore',pointId:intent.pointId}),bound=client.bindRootPointReview(client.decodeRootPointReview(raw,binding),binding);
 assert.equal(typeof bound.rootBase.bytes,'string');assert.equal(bound.rootBase.bytes,intent.base.bytes);
 for(const bytes of [Number(intent.base.bytes),'4294967297','-1','1e4','01']){const copy=JSON.parse(JSON.stringify(raw));copy.plan.request.parameters.rootBase.bytes=bytes;assert.throws(()=>client.decodeRootPointReview(copy,binding),undefined,String(bytes))}
});

test('restore receipts require durable proof and settle only verified new boot plus used history',()=>{
 const values=new Map(),storage={getItem:k=>values.get(k)||null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)},pending=loader({sessionStorage:storage})('rootPointPending');
 for(const action of ['restore','cleanup']){
  const {raw,binding}=review(action),bound=client.bindRootPointReview(raw,binding),record={...bound,key:'d'.repeat(32)};
  pending.saveRootPointPending(record);assert.equal(pending.readRootPointPending().rootSnapshotUuid,'snapshot-one');
  assert.throws(()=>pending.saveRootPointPending({...binding,key:'e'.repeat(32)}));assert.equal(pending.readRootPointPending().key,record.key);
  const point={...raw.point,state:'used'},status={sources:[raw.source],points:[point],partial:false,retention:'保留',readState:'fresh',sampledAt:'2026-12-01T00:00:00Z'},response={pointId:point.id,restoreTaskId:bound.restoreTaskId,restoreState:'verified',cleanupState:'done',observation:{bootId:'22222222-2222-4222-8222-222222222222',lvUuid:'original-root',fsUuid:'44444444-4444-4444-8444-444444444444'}},done={...task(raw),state:'succeeded',response};
  assert.equal(client.rootPointObserved(done,bound,status),true);
  assert.equal(client.rootPointObserved(done,bound,{...status,readState:'stale'}),false);
  assert.equal(client.rootPointObserved(done,bound,{...status,points:[{...point,state:'available'}]}),false);
  assert.equal(client.rootPointObserved({...done,response:{...response,cleanupState:'pending'}},bound,status),false);
  if(action==='restore')assert.equal(client.rootPointObserved({...done,response:{...response,observation:{...response.observation,bootId:owner.bootId}}},bound,status),false);
  else assert.equal(client.rootPointObserved({...done,response:{...response,restoreTaskId:'f'.repeat(64)}},bound,status),false);
 }
});
