const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const ts=require('typescript')
const code=ts.transpileModule(readFileSync('src/backend/capabilities.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
const shared={exports:{}};new Function('exports','require','module',code)(shared.exports,require,shared)
const {parseCapabilities,SystemReader,capabilityPath}=shared.exports
const envelope={result:{schemaVersion:1,product:'quickstart-rust',operations:['system.version.read','system.status.read','docker.manage']}}
test('only supported operations, and all invalid/permission states fail closed',()=>{
 assert.deepEqual([...parseCapabilities(envelope)],['system.version.read','system.status.read'])
 for(const value of [undefined,{}, {success:-1001}, {result:{...envelope.result,schemaVersion:2}}, {result:{...envelope.result,operations:'all'}}])assert.throws(()=>parseCapabilities(value))
 assert.equal(parseCapabilities({result:{...envelope.result,product:'quickstart-go',operations:[]}}).size,0)
})
test('minimum reader requests only declared paths; close discards late replies',async()=>{
 const original=global.fetch;const paths=[],published=[];let release
 global.fetch=async path=>{paths.push(path);if(path===capabilityPath)return Response.json({result:{...envelope.result,operations:['system.status.read']}});await new Promise(r=>release=r);return Response.json({result:{uptime:1}})}
 const reader=new SystemReader((...args)=>published.push(args),()=>assert.fail('unexpected failure'))
 try{
  const pending=reader.refresh();while(!release)await new Promise(r=>setImmediate(r))
  reader.close();release();await pending
  assert.deepEqual(paths,[capabilityPath,'/cgi-bin/luci/istore/system/status/']);assert.equal(published.length,0)
 }finally{reader.close();global.fetch=original}
})
test('missing Rust capability endpoint never falls back to legacy Go requests',async()=>{
 const original=global.fetch;const paths=[],errors=[]
 global.fetch=async path=>{paths.push(path);return new Response('missing',{status:404})}
 const reader=new SystemReader(()=>assert.fail('must not publish'),reason=>errors.push(reason))
 try{await reader.refresh();assert.deepEqual(paths,[capabilityPath]);assert.equal(errors.length,1)}finally{reader.close();global.fetch=original}
})
test('legacy Go bootstrap is retained and Rust has a separate bounded graph',()=>{
 const main=readFileSync('src/main.ts','utf8'),vite=readFileSync('vite.config.ts','utf8')
 assert.match(main,/app\.use\(router\)/);assert.match(vite,/mode==='rust-lite'/)
 const lite=readFileSync('src/lite/main.ts','utf8');assert.doesNotMatch(lite,/plugins\/router|pages\/index/)
})
test('late capability reply after close cannot start business requests',async()=>{
 const original=global.fetch;const paths=[];let release
 global.fetch=async path=>{paths.push(path);await new Promise(r=>release=r);return Response.json(envelope)}
 const reader=new SystemReader(()=>assert.fail('closed'),()=>assert.fail('closed'))
 try{const pending=reader.refresh();reader.close();release();await pending;assert.deepEqual(paths,[capabilityPath])}finally{reader.close();global.fetch=original}
})
test('oversized capability response is rejected before starting business requests',async()=>{
 const original=global.fetch;const paths=[],errors=[]
 global.fetch=async path=>{paths.push(path);return new Response('x'.repeat(65537))}
 const reader=new SystemReader(()=>assert.fail('invalid'),reason=>errors.push(reason))
 try{await reader.refresh();assert.deepEqual(paths,[capabilityPath]);assert.deepEqual(errors,['response-limit'])}finally{reader.close();global.fetch=original}
})
test('mount-only support never calls RAID or unrelated modules',async()=>{
 const original=global.fetch,paths=[]
 global.fetch=async path=>{paths.push(path);return Response.json(path===capabilityPath?{result:{...envelope.result,operations:['storage.mounts.read']}}:{result:{mounts:[]}})}
 const reader=new SystemReader(()=>{},()=>assert.fail('unexpected'))
 try{await reader.refresh();assert.deepEqual(paths,[capabilityPath,'/cgi-bin/luci/istore/storage/mounts/'])}finally{reader.close();global.fetch=original}
})
test('traffic chart is bounded to 60 samples and rejects invalid values',()=>{
 const moduleState={exports:{}}
 const code=ts.transpileModule(readFileSync('src/lite/trafficSeries.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
 new Function('exports','require','module',code)(moduleState.exports,require,moduleState)
 assert.equal(moduleState.exports.trafficSeries(Array.from({length:100},(_,i)=>({downloadSpeed:i})), 'downloadSpeed').split(' ').length,60)
 assert.equal(moduleState.exports.trafficSeries([{downloadSpeed:NaN},{downloadSpeed:-1}], 'downloadSpeed'),'')
})

test('one unavailable module does not erase other modules; auth failure stops all reads',async()=>{
 const original=global.fetch,paths=[],published=[],failures=[]
 const operations=['devices.observed.read','apps.catalog.read']
 const reader=new SystemReader((op,result)=>published.push([op,result]),(...args)=>failures.push(args))
 try{
  global.fetch=async path=>{paths.push(path);return Response.json(path===capabilityPath?{result:{...envelope.result,operations}}:path.includes('/devices/')?{success:-1000,error:'unavailable'}:{result:{apps:[],complete:false,status:'metadata-unavailable'}})}
  await reader.refresh();assert.deepEqual(failures,[['unavailable','devices.observed.read']]);assert.equal(published[0][0],'apps.catalog.read');assert.equal(published[0][1].complete,false)
  paths.length=0;failures.length=0;published.length=0
  global.fetch=async path=>{paths.push(path);return Response.json(path===capabilityPath?{result:{...envelope.result,operations}}:{success:-1001,error:'Forbidden'})}
  await reader.refresh();assert.deepEqual(failures,[['permission']]);assert.equal(paths.length,2);assert.equal(published.length,0)
 }finally{reader.close();global.fetch=original}
})
test('application entries reject external script encoded traversal and oversized links',()=>{
 const moduleState={exports:{}}
 const code=ts.transpileModule(readFileSync('src/lite/applicationEntry.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
 new Function('exports','require','module',code)(moduleState.exports,require,moduleState)
 const entry=moduleState.exports.applicationEntry
 assert.equal(entry('/cgi-bin/luci/admin/services/aria2'),'/cgi-bin/luci/admin/services/aria2')
 for(const value of ['javascript:alert(1)','//evil.com','/cgi-bin/luci/../admin','/cgi-bin/luci/%2e%2e','/cgi-bin/luci/'+ 'x'.repeat(257),null])assert.equal(entry(value),undefined)
})
