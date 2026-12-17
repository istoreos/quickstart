// Real deployed LuCI: natural timers and native GET responses, never storage writes.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const out=process.env.QS_REFRESH_OUT,sid=process.env.QS_REFRESH_SESSION,base='http://192.168.30.7';
if(!out||!sid)throw Error('explicit output and temporary session required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const cases=[],errors=[],writes=[],contexts=[];
 try{
  for(const width of [1440,390]){
   const c=await b.newContext({viewport:{width,height:1000},locale:'zh-CN'});contexts.push(c);await c.addCookies([{name:'sysauth_http',value:sid,url:base}]);const p=await c.newPage(),requests=[];
   p.on('pageerror',e=>errors.push(e.message));p.on('request',r=>{if(r.url().includes('/storage/v1/inventory/'))requests.push({at:Date.now(),force:new URL(r.url()).searchParams.get('refresh')==='1'})});
   await p.route('**/cgi-bin/luci/istore/**',r=>{if(r.request().method()!=='GET'){writes.push(new URL(r.request().url()).pathname);return r.abort()}return r.continue()});
   await p.goto(base+'/cgi-bin/luci/admin/quickstart/storage',{waitUntil:'domcontentloaded'});await p.locator('[data-storage-device-path="/dev/sdc"] .storage-disk-heading').click();
   await p.evaluate(()=>{
    const first=document.querySelector('.storage-disk-heading');window.storageRefreshFrames=[];let last='';
    const sample=()=>{const drawer=document.querySelector('[data-storage-detail]'),body=drawer?.querySelector('.storage-drawer-body');const value={tools:Array.from(document.querySelectorAll('.storage-page-tools>button')).map(e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height}}),resourceConnected:first.isConnected,drawerHeight:body?.scrollHeight,drawerScroll:body?.scrollTop,unverified:drawer?.textContent.includes('此对象当前事实尚未核实'),focus:drawer?.contains(document.activeElement)};const encoded=JSON.stringify(value);if(last!==encoded){window.storageRefreshFrames.push({at:Date.now(),...value});last=encoded}};
    window.storageRefreshTimer=setInterval(sample,50);sample();
   });
   await p.screenshot({path:out+'/before-'+width+'.png'});cases.push({width,page:p,requests});
  }
  // Both contexts run together; leave the real browser clock untouched.
  await new Promise(resolve=>setTimeout(resolve,97000));
  const results=[];
  for(const item of cases){
   const frames=await item.page.evaluate(()=>{clearInterval(window.storageRefreshTimer);return window.storageRefreshFrames});
   fs.writeFileSync(out+'/frames-'+item.width+'.json',JSON.stringify(frames,null,2)+'\n');
   const intervals=item.requests.slice(1).map((r,i)=>r.at-item.requests[i].at);
   assert.ok(intervals.length>=3,`${item.width}: need three natural polls`);assert.ok(intervals.every(ms=>ms>=30000),`${item.width}: inventory cadence too fast`);assert.ok(item.requests.every(r=>!r.force));
   assert.ok(frames.every(f=>f.resourceConnected&&f.focus&&!f.unverified),`${item.width}: resource, focus or trustworthy detail changed`);
   assert.equal(new Set(frames.map(f=>JSON.stringify({tools:f.tools,height:f.drawerHeight,scroll:f.drawerScroll}))).size,1,`${item.width}: layout moved`);
   const geometry=(await item.page.locator('[data-storage-detail]').boundingBox());assert.ok(geometry);await item.page.keyboard.press('Escape');await item.page.locator('[data-storage-detail]').waitFor({state:'detached'});
   const button=item.page.locator('[data-storage-refresh]');await button.scrollIntoViewIfNeeded();const before=await button.boundingBox();const response=item.page.waitForResponse(r=>r.url().includes('/storage/v1/inventory/?refresh=1'));await button.click();await response;await button.locator('.storage-refresh-progress').waitFor({state:'hidden'});assert.deepEqual(await button.boundingBox(),before);
   await item.page.screenshot({path:out+'/after-'+item.width+'.png'});results.push({width:item.width,naturalIntervals:intervals,frames,manualForce:true});
  }
  assert.deepEqual(errors,[]);assert.deepEqual(writes,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',target:base,scope:'real authenticated deployed LuCI; natural 30s timers; native GET responses; storage writes blocked',results,errors,writes},null,2)+'\n');console.log(JSON.stringify({status:'passed',viewports:results.map(r=>({width:r.width,intervals:r.naturalIntervals,stableFrames:r.frames.length,manualForce:r.manualForce}))}));
 }catch(e){for(const item of cases)await item.page.screenshot({path:out+'/failure-'+item.width+'.png'}).catch(()=>{});fs.writeFileSync(out+'/failure.json',JSON.stringify({error:e.message,errors,writes},null,2)+'\n');throw e}finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
