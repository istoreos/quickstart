const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const ts=require('typescript')
function load(file,deps={}){const state={exports:{}};new Function('exports','require','module',ts.transpileModule(readFileSync(file,'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2020}}).outputText)(state.exports,name=>deps[name]||require(name),state);return state.exports}
const capabilities=load('src/backend/capabilities.ts')
const {AuditClient}=load('src/lite/auditClient.ts',{'../backend/capabilities':capabilities})
test('audit capabilities are separate from policy and webhook writes fail closed',async()=>{
 const allowed=capabilities.parseCapabilities({result:{schemaVersion:1,product:'quickstart-rust',operations:['audit.events.read','audit.webhook.configure','policy.future']}})
 assert.deepEqual([...allowed],['audit.events.read','audit.webhook.configure'])
 const original=global.fetch;let calls=0;global.fetch=async()=>{calls++;throw new Error('unexpected')}
 try{await assert.rejects(new AuditClient(()=>new Set()).configure(false,'',[]),/permission/);assert.equal(calls,0)}finally{global.fetch=original}
})
test('webhook configuration preserves Go POST wire and handles nested validation',async()=>{
 const original=global.fetch,calls=[];let failure=false
 global.fetch=async(path,options)=>{calls.push([path,options]);return Response.json(failure?{result:{error:{code:'validation_failed',message:'bad'}}}:{result:{events:[],eventLimit:512,capabilities:null,webhook:{enabled:false,events:null}}})}
 const client=new AuditClient(()=>new Set(['audit.webhook.configure']))
 try{await client.configure(false,'discarded-secret',['ignored']);assert.deepEqual(JSON.parse(calls[0][1].body),{enabled:false});assert.equal(calls[0][0],'/cgi-bin/luci/istore/lanctrl/v2/network-webhook/');assert.equal(calls[0][1].method,'POST');await client.configure(true,'https://example.test/hook',['policy_changed']);failure=true;await assert.rejects(client.configure(false,'',[]),/invalid/)}finally{client.pause();global.fetch=original}
})
test('late response and revoked capability cannot publish, uncertain writes never retry',async()=>{
 const original=global.fetch;let release,calls=0,allowed=new Set(['audit.webhook.configure']);const client=new AuditClient(()=>allowed)
 global.fetch=()=>{calls++;return new Promise(resolve=>release=()=>resolve(Response.json({result:{webhook:{enabled:false}}})))}
 try{const pending=client.configure(false,'',[]);await assert.rejects(client.configure(false,'',[]),/busy/);allowed=new Set();client.pause();release();await assert.rejects(pending,/permission/);assert.equal(calls,1);allowed=new Set(['audit.webhook.configure']);global.fetch=async()=>{calls++;throw new Error('lost')};await assert.rejects(client.configure(false,'',[]),/uncertain/);assert.equal(calls,2)}finally{client.pause();global.fetch=original}
})
