// Actual cleanup-pending production state. Every case returns without applying.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const host='http://127.0.0.1:24380',base='/cgi-bin/luci/istore/storage/v1/';
const out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION,preparedFile=process.env.M4_CLEANUP_PREPARED,outcomeFile=process.env.M4_CLEANUP_OUTCOME;
const ready=process.env.M4_CLEANUP_READY==='1';
if(!out||!privateFile||!preparedFile||!outcomeFile)throw Error('fixed VM preparation, outcome, private session and new evidence directory required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});const secret=JSON.parse(fs.readFileSync(privateFile)),prepared=JSON.parse(fs.readFileSync(preparedFile)),outcome=JSON.parse(fs.readFileSync(outcomeFile));
 assert.equal(outcome.status,'passed-real-restore-verified-cleanup-blocked');const pointID=prepared.point.point.id,boot=outcome.bootId;
 const report={status:'running',ready,checks:[],screens:[],errors:[],storagePosts:[]};
 const redact=s=>[secret.sid,secret.token].filter(Boolean).reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=5','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24372','root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000});
 const journal=()=>remote('cat /overlay/upper/etc/quickstart/storage/root-points.json');
 const proof=()=>remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/tasks/'+prepared.expectedTaskId+'.json /overlay/upper/etc/quickstart/storage/tasks/07c92eed51ab20875e36f0237b748f112cd43bb05c987117bba5bb6a3e3f6f58.json /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent');
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:90000});
 const call=async p=>{const response=await api.get(base+p),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 let browser,page;
 async function open(context,surface){
  page=await context.newPage();page.setDefaultTimeout(60000);page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname)});
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));let opener;
  if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{opener=page.locator('[data-favorite-app="tool-sandbox"]');if(await opener.count())await opener.click();else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])'),points=panel.locator('[data-sandbox-points]');
  await panel.getByText('使用中 · 待清理恢复点',{exact:true}).waitFor();await points.locator('[data-cleanup-entry]').waitFor();
  return {panel,points,footer:panel.locator('footer'),opener};
 }
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 try{
  assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),'QS-M4-RESTORE-V2-20261201');assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),boot);
  const status=await call('sandbox/');assert.equal(status.restoration.taskId,prepared.expectedTaskId);assert.equal(status.restoration.phase,'cleanup-pending');assert.equal(status.restoration.taskState,'failed');
  const actualPoints=await call('sandbox/points/'),selected=actualPoints.points.find(p=>p.id===pointID);assert.equal(selected.state,'used');assert.equal(selected.reason,'系统已恢复，所选恢复点清理未完成');
  const before=journal();report.proofBefore=proof();assert.deepEqual(JSON.parse(before),outcome.pointRecords);pass('actual verified restore, failed original task and exact retained selected point');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const surface of ['page','home'])for(const width of [1440,390])for(const theme of ['light','dark']){
   const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   const {panel,points,footer,opener}=await open(context,surface),label=surface+'-'+width+'-'+theme,body=panel.locator(surface==='page'?'.storage-drawer-body':'.ssb-modal-body'),entry=points.locator('[data-cleanup-entry]');
   await page.waitForFunction(expected=>{const b=document.querySelector('[data-cleanup-entry]');return b&&b.disabled!==expected},ready);
   assert.match(await points.innerText(),/清理完成前，暂不能执行其他沙箱操作/);assert.equal(await panel.getByRole('button',{name:'继续开启',exact:true}).count(),0);
   assert.equal(await points.locator('[data-restore-entry]:not(:disabled)').count(),0);assert.equal(await points.locator('button[aria-label^="删除恢复点"]:not(:disabled)').count(),0);assert.equal(await footer.getByRole('button',{name:'创建恢复点',exact:true}).count(),0);
   await points.locator('[data-point-id="'+pointID+'"] small').filter({hasText:'系统已恢复，所选恢复点清理未完成'}).waitFor();await entry.scrollIntoViewIfNeeded();const scroll=await body.evaluate(n=>n.scrollTop);
   if(ready){
    await entry.click();await points.getByRole('heading',{name:'清理已用于恢复的点',exact:true}).waitFor();assert.match(await points.locator('.ssb-target').innerText(),new RegExp(prepared.point.point.name));assert.match(await points.innerText(),/不会再次恢复或重启/);assert.match(await points.innerText(),/其他恢复点、当前系统与独立挂载数据保持现状/);assert.equal(await footer.getByRole('button',{name:'确认清理',exact:true}).isEnabled(),true);
    await points.evaluate(n=>{window.__qsCleanupStage=n});const sampled=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/points/'&&r.request().method()==='GET');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await sampled;assert.equal(await points.evaluate(n=>n===window.__qsCleanupStage&&n===document.activeElement),true);await screen(label+'-cleanup-confirm.png');
    await footer.getByRole('button',{name:'返回',exact:true}).click();assert.equal(await entry.evaluate(n=>n===document.activeElement),true);assert.ok(Math.abs(await body.evaluate(n=>n.scrollTop)-scroll)<=2);
   }else{assert.equal(await entry.isDisabled(),true);await screen(label+'-cleanup-blocked.png')}
   const row=points.locator('[data-point-id="'+pointID+'"]');await row.evaluate(n=>{window.__qsCleanupRow=n});const rowIds=await points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId)),sampledList=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/points/'&&r.request().method()==='GET');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await sampledList;assert.deepEqual(await points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId)),rowIds);assert.equal(await row.evaluate(n=>n===window.__qsCleanupRow),true);
   await footer.getByRole('button',{name:'查询原恢复任务',exact:true}).click();await points.getByRole('button',{name:'查看原任务',exact:true}).waitFor();assert.match(await points.innerText(),/不会再次恢复或重启|不重复恢复或重启/);
   await panel.locator('summary').filter({hasText:'保护范围与技术信息'}).click();await body.hover();await page.mouse.wheel(0,1000);await page.waitForTimeout(150);const metrics=await body.evaluate(n=>({overflow:n.scrollHeight>n.clientHeight,top:n.scrollTop}));if(metrics.overflow)assert.ok(metrics.top>0);
   const title=surface==='page'?panel.locator('#storage-detail-title'):panel.locator('header h2');assert.ok(await title.evaluate(n=>{const r=n.getBoundingClientRect(),top=document.elementFromPoint(r.x+12,r.y+r.height/2);return !!top&&(n===top||n.contains(top))}));assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await screen(label+'-pending-list.png');
   await footer.getByRole('button',{name:'返回',exact:true}).click();await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));pass(label+': '+(ready?'cleanup target/cancel/focus':'readonly consumer blocks cleanup')+', original-task query, stable rows, scroll and return');await context.close();
  }
  assert.deepEqual(report.storagePosts,[]);assert.equal(journal(),before);assert.equal(proof(),report.proofBefore);assert.deepEqual(report.errors,[]);pass('all cases preserve root, failed task, selected and sibling histories and boot; zero storage POST');report.status='passed-production-cleanup-'+(ready?'confirmation':'blocked')+'-review-only';
 }catch(e){report.status='failed';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});throw Error(redact(e.message))}
 finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storagePosts:report.storagePosts.length}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
