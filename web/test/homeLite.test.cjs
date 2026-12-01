const {test}=require('node:test'),assert=require('node:assert/strict')
const {readFileSync}=require('node:fs'),path=require('node:path'),ts=require('typescript')
const cache=new Map()
function load(file){
 const full=path.resolve(file);if(cache.has(full))return cache.get(full)
 const module={exports:{}};cache.set(full,module.exports)
 const code=ts.transpileModule(readFileSync(full,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
 new Function('exports','require','module',code)(module.exports,name=>name.startsWith('.')?load(path.resolve(path.dirname(full),name+'.ts')):require(name),module)
 return module.exports
}
const {visibleRows,visibleCards,moveRow,safeHomeURL,homeSnapshot}=load('src/lite/homeModel.ts')
const {HomeClient}=load('src/lite/homeClient.ts')
test('imported Go layout filters display while preserving all rows preferences and unknown favorites',()=>{
 const go=JSON.parse(readFileSync('../backend/modules/homeconfig/defaults.json','utf8')),original=JSON.stringify(go)
 const allowed=new Set(['system.status.read','network.overview.read','devices.observed.read'])
 const ids=visibleCards(go.layout,allowed)
 assert.deepEqual(ids,['connection','networkInterface','devices','system'])
 assert.ok(!visibleRows(go.layout,allowed).flatMap(r=>r.columns.flatMap(c=>c.cards)).includes('docker'))
 const moved=moveRow(go.layout,0,1);assert.deepEqual(moved.rows[1],go.layout.rows[0]);assert.deepEqual(moved.widgetPreferences,go.layout.widgetPreferences)
 assert.equal(homeSnapshot({version:'v',state:'saved',value:{schemaVersion:4,rows:[null]}}),undefined)
 assert.equal(JSON.stringify(go),original);assert.deepEqual(go.launcher.favorites.filter(id=>id==='tool-sandbox'),['tool-sandbox'])
 assert.equal(safeHomeURL('javascript:alert(1)'),undefined);assert.equal(safeHomeURL('https://user:secret@host'),undefined);assert.equal(safeHomeURL('https://example.com/#test'),'https://example.com/#test')
})
test('read capability alone never permits a write or starts polling',async()=>{
 const original=global.fetch;global.fetch=()=>assert.fail('no I/O without write capability')
 const client=new HomeClient(()=>new Set(['home.layout.read']))
 try{await assert.rejects(client.apply('layout','configure',{version:'missing',value:{}},()=>{}),/unsupported/)}finally{client.close();global.fetch=original}
})
test('accepted write polls only its receipt and preserves JSON/auth request boundary',async()=>{
 const original=global.fetch,calls=[],states=[]
 const client=new HomeClient(()=>new Set(['home.layout.configure','home.jobs.read']))
 global.fetch=async(url,options)=>{
  calls.push(url)
  if(options.method==='POST'){
   assert.equal(options.credentials,'same-origin');assert.equal(options.headers['Content-Type'],'application/json')
   assert.equal(JSON.parse(options.body).version,'missing')
   return Response.json({result:{jobId:'abc-1',state:'queued'}},{status:202})
  }
  return Response.json({result:{jobId:'abc-1',state:'succeeded',version:'v1'}})
 }
 try{
  const result=await client.apply('layout','configure',{version:'missing',value:{}},r=>states.push(r.state))
  assert.equal(result.state,'succeeded');assert.deepEqual(states,['queued','succeeded'])
  assert.deepEqual(calls,['/cgi-bin/luci/istore/rust/v1/home/layout/','/cgi-bin/luci/istore/rust/v1/home/jobs/abc-1/'])
 }finally{client.close();global.fetch=original}
})
test('close after POST discards late acceptance and starts no job poll',async()=>{
 const original=global.fetch,calls=[],states=[];let release
 const client=new HomeClient(()=>new Set(['home.layout.configure','home.jobs.read']))
 global.fetch=async url=>{calls.push(url);await new Promise(r=>release=r);return Response.json({result:{jobId:'abc-1',state:'queued'}},{status:202})}
 try{
  const pending=client.apply('layout','configure',{version:'missing',value:{}},r=>states.push(r))
  client.close();release();await assert.rejects(pending,e=>e.name==='AbortError')
  assert.equal(calls.length,1);assert.equal(states.length,0)
 }finally{client.close();global.fetch=original}
})
test('capability removal rejects a late job result and stops subsequent reads',async()=>{
 const original=global.fetch,allowed=new Set(['home.layout.configure','home.jobs.read']),states=[];let release
 const client=new HomeClient(()=>allowed)
 global.fetch=async(url,options)=>{
  if(options.method==='POST')return Response.json({result:{jobId:'abc-1',state:'queued'}},{status:202})
  await new Promise(r=>release=r);return Response.json({result:{jobId:'abc-1',state:'succeeded'}})
 }
 try{
  const pending=client.apply('layout','configure',{version:'missing',value:{}},r=>states.push(r.state))
  while(!release)await new Promise(r=>setImmediate(r))
  allowed.clear();release();await assert.rejects(pending,e=>e.name==='AbortError');assert.deepEqual(states,['queued'])
 }finally{client.close();global.fetch=original}
})

const {JobClient}=load('src/lite/jobClient.ts')
test('each downloader previews without job polling and submits only its own capability',async()=>{
 const original=global.fetch
 try{
  for(const service of ['aria2','qbittorrent','transmission']){
   const op='downloads.'+service+'.configure',calls=[]
   const denied=new JobClient(()=>new Set(['downloads.status.read','home.jobs.read']))
   global.fetch=()=>assert.fail('read-only cannot configure');await assert.rejects(denied.preview('/guide/'+service+'/plan/',op,{}),/unsupported/);denied.close()
   const client=new JobClient(()=>new Set([op,'home.jobs.read']))
   global.fetch=async(path,options)=>{calls.push(path);if(path.endsWith('/plan/'))return Response.json({result:{service,version:'a'.repeat(64)}});if(options.method==='POST')return Response.json({result:{jobId:'abc-2',state:'queued'}},{status:202});return Response.json({result:{jobId:'abc-2',state:'failed',error:'restart_failed',phase:'compensating'}})}
   try{
    const plan=await client.preview('/guide/'+service+'/plan/',op,{configPath:'/mnt/storage/cache',downloadPath:'/mnt/storage/downloads'})
    assert.equal(plan.service,service);assert.equal(calls.length,1)
    await assert.rejects(client.submit('/guide/'+service+'/init/',op,{version:plan.version},()=>{}),/restart_failed/)
    assert.deepEqual(calls,['/guide/'+service+'/plan/','/guide/'+service+'/init/','/cgi-bin/luci/istore/rust/v1/home/jobs/abc-2/'])
   }finally{client.close()}
  }
 }finally{global.fetch=original}
})
test('download page readers skip home and unsupported modules entirely',async()=>{
 const {SystemReader,capabilityPath}=load('src/backend/capabilities.ts'),original=global.fetch,calls=[]
 const operations=['home.layout.read','network.overview.read','downloads.status.read','downloads.partitions.read','downloads.aria2.configure']
 global.fetch=async path=>{calls.push(path);return Response.json(path===capabilityPath?{result:{schemaVersion:1,product:'fixture',operations}}:{result:{complete:true}})}
 const reader=new SystemReader(()=>{},()=>assert.fail('unexpected'),()=>{},op=>op.startsWith('downloads.'))
 try{await reader.refresh();assert.deepEqual(calls,[capabilityPath,'/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/','/cgi-bin/luci/istore/rust/v1/downloads/download/partition/list/'])}finally{reader.close();global.fetch=original}
})
