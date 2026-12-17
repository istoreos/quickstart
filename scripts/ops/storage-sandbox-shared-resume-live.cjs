// Production failed/resume views and one explicit existing-filesystem resume.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const host='http://127.0.0.1:24080',base='/cgi-bin/luci/istore/storage/v1/';
const out=process.env.M4_OUT,sidFile=process.env.M4_SESSION,fixtureFile=process.env.M4_FIXTURE,firstFile=process.env.M4_OUTCOME,mode=process.env.M4_MODE,inspectOnly=process.env.M4_INSPECT_ONLY==='1';
if(!out||!sidFile||!fixtureFile||!firstFile||!['missing','ready'].includes(mode)||!/^[a-f0-9-]{36}$/.test(process.env.M4_BOOT||''))throw Error('explicit fixed fixture, boot, phase and private session required');
(async()=>{
 const sid=fs.readFileSync(sidFile,'utf8').trim(),fixture=JSON.parse(fs.readFileSync(fixtureFile)),first=JSON.parse(fs.readFileSync(firstFile));
 fs.mkdirSync(out,{recursive:true});const report={status:'running',phase:mode,checks:[],screens:[],errors:[],writes:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
 const pass=s=>{report.checks.push(s);save();console.log('PASS',s)};
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:90000});
 const call=async p=>{const r=await api.get(base+p),b=await r.json();assert.equal(b.success,0,b.detail||b.error);return b.result};
 let browser,page;
 async function open(surface,width,theme){
  const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN'});
  await context.addCookies([{name:'sysauth_http',value:sid,url:host}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  page=await context.newPage();page.setDefaultTimeout(45000);page.on('pageerror',e=>report.errors.push(e.message));page.on('request',r=>{if(r.method()==='POST'&&new URL(r.url()).pathname.startsWith(base)&&!r.url().endsWith('/plans/'))report.writes.push(new URL(r.url()).pathname)});
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));
  let opener;
  if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{opener=page.locator('[data-favorite-app="tool-sandbox"]');if(await opener.count())await opener.click();else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])'),content=panel.locator('[data-storage-sandbox]');
  await content.getByText('开启未完成',{exact:true}).waitFor();
  if(mode==='ready')await content.getByText(/M4e 系统沙箱/).waitFor();
  return {context,opener,panel,content};
 }
 try{
  const before=await call('sandbox/');assert.equal(before.bootId,process.env.M4_BOOT);assert.equal(before.state,'failed');assert.equal(before.current.kind,'base');assert.equal(before.association.taskId,first.task.id);assert.equal(before.association.taskState,'succeeded');assert.equal(!!before.resumeReason,mode==='missing');
  const tasks=(await call('tasks/')).map(t=>t.id).sort();
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const surface of inspectOnly?['home']:['page','home'])for(const width of mode==='missing'||inspectOnly?[390]:[1440,390])for(const theme of inspectOnly?['dark']:['light','dark']){
   const {context,opener,panel,content}=await open(surface,width,theme);
   assert.match(await content.innerText(),/历史开启任务已成功.*当前启动未启用原沙箱/);assert.match(await content.innerText(),/保留原卷.*不重复格式化/);assert.equal(await content.getByLabel('沙箱存储卷',{exact:true}).count(),0);
   const badge=await content.getByText('开启未完成',{exact:true}).evaluate(n=>{const s=getComputedStyle(n);return {color:s.color,background:s.backgroundColor}});
   report.badges||=[];report.badges.push({surface,width,theme,...badge});save();assert.equal(badge.background,theme==='dark'?'rgb(70, 55, 36)':'rgb(255, 245, 230)');assert.equal(badge.color,theme==='dark'?'rgb(235, 189, 133)':'rgb(154, 90, 28)');
   const action=panel.getByRole('button',{name:'继续开启',exact:true});
   if(mode==='ready')await page.waitForFunction(()=>!!Array.from(document.querySelectorAll('button')).find(n=>n.textContent==='继续开启'&&!n.disabled));
   assert.equal(await action.isDisabled(),mode==='missing');
   if(mode==='missing')assert.doesNotMatch(await content.innerText(),/固件尚未核实/);
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
   const file=surface+'-'+width+'-'+theme+'.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);
   await panel.locator('footer').getByRole('button',{name:'返回',exact:true}).click();await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   pass(surface+' '+width+' '+theme+': current failure and historical success, original owner, resume availability and return');await context.close();
  }
  assert.deepEqual(report.writes,[]);assert.deepEqual((await call('tasks/')).map(t=>t.id).sort(),tasks);pass('all failed-state view and return paths preserve tasks and issue no apply');
  if(mode==='ready'&&!inspectOnly){
   const {context,panel,content}=await open('home',390,'dark');let count=0;
   await page.route('**/storage/v1/sandbox/apply/',async route=>{const body=route.request().postDataJSON(),params=body.plan.request.parameters;assert.equal(params.kind,'resume');assert.equal(params.previousTaskId,first.task.id);assert.equal(params.allowFormat,false);assert.equal('lv:'+params.volume.uuid,fixture.rootResourceId);count++;await route.continue()});
   await page.waitForFunction(()=>!!Array.from(document.querySelectorAll('button')).find(n=>n.textContent==='继续开启'&&!n.disabled));
   const response=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/apply/');await panel.getByRole('button',{name:'继续开启',exact:true}).click();
   const body=await(await response).json();assert.equal(body.success,0,body.detail||body.error);assert.match(body.result.id,/^[a-f0-9]{64}$/);assert.equal(count,1);report.acceptedTaskId=body.result.id;report.beforeBootId=before.bootId;save();
   await page.waitForTimeout(2000);const file='home-mobile-resume-accepted.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);assert.equal(count,1);
   pass('one explicit production resume applies the original EXT4 without formatting or duplicate submission');await context.close();
  }
  assert.deepEqual(report.errors,[]);report.status=mode==='ready'&&!inspectOnly?'passed-awaiting-real-boot-verification':'passed';
 }catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(sid,'[redacted]');if(page&&!page.isClosed()){report.failureBody=await page.locator('[data-storage-sandbox]').innerText().catch(()=>'');await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}throw e}
 finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
