// Two real A maintenance confirmations on the dedicated disposable VM only.
// Drop the accepted HTTP response, retain the original receipt, never replay it.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),crypto=require('node:crypto'),{execFileSync}=require('node:child_process');
const host='http://127.0.0.1:24580',base='/cgi-bin/luci/istore/storage/v1/',slot='quickstart.storage.sandbox.maintenance.pending.v1';
const out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION,dataFile=process.env.M4_MAINTENANCE_DATA,previousDir=process.env.M4_MAINTENANCE_CONTINUE;
if(!out||!privateFile||!dataFile)throw Error('new evidence directory, private session and owned fixture required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});const data=JSON.parse(fs.readFileSync(dataFile)),root=data.root;assert.equal(data.status,'passed-maintenance-running-data-fixture');
 let secret=JSON.parse(fs.readFileSync(privateFile)),api,browser,page,context;
 const credentials=[secret.sid,secret.token].filter(Boolean),redact=s=>credentials.reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const report={status:'readonly-preflight',checks:[],screens:[],errors:[],actions:[],storagePosts:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>{try{return execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=3','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24572','root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000,stdio:['pipe','pipe','pipe']})}catch{throw Error('dedicated maintenance VM unavailable')}};
 const connect=async()=>{await api?.dispose();api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:90000})};
 const call=async p=>{const response=await api.get(base+p),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 const fence=()=>{assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),'QS-M4-MAINT-20261201');assert.equal(remote('cat /sys/class/block/nvme0n1/device/serial'),'QS-M4-MAINT-ROOT    \n')};
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 async function open(surface){
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));
  if(surface==='page'){await page.getByLabel('更多存储管理',{exact:true}).click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{const fav=page.locator('[data-favorite-app="tool-sandbox"]');if(await fav.count())await fav.click();else{await page.locator('[data-all-apps]').click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])');await panel.locator('[data-sandbox-points]').waitFor();return {panel,points:panel.locator('[data-sandbox-points]'),maintenance:panel.locator('[data-sandbox-maintenance]'),footer:panel.locator('footer')};
 }
 try{
  fence();const candidate=JSON.parse(fs.readFileSync('docs/product/storage-production-20261130/M4/maintenance/candidate-artifacts-r1.json'));
  assert.equal(remote('sha256sum /usr/sbin/quickstart').split(/\s+/)[0],candidate.backendSHA256);assert.equal(remote('sha256sum /www/luci-static/quickstart/index.js').split(/\s+/)[0],candidate.indexSHA256);await connect();
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  context=await browser.newContext({viewport:{width:390,height:780},locale:'zh-CN',isMobile:true,hasTouch:true});await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);page=await context.newPage();page.setDefaultTimeout(90000);
  page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname)});
  if(previousDir){
   const previous=JSON.parse(fs.readFileSync(path.join(previousDir,'review.json'))),exit=JSON.parse(fs.readFileSync(path.join(previousDir,'exit-outcome/review.json')));
   assert.equal(previous.status,'failed-preserve-original-maintenance-root-task-and-receipt');assert.equal(previous.actions.length,1);assert.equal(previous.actions[0].action,'exit');assert.equal(previous.actions[0].applyCount,1);assert.equal(previous.actions[0].serverAccepted,true);assert.equal(exit.status,'passed-real-maintenance-exit-original-root-retained');assert.equal(exit.taskId,previous.actions[0].expectedTaskId);
   const current=await call('sandbox/');assert.equal(current.state,'stopped');assert.equal(current.bootId,exit.bootId);assert.equal(current.maintenance.taskId,exit.taskId);assert.equal(current.association.taskId,root.taskId);
   report.continuation={evidence:previousDir,originalExitTaskId:exit.taskId,bootId:exit.bootId,exitApplyCount:0};
   await context.addInitScript(()=>localStorage.setItem('quickstart.theme.preference','light'));const retained=await open('home');await retained.points.locator('.ssb-point').first().waitFor();assert.deepEqual((await retained.points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId))).sort(),data.pointRecords.records.map(r=>r.point.id).sort());assert.equal(await page.evaluate(slot=>sessionStorage.getItem(slot),slot),null);await screen('phone-light-original-exit-retained-points-ready.png');pass('previous real exit remains successful with original two rows after asynchronous read; zero exit replay');
  }
  for(const action of previousDir?['reenter']:['exit','reenter']){
   const theme=action==='exit'?'light':'dark',surface=action==='exit'?'home':'page',beforeBoot=remote('cat /proc/sys/kernel/random/boot_id').trim(),initial=await call('sandbox/');
   assert.equal(initial.state,action==='exit'?'running':'stopped');assert.equal(initial.association.taskId,root.taskId);assert.equal(initial.association.resourceId,'lv:'+root.volume.uuid);assert.equal(initial[action+'Reason'],'');fence();
   assert.deepEqual(JSON.parse(remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')),data.pointRecords);
   const entry={action,beforeBootId:beforeBoot,root,checks:[],applyCount:0,dataEvidence:dataFile};report.actions.push(entry);save();
   entry.nativeMetadataBefore=JSON.parse(remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid '+root.pool.vgName));
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);let ui=await open(surface);
   await ui.panel.locator('.ssb-state').filter({hasText:action==='exit'?'使用中':'已退出'}).waitFor();
   if(action==='exit'){await ui.panel.locator('summary').filter({hasText:'更多维护'}).click();await ui.panel.locator('[data-maintenance-entry="exit"]').click()}
   else await ui.footer.getByRole('button',{name:'重新开启',exact:true}).click();
   await ui.maintenance.getByRole('heading',{name:action==='exit'?'退出沙箱':'重新开启沙箱',exact:true}).waitFor();assert.match(await ui.maintenance.locator('.ssb-target').innerText(),/F4a 系统沙箱/);await screen('phone-'+theme+'-'+action+'-confirm.png');
   let hold=false,routeFailure;
   const holdRoute=r=>hold?r.abort('failed'):r.continue();await context.route('**/storage/v1/task-by-key/**',holdRoute);await context.route('**/storage/v1/sandbox/',holdRoute);
   const applyRoute=async route=>{
    try{
     const payload=route.request().postDataJSON();assert.equal(payload.plan.request.parameters.action,action);assert.equal(payload.plan.request.parameters.root.taskId,root.taskId);assert.equal(payload.plan.request.parameters.beforeBootId,beforeBoot);
     hold=true;entry.applyCount++;assert.equal(entry.applyCount,1);entry.key=payload.idempotencyKey;entry.expectedTaskId=crypto.createHash('sha256').update(JSON.stringify(entry.key)).digest('hex');entry.status='acceptance-unknown-original-key-only';report.status=entry.status;save();
     fs.writeFileSync('/tmp/qs-f4a-ui-'+action+'-private-request.json',JSON.stringify(payload),{mode:0o600,flag:'wx'});
     const response=await route.fetch(),body=await response.json();assert.equal(body.success,0,body.detail||body.error);assert.equal(body.result.id,entry.expectedTaskId);entry.serverAccepted=true;save();await route.abort('failed');
    }catch(e){routeFailure=e;await route.abort('failed').catch(()=>{})}
   };
   await context.route('**/storage/v1/sandbox/maintenance/apply/',applyRoute);
   // A known, rejected preflight is safe to review again. Never retry apply,
   // an unreadable response, an unknown error or a persisted pending receipt.
   entry.preflightResponses=[];
   const preflightUntil=Date.now()+60000;
   for(;;){
    const responsePromise=page.waitForResponse(r=>new URL(r.url()).pathname===base+'sandbox/maintenance/plans/'&&r.request().method()==='POST');
    await ui.footer.getByRole('button',{name:action==='exit'?'退出沙箱并重启':'重新开启并重启',exact:true}).click();const response=await responsePromise,value=await response.json();entry.preflightResponses.push({httpStatus:response.status(),success:value.success,error:value.error,detail:value.detail});save();
    if(value.success===0)break;
    assert.equal(entry.applyCount,0);assert.equal(await page.evaluate(slot=>sessionStorage.getItem(slot),slot),null);assert.match(String(value.detail||value.error),/STORAGE_BUSY/);assert.ok(Date.now()<preflightUntil,'preflight remained busy; no apply or automatic retry');await page.waitForTimeout(1200);
   }
   await ui.maintenance.getByRole('button',{name:'查询原任务',exact:true}).waitFor({timeout:120000});if(routeFailure)throw routeFailure;
   assert.equal(entry.serverAccepted,true);const receipt=await page.evaluate(slot=>JSON.parse(sessionStorage.getItem(slot)),slot);assert.equal(receipt.action,action);assert.equal(receipt.key,entry.key);assert.equal(receipt.rootTaskId,root.taskId);assert.equal(receipt.resourceId,'lv:'+root.volume.uuid);assert.equal(receipt.beforeBootId,beforeBoot);assert.ok(!receipt.taskId);assert.equal(await ui.maintenance.getByRole('button',{name:'撤销尚未接收的提交',exact:true}).count(),0);await screen('phone-'+theme+'-'+action+'-unknown-original-receipt.png');pass(action+': accepted response aborted; durable original receipt, one apply, query only');
   const requestFile=path.join(out,action+'-request.json');fs.writeFileSync(requestFile,JSON.stringify(entry,null,2)+'\n');
   // This observer never submits or requests reboot; it requires a real new
   // kernel and the same original LV/FS/points/data before reporting success.
   const observed=execFileSync('rtk',['proxy','python3','scripts/ops/storage-sandbox-maintenance-outcome.py','--private-helper','/tmp/qs-maintenance-api-private.py','--request',requestFile,'--out',path.join(out,action+'-outcome')],{encoding:'utf8',timeout:330000,stdio:['pipe','pipe','pipe']});assert.match(observed,/passed-real-maintenance/);
   const outcome=JSON.parse(fs.readFileSync(path.join(out,action+'-outcome/review.json')));entry.bootId=outcome.bootId;assert.notEqual(entry.bootId,beforeBoot);entry.state='succeeded';save();
   secret=JSON.parse(fs.readFileSync(privateFile));credentials.push(secret.sid,secret.token);await connect();await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);hold=false;
   // Reload the same tab: sessionStorage must survive the connection loss.
   ui=await open(surface);await ui.maintenance.getByText(action==='exit'?'已退出沙箱，原卷、文件与恢复点保留。':'原沙箱已重新开启，文件与 UUID 保持。',{exact:true}).waitFor({timeout:120000});assert.equal(await page.evaluate(slot=>sessionStorage.getItem(slot),slot),null);assert.equal(entry.applyCount,1);
   await ui.points.locator('.ssb-point').first().waitFor();assert.deepEqual((await ui.points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId))).sort(),data.pointRecords.records.map(r=>r.point.id).sort());await screen('phone-'+theme+'-'+action+'-actual-new-boot-done.png');pass(action+': tab reload queries original key, actual new boot and original root/data/history verified; no replay');
   await context.unroute('**/storage/v1/task-by-key/**',holdRoute);await context.unroute('**/storage/v1/sandbox/',holdRoute);await context.unroute('**/storage/v1/sandbox/maintenance/apply/',applyRoute);
  }
  assert.deepEqual(report.errors,[]);assert.equal(report.storagePosts.filter(p=>p.endsWith('/apply/')).length,previousDir?1:2);assert.ok(report.storagePosts.every(p=>[base+'sandbox/maintenance/plans/',base+'sandbox/maintenance/apply/'].includes(p)));pass('only confirmed maintenance plans and one apply per action; zero restore/format/enable/reset/commit calls');report.status='passed-production-phone-maintenance-real-reboots-and-unknown-acceptance';
 }catch(e){report.status='failed-preserve-original-maintenance-root-task-and-receipt';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed()){report.pageText=redact(await page.locator('[data-storage-sandbox]').innerText().catch(()=>''));await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}throw Error(redact(e.message))}
 finally{save();await browser?.close();await api?.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,applyCount:report.actions.reduce((n,a)=>n+a.applyCount,0)}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
