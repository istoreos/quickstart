const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function load(fetcher=fetch){const module={exports:{}};vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/ext4Client.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module,exports:module.exports,Error,Date,fetch:fetcher});return module.exports}
function preview(){return structuredClone(JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M03/initial/vm-range-512.json','utf8')).preflight)}
test('EXT4 client preserves signed plan and decimal ranges without JS-number conversion',async()=>{
 const sample=preview();sample.impacts[0].range.startSector='9007199254740993';let posted;
 const client=load(async(url,init)=>{posted={url,body:JSON.parse(init.body)};return new Response(JSON.stringify({success:0,result:{id:'a'.repeat(64)}}))});
 const decoded=client.decodePreview(sample);assert.equal(decoded.impacts[0].range.startSector,'9007199254740993');
 assert.equal(await client.applyEXT4(decoded,'persistent-key',sample.confirmation,true),'a'.repeat(64));
 assert.deepEqual(posted.body.plan,sample.plan);assert.equal(posted.url,'/cgi-bin/luci/istore/storage/v1/plans/apply/');assert.equal(posted.body.confirmation,sample.confirmation);
});
test('incomplete or unsafe confirmation responses never become an applicable preview',()=>{
 const client=load();for(const change of [s=>s.impacts[0].range.startSector=9007199254740993,s=>s.impacts.push(null),s=>s.impacts[0].identity=null,s=>s.impacts[0].metadata=[null],s=>s.plan.expiresAt='unknown',s=>s.steps=[null],s=>s.confirmation=null]){const sample=preview();change(sample);assert.throws(()=>client.decodePreview(sample))}
});
test('transport ambiguity and explicit backend rejection remain distinguishable',async()=>{
 const explicit=load(async()=>new Response(JSON.stringify({success:1,error:'PLAN_CHANGED'})));
 await assert.rejects(()=>explicit.preflightEXT4([]),explicit.Ext4RejectedError);
 const transport=load(async()=>{throw new Error('connection lost after write')});
 await assert.rejects(()=>transport.applyEXT4(preview(),'same-key','',true),e=>!(e instanceof transport.Ext4RejectedError));
 const incomplete=load(async()=>new Response(JSON.stringify({success:0,result:{}})));
 await assert.rejects(()=>incomplete.applyEXT4(preview(),'same-key','',true),e=>!(e instanceof incomplete.Ext4RejectedError));
});

function editorPreparation(count=128){
 const sample=preview(),scope={diskId:'native-disk',baseline:'b'.repeat(64)},impact=sample.impacts[0];
 sample.confirmation='';sample.steps=['核对整盘卸载准备范围','卸载并核实结果'];
 sample.impacts=Array.from({length:count},(_,i)=>({...structuredClone(impact),resourceId:'part-'+i}));
 sample.plan.request={action:'ordinary-ext4',targets:[{id:scope.diskId,mode:'unmount'}],capabilities:['mount','ext4-mount'],parameters:{editorPreparation:{...scope},operations:sample.impacts.map(i=>({kind:'unmount',parent:{id:scope.diskId},resource:{id:i.resourceId,kind:'partition'}}))}};
 return {sample,scope};
}
test('only the editor can decode its complete single-disk 128-filesystem unmount preparation',()=>{
 const client=load();for(const count of[17,128]){const{sample,scope}=editorPreparation(count),before=JSON.stringify(sample);assert.equal(client.decodePreview(sample,scope).impacts.length,count);assert.equal(JSON.stringify(sample),before);assert.throws(()=>client.decodePreview(sample))}
});
test('editor preparation decoder cannot broaden ordinary operations or accept another confirmed scope',()=>{
 const client=load();for(const change of[
  (s,c)=>c.diskId='other', (s,c)=>c.baseline='c'.repeat(64), (s,c)=>c.rangeId='part-0',
  s=>s.plan.request.parameters.operations[0].kind='format-ext4',s=>s.plan.request.parameters.operations[0].parent.id='other',
  s=>s.plan.request.parameters.operations[1].resource.id='part-0',s=>s.impacts[0].resourceId='other',
  s=>s.plan.request.targets[0].mode='erase',s=>s.plan.request.capabilities.push('partition'),
  s=>s.plan.request.action='raid',s=>delete s.plan.request.parameters.editorPreparation,
 ]){const{sample,scope}=editorPreparation();change(sample,scope);assert.throws(()=>client.decodePreview(sample,scope))}
 const{sample,scope}=editorPreparation(129);assert.throws(()=>client.decodePreview(sample,scope));
});
