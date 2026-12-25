// Real production UI gate on the fixed, disposable M4e guest. No mocked inventory.
const {chromium, request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const manualFile=process.env.M5_MANUAL_STARTED,manual=manualFile?JSON.parse(fs.readFileSync(manualFile)):undefined;
if(manual){assert.equal(manual.deploymentKind,'manual-payload');assert.equal(manual.SDKQualified,false);assert.equal(manual.dmi,'QS-M5-MANUAL-20261205');assert.ok([1,2,3].includes(manual.round));assert.equal(manual.authorization,'user-manual-functional-validation-20261205');assert.equal(manual.webPort,29080+(manual.round-1)*100);assert.equal(manual.memoryMiB,1024);const lab=path.resolve(__dirname,'../../bin/storage-manual-20261205/vm-r'+manual.round);assert.equal(manual.labPath,lab);assert.equal(fs.readFileSync(lab+'/.qs-manual-owned','utf8'),'quickstart-manual-acceptance-20261205\n')}
const host=manual?'http://127.0.0.1:'+manual.webPort:'http://127.0.0.1:24080',base='/cgi-bin/luci/istore/storage/v1/';
const out=process.env.M4_OUT,sessionFile=process.env.M4_SESSION,fixtureFile=process.env.M4_FIXTURE;
if(!out||!sessionFile||!fixtureFile)throw Error('explicit evidence, private session and fixed fixture required');
(async()=>{
 const fixture=JSON.parse(fs.readFileSync(fixtureFile)),sid=manual?JSON.parse(fs.readFileSync(sessionFile)).sid:fs.readFileSync(sessionFile,'utf8').trim();
 assert.equal(fixture.kind,manual?'fixed-manual-production-raw-fixture':'fixed-M4e-production-raw-fixture');assert.equal(fixture.status,'passed');
 fs.mkdirSync(out,{recursive:true});
 const report={deploymentKind:manual?'manual-payload':'legacy-candidate',SDKQualified:false,status:'running',checks:[],screens:[],errors:[],writes:[],preflights:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
 const pass=s=>{report.checks.push(s);save();console.log('PASS',s)};
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:120000});
 const call=async p=>{const r=await api.get(base+p),b=await r.json();assert.equal(b.success,0,b.detail||b.error);return b.result};
 let browser,page;const pending=[];
 async function shot(name){assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await page.screenshot({path:path.join(out,name+'.png')});report.screens.push(name+'.png');save()}
 async function open(surface,width,theme){
  const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN'});
  await context.addCookies([{name:'sysauth_http',value:sid,url:host}]);
  await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  page=await context.newPage();page.setDefaultTimeout(45000);
  page.on('pageerror',e=>report.errors.push(e.message));
  page.on('request',r=>{if(r.method()==='POST'&&new URL(r.url()).pathname.startsWith(base)&&!r.url().endsWith('/plans/'))report.writes.push(new URL(r.url()).pathname)});
  page.on('response',r=>{if(new URL(r.url()).pathname===base+'sandbox/plans/')pending.push((async()=>{const b=await r.json();report.preflights.push({status:r.status(),success:b.success,error:b.error,detail:b.detail,resourceId:b.result?.resourceId,willFormat:b.result?.willFormat});save()})().catch(()=>{}))});
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools&pool='+encodeURIComponent(fixture.poolResourceID):''));
  let opener;
  if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{
   opener=page.locator('[data-favorite-app="tool-sandbox"]');
   if(await opener.count())await opener.click();
   else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}
  }
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])');
  const content=panel.locator('[data-storage-sandbox]'),select=content.getByLabel('沙箱存储卷',{exact:true});
  await select.waitFor();await panel.getByRole('button',{name:'开启沙箱',exact:true}).waitFor();
  await page.waitForFunction(()=>{const s=document.querySelector('[data-storage-sandbox] select');return s&&Array.from(s.options).filter(o=>o.value&&!o.disabled).length>=2});
  return {context,opener,panel,content,select};
 }
 try{
  const before=await call('sandbox/');assert.equal(before.bootId,fixture.boot);assert.equal(before.current.kind,'base');assert.equal(before.association,null);
  const tasksBefore=(await call('tasks/')).map(t=>t.id).sort();
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const surface of ['page','home'])for(const width of [1440,390])for(const theme of ['light','dark']){
   const {context,opener,panel,content,select}=await open(surface,width,theme),tag=surface+'-'+width+'-'+theme;
   assert.equal(await page.locator('.sandbox_info').count(),0,'new LV never enters legacy disk formatter');
   await select.selectOption(fixture.otherResourceId);await content.locator('summary').filter({hasText:'保护范围与技术信息'}).click();
   assert.match(await content.innerText(),/独立挂载的 Docker.*不包含/);await shot(tag+'-choose');
   const response=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/plans/');
   await panel.getByRole('button',{name:'开启沙箱',exact:true}).click();
   const envelope=await(await response).json();assert.equal(envelope.success,0,envelope.detail||envelope.error);assert.equal(envelope.result.resourceId,fixture.otherResourceId);assert.equal(envelope.result.willFormat,true);
   await content.getByRole('heading',{name:'确认开启沙箱',exact:true}).waitFor();assert.ok((await content.innerText()).includes(fixture.otherName||'M4e 备用空白卷'));
   assert.equal(await content.evaluate(n=>n===document.activeElement),true);assert.ok(await panel.getByRole('button',{name:'开启并重启',exact:true}).isEnabled());
   await shot(tag+'-confirm');await panel.locator('footer').getByRole('button',{name:'返回',exact:true}).click();assert.equal(await select.inputValue(),fixture.otherResourceId);
   assert.equal(await content.evaluate(n=>n===document.activeElement),true);
   if(surface==='page'&&width===390&&theme==='dark'){
    await content.locator('summary').filter({hasText:'保护范围与技术信息'}).click();
    let reads=0;page.on('response',r=>{if(new URL(r.url()).pathname===base+'sandbox/'&&r.ok())reads++});
    await content.evaluate(n=>n.dataset.retained='original');await select.focus();
    const body=panel.locator('.storage-drawer-body');await body.evaluate(n=>n.scrollTop=65);const top=await body.evaluate(n=>n.scrollTop);
    await page.waitForTimeout(32500);assert.ok(reads>0);assert.equal(await content.getAttribute('data-retained'),'original');assert.equal(await select.inputValue(),fixture.otherResourceId);assert.equal(await select.evaluate(n=>n===document.activeElement),true);assert.ok(Math.abs(await body.evaluate(n=>n.scrollTop)-top)<=1);
    pass('real background status response retains mobile selection, DOM, focus and scroll');
   }
   await panel.locator('footer').getByRole('button',{name:surface==='home'?'取消':'返回',exact:true}).click();
   await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   pass(tag+': exact selected raw volume, backend review, stage focus, back/cancel and restored page scroll');await context.close();
  }
  assert.deepEqual(report.writes,[]);assert.deepEqual((await call('tasks/')).map(t=>t.id).sort(),tasksBefore);const after=await call('sandbox/');assert.equal(after.bootId,fixture.boot);assert.equal(after.association,null);
  pass('all choose/review/back/cancel paths issue no apply, root intent or task');
  // One final explicit apply. Drop its real accepted response, then only query.
  const {context,panel,content,select}=await open('home',390,'light');await select.selectOption(fixture.rootResourceId);
  await panel.getByRole('button',{name:'开启沙箱',exact:true}).click();await content.getByRole('heading',{name:'确认开启沙箱',exact:true}).waitFor();
  assert.ok((await content.innerText()).includes(fixture.rootName||'M4e 系统沙箱'));let count=0,accepted='';
  await page.route('**/storage/v1/sandbox/apply/',async route=>{count++;
   let privateState,privatePath;
   const persist=()=>{const fd=fs.openSync(privatePath,fs.constants.O_WRONLY|fs.constants.O_TRUNC|fs.constants.O_NOFOLLOW);try{fs.writeFileSync(fd,JSON.stringify(privateState));fs.fsyncSync(fd)}finally{fs.closeSync(fd)}};
   if(manual){privatePath=process.env.M5_MANUAL_SUBMISSION;assert.match(privatePath||'',/^\/tmp\/qs-manual-r[123]-enable-private\.json$/);assert.equal(fs.statSync(privatePath).mode&0o777,0o600);privateState=JSON.parse(fs.readFileSync(privatePath));assert.equal(privateState['root-enable'],undefined);const body=route.request().postDataJSON();assert.match(body.idempotencyKey,/^[a-f0-9]{32}$/);privateState['root-enable']={key:body.idempotencyKey,state:'acceptance-unknown-query-only'};persist()}
   const r=await route.fetch(),b=await r.json();assert.equal(b.success,0,b.detail||b.error);accepted=b.result.id;
   if(manual){privateState['root-enable'].taskID=accepted;privateState['root-enable'].state='accepted';persist()}
   report.acceptedTaskId=accepted;report.acceptedTaskState=b.result.state;report.beforeBootId=fixture.boot;save();await route.abort('failed')});
  await panel.getByRole('button',{name:'开启并重启',exact:true}).click();
  await page.waitForFunction(()=>!!sessionStorage.getItem('quickstart.storage.sandbox.pending.v1'));
  for(let i=0;i<120&&!accepted;i++)await page.waitForTimeout(1000);
  assert.match(accepted,/^[a-f0-9]{64}$/);assert.equal(count,1);
  await shot('home-mobile-lost-acceptance');
  await page.waitForTimeout(10000);assert.equal(count,1);
  const receipt=await page.evaluate(()=>JSON.parse(sessionStorage.getItem('quickstart.storage.sandbox.pending.v1')||'null'));
  report.receipt={retained:!!receipt,resourceId:receipt?.resourceId,taskId:receipt?.taskId};assert.ok(!receipt||receipt.resourceId===fixture.rootResourceId);
  pass('one explicitly confirmed production apply; dropped response retains original receipt and never resubmits');
  assert.deepEqual(report.errors,[]);report.status='passed-awaiting-real-boot-verification';await context.close();
 }catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(sid,'[redacted]');if(page&&!page.isClosed()){report.failureBody=await page.locator('[data-storage-sandbox]').innerText().catch(()=>'');await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}throw e}
 finally{await Promise.allSettled(pending);save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
