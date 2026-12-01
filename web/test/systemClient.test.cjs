const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const ts=require('typescript')
function load(file,dependencies={}){const state={exports:{}};const code=ts.transpileModule(readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText;new Function('exports','require','module',code)(state.exports,name=>dependencies[name]||require(name),state);return state.exports}
const capabilities=load('src/backend/capabilities.ts')
const {SystemClient,systemOperations}=load('src/lite/systemClient.ts',{'../backend/capabilities':capabilities})
test('system commands require their own capability and keep legacy synchronous JSON semantics',async()=>{
 const original=global.fetch,calls=[];let allowed=new Set()
 const client=new SystemClient(()=>allowed)
 global.fetch=async(path,options)=>{calls.push([path,options]);return Response.json(options.method==='GET'?{result:{token:'synthetic-token'}}:{success:0})}
 try{
  for(const action of Object.keys(systemOperations))await assert.rejects(client.run(action,{}),/permission/)
  assert.equal(calls.length,0)
  allowed=new Set(Object.values(systemOperations))
  for(const action of Object.keys(systemOperations))await client.run(action,action==='password'?{password:'synthetic-password'}:action==='modules'?{diableDisplay:['devices','unknown']}:undefined)
  assert.deepEqual(calls.map(([path])=>path),['setPassword','reboot','poweroff','module-settings','getToken'].map(name=>'/cgi-bin/luci/istore/system/'+name+'/'))
  for(const [,options] of calls.slice(0,4)){assert.equal(options.method,'POST');assert.equal(options.headers['Content-Type'],'application/json');assert.equal(options.credentials,'same-origin');assert.equal(options.cache,'no-store')}
  assert.equal(calls[4][1].method,'GET');assert.equal(calls[4][1].body,undefined)
 }finally{client.pause();global.fetch=original}
})
test('lost power response is uncertain and never triggers an automatic retry or polling',async()=>{
 const original=global.fetch;let calls=0
 global.fetch=async()=>{calls++;throw new Error('socket closed')}
 const client=new SystemClient(()=>new Set(['system.reboot']))
 try{await assert.rejects(client.run('reboot'),/uncertain/);assert.equal(calls,1)}finally{client.pause();global.fetch=original}
})
test('pausing the component waiter discards late token and forbids overlapping writes',async()=>{
 const original=global.fetch;let release;const client=new SystemClient(()=>new Set(['system.token.read','system.password.configure']))
 global.fetch=()=>new Promise(resolve=>release=()=>resolve(Response.json({result:{token:'synthetic-token'}})))
 try{const wait=client.run('token');await assert.rejects(client.run('password',{password:'x'}),/busy/);client.pause();release();await assert.rejects(wait,/permission/)}finally{client.pause();global.fetch=original}
})
test('revoked capabilities cannot publish a completed mutation',async()=>{
 const original=global.fetch;let release,allowed=new Set(['system.modules.configure']);const client=new SystemClient(()=>allowed)
 global.fetch=()=>new Promise(resolve=>release=()=>resolve(Response.json({success:0})))
 try{const wait=client.run('modules',{diableDisplay:[]});allowed=new Set();release();await assert.rejects(wait,/permission/)}finally{client.pause();global.fetch=original}
})
