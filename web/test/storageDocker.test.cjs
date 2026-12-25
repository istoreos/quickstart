const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function load(fetcher=fetch){const cache={};function get(name){if(cache[name])return cache[name];const module={exports:{}};cache[name]=module.exports;vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Error,Date,fetch:fetcher,require:p=>get(p.replace('./',''))});return cache[name]=module.exports}return get('dockerClient')}
const evidence=()=>JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M06/initial/vm-resume-files-development-2.json','utf8')).result;
test('Docker path-only switch is recommended only for a proven empty workload',()=>{
 const c=load(),runtime=evidence().status.runtime;
 assert.equal(c.recommendedDockerMode(runtime),'copy');
 for(const [known,empty,want] of [[false,false,'copy'],[true,false,'copy'],[true,true,'switch']]){
  assert.equal(c.recommendedDockerMode({...runtime,workloadKnown:known,workloadEmpty:empty}),want);
 }
 const invalid=evidence().status;invalid.runtime.workloadKnown=false;invalid.runtime.workloadEmpty=true;
 assert.throws(()=>c.decodeDockerStatus(invalid),/状态响应不完整/);
});
test('Docker review refuses an empty-source switch if the signed plan sees new data',()=>{
 const c=load(),f=reviewFixture();f.draft.mode='switch';f.p.mode='switch';f.p.targetContents='empty';
 f.p.plan.request.parameters.mode='switch';f.p.plan.request.parameters.targetContents='empty';
 f.status.runtime.workloadKnown=true;f.status.runtime.workloadEmpty=true;
 f.p.plan.request.parameters.runtime={workloadKnown:true,workloadEmpty:true};
 assert.doesNotThrow(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target));
 f.p.plan.request.parameters.runtime.workloadEmpty=false;
 assert.throws(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target),/重新核对/);
});
test('Docker handoff preserves exact signed identities and one persistent submission key',async()=>{let sent;const c=load(async(url,init)=>{sent={url,init,body:JSON.parse(init.body)};return new Response(JSON.stringify({success:0,result:{id:'a'.repeat(64)}}))});const p=c.decodeDockerPreview(evidence().preview);p.requiredBytes='9007199254740993';assert.equal(await c.applyDocker(p,'same-stored-key',p.confirmation,true),'a'.repeat(64));assert.equal(sent.url,'/cgi-bin/luci/istore/storage/v1/docker/apply/');assert.equal(sent.init.credentials,'same-origin');assert.deepEqual(sent.body.plan,p.plan);assert.equal(sent.body.idempotencyKey,'same-stored-key');assert.equal(p.requiredBytes,'9007199254740993')});
test('Docker read status keeps incomplete handoff and recovery distinct from running',()=>{const c=load(),s=evidence().status;s.ready=false;s.handoff.phase='starting';s.reason='startup not verified';s.recovery='continue new root';const decoded=c.decodeDockerStatus(s);assert.equal(decoded.runtime.running,true);assert.equal(decoded.ready,false);assert.equal(decoded.handoff.phase,'starting')});
test('incomplete Docker response cannot become an applicable plan or current state',()=>{const c=load();for(const mutate of [p=>p.plan=null,p=>p.target=null,p=>p.target.ancestry=[null],p=>p.source.inode=12,p=>p.steps=[null],p=>p.confirmation='another root',p=>p.requiredBytes=42,p=>p.plan.expiresAt='unknown']){const p=evidence().preview;mutate(p);assert.throws(()=>c.decodeDockerPreview(p))}for(const mutate of [s=>s.canPlan=null,s=>s.runtime.containers=-1,s=>s.handoff.parameters.target=null,s=>s.handoff.phase='copied-and-rolled-back',s=>s.runtime.bytes=null]){const s=evidence().status;mutate(s);assert.throws(()=>c.decodeDockerStatus(s))}});
test('rejected migration and unknown acceptance remain different errors',async()=>{const known=load(async()=>new Response(JSON.stringify({success:-1,error:'denied',detail:'DOCKER_SPACE_INSUFFICIENT'})));await assert.rejects(()=>known.planDocker({kind:'resume'}),e=>e.name==='Error'&&e.message==='DOCKER_SPACE_INSUFFICIENT'&&e.constructor.name==='Ext4RejectedError');const unknown=load(async()=>new Response(JSON.stringify({success:0,result:{id:null}})));const p=unknown.decodeDockerPreview(evidence().preview);await assert.rejects(()=>unknown.applyDocker(p,'same-key',p.confirmation,true),/原任务/)});

function reviewFixture(kind='migrate'){
 const p=evidence().preview;p.plan.expiresAt=new Date(Date.now()+300000).toISOString();p.plan.request.parameters.kind=kind;
 const status=evidence().status;status.canPlan=true;status.runtime.running=true;
 const target={id:p.target.resourceId,identity:{key:p.target.identity,uuid:p.target.uuid},mounts:[p.target.mountPoint]};
 if(kind==='migrate'){status.handoff=null;status.runtime.path=p.source.path}else{status.handoff.phase='starting';status.handoff.parameters={source:structuredClone(p.source),target:structuredClone(p.target)};status.runtime.path=p.target.path}
 return {p,status,target,draft:kind==='resume'?{kind}:{kind,resourceId:target.id,mountPoint:p.target.mountPoint,path:p.target.path}};
}
test('Docker review binds the displayed identities, directory and capacity to the signed request',()=>{
 const c=load();let f=reviewFixture();assert.doesNotThrow(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target));
 for(const mutate of [f=>f.p.target.uuid='another-filesystem',f=>f.p.source.path='/another-source',f=>f.p.requiredBytes='1',f=>f.p.plan.request.targets[0].id='another-resource',f=>f.p.plan.request.action='ordinary-ext4',f=>f.p.plan.request.parameters.kind='resume',f=>f.p.plan.expiresAt='2000-01-01T00:00:00Z']){f=reviewFixture();mutate(f);assert.throws(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target),/重新核对/)}
 for(const mutate of [f=>f.target.identity.key='replaced-device',f=>f.target.identity.uuid='reformatted-filesystem',f=>f.target.mounts=['/another-mount'],f=>f.draft.path='/unreviewed-directory',f=>f.status.runtime.path='/externally-changed-root',f=>f.status.canPlan=false]){f=reviewFixture();mutate(f);assert.throws(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target),/重新核对/)}
});
test('backend generated unmounted directories are accepted without a frontend UUID path guess',()=>{
 const c=load(),f=reviewFixture();f.target.mounts=[];delete f.draft.mountPoint;delete f.draft.path;
 assert.doesNotThrow(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target));
});
test('resume review uses the original handoff after a switch, never a newly selected target',()=>{
 const c=load(),f=reviewFixture('resume');assert.doesNotThrow(()=>c.verifyDockerPreview(f.p,f.draft,f.status));
 f.status.handoff.parameters.target.path='/externally-changed-directory';assert.throws(()=>c.verifyDockerPreview(f.p,f.draft,f.status),/重新核对/);
});
test('Docker mode and retained backup shown to the user match the signed operation',()=>{
 const c=load(),f=reviewFixture();f.p.mode='replace';f.p.targetContents='docker';f.p.backupPath='/mnt/target/.quickstart-docker-backup-0123456789abcdef0123456789abcdef';
 Object.assign(f.p.plan.request.parameters,{mode:'replace',targetContents:'docker',backupPath:f.p.backupPath});f.draft.mode='replace';
 assert.doesNotThrow(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target));
 f.p.backupPath='/mnt/target/another-backup';assert.throws(()=>c.verifyDockerPreview(f.p,f.draft,f.status,f.target),/重新核对/);
});
test('background task progress comes from the durable task endpoint',async()=>{
 const id='b'.repeat(64);let path='';const c=load(async url=>{path=url;return new Response(JSON.stringify({success:0,result:{id,state:'running',plan:{request:{action:'docker-migrate',parameters:{target:{path:'/mnt/target/docker'}}}},steps:[{name:'复制Docker数据（保留原目录）',state:'running'}]}}))});
 const task=await c.readDockerTask(id);assert.match(path,/\/storage\/v1\/task\/\?id=/);assert.equal(task.steps[0].state,'running');assert.equal(task.targetPath,'/mnt/target/docker');
 await assert.rejects(()=>c.readDockerTask('bad'),/标识无效/);
});
