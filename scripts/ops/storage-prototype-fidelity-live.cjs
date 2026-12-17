// Read-only UI contract against the installed LuCI shell. Optional recorded
// inventory makes visual regressions repeatable; it never enables writes.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const path=require('node:path');
const out=process.env.FIDELITY_OUT,session=process.env.FIDELITY_SESSION_FILE;
const base=process.env.FIDELITY_BASE||'http://192.168.30.7/cgi-bin/luci/admin/quickstart';
if(!out||!session)throw Error('explicit evidence directory and private session file required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const report={status:'running',mode:process.env.FIDELITY_INVENTORY?'recorded-inventory':'live',bundle:process.env.FIDELITY_WEB_DIR?'local-candidate':'installed',checks:[],failures:[],errors:[],blockedWrites:[],views:[]};
 const check=(name,fn)=>{try{fn();report.checks.push(name)}catch(e){report.failures.push(e.message)}};
 try{for(const width of [1440,390])for(const theme of ['light','dark']){
  const context=await browser.newContext({viewport:{width,height:1000},locale:'zh-CN'});
  await context.addCookies([{name:'sysauth_http',value:fs.readFileSync(session,'utf8').trim(),url:'http://192.168.30.7'}]);
  await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  await context.route('**/*',route=>{
   const request=route.request(),url=new URL(request.url());
   if(process.env.FIDELITY_WEB_DIR&&url.pathname.startsWith('/luci-static/quickstart/')){
    const root=path.resolve(process.env.FIDELITY_WEB_DIR),file=path.resolve(root,'.'+url.pathname);
    if(file.startsWith(root+path.sep)&&fs.existsSync(file))return route.fulfill({path:file});
   }
   if(process.env.FIDELITY_INVENTORY&&url.pathname.includes('/storage/v1/inventory/'))return route.fulfill({contentType:'application/json',body:fs.readFileSync(process.env.FIDELITY_INVENTORY,'utf8')});
   if(request.method()!=='GET'){let safe=false;try{safe=[].concat(JSON.parse(request.postData()||'null')).every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]))}catch{}
    if(!safe&&!url.pathname.endsWith('/raid/detail/')){report.blockedWrites.push(url.pathname);return route.abort()}}
   return route.continue();
  });
  const page=await context.newPage();page.setDefaultTimeout(90000);page.on('pageerror',e=>report.errors.push(e.message));
  const label=width+'/'+theme,shot=async name=>{const overflow=await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1);check(label+' '+name+' no overflow',()=>assert.equal(overflow,false));await page.screenshot({path:out+'/'+name+'-'+width+'-'+theme+'.png'});report.views.push({name,width,theme});};
  await page.goto(base+'/storage',{waitUntil:'domcontentloaded'});await page.locator('.storage-disk-heading').first().waitFor();
  const facts=await page.locator('.storage-disk').evaluateAll(es=>es.map(e=>{const h=e.querySelector('.storage-disk-heading'),cap=h.querySelector('.storage-identity-capacity'),model=h.querySelector('.storage-identity-model');return {path:e.getAttribute('data-storage-device-path'),capacity:cap?.textContent,capacityFont:cap&&parseFloat(getComputedStyle(cap).fontSize),model:model?.textContent,hasModelAndCapacity:!!(model&&cap&&cap!==model),regions:[...e.querySelectorAll('.storage-region')].map(p=>({id:p.querySelector('.storage-part-id')?.textContent,use:p.className,hasLeftStripe:parseFloat(getComputedStyle(p).borderLeftWidth)>1}))}}));
  for(const disk of facts){check(label+' '+disk.path+' identity hierarchy',()=>{assert.ok(disk.capacity&&disk.capacityFont>=14&&disk.hasModelAndCapacity,label+' '+disk.path+' capacity/model hierarchy missing')});for(const part of disk.regions){if(!part.use.includes('free'))check(label+' '+disk.path+' partition ID',()=>assert.ok(part.id,label+' '+disk.path+' partition ID missing'));check(label+' '+disk.path+' single colour edge',()=>assert.equal(part.hasLeftStripe,false,label+' legacy left stripe remains'))}}
  await shot('disks');
  const file=page.locator('.storage-region.files').first();await file.click();const drawer=page.locator('[data-storage-detail]');await drawer.waitFor();
  const pressed=await file.getAttribute('aria-pressed');check(label+' selected state',()=>assert.equal(pressed,'true'));
  const overview=drawer.locator('[data-storage-overview]');
  
  const contextCount=await overview.locator('.storage-overview-identity').count();const titleCount=await overview.locator('h2').count();check(label+' contextual object heading',()=>assert.ok(contextCount===1&&titleCount===1,label+' object identity/title absent from body'));
  const health=overview.getByRole('button',{name:/硬盘健康与检测/}),adjust=overview.getByRole('button',{name:/调整整块硬盘/});
  const healthCount=await health.count(),adjustCount=await adjust.count();check(label+' prototype section links',()=>assert.ok(healthCount===1&&adjustCount===1,label+' missing health/adjust section links'));
  const recovery=await overview.getByRole('button',{name:'恢复点与备份',exact:true}).count();check(label+' ordinary EXT4 recovery boundary',()=>assert.equal(recovery,0));
  const box=await drawer.boundingBox();check(label+' drawer width',()=>assert.equal(Math.round(box.width),width<600?width:440));
  await shot('file-detail');await page.keyboard.press('Escape');await drawer.waitFor({state:'hidden'});
  const focus=await file.evaluate(e=>e===document.activeElement),retained=await file.getAttribute('aria-pressed');check(label+' selection/focus return',()=>assert.ok(focus&&retained==='true',label+' lost selected region or focus'));
  await page.getByRole('button',{name:'存储池与卷',exact:true}).click();await page.locator('.storage-pool-selector button').first().waitFor();await shot('pools');
  const selectors=await page.locator('.storage-pool-selector button').count();check(label+' pools directly selectable',()=>assert.ok(selectors>0));assert.equal(await page.locator('.storage-metrics').count(),0);
  const overflow=await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1);check(label+' viewport width',()=>assert.equal(overflow,false));
  await page.locator('.storage-name-button').first().click();await drawer.waitFor();await shot('volume-detail');await page.keyboard.press('Escape');
  await page.getByRole('button',{name:'RAID 阵列',exact:true}).click();await page.locator('[data-array-path]').first().waitFor();
  const arrays=await page.locator('[data-array-path]').count(),cards=await page.locator('.storage-raid-card-content').count();check(label+' RAID capacity/members/files hierarchy',()=>assert.equal(cards,arrays));await shot('raid');
  await page.getByRole('button',{name:'管理阵列',exact:true}).first().click();const raid=page.getByRole('dialog',{name:'RAID 详情',exact:true});await raid.waitFor();await shot('raid-detail');await page.keyboard.press('Escape');
  await page.getByRole('button',{name:'任务记录',exact:true}).click();await page.locator('[data-storage-task]').first().waitFor();await shot('tasks');
  await page.goto(base+'/',{waitUntil:'domcontentloaded'});await page.locator('[data-home-physical-disk]').first().waitFor();
  await page.getByRole('button',{name:'查看硬盘 sda',exact:true}).click();const popup=page.locator('[data-home-disk-dialog]');await popup.waitFor();
  assert.equal(await popup.getByText('分区 / 挂载点',{exact:true}).count(),1);assert.equal(await popup.getByRole('button',{name:'返回',exact:true}).count(),1);await shot('home-popup');await page.keyboard.press('Escape');
  await context.close();
 }
 check('no browser errors',()=>assert.deepEqual(report.errors,[]));check('no attempted writes',()=>assert.deepEqual(report.blockedWrites,[]));report.status=report.failures.length?'failed':'passed';
 }catch(e){report.status='failed';report.failures.push(e.message);throw e}finally{fs.writeFileSync(out+'/review.json',JSON.stringify(report,null,2)+'\n');await browser.close()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,failures:report.failures}));if(report.status!=='passed')process.exitCode=1;
})().catch(e=>{console.error(e.message);process.exitCode=1});
