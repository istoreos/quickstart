// Production Vue with explicit read fixtures; no device writes are forwarded.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182',out=process.env.STORAGE_REVIEW_OUTPUT;
if(!out)throw Error('explicit output required');
const wait=async fn=>{for(let i=0;i<200;i++){if(await fn())return;await new Promise(r=>setTimeout(r,10))}throw Error('fixture request did not settle')};
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const checks=[],errors=[],writes=[],measurements=[];let activePage;
 try{
 for(const width of [1440,390]){
  const c=await b.newContext({viewport:{width,height:1000},locale:'zh-CN'}),p=await c.newPage();activePage=p;p.setDefaultTimeout(10000);
  await p.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data=''});await p.clock.install();p.on('pageerror',e=>errors.push(e.message));
  const original=JSON.parse(fs.readFileSync('docs/contracts/storage-v1.json','utf8'));
  original.capabilities.push({feature:'authorization',state:'ready',reasonCode:'',message:'fixture admin',sampledAt:original.sampledAt});
  original.resources[0].filesystem='ext4';original.resources[0].operations=[{name:'mount',allowed:true,reasons:[]}];
  for(const name of ['format','delete','prepare','create-range','grow','create-volume'])original.resources[0].operations.push({name,allowed:false,reasons:[{code:'FIXTURE_DISABLED',message:'测试场景：此操作当前不可用，请查看所属范围与能力。'.repeat(6)}]});
  original.resources.push({...structuredClone(original.resources[0]),id:'fs:example',kind:'filesystem',owner:'system',parents:[original.resources[0].id],operations:[]});
  const native=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-ux/native-inputs.json','utf8'));
  const task=structuredClone(native.tasks[0]);task.state='succeeded';
  let inventory=structuredClone(original),mode='good',hold=false,gates=[],requests=[],taskReads=0,taskChange=false;
  const preview=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M03/initial/vm-smoke.json','utf8')).Preview;
  preview.impacts=preview.impacts.map(i=>({...i,identity:original.resources[0].identity,model:'QEMU fixture'}));
  await p.route('**/cgi-bin/luci/istore/**',async route=>{
   const r=route.request(),u=new URL(r.url()),now=await p.evaluate(()=>Date.now());
   if(u.pathname.endsWith('/inventory/')){
    requests.push({at:now,force:u.searchParams.get('refresh')==='1'});
    if(hold)await new Promise(resolve=>gates.push(resolve));
    if(mode==='denied'||mode==='forbidden')return route.fulfill({status:mode==='denied'?401:403,json:{success:-1001}});
    if(mode==='offline')return route.fulfill({status:503,json:{error:'offline'}});
    const value=structuredClone(inventory);value.sampledAt=new Date(mode==='expired'?now-91000:now).toISOString();
    if(mode==='malformed')value.resources=[null];
    if(mode==='partial'){value.sources[0].readState='stale';value.resources[0].readState='stale'}
    return route.fulfill({json:{success:0,result:value}});
   }
   if(u.pathname.endsWith('/plans/')&&r.method()==='POST')return route.fulfill({json:{success:0,result:preview}});
   if(r.method()!=='GET'){writes.push(u.pathname);return route.abort()}
   let value={};
   if(u.pathname.endsWith('/attention/'))value={version:1,sampledAt:new Date(now).toISOString(),observationState:'fresh',channel:{enabled:false,configured:false,hasSecret:false,destination:''},aliases:[],events:[],deliveries:[]};
   if(u.pathname.endsWith('/tasks/')){taskReads++;value=[task];if(taskChange)value.push({...structuredClone(task),id:'1'.repeat(64)},{...structuredClone(task),id:'2'.repeat(64)})}
   if(u.pathname.endsWith('/backups/'))value={available:false,state:{version:1,jobs:[],restores:[]}};
   return route.fulfill({json:{success:0,result:value}});
  });
  const tick=async(ms=30000)=>{const response=p.waitForResponse(r=>r.url().includes('/storage/v1/inventory/'));await p.clock.fastForward(ms);await response;await p.clock.runFor(32)};
  const fill=async()=>{await p.locator('.storage-disk-heading').click();await p.getByRole('button',{name:'挂载并保留文件',exact:true}).click();await p.getByText('维护与更多操作',{exact:true}).click();await p.getByLabel('挂载目录',{exact:true}).fill('/mnt/retained-files');await p.getByLabel('挂载目录',{exact:true}).evaluate(e=>{e.focus();e.setSelectionRange(5,13);document.querySelector('.storage-drawer-body').scrollTop=40;window.retainedInput=e})};
  const open=async()=>{await p.goto(base+'/storage');await p.locator('.storage-disk-heading').waitFor();await fill()};
  const geometry=()=>p.evaluate(()=>({tools:Array.from(document.querySelectorAll('.storage-page-tools>button')).map(e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height}}),drawerHeight:document.querySelector('.storage-drawer-body')?.scrollHeight,scroll:document.querySelector('.storage-drawer-body')?.scrollTop}));
  const form=async()=>{const input=p.getByLabel('挂载目录',{exact:true});assert.equal(await input.inputValue(),'/mnt/retained-files');assert.equal(await input.evaluate(e=>e===window.retainedInput&&e===document.activeElement&&e.selectionStart===5&&e.selectionEnd===13),true);assert.equal(await p.getByRole('button',{name:'挂载并保留文件',exact:true}).isEnabled(),true);assert.ok(!(await p.locator('[data-storage-detail]').innerText()).includes('此对象当前事实尚未核实'))};
  await open();const baseline=await geometry();assert.ok(baseline.scroll>0);
  for(let i=0;i<3;i++){
   hold=true;const count=requests.length;await p.clock.fastForward(30000);await wait(()=>gates.length===1);assert.equal(requests.length,count+1);await form();assert.deepEqual(await geometry(),baseline);
   const response=p.waitForResponse(r=>r.url().includes('/storage/v1/inventory/'));gates.shift()();await response;hold=false;await p.clock.runFor(32);await form();assert.deepEqual(await geometry(),baseline);
  }
  measurements.push({width,baseline,after:await geometry(),pollIntervals:requests.slice(1).map((r,i)=>r.at-requests[i].at)});checks.push(width+'px 三次后台同步：几何/输入/选区/焦点/滚动/节点保留');
  await p.screenshot({path:out+'/stable-'+width+'.png'});
  await p.keyboard.press('Escape');await p.locator('[data-storage-detail]').waitFor({state:'detached'});
  const tools=(await geometry()).tools;hold=true;await p.clock.fastForward(30000);await wait(()=>gates.length===1);await p.locator('[data-storage-refresh]').click();assert.equal(await p.locator('[data-storage-refresh]').getAttribute('aria-busy'),'true');assert.deepEqual((await geometry()).tools,tools);
  gates.shift()();await wait(()=>gates.length===1);assert.equal(requests.at(-1).force,true);assert.deepEqual((await geometry()).tools,tools);
  const manualResponse=p.waitForResponse(r=>r.url().includes('/storage/v1/inventory/'));gates.shift()();await manualResponse;hold=false;await p.clock.runFor(32);assert.equal(await p.locator('[data-storage-refresh]').getAttribute('aria-busy'),'false');assert.deepEqual((await geometry()).tools,tools);await fill();checks.push(width+'px 后台读取期间主动刷新排队强制核对，进度控件尺寸稳定');
  for(const failure of ['offline','malformed','expired','partial']){
   mode=failure;await tick();assert.equal(await p.getByRole('button',{name:'挂载并保留文件',exact:true}).isDisabled(),true);if(failure!=='partial')assert.ok(await p.locator('.storage-status-message').count());else assert.match(await p.locator('[data-storage-detail]').innerText(),/部分来源尚未核实/);assert.equal(await p.getByLabel('挂载目录',{exact:true}).inputValue(),'/mnt/retained-files');
   mode='good';await tick();await form();
  }
  checks.push(width+'px 真实错误、异常响应、过期保留表单并阻止修改，成功后恢复');
  inventory.resources=inventory.resources.map(r=>({...r,id:r.id+'-replacement',name:'replacement-vdb',parents:r.parents.map(id=>id+'-replacement'),identity:{...r.identity,key:'serial:NEW',serial:'NEW'}}));inventory.topologyRevision='replacement';
  await tick();assert.match(await p.locator('[data-storage-detail]').innerText(),/此资源已离线或身份发生变化/);assert.equal(await p.getByLabel('挂载目录',{exact:true}).inputValue(),'/mnt/retained-files');assert.equal(await p.getByRole('button',{name:'挂载并保留文件',exact:true}).isDisabled(),true);
  for(const denied of ['denied','forbidden']){mode=denied;await tick();assert.equal(await p.locator('[data-storage-detail]').count(),0);assert.equal(await p.locator('.storage-disk-heading').count(),0)}checks.push(width+'px 同盘符新身份保留只读旧详情，401/403撤去敏感快照和详情');
  mode='good';inventory=structuredClone(original);requests=[];await open();await p.getByRole('button',{name:'加入待执行',exact:true}).click();await p.getByRole('button',{name:'检查并应用',exact:true}).click();const review=p.locator('[data-storage-plan-review]');
  await review.getByRole('button',{name:'重新核对计划',exact:true}).click();await review.getByRole('checkbox').check();await review.getByLabel('清空确认名称',{exact:true}).fill(preview.confirmation);assert.equal(await review.getByRole('button',{name:'应用这份计划',exact:true}).isEnabled(),true);
  await tick();assert.equal(await review.getByRole('button',{name:'应用这份计划',exact:true}).isEnabled(),true);
  inventory.capabilityRevision='changed';await tick();assert.equal(await review.getByRole('button',{name:'应用这份计划',exact:true}).count(),0);assert.match(await review.getByRole('alert').innerText(),/重新核对计划/);assert.equal(await review.getByRole('button',{name:'重新核对计划',exact:true}).evaluate(e=>e===document.activeElement),true);checks.push(width+'px 普通同步保持确认，能力变化撤销旧确认、恢复焦点且不重放');
  await p.keyboard.press('Escape');await p.getByRole('button',{name:'撤销整份计划',exact:true}).click();requests=[];await p.goto(base+'/storage?tab=jobs');await p.locator('[data-storage-task]').waitFor();await p.clock.runFor(32);assert.equal(requests.length,1);
  taskChange=true;const response=p.waitForResponse(r=>r.url().includes('/storage/v1/inventory/'));await p.clock.fastForward(5000);await response;await p.clock.runFor(32);assert.equal(requests.length,2);assert.equal(requests[1].force,true);const reads=taskReads;await p.clock.fastForward(5000);await wait(()=>taskReads>reads);assert.equal(requests.length,2);checks.push(width+'px 历史任务不刷新库存，多任务完成合并一次强制刷新');
  assert.deepEqual(writes,[]);await c.close();
 }
 assert.deepEqual(errors,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:'production Vue, deterministic browser clock, explicit GET/preflight fixtures; all apply writes blocked',checks,measurements,errors,writes},null,2)+'\n');console.log(JSON.stringify({status:'passed',checks}));
 }catch(e){if(activePage&&!activePage.isClosed()){await activePage.screenshot({path:out+'/failure.png'});fs.writeFileSync(out+'/failure.html',await activePage.content())}fs.writeFileSync(out+'/failure.json',JSON.stringify({error:e.message,checks,measurements,errors,writes},null,2)+'\n');throw e}finally{await b.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
