// Actual interrupted root on the dedicated VM. Queries/returns only, zero POST.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const host='http://127.0.0.1:24480',base='/cgi-bin/luci/istore/storage/v1/',out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION;
if(!out||!privateFile)throw Error('private session and new evidence directory required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});const secret=JSON.parse(fs.readFileSync(privateFile)),evidence='docs/product/storage-production-20261130/M4/points/',accepted=JSON.parse(fs.readFileSync(process.env.M4_INTERRUPT_ACCEPTED||evidence+'root-interrupt-http-r1/review.json')),outcome=JSON.parse(fs.readFileSync(process.env.M4_INTERRUPT_OUTCOME||evidence+'root-interrupt-http-outcome-r1/review.json'));
 assert.equal(outcome.status,'passed-real-partial-root-copy-and-base-fallback-no-replay');const boot=outcome.bootId,taskID=accepted.expectedTaskId,pointIDs=outcome.pointRecords.records.map(r=>r.point.id);
 const diagnostic=process.env.M4_DIAGNOSE_POINT_LIST_GAP==='1';
 const report={status:'running',diagnostic,checks:[],screens:[],errors:[],storagePosts:[],taskReads:[],gaps:[]};const redact=s=>[secret.sid,secret.token].filter(Boolean).reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=5','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24472','root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000});
 const proof=()=>remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/'+taskID+'.json /overlay/upper/etc/quickstart/storage/tasks/'+accepted.root.taskId+'.json /root/qs-f3-v2-anchor /etc/config/fstab');
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:90000});
 const call=async p=>{const response=await api.get(base+p),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 let browser,page;
 async function open(context,surface){
  page=await context.newPage();page.setDefaultTimeout(60000);page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname);if(r.method()==='GET'&&u.pathname===base+'task/')report.taskReads.push(u.searchParams.get('id'))});
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));let opener;
  if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{opener=page.locator('[data-favorite-app="tool-sandbox"]');if(await opener.count())await opener.click();else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])'),points=panel.locator('[data-sandbox-points]');await panel.getByText('恢复中断',{exact:true}).waitFor();if(diagnostic)await points.waitFor();else await points.locator('.ssb-point').first().waitFor();return {panel,points,footer:panel.locator('footer'),opener};
 }
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 try{
  assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),'QS-M4-INTERRUPT-20261201');assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),boot);const status=await call('sandbox/');assert.equal(status.current.kind,'base');assert.equal(status.restoration.phase,'interrupted');assert.equal(status.restoration.taskId,taskID);report.proofBefore=proof();pass('real base fallback retains original partial volume and failed restore binding');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const surface of ['page','home'])for(const width of [1440,390])for(const theme of ['light','dark']){
   const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   const {panel,points,footer,opener}=await open(context,surface),label=surface+'-'+width+'-'+theme,body=panel.locator(surface==='page'?'.storage-drawer-body':'.ssb-modal-body');
   assert.match(await panel.innerText(),/基础系统运行 · 沙箱卷未启用/);assert.match(await points.innerText(),/不自动回滚，也不直接启用可能只恢复了部分内容的卷/);assert.match(await points.innerText(),/保留原卷与恢复点并查看原任务/);
   for(const name of ['继续开启','开启并重启','恢复沙箱并重启','确认清理','创建恢复点'])assert.equal(await panel.getByRole('button',{name,exact:true}).count(),0);
   assert.equal(await points.locator('[data-cleanup-entry]').count(),0);assert.equal(await points.locator('[data-restore-entry]:not(:disabled)').count(),0);assert.equal(await points.locator('button[aria-label^="删除恢复点"]:not(:disabled)').count(),0);
   const rowIDs=(await points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId))).sort();
   if(diagnostic&&JSON.stringify(rowIDs)!==JSON.stringify(pointIDs.slice().sort()))report.gaps.push({case:label,issue:'retained-point-list-missing',expected:pointIDs,actual:rowIDs});else assert.deepEqual(rowIDs,pointIDs.slice().sort());
   await points.locator('.ssb-recovery summary').click();assert.match(await points.locator('.ssb-recovery').innerText(),new RegExp(taskID));
   const selectedName=outcome.pointRecords.records.find(p=>p.point.id===accepted.pointId).point.name;
   if(diagnostic&&!(await points.locator('.ssb-recovery').innerText()).includes(selectedName))report.gaps.push({case:label,issue:'original-selected-point-name-missing',expected:selectedName});else assert.match(await points.locator('.ssb-recovery').innerText(),new RegExp(selectedName));
   await screen(label+'-interrupted-original-target.png');
   const row=points.locator('[data-point-id="'+accepted.pointId+'"]'),stableNode=diagnostic&&!(await row.count())?points:row;await stableNode.evaluate(n=>{window.__qsInterruptedRow=n});const sampled=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/points/'&&r.request().method()==='GET');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await sampled;assert.equal(await stableNode.evaluate(n=>n===window.__qsInterruptedRow),true);
   await footer.getByRole('button',{name:'查询原恢复任务',exact:true}).click();await points.getByRole('button',{name:'查看原任务',exact:true}).waitFor();assert.match(await points.innerText(),/当前为基础系统，原卷和恢复点保留，不能直接继续开启/);assert.equal(await footer.getByRole('button',{name:'查询原恢复任务',exact:true}).isEnabled(),true);
   await panel.locator('summary').filter({hasText:'保护范围与技术信息'}).click();await body.hover();await page.mouse.wheel(0,1000);await page.waitForTimeout(150);const metrics=await body.evaluate(n=>({overflow:n.scrollHeight>n.clientHeight,top:n.scrollTop}));if(metrics.overflow)assert.ok(metrics.top>0);const title=surface==='page'?panel.locator('#storage-detail-title'):panel.locator('header h2');assert.ok(await title.evaluate(n=>{const r=n.getBoundingClientRect(),top=document.elementFromPoint(r.x+12,r.y+r.height/2);return !!top&&(n===top||n.contains(top))}));assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await screen(label+'-original-task-query-and-scroll.png');
   await footer.getByRole('button',{name:'返回',exact:true}).click();await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));pass(label+': '+(diagnostic?'diagnostic original-task query and safety; point-list gaps separately retained':'original target/task only, partial volume remains disabled, stable rows')+', scroll, focus and return');await context.close();
  }
  assert.deepEqual(report.storagePosts,[]);assert.ok(report.taskReads.length>=8);assert.ok(report.taskReads.every(id=>id===taskID));assert.equal(proof(),report.proofBefore);assert.deepEqual(report.errors,[]);pass('all cases query only failed original restore; points intent original tasks files and boot unchanged; zero storage POST');report.status=report.gaps.length?'failed-production-retained-point-display-with-readonly-diagnostics':'passed-production-interrupted-root-query-only-browser';
 }catch(e){report.status='failed';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});throw Error(redact(e.message))}
 finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storagePosts:report.storagePosts.length}));
 if(report.gaps.length)process.exitCode=1;
})().catch(e=>{console.error(e.message);process.exitCode=1});
