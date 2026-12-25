const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs');
(async()=>{
 const out=process.env.QS_REFRESH_OUT;fs.mkdirSync(out,{recursive:true});
 const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const c=await b.newContext({viewport:{width:Number(process.env.QS_REFRESH_WIDTH||1440),height:1000},locale:'zh-CN'});
 await c.addCookies([{name:'sysauth_http',value:process.env.QS_REFRESH_SESSION,url:'http://192.168.30.7'}]);
 const p=await c.newPage(),requests=[],errors=[],start=Date.now();
 p.on('pageerror',e=>errors.push(e.message));
 p.on('request',r=>{if(r.url().includes('/storage/v1/inventory/'))requests.push({at:Date.now()-start,method:r.method()})});
 await p.route('**/cgi-bin/luci/istore/**',r=>r.request().method()==='GET'?r.continue():r.abort());
 try{
  await p.goto('http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage',{waitUntil:'domcontentloaded'});
  await p.locator('.storage-disk-heading').first().waitFor();
  await p.evaluate(()=>{
   const root=document.querySelector('[data-storage-workbench]'),first=document.querySelector('.storage-disk-heading');
   window.refreshProbe={baseline:performance.now(),events:[],frames:[]};
   let last='';const sample=()=>{const tools=document.querySelector('.storage-page-tools'),buttons=Array.from(tools.querySelectorAll(':scope > button')),box=first.getBoundingClientRect(),drawer=document.querySelector('[data-storage-detail]');const value={tools:buttons.map(e=>({text:e.textContent,disabled:e.disabled,x:Math.round(e.getBoundingClientRect().x),width:Math.round(e.getBoundingClientRect().width)})),resourceY:Math.round(box.y),resourceOrder:Array.from(document.querySelectorAll('.storage-disk-heading strong')).slice(0,4).map(e=>e.textContent),drawerDisabled:document.querySelectorAll('[data-storage-detail] button:disabled').length,drawerHeight:drawer?.querySelector('.storage-drawer-body')?.scrollHeight||0,drawerUnverified:drawer?.textContent.includes('此对象当前事实尚未核实')||false};const key=JSON.stringify(value);if(key!==last){window.refreshProbe.frames.push({ms:Math.round(performance.now()-window.refreshProbe.baseline),...value});last=key}requestAnimationFrame(sample)};sample();
   new MutationObserver(records=>{
    for(const record of records)for(const removed of record.removedNodes){if(removed.nodeType===1&&(removed===first||removed.contains(first)))window.refreshProbe.events.push({ms:Math.round(performance.now()-window.refreshProbe.baseline),type:'original-resource-removed',remaining:document.querySelectorAll('.storage-disk-heading').length,text:root.innerText.slice(0,220)});}
   }).observe(root,{childList:true,subtree:true});
  });
  await p.screenshot({path:out+'/baseline.png'});
  await p.waitForTimeout(7000);
  await p.locator('.storage-disk-heading').filter({hasText:'sdc'}).click();
  await p.waitForTimeout(7000);
  const probe=await p.evaluate(()=>window.refreshProbe);
  const flicker=probe.frames.some(f=>f.tools.some(b=>b.text.includes('读取中')));
  const report={host:'192.168.30.7',scope:'real authenticated LuCI, read-only; natural polling + open EXT4 resource detail',requests,probe,errors,status:flicker?'reproduced':'not-reproduced'};
  fs.writeFileSync(out+'/review.json',JSON.stringify(report,null,2)+'\n');console.log(JSON.stringify(report));
  if(new Set(probe.frames.map(f=>JSON.stringify(f.tools.map(b=>({x:b.x,width:b.width}))))).size>1)throw Error('FAIL: background inventory refresh moves header controls');
  if(probe.frames.some(f=>f.drawerUnverified))throw Error('FAIL: successful background refresh temporarily marks resource unverified');
 }finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
