// Actual frontend reader -> UDS -> Rust -> controlled rpcd/proc fixtures.
// Does not claim a browser, real LuCI or OpenWrt device acceptance.
const {readFileSync}=require('node:fs')
const {request}=require('node:http')
const ts=require('typescript'),assert=require('node:assert/strict')
const source=ts.transpileModule(readFileSync('src/backend/capabilities.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
const moduleState={exports:{}};new Function('exports','require','module',source)(moduleState.exports,require,moduleState)
const {SystemReader,capabilityPath}=moduleState.exports
function loadClient(file){
 const mod={exports:{}}
 const source=ts.transpileModule(readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText
 new Function('exports','require','module',source)(mod.exports,name=>name==='../backend/capabilities'?moduleState.exports:name==='./jobClient'?loadClient('src/lite/jobClient.ts'):require(name),mod)
 return mod.exports
}
const {HomeClient}=loadClient('src/lite/homeClient.ts')
const socketPath=process.argv[2];if(!socketPath)throw Error('socket path required')
const paths=[]
global.fetch=(path,options)=>new Promise((resolve,reject)=>{
 paths.push(path)
 const req=request({socketPath,path,method:options.method||'GET',headers:{...options.headers,...(options.body?{'Content-Length':Buffer.byteLength(options.body)}:{}),Host:'router','X-Forwarded-Sid':'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','X-Forwarded-Token':'fixture-token'}},res=>{
  const chunks=[];let bytes=0
  res.on('data',chunk=>{bytes+=chunk.length;if(bytes>65536)req.destroy(Error('response limit'));else chunks.push(chunk)})
  res.on('end',()=>resolve(new Response(Buffer.concat(chunks),{status:res.statusCode})))
  res.on('error',reject)
 })
 const abort=()=>req.destroy(Error('cancelled'))
 options.signal.addEventListener('abort',abort,{once:true})
 req.on('close',()=>options.signal.removeEventListener('abort',abort))
 req.on('error',reject);req.end(options.body)
})
const results=new Map(),failures=[]
// This fixture exercises the home reader; settings reads belong to its own page.
const reader=new SystemReader((operation,result)=>results.set(operation,result),reason=>failures.push(reason),()=>{},op=>op!=='settings.read')
;(async()=>{
 try{
  await reader.refresh()
  assert.deepEqual(failures,[])
  assert.equal(results.get('system.status.read').memTotal,'128MB')
  assert.equal(results.get('system.version.read').model,'x86 Generic')
  assert.equal(results.get('network.overview.read').interfaces.length,2)
  assert.equal(results.get('devices.observed.read').devices.length,1)
  assert.equal(results.get('apps.catalog.read').status,'metadata-unavailable')
  assert.equal(results.get('home.layout.read').state,'missing')
  assert.equal(results.get('home.launcher.read').value.schemaVersion,1)
  assert.deepEqual(paths,[capabilityPath,'/cgi-bin/luci/istore/u/system/version/','/cgi-bin/luci/istore/system/status/','/cgi-bin/luci/istore/network/overview/','/cgi-bin/luci/istore/network/port/list/','/cgi-bin/luci/istore/rust/v1/network/statistics/','/cgi-bin/luci/istore/storage/mounts/','/cgi-bin/luci/istore/devices/observed/','/cgi-bin/luci/istore/apps/installed/','/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/','/cgi-bin/luci/istore/rust/v1/downloads/download/partition/list/','/cgi-bin/luci/istore/rust/v1/home/layout/','/cgi-bin/luci/istore/rust/v1/home/launcher/'])
  reader.pause()
  const writer=new HomeClient(()=>new Set(['home.launcher.configure','home.jobs.read']))
  try{
    const result=await writer.apply('launcher','configure',{version:'missing',value:{schemaVersion:1,favorites:['aria2'],links:[]}},()=>{})
    assert.equal(result.state,'succeeded')
    const saved=await moduleState.exports.readEnvelope('/cgi-bin/luci/istore/rust/v1/home/launcher/',new AbortController().signal)
    assert.deepEqual(saved.result.value.favorites,['aria2'])
  }finally{writer.close()}
  console.log('PASS: shared frontend readers and owned-write client -> Rust UDS, declared reads, accepted job, persisted favorites.')
 }finally{reader.close()}
})().catch(error=>{console.error(error);process.exitCode=1})
