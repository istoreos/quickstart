// Read-only UX observation of deployed LuCI and the approved A design preview.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const out=process.env.QS_INFORMATION_OUT,base='http://192.168.30.7',preview='http://127.0.0.1:5181';
if(!out||!process.env.QS_REFRESH_SESSION)throw Error('output and temporary lab session required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const c=await b.newContext({locale:'zh-CN'});await c.addCookies([{name:'sysauth_http',value:process.env.QS_REFRESH_SESSION,url:base}]);
 const report={scope:'actual deployed LuCI and separate A prototype; no product writes or loop creation',pages:[],details:[],errors:[],blockedWrites:[]};
 try{
  const inventory=await (await c.request.get(base+'/cgi-bin/luci/istore/storage/v1/inventory/')).json();assert.equal(inventory.success,0);
  const attention=await (await c.request.get(base+'/cgi-bin/luci/istore/storage/v1/attention/')).json();
  if(attention.success===0)report.activeAlerts=(attention.result.events||[]).filter(e=>e.active).map(({id,resourceId,kind,severity,title,message})=>({id,resourceId,kind,severity,title,message}));
  const resources=inventory.result.resources,byId=new Map(resources.map(r=>[r.id,r]));
  function roots(r,seen=new Set()){if(seen.has(r.id))return [];seen.add(r.id);return r.parents.length?r.parents.flatMap(id=>byId.has(id)?roots(byId.get(id),new Set(seen)):[]):[r]}
  const loops=resources.filter(r=>r.kind==='disk'&&r.details?.blockType==='loop'),groups=resources.filter(r=>r.kind==='vg');
  report.inventory={sampledAt:inventory.result.sampledAt,total:resources.length,disks:resources.filter(r=>r.kind==='disk').length,loopDevices:loops.length,registeredTestLoops:loops.filter(r=>r.identity.key.startsWith('test-image:')).length,volumeGroups:groups.length,loopBackedVolumeGroups:groups.filter(r=>roots(r).some(p=>p.details?.blockType==='loop')).length,filesystems:resources.filter(r=>r.kind==='filesystem').length,resourceKinds:Object.fromEntries([...new Set(resources.map(r=>r.kind))].map(kind=>[kind,resources.filter(r=>r.kind===kind).length])),groups:groups.map(r=>({id:r.id,name:r.name,owner:r.owner,roots:roots(r).map(p=>({name:p.name,type:p.details?.blockType,testEnrolled:p.identity.key.startsWith('test-image:')}))}))};
  for(const environment of ['production','prototype'])for(const width of [1440,390]){
   const p=await c.newPage();await p.setViewportSize({width,height:width===390?844:1000});p.setDefaultTimeout(30000);p.on('pageerror',e=>report.errors.push({environment,width,error:e.message}));
   await p.route('**/cgi-bin/luci/istore/**',r=>{if(r.request().method()!=='GET'){report.blockedWrites.push(new URL(r.request().url()).pathname);return r.abort()}return r.continue()});
   for(const tab of ['disks','pools','raid','jobs']){
    const path=environment==='production'?base+'/cgi-bin/luci/admin/quickstart/storage?tab='+tab:preview+'/storage?presentation=1&variant=A&tab='+tab;
    await p.goto(path,{waitUntil:'domcontentloaded'});
    if(environment==='production'){
     await p.waitForFunction(()=>document.querySelector('.storage-updated')?.textContent.startsWith('更新于')&&document.querySelector('[data-storage-refresh]')?.getAttribute('aria-busy')==='false');
     const selector={disks:'.storage-disk-heading',pools:'.storage-pool-row',raid:'[data-storage-raid] article',jobs:'[data-storage-task]'}[tab];await p.locator(selector).first().waitFor();if(tab==='raid')await p.waitForFunction(()=>{const b=Array.from(document.querySelectorAll('[data-storage-raid] button')).find(e=>e.textContent==='刷新阵列');return b&&!b.disabled});
    }else await p.locator('.sw').waitFor();
    const metrics=await p.evaluate(()=>{
     const root=document.querySelector('[data-storage-workbench]'),visible=e=>{if(!e.getClientRects().length||getComputedStyle(e).visibility==='hidden')return false;for(let a=e.parentElement;a&&a!==root;a=a.parentElement)if(a.tagName==='DETAILS'&&!a.open&&!a.querySelector(':scope > summary')?.contains(e))return false;return true},controls=Array.from(root.querySelectorAll('button,a,summary,input,select')).filter(visible);
     return {height:Math.round(root.getBoundingClientRect().height),visibleTextCharacters:root.innerText.length,buttons:controls.filter(e=>e.tagName==='BUTTON').length,disabledButtons:controls.filter(e=>e.disabled).length,paragraphs:Array.from(root.querySelectorAll('p')).filter(visible).length,firstScreenControls:controls.filter(e=>{const r=e.getBoundingClientRect();return r.bottom>0&&r.y<innerHeight}).map(e=>e.innerText||e.getAttribute('aria-label')||e.tagName),headings:Array.from(root.querySelectorAll('h1,h2,h3')).filter(visible).map(e=>e.innerText),text:root.innerText.slice(0,5000)};
    });report.pages.push({environment,width,tab,...metrics});await p.screenshot({path:out+'/'+environment+'-'+tab+'-'+width+'.png'});
    if(environment==='production'&&tab==='disks'){
     await p.locator('.storage-disk-heading').filter({hasText:'sdc'}).click();await p.locator('[data-storage-detail]').waitFor();
     for(const section of ['overview','more','maintenance']){
      const drawer=p.locator('[data-storage-detail]');
      if(section==='more'){const more=drawer.getByText('更多操作',{exact:true});if(await more.count())await more.click()}
      if(section==='maintenance')await drawer.getByRole('button',{name:'维护',exact:true}).click();
      report.details.push({width,section,...await drawer.evaluate(root=>({height:root.querySelector('.storage-drawer-body').scrollHeight,characters:root.innerText.length,buttons:Array.from(root.querySelectorAll('button')).filter(e=>e.getClientRects().length).map(e=>({text:e.innerText,disabled:e.disabled})),text:root.innerText}))});await p.screenshot({path:out+'/production-disk-detail-'+section+'-'+width+'.png'});
     }
     await p.keyboard.press('Escape');
     const loopSummary=p.locator('[data-storage-internal-disks] > summary');await loopSummary.click();
     const loop=p.locator('[data-storage-internal-disks] .storage-disk-heading').first();await loop.click();
     report.details.push({width,section:'loop',text:await p.locator('[data-storage-detail]').innerText()});await p.screenshot({path:out+'/production-loop-detail-'+width+'.png'});
    }
   }
   await p.close();
  }
  assert.deepEqual(report.blockedWrites,[]);fs.writeFileSync(out+'/review.json',JSON.stringify(report,null,2)+'\n');console.log(JSON.stringify({inventory:report.inventory,pages:report.pages.map(({environment,width,tab,height,visibleTextCharacters,buttons,disabledButtons})=>({environment,width,tab,height,visibleTextCharacters,buttons,disabledButtons})),details:report.details.map(({width,section,height,characters})=>({width,section,height,characters})),errors:report.errors}));
 }catch(e){fs.writeFileSync(out+'/failure.json',JSON.stringify({...report,error:e.message},null,2)+'\n');throw e}finally{await b.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
