// One actual phone restore, unknown response, real reboot and original receipt.
// Creates only a new point D. Never selects/deletes the retained original B.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const host='http://127.0.0.1:24380',base='/cgi-bin/luci/istore/storage/v1/',beforeBoot='3d5160d8-891b-4d56-b3b0-7dcc24f8320e';
const out=process.env.M4_OUT,privateFile=process.env.M4_POINT_SESSION;
if(!out||!privateFile)throw Error('private session and new evidence directory required');
(async()=>{
 fs.mkdirSync(out,{recursive:false});let secret=JSON.parse(fs.readFileSync(privateFile)),api;
 const credentials=[secret.sid,secret.token].filter(Boolean),redact=s=>credentials.reduce((s,v)=>s.replaceAll(v,'[redacted]'),s);
 const report={status:'preparing-new-owned-point',checks:[],screens:[],errors:[],createApplyPosts:0,restoreApplyPosts:0,storagePosts:[]};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),redact(JSON.stringify(report,null,2))+'\n'),pass=name=>{report.checks.push(name);save();console.log('PASS',name)};
 const remote=cmd=>{try{return execFileSync('rtk',['proxy','ssh','-o','BatchMode=yes','-o','ConnectTimeout=3','-o','HostKeyAlias=[127.0.0.1]:24072','-i','/tmp/qs-m3-guest-key','-o','UserKnownHostsFile=/tmp/qs-m3-known-hosts','-o','StrictHostKeyChecking=yes','-p','24372','root@127.0.0.1',cmd],{encoding:'utf8',timeout:30000})}catch{throw Error('fixed disposable VM command unavailable')}};
 const connect=async()=>{await api?.dispose();api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:180000})};
 const call=async(p,data)=>{const response=data===undefined?await api.get(base+p):await api.post(base+p,{data}),body=await response.json();assert.equal(body.success,0,body.detail||body.error);return body.result};
 const preview=async draft=>{const until=Date.now()+60000;for(;;){try{return await call('sandbox/points/plans/',draft)}catch(e){if(!String(e.message).includes('STORAGE_BUSY')||Date.now()>until)throw e;await new Promise(r=>setTimeout(r,1000))}}};
 const journal=()=>JSON.parse(remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'));
 let browser,page,context;
 async function screen(name){await page.screenshot({path:path.join(out,name)});report.screens.push(name);save()}
 async function openHome(){
  await page.goto(host+'/cgi-bin/luci/admin/quickstart/');let opener=page.locator('[data-favorite-app="tool-sandbox"]');
  if(await opener.count())await opener.click();else{await page.locator('[data-all-apps]').click();await page.locator('[data-category="tools"]').click();await page.getByLabel('搜索应用或系统工具',{exact:true}).fill('沙箱');await page.locator('[data-open-app="tool-sandbox"]').click()}
  const panel=page.locator('.network-dialog:has([data-storage-sandbox])');await panel.locator('[data-sandbox-points]').waitFor();return {panel,points:panel.locator('[data-sandbox-points]'),footer:panel.locator('footer')};
 }
 try{
  assert.equal(remote('cat /sys/class/dmi/id/product_serial').trim(),'QS-M4-RESTORE-V2-20261201');assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),beforeBoot);await connect();
  assert.equal(remote('sha256sum /usr/sbin/quickstart').split(/\s+/)[0],'815910a6d491dfcca25a9e09d588c43637440c43063f30a1d00fd4afa6f30de1');assert.equal(remote('sha256sum /www/luci-static/quickstart/index.js').split(/\s+/)[0],'7e6c0c14987239935a2d1decdca10f687bd500c08c9fb5843fdf48dc52cabcf5');
  const original=await call('sandbox/');assert.equal(original.state,'running');assert.equal(original.current.uuid,'f535d239-e012-42f5-9c50-a857fba6bc1f');report.rootTaskId=original.association.taskId;report.rootResourceId=original.association.resourceId;
  const before=journal();assert.equal(before.records.length,3);report.journalBefore=before;pass('fixed restored root and original three histories verified');
  const createKey='f3g-phone-root-restore-d-create-20261201-r1';assert.equal((await call('task-by-key/?key='+createKey)).state,'not-found');assert.ok(!fs.existsSync('/tmp/qs-f3g-phone-restore-private-request.json'));
  const ready=await preview({owner:'system',sourceId:original.association.volumeId,action:'create',name:'F3g 手机恢复 D'});report.createApplyPosts=1;save();
  let created=await call('sandbox/points/apply/',{plan:ready.plan,idempotencyKey:createKey,confirmation:ready.confirmation,acknowledged:true});report.createTaskId=created.id;save();
  const createUntil=Date.now()+180000;while(['queued','running'].includes(created.state)&&Date.now()<createUntil){await new Promise(r=>setTimeout(r,1000));created=await call('task/?id='+created.id)}
  assert.equal(created.state,'succeeded',created.error);const point=created.response.point;assert.equal(point.consistency,'filesystem');report.pointId=point.id;
  const afterCreate=journal();assert.deepEqual(afterCreate.records.slice(0,3),before.records);assert.equal(afterCreate.records.length,4);const owned=afterCreate.records[3];assert.equal(owned.point.id,point.id);report.snapshotUuid=owned.snapshotUuid;report.pointBefore=owned;
  remote('test "$(cat /root/qs-f3-v2-version)" = version-a && printf %s version-ui-d > /root/qs-f3-v2-version && chmod 640 /root/qs-f3-v2-version && sync');
  const proofPaths=['/overlay/upper/etc/quickstart/storage/tasks/'+original.association.taskId+'.json','/overlay/upper/etc/quickstart/storage/tasks/64658be88a2347247cd76b98a7bdd3735829ef1bd095c9134d2416e168b8dd38.json','/overlay/upper/etc/quickstart/storage/tasks/ca98c612526c3294a7609049b941a8a0e90333680807b8c4379461e0b96013d6.json','/root/qs-f3-v2-anchor','/mnt/f3-v2-independent/f3-independent','/rom/usr/share/quickstart/root-sandbox.json','/rom/usr/libexec/quickstart-storage-guard'];
  report.proofBefore=remote('sha256sum '+proofPaths.join(' '));pass('new point D captures current candidate and original histories remain untouched');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  context=await browser.newContext({viewport:{width:390,height:780},locale:'zh-CN',isMobile:true,hasTouch:true});await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);await context.addInitScript(()=>localStorage.setItem('quickstart.theme.preference','light'));
  page=await context.newPage();page.setDefaultTimeout(90000);page.on('pageerror',e=>report.errors.push(redact(e.message)));page.on('request',r=>{const u=new URL(r.url());if(r.method()==='POST'&&u.pathname.startsWith(base))report.storagePosts.push(u.pathname)});
  let ui=await openHome();const row=ui.points.locator('[data-point-id="'+point.id+'"]');await row.waitFor();const restore=row.getByRole('button',{name:'恢复',exact:true});await page.waitForFunction(id=>{const row=document.querySelector('[data-point-id="'+id+'"]');return row&&Array.from(row.querySelectorAll('button')).some(b=>b.textContent==='恢复'&&!b.disabled)},point.id);await restore.click();await ui.points.getByRole('heading',{name:'恢复沙箱',exact:true}).waitFor();assert.match(await ui.points.locator('.ssb-target').innerText(),/F3g 手机恢复 D/);await screen('phone-light-real-restore-confirm.png');
  let heldLookup=true,heldStatus=true;
  await context.route('**/storage/v1/task-by-key/**',r=>heldLookup?r.abort('failed'):r.continue());
  await context.route('**/storage/v1/sandbox/',r=>heldStatus?r.abort('failed'):r.continue());
  await context.route('**/storage/v1/sandbox/points/apply/',async route=>{
   const payload=route.request().postDataJSON();assert.equal(payload.plan.request.action,'recovery-restore');assert.equal(payload.plan.request.parameters.draft.pointId,point.id);report.restoreApplyPosts++;report.originalKey=payload.idempotencyKey;report.status='restore-acceptance-unknown-original-key-only';save();
   fs.writeFileSync('/tmp/qs-f3g-phone-restore-private-request.json',JSON.stringify(payload),{mode:0o600,flag:'wx'});
   const response=await route.fetch(),body=await response.json();assert.equal(body.success,0,body.detail||body.error);report.restoreTaskId=body.result.id;save();await route.abort('failed');
  });
  await ui.footer.getByRole('button',{name:'恢复沙箱并重启',exact:true}).click();await ui.points.getByRole('button',{name:'查询原任务',exact:true}).waitFor({timeout:120000});
  const receipt=await page.evaluate(()=>JSON.parse(sessionStorage.getItem('quickstart.storage.root-point.pending.v1')));assert.equal(receipt.action,'restore');assert.equal(receipt.pointId,point.id);assert.equal(receipt.key,report.originalKey);assert.equal(receipt.rootSnapshotUuid,owned.snapshotUuid);assert.deepEqual(receipt.rootBase,owned.root.base);assert.ok(!receipt.taskId);assert.equal(await ui.points.getByRole('button',{name:'撤销尚未接收的提交',exact:true}).count(),0);assert.equal(await ui.panel.getByRole('button',{name:'继续开启',exact:true}).count(),0);await screen('phone-light-real-restore-unknown.png');pass('lost real response retains exact proof and only original-task queries with no enable or cancel bypass');
  const bootUntil=Date.now()+360000;let newBoot;
  while(Date.now()<bootUntil){try{const observed=remote('cat /proc/sys/kernel/random/boot_id').trim();if(/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(observed)&&observed!==beforeBoot){newBoot=observed;break}}catch{}await new Promise(r=>setTimeout(r,2000))}
  assert.ok(newBoot,'actual new boot unavailable; never replay restore');report.bootId=newBoot;save();
  // Reauthenticate only after the independently observed actual new boot. No
  // session/token enters reports, screenshots or command output.
  execFileSync('rtk',['proxy','python3','-c',"import importlib.util; s=importlib.util.spec_from_file_location('p','/tmp/qs-restore-v2-api-private.py');m=importlib.util.module_from_spec(s);s.loader.exec_module(m);m.create('"+newBoot+"')"],{stdio:'pipe',timeout:30000});
  secret=JSON.parse(fs.readFileSync(privateFile));credentials.push(secret.sid,secret.token);await connect();await context.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);heldLookup=false;heldStatus=false;
  ui=await openHome();await ui.points.getByText('系统已恢复并核实，所选恢复点已用于恢复，历史保留。',{exact:true}).waitFor({timeout:180000});assert.equal(report.restoreApplyPosts,1);assert.equal(await page.evaluate(()=>sessionStorage.getItem('quickstart.storage.root-point.pending.v1')),null);pass('new boot reload finds original key and settles only actual used-point observation without another apply');
  const done=await call('task/?id='+report.restoreTaskId);assert.equal(done.state,'succeeded',done.error);assert.equal(done.response.restoreState,'verified');assert.equal(done.response.cleanupState,'done');assert.equal(done.response.observation.bootId,newBoot);assert.equal(done.response.observation.lvUuid,original.current.lvUuid);assert.equal(done.response.observation.fsUuid,original.current.uuid);report.restoreResult=done.response;
  const after=journal();assert.deepEqual(after.records.slice(0,3),before.records);assert.equal(after.records.length,4);const used=after.records[3];assert.equal(used.point.id,point.id);assert.equal(used.point.state,'used');assert.deepEqual(used.deletion,{taskId:done.id,state:'done',restoreTaskId:done.id});assert.equal(used.snapshotUuid,owned.snapshotUuid);
  const metadata=JSON.parse(remote('lvs --reportformat json -o lv_uuid,origin_uuid,thin_id '+owned.pool.vgName));const lvs=metadata.report.flatMap(g=>g.lv);assert.ok(!lvs.some(v=>v.lv_uuid===owned.snapshotUuid));const retained=before.records.find(p=>p.point.id==='6d3f46e827a8f0fa800b7f80c833178d');assert.ok(lvs.some(v=>v.lv_uuid===retained.snapshotUuid&&v.origin_uuid===owned.volume.uuid));report.nativeMetadata=metadata;
  assert.equal(remote('cat /root/qs-f3-v2-version').trim(),'version-a');report.proofAfter=remote('sha256sum '+proofPaths.join(' '));assert.equal(report.proofAfter,report.proofBefore);assert.equal(remote('stat -c %a:%u:%g /root/qs-f3-v2-version /root/qs-f3-v2-anchor /mnt/f3-v2-independent/f3-independent').trim(),'640:0:0\n640:0:0\n640:0:0');assert.deepEqual(report.errors,[]);pass('actual selected D removed while B origin original LV/FS UUID files and old task histories remain');await screen('phone-light-real-restore-done.png');report.status='passed-phone-production-restore-unknown-acceptance-and-real-reboot';
 }catch(e){report.status='failed-preserve-original-task-point-and-receipt';report.failure=redact(String(e.stack||e));if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});throw Error(redact(e.message))}
 finally{save();await browser?.close();await api?.dispose()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,restoreApplyPosts:report.restoreApplyPosts,bootId:report.bootId}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
