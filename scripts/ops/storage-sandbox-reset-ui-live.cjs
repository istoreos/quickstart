// One real A reset/commit confirmation on its dedicated disposable VM only.
// Drop the accepted HTTP response, retain the original receipt, never replay it.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),crypto=require('node:crypto'),{execFileSync}=require('node:child_process');
const c3Round=Number(process.env.M4_C3_ROUND||1);assert.ok([1,2,3].includes(c3Round));const c3SSH={1:25172,2:25372,3:25472}[c3Round],c3Web={1:25180,2:25380,3:25480}[c3Round];
const commit=process.env.M4_MAINTENANCE_ACTION==='commit',commitRound=Number(process.env.M4_COMMIT_ROUND||2);assert.ok([2,3].includes(commitRound));const commitSSH={2:25672,3:25772}[commitRound],commitWeb={2:25680,3:25780}[commitRound];
const host='http://127.0.0.1:'+(commit?commitWeb:c3Web),base='/cgi-bin/luci/istore/storage/v1/',slot='quickstart.storage.sandbox.maintenance.pending.v1';
const out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION,dataFile=process.env.M4_MAINTENANCE_DATA;
if(!out||!privateFile||!dataFile)throw Error('new evidence directory, private session and owned fixture required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});const data=JSON.parse(fs.readFileSync(dataFile)),root=data.root;assert.equal(data.status,commit?'passed-commit-running-data':'passed-reset-running-data');
 let secret=JSON.parse(fs.readFileSync(privateFile)),api,browser,page,context;
 const credentials=[secret.sid,secret.token].filter(Boolean),redact=s=>credentials.reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const report={status:'readonly-preflight',checks:[],screens:[],errors:[],actions:[],storagePosts:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>{try{return execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=3','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p',String(commit?commitSSH:c3SSH),'root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000,stdio:['pipe','pipe','pipe']})}catch{throw Error('dedicated maintenance VM unavailable')}};
 const connect=async()=>{await api?.dispose();api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:90000})};
 const call=async p=>{const response=await api.get(base+p),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 const fence=()=>{assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),commit?'QS-M4-COMMIT-20261201':'QS-M4-CONFIG-20261201');assert.equal(remote('cat /sys/class/block/nvme0n1/device/serial'),commit?'QS-M4-COMMIT-ROOT   \n':'QS-M4-CONFIG-ROOT   \n')};
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 async function open(surface){
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/'+(surface==='page'?'storage?tab=pools':''));
  if(surface==='page'){await page.getByLabel('更多存储管理',{exact:true}).click();await page.getByRole('button',{name:'系统沙箱',exact:true}).click()}
  else{const fav=page.locator('[data-favorite-app="tool-sandbox"]');if(await fav.count())await fav.click();else{await page.locator('[data-all-apps]').click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}}
  const panel=surface==='page'?page.locator('[data-storage-detail]'):page.locator('.network-dialog:has([data-storage-sandbox])');await panel.locator('[data-sandbox-points]').waitFor();return {panel,points:panel.locator('[data-sandbox-points]'),maintenance:panel.locator('[data-sandbox-maintenance]'),footer:panel.locator('footer')};
 }
 try{
  fence();const candidate=JSON.parse(fs.readFileSync(process.env.M4_CANDIDATE));
  assert.equal(remote('sha256sum /usr/sbin/quickstart').split(/\s+/)[0],candidate.backendSHA256);assert.equal(remote('sha256sum /www/luci-static/quickstart/index.js').split(/\s+/)[0],candidate.indexSHA256);await connect();
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  context=await browser.newContext({viewport:{width:390,height:780},locale:'zh-CN',isMobile:true,hasTouch:true});await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);page=await context.newPage();page.setDefaultTimeout(90000);
  page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname)});
  for(const action of [commit?'commit':'reset']){
   const theme='light',surface='home',beforeBoot=remote('cat /proc/sys/kernel/random/boot_id').trim(),initial=await call('sandbox/');
   assert.equal(initial.state,'running');assert.equal(initial.association.taskId,root.taskId);assert.equal(initial.association.resourceId,'lv:'+root.volume.uuid);assert.equal(initial[action+'Reason'],'');fence();
   assert.deepEqual(JSON.parse(remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')),data.pointRecords);
   const entry={action,beforeBootId:beforeBoot,root,checks:[],applyCount:0,dataEvidence:dataFile};report.actions.push(entry);save();
   entry.nativeMetadataBefore=JSON.parse(remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid '+root.pool.vgName));
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);let ui=await open(surface);
   await ui.panel.locator('.ssb-state').filter({hasText:'使用中'}).waitFor();
   const displayedTarget=(await ui.panel.locator('.ssb-facts dd').first().innerText()).split(' · ')[0].trim();
   await ui.panel.locator('summary').filter({hasText:'更多维护'}).click();await ui.panel.locator('[data-maintenance-entry="'+action+'"]').click();
   await ui.maintenance.getByRole('heading',{name:commit?'回写基础系统':'重置沙箱',exact:true}).waitFor();assert.equal(await ui.maintenance.locator('.ssb-target strong').innerText(),displayedTarget);await screen('phone-'+theme+'-'+action+'-confirm.png');
   let hold=false,routeFailure;
   const holdRoute=r=>hold?r.abort('failed'):r.continue();await context.route('**/storage/v1/task-by-key/**',holdRoute);await context.route('**/storage/v1/sandbox/',holdRoute);
   const applyRoute=async route=>{
    try{
     const payload=route.request().postDataJSON();const persisted=await page.evaluate(slot=>JSON.parse(sessionStorage.getItem(slot)),slot);assert.equal(persisted.key,payload.idempotencyKey);assert.equal(persisted.action,action);assert.equal(persisted.rootTaskId,root.taskId);assert.equal(payload.acknowledged,true);assert.equal(payload.confirmation,commit?'回写基础系统并重启':'重置沙箱并重启');assert.equal(payload.plan.request.targets.length,1);assert.equal(payload.plan.request.targets[0].id,'lv:'+root.volume.uuid);assert.equal(payload.plan.request.parameters.allowFormat,undefined);assert.equal(payload.plan.request.parameters.action,action);assert.equal(payload.plan.request.parameters.root.taskId,root.taskId);assert.equal(payload.plan.request.parameters.beforeBootId,beforeBoot);
     hold=true;entry.applyCount++;assert.equal(entry.applyCount,1);entry.key=payload.idempotencyKey;entry.expectedTaskId=crypto.createHash('sha256').update(JSON.stringify(entry.key)).digest('hex');if(commit){entry.commitBinding=payload.plan.request.parameters.commit;assert.equal(entry.commitBinding.currentFstabSHA256,data.fstabSHA256);assert.equal(entry.commitBinding.runtime.webSHA256,candidate.indexSHA256);assert.notEqual(data.fstabSHA256,data.baseFstabSHA256)}else{entry.resetBinding=payload.plan.request.parameters.reset;assert.equal(entry.resetBinding.mountConfig.sha256,data.fstabSHA256);assert.equal(entry.resetBinding.runtime.webSHA256,candidate.indexSHA256)};entry.status='acceptance-unknown-original-key-only';report.status=entry.status;save();
     fs.writeFileSync('/tmp/qs-'+(commit?'commit-v5-r'+commitRound:'c3-r'+c3Round)+'-ui-'+action+'-private-request.json',JSON.stringify(payload),{mode:0o600,flag:'wx'});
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
    await ui.footer.getByRole('button',{name:commit?'回写基础系统并重启':'重置沙箱并重启',exact:true}).click();const response=await responsePromise,value=await response.json();entry.preflightResponses.push({httpStatus:response.status(),success:value.success,error:value.error,detail:value.detail});save();
    if(value.success===0)break;
    assert.equal(entry.applyCount,0);assert.equal(await page.evaluate(slot=>sessionStorage.getItem(slot),slot),null);assert.match(String(value.detail||value.error),/STORAGE_BUSY/);assert.ok(Date.now()<preflightUntil,'preflight remained busy; no apply or automatic retry');await page.waitForTimeout(1200);
   }
   await (commit?ui.footer:ui.maintenance).getByRole('button',{name:commit?'查询原回写任务':'查询原任务',exact:true}).waitFor({timeout:120000});if(routeFailure)throw routeFailure;
   assert.equal(entry.serverAccepted,true);const receipt=await page.evaluate(slot=>JSON.parse(sessionStorage.getItem(slot)),slot);assert.equal(receipt.action,action);assert.equal(receipt.key,entry.key);assert.equal(receipt.rootTaskId,root.taskId);assert.equal(receipt.resourceId,'lv:'+root.volume.uuid);assert.equal(receipt.beforeBootId,beforeBoot);assert.ok(!receipt.taskId);assert.equal(await ui.maintenance.getByRole('button',{name:'撤销尚未接收的提交',exact:true}).count(),0);if(commit){assert.match(await ui.maintenance.locator('[data-commit-pending]').innerText(),/受理结果未知不代表失败/);assert.equal(await ui.panel.locator('[data-maintenance-entry]:not(:disabled)').count(),0);assert.equal(await ui.points.locator('[data-restore-entry]:not(:disabled)').count(),0);assert.equal(await ui.panel.getByRole('button',{name:/忽略继续|再次回写|继续开启|确认清理/}).count(),0)}await screen('phone-'+theme+'-'+action+'-unknown-original-receipt.png');pass(action+': accepted response aborted; durable original receipt, one apply, query only');
   const requestFile=path.join(out,action+'-request.json');fs.writeFileSync(requestFile,JSON.stringify(entry,null,2)+'\n');
   // This observer never submits or requests reboot; it requires a real new
   // kernel and the same original LV/FS/points/data before reporting success.
   const observerArgs=commit?['scripts/ops/storage-sandbox-commit-outcome.py','--private-helper','/tmp/qs-commit-v5-r'+commitRound+'-api-private.py']:['scripts/ops/storage-sandbox-reset-outcome.py','--lab','config','--private-helper',c3Round===1?'/tmp/qs-c3-api-private.py':'/tmp/qs-c3-r'+c3Round+'-api-private.py'];const observed=execFileSync('rtk',['proxy','python3',...observerArgs,'--request',requestFile,'--out',path.join(out,action+'-outcome')],{encoding:'utf8',timeout:330000,stdio:['pipe','pipe','pipe']});assert.match(observed,commit?/passed-native-commit-data-config-and-original-history/:/passed-native-reset-data-and-config/);
   const outcome=JSON.parse(fs.readFileSync(path.join(out,action+'-outcome/review.json')));entry.bootId=outcome.bootId;assert.notEqual(entry.bootId,beforeBoot);entry.state='succeeded';save();
   secret=JSON.parse(fs.readFileSync(privateFile));credentials.push(secret.sid,secret.token);await connect();await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);hold=false;
   // Reload the same tab: sessionStorage must survive the connection loss.
   ui=await open(surface);await ui.maintenance.getByText(commit?'已回写基础系统并核实原卷启动。旧恢复点保留查看，不能恢复新的基础系统。':'已重置并核实原卷启动，从当前基础系统重新开始。已有恢复点保留。',{exact:true}).waitFor({timeout:120000});assert.equal(await page.evaluate(slot=>sessionStorage.getItem(slot),slot),null);assert.equal(entry.applyCount,1);
   await ui.points.locator('.ssb-point').first().waitFor();assert.deepEqual((await ui.points.locator('.ssb-point').evaluateAll(ns=>ns.map(n=>n.dataset.pointId))).sort(),data.pointRecords.records.map(r=>r.point.id).sort());await screen('phone-'+theme+'-'+action+'-actual-new-boot-done.png');pass(action+': tab reload queries original key, actual new boot and original root/data/history verified; no replay');
   await context.unroute('**/storage/v1/task-by-key/**',holdRoute);await context.unroute('**/storage/v1/sandbox/',holdRoute);await context.unroute('**/storage/v1/sandbox/maintenance/apply/',applyRoute);
  }
  assert.deepEqual(report.errors,[]);assert.equal(report.storagePosts.filter(p=>p.endsWith('/apply/')).length,1);assert.ok(report.storagePosts.every(p=>[base+'sandbox/maintenance/plans/',base+'sandbox/maintenance/apply/'].includes(p)));pass('only confirmed '+(commit?'commit':'reset')+' maintenance plans and one apply; zero restore/format/enable or other action calls');report.status=commit?'passed-production-phone-commit-real-boot-and-unknown-acceptance':'passed-production-phone-reset-real-boot-and-unknown-acceptance';
 }catch(e){report.status='failed-preserve-original-reset-root-task-and-receipt';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed()){report.pageText=redact(await page.locator('[data-storage-sandbox]').innerText().catch(()=>''));await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}throw Error(redact(e.message))}
 finally{save();await browser?.close();await api?.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,applyCount:report.actions.reduce((n,a)=>n+a.applyCount,0)}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
