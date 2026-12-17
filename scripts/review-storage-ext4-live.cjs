const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182';
const backend=process.env.STORAGE_LAB_URL||'http://127.0.0.1:15184';
const out=process.env.STORAGE_REVIEW_OUTPUT||'docs/archive/evidence/storage-production/M03/initial/live-browser';
const source=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M03/initial/vm-smoke.json','utf8'));
(async()=>{
 fs.mkdirSync(out,{recursive:true});const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const page=await browser.newPage({viewport:{width:390,height:900}});page.setDefaultTimeout(30000);const errors=[],writes=[],checks=[];
 page.on('pageerror',e=>errors.push(e.message));await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data='';localStorage.setItem('quickstart.theme.preference','dark')});
 const api=await browser.newContext();
 const initial=(await (await api.request.get(backend+'/cgi-bin/luci/istore/storage/v1/inventory/')).json()).result;
 const disk=initial.resources.find(r=>r.id===source.ResourceID&&r.kind==='disk'&&r.identity.reliable&&r.identity.key.startsWith('test-image:'));
 assert.ok(disk,'only enrolled task-created source may be selected');
 let part=initial.resources.find(r=>r.kind==='partition'&&r.parents.includes(disk.id));assert.ok(part);assert.match(part.currentPath,/^\/dev\/loop\d+p\d+$/);
 await page.route('**/*',async route=>{
  const request=route.request(),url=new URL(request.url());
  if(url.pathname.startsWith('/cgi-bin/luci/istore/storage/v1/')){
   if(request.method()==='POST'){const body=request.postDataJSON();writes.push({path:url.pathname,body});if(url.pathname.endsWith('/plans/'))assert.ok(body.operations.every(o=>o.resourceId===part.id&&['unmount','mount-existing-ext4'].includes(o.kind)),'live browser may only mount/unmount its own test partition')}
   const response=await route.fetch({url:backend+url.pathname+url.search,headers:{...request.headers(),'x-quickstart-storage-lab':'3d0a'}});return route.fulfill({response})
  }
  if(url.pathname.startsWith('/cgi-bin/luci/istore/'))return route.fulfill({json:{success:0,result:{}}});
  return route.continue()
 });
 async function check(name,run){await run();checks.push(name);console.log('PASS '+name)}
 async function action(kind,label){
  await page.goto(base+'/storage?resource='+encodeURIComponent(part.id));const drawer=page.locator('[data-storage-detail]');await drawer.waitFor();
  await drawer.getByRole('button',{name:label,exact:true}).click();
  if(kind==='mount-existing-ext4')await drawer.getByLabel('挂载目录',{exact:true}).fill(source.Mount);
  await drawer.getByRole('button',{name:'加入待执行',exact:true}).click();await drawer.waitFor({state:'detached'});
  await page.getByRole('button',{name:'检查并应用',exact:true}).click();const review=page.locator('[data-storage-plan-review]');await review.waitFor();
  await review.getByRole('button',{name:'重新核对计划',exact:true}).click();await review.getByRole('checkbox').waitFor();
  assert.equal(await review.getByLabel('清空确认名称',{exact:true}).count(),0,'non-destructive action must not ask to erase');
  assert.match(await review.innerText(),/保留|卸载/);await review.getByRole('checkbox').check();await review.getByRole('button',{name:'应用这份计划',exact:true}).click();
  await page.waitForURL(/tab=jobs/);const record=page.locator('[data-storage-task]').first();await record.waitFor();
  await page.waitForFunction(()=>document.querySelector('[data-storage-task] h3')?.textContent?.includes('执行完成'),null,{timeout:30000});
  assert.match(await record.innerText(),/读取执行后实际状态/);return record
 }
 try{
  await check('正式页面连接真实VM库存，受限于已登记镜像来源',async()=>{await page.goto(base+'/storage');await page.locator('.storage-disk').first().waitFor();assert.match(await page.locator('[data-storage-workbench]').innerText(),new RegExp(disk.name))});
  await check('手机正式抽屉：保留文件卸载→统一核对→真实任务完成',async()=>{await action('unmount','卸载');await page.screenshot({path:out+'/unmounted-dark-390.png'})});
  await check('手机正式抽屉：已有EXT4保留挂载→UUID配置→真实任务完成',async()=>{await action('mount-existing-ext4','挂载并保留文件');await page.screenshot({path:out+'/mounted-dark-390.png'})});
  const final=(await (await api.request.get(backend+'/cgi-bin/luci/istore/storage/v1/inventory/')).json()).result;
  const file=final.resources.find(r=>r.kind==='filesystem'&&r.parents.includes(part.id));assert.ok(file.mounts.includes(source.Mount));assert.equal(errors.length,0,errors.join('\n'));
  assert.equal(writes.filter(w=>w.path.endsWith('/plans/apply/')).length,2);
  const cleanWrites=writes.map(w=>({path:w.path,kinds:w.body.operations?.map(o=>o.kind),targets:w.body.operations?.map(o=>o.resourceId),idempotencyKey:w.body.idempotencyKey}));
  fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:'production Vue to isolated authorized VM harness; only enrolled task-created loop mount/unmount; no physical disk writes',checks,errors,writes:cleanWrites,resourceId:part.id,fsUUID:file.identity.uuid,mount:source.Mount},null,2)+'\n');
 }catch(error){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(error),errors,checks},null,2));await page.screenshot({path:out+'/failure.png'});fs.writeFileSync(out+'/failure.html',await page.content());throw error}
 finally{await api.close();await browser.close()}
})().catch(error=>{console.error(error);process.exit(1)});
