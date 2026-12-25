const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const source=fs.readFileSync('web/src/storage/lightHostChoice.ts','utf8'),loaded={exports:{}};
vm.runInNewContext(ts.transpileModule(source,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:loaded,exports:loaded.exports});
const {lightHostMode,lightHostPurpose}=loaded.exports;
const status={ready:true,canPlan:true,state:{phase:'active'}};
test('one LightHost choice resolves to direct only with verified management, tools and no pool',()=>{
 const facts={installed:true,loading:false,failed:false,toolsReady:true,status};
 assert.equal(lightHostMode(facts),'direct');assert.equal(lightHostPurpose(lightHostMode(facts)),'host');
 for(const change of [{toolsReady:false},{status:{...status,ready:false}},{status:{...status,state:null}},{status:{...status,state:{phase:'starting'}}},{status:{...status,canPlan:false}}]){
  assert.equal(lightHostMode({...facts,...change}),'reserve');assert.equal(lightHostPurpose(lightHostMode({...facts,...change})),'host-reserve');
 }
 assert.equal(lightHostMode({...facts,installed:false,status:undefined}),'reserve');
});
test('existing pool and unknown status cannot silently become a new LightHost plan',()=>{
 const facts={installed:true,loading:false,failed:false,toolsReady:true,status};
 for(const change of [{status:{...status,state:{phase:'active',pool:{name:'existing'}}}},{loading:true},{failed:true},{status:undefined}]){
  const mode=lightHostMode({...facts,...change});assert.ok(['checking','unknown','existing'].includes(mode));assert.equal(lightHostPurpose(mode),undefined);
 }
 assert.equal(lightHostMode({...facts,failed:true}),'unknown');
});
