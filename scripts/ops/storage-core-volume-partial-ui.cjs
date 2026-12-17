// K2 authorized extra round: real installed UI, original partial LV only.
// Four read-only lanes, then ONE explicitly bounded original-volume resume.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),crypto=require('node:crypto'),{execFileSync}=require('node:child_process');
const root='docs/product/storage-production-20261130/core-closure-20261207',out=process.env.QS_UI_OUT,base='http://192.168.30.7',api='/cgi-bin/luci/istore/storage/v1/';
assert.ok(out);fs.mkdirSync(out);
const proof=JSON.parse(fs.readFileSync(root+'/volume-partial-r4/review.json'));assert.equal(proof.status,'passed-native-anonymous-volume-partial');
const target=proof.retained,secret=JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const privateReceipt='/tmp/qs-core-k2-ui-original-resume-private.json';assert.ok(!fs.existsSync(privateReceipt));
const report={status:'running',scope:'authorized extra2; installed Web b8bf88d3/backend 6d210d92; actual original LV/EXT4/task; no fixtures or asset substitution',checks:[],screens:[],errors:[],blocked:[],occupancyProtections:[],forwardedStorageApplies:0,reboots:0};
const save=()=>{fs.writeFileSync(path.join(out,'review.tmp'),JSON.stringify(report,null,2)+'\n');fs.renameSync(path.join(out,'review.tmp'),path.join(out,'review.json'))};
(async()=>{const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let p;
try{
 const context=async(width,theme,canApply=false)=>{
  const c=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
  await c.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  await c.route('**/*',async route=>{const q=route.request(),u=new URL(q.url());if(u.origin!==base)return route.abort();if(!['GET','HEAD'].includes(q.method())){
   let body;try{body=q.postDataJSON()}catch{}
   const rpc=u.pathname.includes('ubus')&&[].concat(body||[]).every(x=>x.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
   const preview=u.pathname===api+'lvm/plans/';
   if(u.pathname===api+'layout/apply/'&&canApply){
    assert.equal(report.forwardedStorageApplies,0,'no second apply after unknown or accepted original receipt');
    const operations=body.plan.request.parameters.operations;assert.equal(operations.length,1);const op=operations[0];
    assert.equal(op.kind,'finish-system-volume');assert.equal(op.target.id,target.resourceId);assert.equal(op.volume.id,target.id);assert.equal(op.volume.uuid,target.uuid);assert.equal(op.volume.fsUUID,target.fsUUID);assert.equal(op.volume.mountPoint,target.mountPoint);assert.notEqual(op.volume.autoMount,true);assert.equal(op.filesystem.identity.uuid,target.fsUUID);
    assert.match(body.idempotencyKey,/^[a-f0-9]{32}$/);assert.equal(body.acknowledged,true);
    const fd=fs.openSync(privateReceipt,'wx',0o600);try{fs.writeFileSync(fd,JSON.stringify({body,route:u.pathname,acceptance:'unknown-query-original-key-only'}));fs.fsyncSync(fd)}finally{fs.closeSync(fd)}
    report.forwardedStorageApplies++;report.originalKeySHA256=crypto.createHash('sha256').update(body.idempotencyKey).digest('hex');save();return route.continue();
   }
   if(!rpc&&!preview&&!u.pathname.endsWith('/raid/detail/')){report.blocked.push({method:q.method(),path:u.pathname});save();return route.abort()}
  }return route.continue()});return c;
 };
 const native=async(c,suffix)=>{const response=await c.request.get(base+api+suffix),body=await response.json();assert.equal(body.success,0,body.error||body.detail);return body.result};
 const check=(name,value)=>{assert.ok(value,name);report.checks.push(name);save()};
 const shot=async(tag,name)=>{check(tag+' '+name+' no horizontal overflow',await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=tag+'-'+name+'.png';await p.screenshot({path:path.join(out,file)});report.screens.push(file);save()};
 const openOriginal=async()=>{await p.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=pools');const row=p.locator('[data-storage-volume="'+target.resourceId+'"]');await row.waitFor();await p.waitForFunction(()=>document.querySelector('.storage-updated')?.textContent.startsWith('更新于'));return row};
 const reviewOriginal=async row=>{await row.getByRole('button',{name:'继续未完成步骤',exact:true}).click();const form=p.locator('[data-storage-volume-form]');await form.waitFor();assert.ok((await form.innerText()).includes('不重复创建或格式化'));await form.getByRole('button',{name:'加入待执行',exact:true}).click();await p.locator('.storage-plan-banner').getByRole('button',{name:'检查并应用',exact:true}).click();const review=p.locator('[data-storage-plan-review]');await review.waitFor();return review};
 for(const width of [1440,390])for(const theme of ['light','dark']){
  const tag=width+'-'+theme,c=await context(width,theme);p=await c.newPage();p.setDefaultTimeout(25000);p.on('pageerror',e=>report.errors.push(e.message));
  const row=await openOriginal(),continuation=row.getByRole('button',{name:'继续未完成步骤',exact:true}),rowText=await row.innerText();
  check(tag+' original partial volume shows actual EXT4 unmounted, with guarded continuation',await continuation.isDisabled()&&rowText.toLowerCase().includes('ext4')&&rowText.includes('未挂载')&&rowText.includes('初始化未完成'));
  const reason=await continuation.getAttribute('title');check(tag+' disabled continuation retains native target-occupancy reason without preflight or apply',reason?.includes('目标目录已有文件')&&report.forwardedStorageApplies===0);report.occupancyProtections.push({tag,reason});await shot(tag,'actual-protected-partial-volume');
  await p.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=jobs&task='+proof.failedTaskId);const task=p.locator('#storage-task-'+proof.failedTaskId);await task.waitFor();await task.getByText('步骤错误',{exact:true}).click();await task.locator('pre').filter({hasText:'MOUNT_TARGET_NOT_EMPTY'}).waitFor();check(tag+' actual failed task exposes successful mkfs and guarded remaining stage without replay',(await task.innerText()).includes('格式化新建卷为EXT4')&&await task.getByRole('button',{name:'读取中断后的实际状态',exact:true}).count()===0);await shot(tag,'original-failed-task');
  const tasks=await native(c,'tasks/');check(tag+' readonly inspection adds no storage task',tasks.length===34);await c.close();
 }
 // The user explicitly authorized removal of this exact fixture before resume.
 report.fixtureCleanup=JSON.parse(execFileSync('python3',['scripts/ops/storage-core-volume-partial-native.py','--remove-owned-blocker'],{encoding:'utf8',timeout:30000}));save();
 const c=await context(1440,'light',true);p=await c.newPage();p.setDefaultTimeout(30000);p.on('pageerror',e=>report.errors.push(e.message));
 const row=await openOriginal();await p.getByLabel('更多存储管理',{exact:true}).click();
 const refreshed=p.waitForResponse(r=>new URL(r.url()).pathname===api+'inventory/'&&new URL(r.url()).searchParams.get('refresh')==='1');await p.getByRole('button',{name:'刷新存储信息',exact:true}).click();assert.equal((await(await refreshed).json()).success,0);
 await row.getByRole('button',{name:'继续未完成步骤',exact:true}).waitFor();await p.waitForFunction(id=>{const button=document.querySelector('[data-storage-volume="'+id+'"] .storage-volume-actions>button');return button&&button.disabled===false},target.resourceId);
 check('explicit installed-page refresh requalifies only the original volume after exact fixture removal',await row.getByRole('button',{name:'继续未完成步骤',exact:true}).isEnabled());
 const review=await reviewOriginal(row);let preview;
 const response=p.waitForResponse(r=>new URL(r.url()).pathname===api+'lvm/plans/');await review.getByRole('button',{name:'重新核对计划',exact:true}).click();const envelope=await(await response).json();assert.equal(envelope.success,0,envelope.detail||envelope.error);preview=envelope.result;
 const op=preview.plan.request.parameters.operations[0];check('fresh native resume plan targets original LV/EXT4 and contains no recreate or reformat',op.kind==='finish-system-volume'&&op.volume.id===target.id&&op.volume.uuid===target.uuid&&op.filesystem.identity.uuid===target.fsUUID&&preview.volume.filesystemReady===true&&!preview.steps.some(step=>step.startsWith('仅初始化已确认未格式化卷')||step.includes('创建并登记真实')));
 const apply=review.getByRole('button',{name:'应用这份计划',exact:true});await apply.waitFor();check('unified review explicitly retains existing EXT4 and original mount/disabled boot policy',(await review.innerText()).includes('保留已有 EXT4，仅继续挂载与配置')&&(await review.innerText()).includes(target.mountPoint)&&(await review.innerText()).includes('不启用'));
 check('final original-volume resume requires explicit acknowledgement',await apply.isDisabled());
 // The backend requires a typed name only for operations with a nonempty confirmation.
 if(preview.confirmation){await review.getByLabel('清空确认名称',{exact:true}).fill(preview.confirmation);check('typed name alone cannot apply original resume',await apply.isDisabled())}
 else check('preserve-existing-files resume follows native acknowledgement-only confirmation',await review.getByLabel('清空确认名称',{exact:true}).count()===0);
 await review.getByRole('checkbox').check();await shot('resume','review-original-no-format');
 const accepted=p.waitForResponse(r=>new URL(r.url()).pathname===api+'layout/apply/');await apply.click();const acceptedBody=await(await accepted).json();assert.equal(acceptedBody.success,0,acceptedBody.error||acceptedBody.detail);report.resumeTaskId=acceptedBody.result.id;save();
 const result=p.locator('[data-storage-volume-result]');await result.waitFor();await result.getByRole('heading',{name:'操作已完成',exact:true}).waitFor({timeout:60000});
 const task=await native(c,'task/?id='+report.resumeTaskId);assert.equal(task.state,'succeeded',task.error);const fresh=await native(c,'inventory/?refresh=1');const actualLV=fresh.resources.find(r=>r.id===target.resourceId),actualFS=fresh.resources.find(r=>r.kind==='filesystem'&&r.parents.length===1&&r.parents[0]===target.resourceId);
 check('one real explicit resume succeeds on same UUIDs without another mkfs or lvcreate',report.forwardedStorageApplies===1&&actualLV.identity.uuid===target.uuid&&actualFS.identity.uuid===target.fsUUID&&!task.steps.some(step=>step.name.includes('格式化')||step.name.includes('创建未接入的系统应用卷')));
 check('actual original directory is mounted and boot policy remains disabled',actualFS.mounts.length===1&&actualFS.mounts[0]===target.mountPoint&&actualFS.details.automaticMount==='false');check('real result identifies verified directory and preserves old failed task', (await result.innerText()).includes(target.mountPoint)&&(await native(c,'task/?id='+proof.failedTaskId)).state==='failed');await shot('resume','completed-original-volume');
 report.resumeTask={id:task.id,state:task.state,steps:task.steps};report.actual={resourceId:actualLV.id,volumeUUID:actualLV.identity.uuid,filesystemUUID:actualFS.identity.uuid,mounts:actualFS.mounts,automaticMount:actualFS.details.automaticMount};
 check('exactly one new task after explicit original resume',(await native(c,'tasks/')).length===35);await c.close();assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);report.status='passed-K2-installed-native-partial-and-original-resume';save();
}catch(e){report.status='failed-preserve-original-volume-and-receipt';report.failure=String(e.stack||e).replaceAll(secret.sid,'[redacted]');if(p&&!p.isClosed()){report.failureBody=await p.locator('body').innerText().catch(()=>'');await p.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}save();throw e}finally{await browser.close()}
console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,realResumeApplies:report.forwardedStorageApplies,reboots:0}));})().catch(e=>{console.error(e.message);process.exitCode=1});
