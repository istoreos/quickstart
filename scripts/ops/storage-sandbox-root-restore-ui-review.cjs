// Actual production responses on the dedicated v2 VM. All eight cases cancel.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const host='http://127.0.0.1:24380',base='/cgi-bin/luci/istore/storage/v1/',boot='3d5160d8-891b-4d56-b3b0-7dcc24f8320e',pointID='6d3f46e827a8f0fa800b7f80c833178d';
const out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION;
if(!out||!privateFile)throw Error('private session and new evidence directory required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});const secret=JSON.parse(fs.readFileSync(privateFile)),sid=secret.sid;
 const report={status:'running',checks:[],screens:[],errors:[],storagePosts:[]};
 const redact=s=>[sid,secret.token].filter(v=>typeof v==='string'&&v.length>10).reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=5','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24372','root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000});
 const journal=()=>remote('cat /overlay/upper/etc/quickstart/storage/root-points.json');
 const proof=()=>remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/tasks/07c92eed51ab20875e36f0237b748f112cd43bb05c987117bba5bb6a3e3f6f58.json /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent; stat -c %a:%u:%g /root/qs-f3-v2-anchor /root/qs-f3-v2-version /mnt/f3-v2-independent/f3-independent');
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:90000});
 const call=async p=>{const response=await api.get(base+p),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 let browser,page;
 async function open(context,surface){
  page=await context.newPage();page.setDefaultTimeout(60000);page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname)});
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));let opener;
  if(surface==='page'){opener=page.getByLabel('更多存储管理',{exact:true});await opener.click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{opener=page.locator('[data-favorite-app="tool-sandbox"]');if(await opener.count())await opener.click();else{opener=page.locator('[data-all-apps]');await opener.click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])');
  await panel.getByText('使用中',{exact:true}).waitFor();const points=panel.locator('[data-sandbox-points]'),footer=panel.locator('footer');await points.waitFor();
  return {panel,points,footer,opener};
 }
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 try{
  assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),'QS-M4-RESTORE-V2-20261201');assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),boot);
  const status=await call('sandbox/');assert.equal(status.state,'running');assert.equal(status.current.uuid,'f535d239-e012-42f5-9c50-a857fba6bc1f');assert.equal(status.association.taskId,'07c92eed51ab20875e36f0237b748f112cd43bb05c987117bba5bb6a3e3f6f58');
  const before=journal();report.proofBefore=proof();assert.equal(JSON.parse(before).records.length,3);pass('fixed production v2 root and three retained histories verified');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const surface of ['page','home'])for(const width of [1440,390])for(const theme of ['light','dark']){
   const context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});await context.addCookies([{name:'sysauth_http',value:sid,url:host}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   const {panel,points,footer,opener}=await open(context,surface),label=surface+'-'+width+'-'+theme,body=panel.locator(surface==='page'?'.storage-drawer-body':'.ssb-modal-body'),row=points.locator('[data-point-id="'+pointID+'"]'),restore=row.getByRole('button',{name:'恢复',exact:true});
   await page.waitForFunction(()=>{const row=document.querySelector('[data-point-id="6d3f46e827a8f0fa800b7f80c833178d"]');return row&&Array.from(row.querySelectorAll('button')).some(b=>b.textContent==='恢复'&&!b.disabled)},{},{timeout:90000});
   assert.equal(await points.locator('.ssb-point').count(),3);assert.equal(await points.getByText('已用于恢复 · 历史保留',{exact:true}).count(),2);await restore.scrollIntoViewIfNeeded();const scroll=await body.evaluate(n=>n.scrollTop);await restore.click();
   await points.getByRole('heading',{name:'恢复沙箱',exact:true}).waitFor();assert.match(await points.locator('.ssb-target').innerText(),/F3v2 恢复 B/);assert.match(await points.innerText(),/网络与系统配置也可能回到/);assert.match(await points.innerText(),/独立挂载的数据保持现状/);assert.equal(await footer.getByRole('button',{name:'恢复沙箱并重启',exact:true}).isEnabled(),true);
   await points.evaluate(n=>{window.__qsRestoreStage=n});const sampled=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/points/'&&r.request().method()==='GET');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await sampled;
   assert.equal(await points.evaluate(n=>n===window.__qsRestoreStage&&n===document.activeElement),true);assert.match(await points.locator('.ssb-target').innerText(),/F3v2 恢复 B/);await screen(label+'-restore-confirm.png');
   await footer.getByRole('button',{name:'返回',exact:true}).click();if(!await restore.evaluate(n=>n===document.activeElement)){report.focusFailure=await page.evaluate(()=>({tag:document.activeElement?.tagName,text:document.activeElement?.textContent?.slice(0,120),aria:document.activeElement?.getAttribute('aria-label')}));save()}assert.equal(await restore.evaluate(n=>n===document.activeElement),true);assert.ok(Math.abs(await body.evaluate(n=>n.scrollTop)-scroll)<=2);await points.getByRole('heading',{name:'恢复点',exact:true}).waitFor();
   const rowIds=await points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId));await row.evaluate(n=>{window.__qsRestoreRow=n});const sampledList=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/points/'&&r.request().method()==='GET');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await sampledList;assert.deepEqual(await points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId)),rowIds);assert.equal(await row.evaluate(n=>n===window.__qsRestoreRow),true);
   await panel.locator('summary').filter({hasText:'保护范围与技术信息'}).click();await body.hover();await page.mouse.wheel(0,900);await page.waitForTimeout(150);const metrics=await body.evaluate(n=>({overflow:n.scrollHeight>n.clientHeight,top:n.scrollTop}));if(metrics.overflow)assert.ok(metrics.top>0);
   const title=surface==='page'?panel.locator('#storage-detail-title'):panel.locator('header h2');assert.ok(await title.evaluate(n=>{const r=n.getBoundingClientRect(),top=document.elementFromPoint(r.x+12,r.y+r.height/2);return !!top&&(n===top||n.contains(top))}));assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await screen(label+'-list.png');
   await footer.getByRole('button',{name:'返回',exact:true}).click();await panel.waitFor({state:'detached'});assert.equal(await opener.evaluate(n=>n===document.activeElement),true);assert.ok(await page.evaluate(()=>document.body.style.overflow!=='hidden'));pass(label+': actual target, restore cancel, stable focus/DOM/scroll, used history and dialog return');await context.close();
  }
  assert.deepEqual(report.storagePosts,[]);assert.equal(journal(),before);assert.equal(proof(),report.proofBefore);assert.deepEqual(report.errors,[]);pass('all visual cases leave original journal, root, UUID/files and boot unchanged; no storage POST');report.status='passed-production-restore-review-only';
 }catch(e){report.status='failed';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});throw Error(redact(e.message))}
 finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storagePosts:report.storagePosts.length}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
