const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const eligibilityContext = {URL, exports:{}};
vm.runInNewContext(ts.transpileModule(fs.readFileSync(path.join(__dirname,'../src/components/action-ddnsto/eligibility.ts'),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,eligibilityContext);
const serviceEligibility = eligibilityContext.exports.serviceEligibility;
const syncContext = {URL, exports:{}, require:name => name === './eligibility' ? {serviceEligibility} : {safeUrl:v=>{try {return new URL(v).href} catch {return ''}}}};
vm.runInNewContext(ts.transpileModule(fs.readFileSync(path.join(__dirname,'../src/components/action-ddnsto/sync.ts'),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,syncContext);
function setup() {
 const a = { id:'plugin-a',name:'A',domainPrefix:'prefix-a',localAddress:'http://192.168.1.1:9000' };
 const b = { id:'plugin-b',name:'B',domainPrefix:'prefix-b',localAddress:'http://192.168.1.1:10780' };
 const state = { draft:{targets:[a,b],pending:true,pendingIds:[a.id,b.id]},links:[] };
 let closed=0;
 const context = { readDraft:raw=>JSON.parse(raw),localStorage:{removeItem(){}},serviceEligibility, crypto:require("node:crypto").webcrypto, URL, Set, Map, console, setTimeout,
 ref:value=>({value}), computed:fn=>({get value(){return fn()}}), watch(){},onMounted(){},onUnmounted(){},
 defineProps:()=>({onSetup:()=>closed++}),defineEmits:()=>()=>{},ddnsto:state,
 pendingDraftIds:d=>d?.pendingIds||[],validPrefix:v=>/^[a-z0-9-]{6,30}$/.test(v),safeUrl:v=>v||'', resultData:x=>x,
 saveDraft:async d=>{state.draft=d},saveLinks:links=>{state.links=links},
 request:{Guide:{Ddnsto:{POST:async()=>({})},DdntoConfig:{GET:async()=>({deviceId:'uid',runtime:{running:true,draft:JSON.stringify(state.draft)}})},DdnstoAddress:{POST:async()=>({})}} }};
 const raw=fs.readFileSync(path.join(__dirname,'../src/components/action-ddnsto/onboarding.vue'),'utf8').split('<script setup lang="ts">')[1].split('</script>')[0].replace(/^import .*;\n/gm,'');
 vm.createContext(context);
 vm.runInContext(ts.transpileModule(raw+'\nglobalThis.api={targets,startSubmission,reviseActive,beforeCreate,complete,authorize,resetPending,edit,candidates,addableTargets,message};',{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,context);
 context.api.targets.value=[a,b];context.api.startSubmission([a,b]);
 return {context,state,a,b,closed:()=>closed};
}
test('saving confirmed B removes only B draft and retains unresolved A',async()=>{
 const x=setup();await x.context.api.authorize('fixture');
 await x.context.api.complete([{...x.b,url:'https://existing.example.test'}]);
 assert.equal(x.state.links[0].id,x.b.id);
 assert.deepEqual(Array.from(x.state.draft.targets,t=>t.id),[x.a.id]);
 assert.deepEqual(Array.from(x.state.draft.pendingIds),[x.a.id]);
 assert.equal(x.closed(),1);
});
test('unresolved prefix cannot write again; an explicitly revised conflict can',async()=>{
 const x=setup();await x.context.api.authorize('fixture');
 await assert.rejects(()=>x.context.api.beforeCreate(x.a.domainPrefix),/待确认/);
 x.context.api.reviseActive([{...x.a,domainPrefix:'prefix-new'}]);
 await x.context.api.beforeCreate('prefix-new');
 assert.equal(x.state.draft.targets[0].domainPrefix,'prefix-new');
 assert.equal(x.state.draft.targets[1].domainPrefix,x.b.domainPrefix);
});

test('frame accepts only verified partial results from its own origin, window and request',async()=>{
 const targets=[{id:'a',name:'A',domainPrefix:'prefix-a',localAddress:'http://192.168.1.1:9000'}, {id:'b',name:'B',domainPrefix:'prefix-b',localAddress:'http://192.168.1.1:10780'}];
 const events=[],source={postMessage(){}};
 const c={URL,URLSearchParams,Map,Set,Math,Number,Date,crypto:require('node:crypto').webcrypto,setTimeout,clearTimeout,
 ref:value=>({value}),onMounted(){},onUnmounted(){},defineProps:()=>({targets,authorize:async()=> 'uid'}),defineEmits:()=>((...args)=>events.push(args)),
 safeUrl:v=>typeof v==='string'&&v.startsWith('https://')?v:'',validPrefix:()=>true,window:{location:{origin:'http://192.168.1.1'}}};
 const raw=fs.readFileSync(path.join(__dirname,'../src/components/action-ddnsto/services-frame.vue'),'utf8').split('<script setup lang="ts">')[1].split('</script>')[0].replace(/^import .*;\n/gm,'');
 vm.createContext(c);vm.runInContext(ts.transpileModule(raw+'\nglobalThis.api={frame,receive,requestId};',{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);
 c.api.frame.value={contentWindow:source};
 const send=(data,origin='https://web.ddnsto.com')=>c.api.receive({source,origin,data:{channel:'ddnsto-services-v1',requestId:c.api.requestId,...data}});
 await send({type:'device-auth',operationId:'auth',token:'fixture',sign:'fixture'});
 await send({type:'review-result',result:{id:'a',status:'failed',code:'prefix-conflict'}});
 await send({type:'review-result',result:{id:'b',status:'success',prefix:'prefix-b',url:'https://existing.test'}});
 await send({type:'complete'},'https://untrusted.test');assert.equal(events.length,0);
 await send({type:'complete'});assert.equal(events.length,1);
 assert.equal(events[0][0],'complete');assert.deepEqual(Array.from(events[0][1],x=>x.id),['b']);
});

test('explicit recovery resets only the selected pending service',async()=>{
 const x=setup();await x.context.api.authorize('fixture');
 await x.context.api.resetPending(x.a.domainPrefix);
 assert.deepEqual(Array.from(x.state.draft.pendingIds),[x.b.id]);
 await assert.rejects(()=>x.context.api.resetPending('unknown-prefix'));
 await x.context.api.beforeCreate(x.a.domainPrefix);
 assert.deepEqual(new Set(x.state.draft.pendingIds),new Set([x.a.id,x.b.id]));
});
function panelSetup(props = {}, storage = new Map(), language = 'zh') {
 const state={uid:'uid',links:[{id:'a',name:'A',domainPrefix:'prefix-a',localAddress:'http://local.test',url:'https://a.test'}],draft:null,runtime:{},loading:false,error:''};
 const emitted = [];
 const c={window:{vue_lang:language},...syncContext.exports,serviceEligibility,resultData:x=>x,localStorage:{getItem:k=>storage.get(k)||null,setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)},URL,Map,Set,Date,setTimeout:()=>1,clearTimeout,document:{hidden:false},
 ref:value=>({value}),computed:fn=>({get value(){return fn()}}),watch(_sources, cb, options){if(options?.immediate)cb()},onMounted(){},onUnmounted(){},defineAsyncComponent(){},defineProps:()=>props,defineEmits:()=>((event, value)=>emitted.push([event,value])),useOwnedBusinessActions:()=>()=>{},
 ddnsto:state,safeUrl:v=>v||'',refreshDdnsto:async()=>{},readLinks:()=>state.links.map(t=>({...t})),saveLinks:values=>{state.links=values},request:{Guide:{Ddnsto:{POST:async()=>({})},GetDdns:{GET:async()=>({ddnstoDomain:props.domain})},DdntoConfig:{GET:async()=>({deviceId:state.uid})},DdnstoAddress:{POST:async()=>({})}}}};
 const raw=fs.readFileSync(path.join(__dirname,'../src/pages/index/service/DdnstoPanel.vue'),'utf8').split('<script setup lang="ts">')[1].split('</script>')[0].replace(/^import .*;\n/gm,'');
 vm.createContext(c);vm.runInContext(ts.transpileModule(raw+'\nglobalThis.api={synchronize,synced,poll,syncTargets,checkSyncAccount,links,available,suggested,dismissSuggestions};',{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);
 return {state,api:c.api,context:c,emitted};
}
test('sync removes deleted links without discarding concurrently added links',async()=>{
 const {state,api}=panelSetup();await api.synchronize(true);
 state.links.push({id:'b',url:'https://b.test'});
 await api.synced([]);
 assert.deepEqual(Array.from(state.links,x=>x.id),['b']);
});
test('sync ignores an obsolete device and preserves links changed during sync',async()=>{
 const {state,api}=panelSetup();await api.synchronize(true);
 state.uid='other';await api.synced([]);assert.equal(state.links.length,1);
 state.uid='uid';await api.synchronize(true);state.links[0]={...state.links[0],url:'https://updated.test'};
 await api.synced([]);assert.equal(state.links[0].url,'https://updated.test');
});
test('pending draft does not block sync of confirmed links',async()=>{
 const {state,api}=panelSetup();state.draft={targets:[{id:'b'}],pending:true};
 await api.poll();assert.equal(api.syncTargets.value?.length,1);
});

test('cloud-deleted device fallback stays absent after a page reload, scoped to device and URL',async()=>{
 const storage=new Map(),props={domain:'https://old.example.test/'};
 const first=panelSetup(props,storage);first.state.links=[{id:'device',url:props.domain,localAddress:'http://192.168.1.1'}];first.state.runtime.target='http://192.168.1.1';
 assert.equal(first.api.links.value.length,1);
 await first.api.synchronize(false);await first.api.checkSyncAccount('fixture');await first.api.synced([]);
 assert.equal(first.api.links.value.length,0);
 const reload=panelSetup(props,storage);reload.state.links=[];
 assert.equal(reload.api.links.value.length,0);
 reload.state.uid='another-device';assert.equal(reload.api.links.value.length,1);
 reload.state.uid='uid';props.domain='https://new.example.test/';assert.equal(reload.api.links.value.length,1);
});
test('an interrupted sync never suppresses the stored router link after reload',()=>{
 const storage=new Map(),props={domain:'https://old.example.test/'};
 const first=panelSetup(props,storage);first.state.links=[];first.state.runtime.target='http://192.168.1.1';
 first.api.synchronize(false);first.api.syncTargets.value=null;
 const reload=panelSetup(props,storage);reload.state.links=[];
 assert.equal(reload.api.links.value.length,1);
});

test('discovery classifies arbitrary metadata without a plugin-name allowlist',()=>{
 assert.equal(serviceEligibility({id:'any-plugin',localAddress:'http://192.168.1.1:8000'}).kind,'direct');
 assert.equal(serviceEligibility({localAddress:'https://192.168.1.1:8000/'}).kind,'direct');
 for(const localAddress of ['http://192.168.1.1/ariang','http://192.168.1.1/apps/example/','http://192.168.1.1/?app=test','http://192.168.1.1/#/ui']) assert.equal(serviceEligibility({localAddress}).kind,'adaptation');
 assert.equal(serviceEligibility({localAddress:'http://192.168.1.1:8000',separateRpc:true}).kind,'adaptation');
 for(const localAddress of ['', 'tcp://192.168.1.1:123', 'http://user:pass@192.168.1.1']) assert.equal(serviceEligibility({localAddress}).kind,'unsupported');
});

test('candidate list hides path and separate RPC entries but preserves pending records',()=>{
 const x=setup();
 const path={id:'path',name:'Path',localAddress:'http://192.168.1.1/apps/demo'};
 const rpc={id:'rpc',name:'RPC',localAddress:'http://192.168.1.1:6800',separateRpc:true};
 x.state.runtime={targets:[x.a,path,rpc]};
 x.state.draft={targets:[x.b],pending:true,pendingIds:[x.b.id]};
 x.context.api.targets.value=[x.a,path,rpc,x.b];
 x.context.api.edit();
 assert.deepEqual(Array.from(x.context.api.candidates.value,t=>t.id),[x.a.id]);
 assert.deepEqual(Array.from(x.context.api.addableTargets.value,t=>t.id),[x.a.id]);
 assert.equal(x.state.draft.targets[0].id,x.b.id);
});

test('dismissed suggestions survive reload, new services still appear, and devices stay isolated',()=>{
 const storage=new Map();
 const a={id:'plugin-a',localAddress:'http://local.test:8000',running:true};
 const b={id:'plugin-b',localAddress:'http://local.test:8001',running:true};
 const first=panelSetup({},storage);first.state.runtime.targets=[a];
 assert.equal(first.api.suggested.value.length,1);first.api.dismissSuggestions();
 assert.equal(first.api.suggested.value.length,0);
 assert.equal(first.api.available.value.length,1);
 const reload=panelSetup({},storage);reload.state.runtime.targets=[a,b];
 assert.deepEqual(Array.from(reload.api.suggested.value,t=>t.id),[b.id]);
 reload.api.dismissSuggestions();assert.equal(reload.api.suggested.value.length,0);
 reload.state.uid='another-router';assert.equal(reload.api.suggested.value.length,2);
 reload.state.uid='uid';assert.equal(reload.api.suggested.value.length,0);
});
test('invalid stored suggestion preferences do not hide candidates or break rendering',()=>{
 const storage=new Map([['quickstart:ddnsto-ignored-services:uid','{broken']]);
 const page=panelSetup({},storage);page.state.runtime.targets=[{id:'b',localAddress:'http://local.test:8000'}];
 assert.equal(page.api.suggested.value.length,1);
 page.api.dismissSuggestions();assert.equal(page.api.suggested.value.length,0);
});

test('public device address overrides browser cache and updates while the page stays open',async()=>{
 const props={domain:'https://current.example.test/'};
 const {state,api}=panelSetup(props);
 state.links.unshift({id:'device',name:'本设备',url:'https://old.example.test/',localAddress:'http://192.168.1.1',domainPrefix:'old'});
 assert.equal(api.links.value.find(l=>l.id==='device').url,props.domain);
 assert.equal(api.links.value.find(l=>l.id==='a').url,'https://a.test');
 await api.synchronize(true);
 props.domain='https://updated.example.test/';
 await api.synced([{id:'device',url:'https://old.example.test/',localAddress:'http://192.168.1.1'}]);
 assert.equal(api.links.value.find(l=>l.id==='device').url,props.domain);
 props.domain='';
 assert.equal(api.links.value.some(l=>l.id==='device'),false);
});

test('manual sync only verifies account and writes shared address, with no token/service mutation',async()=>{
 const x=panelSetup({domain:'https://old.example/'});x.state.runtime.target='http://local.test:80';
 const calls=[];x.context.request.Guide.Ddnsto.POST=async body=>{calls.push(body);return {}};
 await x.api.synchronize(false);await x.api.checkSyncAccount('fixture');
 await x.api.synced([{id:'device',name:'本设备',localAddress:'http://local.test:80',domainPrefix:'cloud-new',url:'https://cloud-new.example/'}]);
 assert.equal(calls.length,2);assert.ok(calls.every(c=>c.verifyOnly===true&&c.preserveAccount===true));
 assert.equal(x.state.links.find(t=>t.id==='device').domainPrefix,'cloud-new');
});
test('device changes during account verification abort manual sync without updating cache',async()=>{
 const x=panelSetup();await x.api.synchronize(false);
 x.context.request.Guide.DdntoConfig.GET=async()=>({deviceId:'different'});
 await assert.rejects(()=>x.api.checkSyncAccount('fixture'),/设备身份/);
 await x.api.synced([]);assert.equal(x.state.links.length,1);
});

test('adding completion and pending updates refuse to overwrite another page draft',async()=>{
 for(const operation of ['complete','pending']) {
  const x=setup();await x.context.api.authorize('fixture');
  const other={...x.a,id:'new-service',domainPrefix:'new-service'};
  x.state.draft.targets.push(other);x.state.draft.pendingIds.push(other.id);
  if(operation==='complete') {
   await x.context.api.complete([{...x.b,url:'https://existing.test/'}]);
   assert.match(x.context.api.message.value,/其他页面变化/);
  } else await assert.rejects(()=>x.context.api.resetPending(x.a.domainPrefix),/其他页面变化/);
  assert.ok(x.state.draft.targets.some(t=>t.id===other.id));
  assert.ok(x.state.draft.pendingIds.includes(other.id));
 }
});
test('successful device recreation clears the exact device deletion marker',async()=>{
 const storage=new Map([['quickstart:ddnsto-discarded-device:uid','https://restored.test/'],['quickstart:ddnsto-discarded-device:other','https://restored.test/']]);
 const x=setup();x.context.localStorage.removeItem=key=>storage.delete(key);
 const device={...x.a,id:'device'};x.state.draft={targets:[device],pending:true,pendingIds:['device']};
 x.context.api.targets.value=[device];x.context.api.startSubmission([device]);await x.context.api.authorize('fixture');
 await x.context.api.complete([{...device,url:'https://restored.test/'}]);
 assert.equal(storage.has('quickstart:ddnsto-discarded-device:uid'),false);
 assert.equal(storage.has('quickstart:ddnsto-discarded-device:other'),true);
 const panel=panelSetup({domain:'https://restored.test/'},storage);
 assert.ok(panel.api.links.value.some(t=>t.id==='device'));
});
test('late address reply cannot write after device/session changes or overwrite new pending services',async()=>{
 for(const change of ['device','session','pending']) {
  const x=panelSetup({domain:'https://old.example/'});x.state.runtime.target='http://local.test:80';
  let finish,started;
  const waiting=new Promise(resolve=>started=resolve);
  x.context.request.Guide.DdnstoAddress.POST=()=>new Promise(resolve=>{finish=resolve;started()});
  await x.api.synchronize(false);await x.api.checkSyncAccount('fixture');
  const saving=x.api.synced([{id:'device',name:'本设备',localAddress:'http://local.test:80',url:'https://new.example/'}]);
  await waiting;
  if(change==='device')x.state.uid='other';
  if(change==='session')x.api.syncTargets.value=null;
  if(change==='pending')x.state.draft={targets:[{id:'device'}],pending:true,pendingIds:['device']};
  finish({});await saving;
  assert.equal(x.state.links.some(t=>t.id==='device'),false);
 }
});

test('a negative lookup from a fresh browser preserves the shared device URL', async () => {
 const props = { domain: 'https://existing.example/' };
 for (const quiet of [false, true]) {
  const {state, api, context} = panelSetup(props);
  state.runtime.target = 'https://192.168.1.1:8443';
  const writes = [];
  context.request.Guide.DdnstoAddress.POST = async body => { writes.push(body); return {}; };
  await api.synchronize(quiet);
  assert.equal(api.syncTargets.value.find(t => t.id === 'device').localAddress, state.runtime.target);
  if (!quiet) await api.checkSyncAccount('fixture');
  await api.synced([]);
  assert.equal(writes.length, 0);
  assert.equal(api.links.value.find(t => t.id === 'device').url, props.domain);
 }
});

test('DDNSTO status follows the selected homepage language', () => {
 assert.equal(panelSetup({}, new Map(), 'en').emitted[0][1], 'Not installed (1/5)');
 assert.equal(panelSetup({}, new Map(), 'zh').emitted[0][1], '未安装（1/5）');
});
