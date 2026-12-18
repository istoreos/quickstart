// Read-only diagnosis on an explicitly supplied, empty registered test image.
// Never submit layout/apply, retain signed plans, or collect credentials/commands.
const {request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict'),path=require('node:path');
(async()=>{
 const out=process.env.A_GPT_OUT,session=process.env.A_GPT_SESSION_FILE,fixturePath=process.env.A_GPT_REUSE_EMPTY_FIXTURE;
 assert.ok(out&&session&&fixturePath,'explicit evidence, private session, empty dedicated fixture required');fs.mkdirSync(out,{recursive:true});
 const fixture=JSON.parse(fs.readFileSync(fixturePath,'utf8')),sid=fs.readFileSync(session,'utf8').trim();
 const api=await request.newContext({baseURL:'http://192.168.30.7',extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:120000});
 const base='/cgi-bin/luci/istore/storage/v1/',evidence={imageID:fixture.imageID,checks:[],responses:[]};
 const call=async(p,body)=>{assert.ok(['inventory/?refresh=1','editor/inspect/','editor/plans/'].includes(p));const r=body?await api.post(base+p,{data:body}):await api.get(base+p);return r.json()};
 try{
  const inv=await call('inventory/?refresh=1');assert.equal(inv.success,0);const d=inv.result.resources.find(r=>r.kind==='disk'&&r.identity.key==='file-image:'+fixture.imageID);
  assert.ok(d?.identity.reliable&&!d.protected&&!d.filesystem);assert.equal(inv.result.resources.filter(r=>r.kind==='partition'&&r.parents.includes(d.id)).length,0);evidence.checks.push('verified explicit empty reliable fixture; no write endpoints allowed');
  for(const overlap of [false,true])for(let n=0;n<4;n++){
   const observed=await call('editor/inspect/',{diskId:d.id});evidence.responses.push({overlap,n,phase:'inspect',success:observed.success,error:observed.error,detail:observed.detail});if(observed.success!==0)continue;
   assert.ok(observed.result.ready);const body={ready:observed.result.ready,operations:[{id:'occupancy-probe',kind:'create',startSector:String(4194304n/BigInt(d.details.logicalSectorBytes)),bytes:'33554432',purpose:'files',alignmentMiB:4,partitionName:'只读预检',noMount:true}]};
   const concurrent=overlap?call('inventory/?refresh=1'):Promise.resolve();
   const result=await call('editor/plans/',body);await concurrent;evidence.responses.push({overlap,n,phase:'preview',success:result.success,error:result.error,detail:result.detail});fs.writeFileSync(path.join(out,'occupancy.json'),JSON.stringify(evidence,null,2)+'\n');console.log(JSON.stringify(evidence.responses.at(-1)));
  }
  const after=await call('inventory/?refresh=1');assert.equal(after.success,0);assert.equal(after.result.resources.filter(r=>r.kind==='partition'&&r.parents.includes(d.id)).length,0);evidence.checks.push('final partition count remains zero');
 }finally{fs.writeFileSync(path.join(out,'occupancy.json'),JSON.stringify(evidence,null,2)+'\n');await api.dispose()}
 console.log(JSON.stringify(evidence));
})().catch(e=>{console.error(e.message);process.exitCode=1});
