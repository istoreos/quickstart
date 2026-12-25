// Read-only production home/page comparison after the one accepted M4e boot.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const host='http://127.0.0.1:24080',base='/cgi-bin/luci/istore/storage/v1/';
const out=process.env.M4_OUT,sidFile=process.env.M4_SESSION,fixtureFile=process.env.M4_FIXTURE,outcomeFile=process.env.M4_OUTCOME;
if(!out||!sidFile||!fixtureFile||!outcomeFile)throw Error('exact private session, fixture and verified real outcome required');
(async()=>{
 const sid=fs.readFileSync(sidFile,'utf8').trim(),fixture=JSON.parse(fs.readFileSync(fixtureFile)),outcome=JSON.parse(fs.readFileSync(outcomeFile));
 assert.equal(outcome.status,'passed');fs.mkdirSync(out,{recursive:true});
 const report={status:'running',checks:[],screens:[],errors:[],mutations:[],headings:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
 const pass=s=>{report.checks.push(s);save();console.log('PASS',s)};
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:90000});
 const call=async p=>{const r=await api.get(base+p),b=await r.json();assert.equal(b.success,0,b.detail||b.error);return b.result};
 let browser,page;
 try{
  const before=await call('sandbox/');assert.equal(before.bootId,outcome.bootId);assert.equal(before.state,'running');assert.equal(before.association.taskId,outcome.task.id);
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  const red=!!process.env.M4_VISUAL_RED_ONLY;
  for(const surface of red?['home']:['page','home'])for(const width of red?[390]:[1440,390])for(const theme of red?['dark']:['light','dark']){
   const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN'});
   await context.addCookies([{name:'sysauth_http',value:sid,url:host}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   page=await context.newPage();page.setDefaultTimeout(45000);page.on('pageerror',e=>report.errors.push(e.message));page.on('request',r=>{if(r.method()==='POST'&&new URL(r.url()).pathname.startsWith(base))report.mutations.push(new URL(r.url()).pathname)});
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools&pool='+encodeURIComponent(fixture.poolResourceID):''));
   let opener;
   if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
   else{opener=page.locator('[data-favorite-app="tool-sandbox"]');if(await opener.count())await opener.click();else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
   const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])'),content=panel.locator('[data-storage-sandbox]');
   await content.getByText('使用中',{exact:true}).waitFor();await content.getByText(/M4e 系统沙箱/).waitFor();
   assert.equal(await content.getByLabel('沙箱存储卷',{exact:true}).count(),0);assert.match(await content.innerText(),/系统管理 · \/ext_overlay/);
   assert.equal(await panel.getByRole('button',{name:'创建恢复点',exact:true}).isDisabled(),true);
   const heading=content.getByRole('heading',{name:'恢复点',exact:true}),style=await heading.evaluate(n=>{const s=getComputedStyle(n);return {background:s.backgroundColor,color:s.color,padding:s.padding,shadow:s.boxShadow}});
   report.headings.push({surface,width,theme,...style});save();assert.equal(style.background,'rgba(0, 0, 0, 0)','sandbox headings must not inherit legacy white cards');assert.equal(style.padding,'0px');assert.equal(style.shadow,'none');
   await content.locator('summary').filter({hasText:'保护范围与技术信息'}).click();assert.ok((await content.innerText()).includes(fixture.rootFSUUID));
   const title=surface==='page'?panel.locator('#storage-detail-title'):panel.locator('header h2');
   assert.ok(await title.evaluate(n=>{const r=n.getBoundingClientRect(),top=document.elementFromPoint(r.x+12,r.y+r.height/2);return !!top&&(n===top||n.contains(top))}));
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
   const file=surface+'-'+width+'-'+theme+'.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);
   await panel.locator('footer').getByRole('button',{name:'返回',exact:true}).click();await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   pass(surface+' '+width+' '+theme+': real running owner/UUID, readable headings, closed unsupported actions, focus and scroll');await context.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.mutations,[]);const after=await call('sandbox/');assert.equal(after.bootId,before.bootId);assert.equal(after.association.taskId,before.association.taskId);
  pass('all status views remain read-only and retain actual root boot and accepted task');report.status='passed';
 }catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});throw e}
 finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
