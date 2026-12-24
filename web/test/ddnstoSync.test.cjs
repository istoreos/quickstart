const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),ts=require('typescript');
const root=path.join(__dirname,'../src/components/action-ddnsto');
const safeUrl=v=>{try{const u=new URL(v);return ['http:','https:'].includes(u.protocol)&&!u.username&&!u.password?u.href:''}catch{return ''}};
function mod(file,deps){const c={exports:{},URL,require:n=>deps[n]};vm.runInNewContext(ts.transpileModule(fs.readFileSync(path.join(root,file),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,c);return c.exports;}
const eligibility=mod('eligibility.ts',{}),sync=mod('sync.ts',{'./eligibility':eligibility,'./state':{safeUrl}});
const a={id:'a',name:'A',localAddress:'http://192.168.1.1:80/'};
const old={...a,domainPrefix:'old-name',url:'https://old.example/'};
const result={id:'a',status:'success',prefix:'real-cloud-name',url:'https://real-cloud-name.example/',target:a.localAddress};
test('empty cache discovers targets, keeps explicit default ports and excludes unsupported/draft services',()=>{
 const targets=sync.manualSyncTargets([a,{...a,id:'rpc',separateRpc:true},{...a,id:'path',localAddress:a.localAddress+'app'},{...a,id:'pending'}],[],{targets:[{id:'pending'}]});
 assert.deepEqual(Array.from(targets,t=>t.id),['a']);
 assert.equal(sync.syncWireTarget(a).localAddress,'http://192.168.1.1:80');
 assert.equal(sync.syncWireTarget({...a,localAddress:'https://host:443/'}).localAddress,'https://host:443');
 assert.equal(sync.manualSyncTargets([a],[old],null).length,1);
 assert.equal(sync.manualSyncTargets([{...a,separateRpc:true}],[old],null).length,0);
});
test('signed sync recovers unknown or changed prefixes and validates complete results',()=>{
 for(const target of [a,old])assert.equal(sync.parseSignedSync([target],{signed:true,results:[result]})[0].domainPrefix,'real-cloud-name');
 for(const data of [{results:[result]},{signed:true,results:[]},{signed:true,results:[result,result]},...[
 {id:'other'},{status:'uncertain'},{prefix:''},{url:'javascript:alert(1)'},{url:'https://user:pass@host'},{target:'http://elsewhere:80'}, {target:''}
 ].map(delta=>({signed:true,results:[{...result,...delta}]}))])assert.throws(()=>sync.parseSignedSync([a],data));
 assert.equal(sync.parseSignedSync([a],{signed:true,results:[{id:'a',status:'deleted'}]}).length,0);
});
test('merge preserves concurrently changed/deleted/new records and pending drafts',()=>{
 const b={...old,id:'b'},newA={...old,url:'https://changed.example/'};
 const values=[{...old,url:result.url}];
 assert.equal(sync.mergeSyncedLinks([newA,b],[old],[a],values,[]).find(t=>t.id==='a').url,newA.url);
 assert.equal(sync.mergeSyncedLinks([b],[old],[a],values,[]).length,1);
 assert.equal(sync.mergeSyncedLinks([old],[old],[a],[],['a']).length,1);
 assert.equal(sync.mergeSyncedLinks([old],[old],[a],[],[]).length,0);
});
function frame(background=false,checkAccount=async()=>{}){
 const sent=[],events=[],source={postMessage:data=>sent.push(data)};
 const props={targets:[old],uid:'uid',mode:'sync',background,checkAccount};
 const c={...sync,URL,URLSearchParams,Map,Set,Math,Number,Date,crypto:require('node:crypto').webcrypto,setTimeout,clearTimeout,safeUrl,
 document:{body:{getAttribute:()=> 'dark'}},window:{location:{origin:'http://router'}},
 ref:value=>({value}),onMounted(){},onUnmounted(){},defineProps:()=>props,defineEmits:()=>((...args)=>events.push(args))};
 const raw=fs.readFileSync(path.join(root,'services-frame.vue'),'utf8').split('<script setup lang="ts">')[1].split('</script>')[0].replace(/^import .*;\n/gm,'');
 vm.createContext(c);vm.runInContext(ts.transpileModule(raw+'\nglobalThis.api={receive,frame,requestId};',{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);
 c.api.frame.value={contentWindow:source};
 const send=(data,override={})=>c.api.receive({origin:'https://web.ddnsto.com',source,data:{channel:'ddnsto-services-v1',requestId:c.api.requestId,...data},...override});
 return {send,sent,events};
}
test('manual frame requires own window/origin/channel/request and successful account check before signed results',async()=>{
 const x=frame();
 await x.send({type:'ready'});assert.equal(x.sent[0].accountCheck,true);assert.equal(x.sent[0].mode,'sync');assert.equal(x.sent[0].targets[0].localAddress,'http://192.168.1.1:80');
 const data={type:'synced',signed:true,results:[result]};
 await x.send(data);assert.equal(x.events.length,0);
 await x.send({type:'account-check',operationId:'1',token:'fixture'});
 for(const override of [{source:{}},{origin:'https://evil.example'},{data:{...data,channel:'wrong'} }])await x.send(data,override);
 await x.send({...data,requestId:'wrong'});await x.send({...data,channel:'wrong'});
 await x.send({...data,signed:false});await x.send({...data,results:[]});assert.equal(x.events.length,0);
 await x.send(data);assert.equal(x.events.length,1);assert.equal(x.events[0][1][0].domainPrefix,result.prefix);
 assert.ok(x.sent.every(m=>['init','device-reply'].includes(m.type)));
});
test('wrong account never authorizes results, background retains prefix restrictions without interactive auth',async()=>{
 const x=frame(false,async()=>{throw Error('wrong account')});
 await x.send({type:'account-check',operationId:'1',token:'wrong'});await x.send({type:'synced',signed:true,results:[result]});assert.equal(x.events.length,0);assert.equal(x.sent[0].ok,false);
 const bg=frame(true);await bg.send({type:'ready'});assert.equal(bg.sent[0].background,true);assert.equal(bg.sent[0].accountCheck,false);
 await bg.send({type:'synced',results:[result]});assert.equal(bg.events.length,0);
 await bg.send({type:'synced',results:[{...result,prefix:old.domainPrefix}]});assert.equal(bg.events.length,1);
});
