const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182',backend=process.env.STORAGE_LAB_URL||'http://127.0.0.1:15184';
const out=process.env.STORAGE_REVIEW_OUTPUT||'docs/archive/evidence/storage-production/M03/initial/ui-browser';
(async()=>{
 fs.mkdirSync(out,{recursive:true});const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const api=await browser.newContext(),page=await browser.newPage({viewport:{width:390,height:900}});page.setDefaultTimeout(15000);
 let inventory,part,readonlyPreview;
 if(process.env.STORAGE_EXT4_FIXTURE==='1'){
  inventory=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M03/initial/vm-current-inventory.json','utf8')).result;
  const captured=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M03/initial/vm-smoke.json','utf8')).Preview;
  part=structuredClone(captured.plan.request.parameters.operations[0].resource);part.operations=[{name:'prepare',allowed:true,reasons:[]}];
  inventory.resources=inventory.resources.filter(r=>r.id!==part.id);inventory.resources.push(part);
  readonlyPreview={success:0,result:{...captured,impacts:captured.impacts.map(i=>({...i,identity:part.identity,model:part.model||'QEMU fixture'}))}};
 }else{
  inventory=(await(await api.request.get(backend+'/cgi-bin/luci/istore/storage/v1/inventory/')).json()).result;
  part=inventory.resources.find(r=>r.kind==='partition'&&/^\/dev\/loop\d+p2$/.test(r.currentPath)&&r.operations.some(o=>o.name==='format'&&o.allowed));assert.ok(part);
  readonlyPreview=await(await api.request.post(backend+'/cgi-bin/luci/istore/storage/v1/plans/',{headers:{'X-Quickstart-Storage-Lab':'3d0a','Content-Type':'application/json'},data:{operations:[{kind:'format-ext4',resourceId:part.id,mountPoint:'/mnt/quickstart-m03-ui-review'}]}})).json();assert.equal(readonlyPreview.success,0,JSON.stringify(readonlyPreview));
 }
 const preview=readonlyPreview.result,checks=[],errors=[],posts=[];let malformed=false,lastKey='',lookups=[];
 page.on('pageerror',e=>errors.push(e.message));await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data='';localStorage.setItem('quickstart.theme.preference','dark')});
 await page.route('**/*',async route=>{
  const request=route.request(),url=new URL(request.url());
  if(!url.pathname.startsWith('/cgi-bin/luci/istore/'))return route.continue();
  if(request.method()==='POST')posts.push({path:url.pathname,body:request.postDataJSON()});
  if(url.pathname.endsWith('/inventory/'))return route.fulfill({json:{success:0,result:{...inventory,sampledAt:new Date().toISOString()}}});
  if(url.pathname.endsWith('/plans/')){const value=structuredClone(preview);if(malformed)value.impacts[0].metadata=[null];return route.fulfill({json:{success:0,result:value}})}
  if(url.pathname.endsWith('/plans/apply/')){lastKey=request.postDataJSON().idempotencyKey;return route.abort('failed')}
  if(url.pathname.endsWith('/task-by-key/')){lookups.push(url.searchParams.get('key'));return route.fulfill({json:{success:0,result:{state:'not-found'}}})}
  if(url.pathname.endsWith('/submission/cancel/')){assert.equal(request.postDataJSON().key,lastKey);return route.fulfill({json:{success:0,result:{id:'a'.repeat(64),plan:{request:{action:'cancelled-submission'}}}}})}
  if(url.pathname.endsWith('/tasks/'))return route.fulfill({json:{success:0,result:[]}});
  return route.fulfill({json:{success:0,result:{}}})
 });
 const applies=()=>posts.filter(p=>p.path.endsWith('/plans/apply/')).length;
 async function check(name,run){await run();checks.push(name);console.log('PASS '+name)}
 async function openReview(){await page.getByRole('button',{name:'检查并应用',exact:true}).click();const review=page.locator('[data-storage-plan-review]');await review.waitFor();return review}
 try{
  await check('加入格式化计划与关闭抽屉不发送执行请求',async()=>{
   await page.goto(base+'/storage?resource='+encodeURIComponent(part.id));const drawer=page.locator('[data-storage-detail]');await drawer.waitFor();if(process.env.STORAGE_EXT4_FIXTURE==='1')await drawer.getByRole('button',{name:'准备普通文件存储',exact:true}).click();else{await drawer.getByText('维护与更多操作',{exact:true}).click();await drawer.getByRole('button',{name:'格式化为 EXT4',exact:true}).click()}assert.equal(await drawer.getByLabel('清空确认名称').count(),0);
   await drawer.getByLabel('挂载目录',{exact:true}).fill('/mnt/quickstart-m03-ui-review');await drawer.getByRole('button',{name:'加入待执行',exact:true}).click();await drawer.waitFor({state:'detached'});
   const review=await openReview();await page.keyboard.press('Escape');await review.waitFor({state:'detached'});assert.equal(posts.length,0);
  });
  await check('最终确认包含身份范围，错误名称与取消均不执行',async()=>{
   const review=await openReview();await review.getByRole('button',{name:'重新核对计划',exact:true}).click();await review.getByRole('checkbox').waitFor();assert.match(await review.innerText(),/型号与稳定身份/);assert.match(await review.innerText(),/实际数据范围/);
   const apply=review.getByRole('button',{name:'应用这份计划',exact:true});await review.getByRole('checkbox').check();await review.getByLabel('清空确认名称',{exact:true}).fill('wrong');assert.equal(await apply.isDisabled(),true);
   await review.getByLabel('清空确认名称',{exact:true}).fill(preview.confirmation);assert.equal(await apply.isEnabled(),true);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);await page.screenshot({path:out+'/confirmation-dark-390.png'});
   await page.keyboard.press('Escape');await review.waitFor({state:'detached'});assert.equal(applies(),0);
  });
  await check('响应丢失后保留提交标识，刷新只查询，不自动重放',async()=>{
   const review=await openReview();await review.getByRole('button',{name:'重新核对计划',exact:true}).click();await review.getByRole('checkbox').check();await review.getByLabel('清空确认名称',{exact:true}).fill(preview.confirmation);await review.getByRole('button',{name:'应用这份计划',exact:true}).click();await review.getByRole('alert').waitFor();await page.keyboard.press('Escape');await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor();assert.equal(applies(),1);assert.match(lastKey,/^[a-f0-9]{32}$/);
   await page.reload();await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor();assert.ok(lookups.includes(lastKey));assert.equal(applies(),1);
   await page.getByRole('button',{name:'撤销尚未接收的提交',exact:true}).click();await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor({state:'detached'});assert.equal(applies(),1);
  });
  await check('不完整预检响应不可确认应用',async()=>{
   malformed=true;const review=await openReview();await review.getByRole('button',{name:'重新核对计划',exact:true}).click();await review.getByRole('alert').waitFor();assert.match(await review.getByRole('alert').innerText(),/计划响应不完整/);assert.equal(await review.getByRole('button',{name:'应用这份计划',exact:true}).count(),0);assert.equal(applies(),1);
  });
  if(process.env.STORAGE_EXT4_FIXTURE==='1')await check('已有 EXT4 保留文件挂载仍作为主要操作且不要求 LVM',async()=>{
   part.filesystem='ext4';part.mounts=[];part.operations=[{name:'mount',allowed:true,reasons:[]}];const filesystem={...structuredClone(part),id:'fixture-ext4-filesystem',kind:'filesystem',parents:[part.id],identity:{...part.identity,uuid:'11111111-2222-4333-8444-555555555555'},filesystem:'ext4'};inventory.resources.push(filesystem);
   await page.goto(base+'/storage?resource='+encodeURIComponent(part.id));const d=page.locator('[data-storage-detail]');await d.getByRole('button',{name:'挂载并保留文件',exact:true}).click();assert.match(await d.innerText(),/保留原文件和UUID，不格式化/);await d.getByLabel('挂载目录',{exact:true}).fill('/mnt/existing-files');await d.getByRole('button',{name:'加入待执行',exact:true}).click();assert.equal(applies(),1);
  });
  assert.deepEqual(errors,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:process.env.STORAGE_EXT4_FIXTURE==='1'?'production Vue; archived native bounds/impact replay, explicit fixture eligibility, all writes mocked':'production Vue; replayed actual VM inventory and read-only preflight; Apply/transport-loss/cancel mocked, no device writes',checks,errors,posts:posts.map(p=>({path:p.path,idempotencyKey:p.body.idempotencyKey})),lookups},null,2)+'\n');
 }catch(error){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(error),checks,errors},null,2));await page.screenshot({path:out+'/failure.png'});fs.writeFileSync(out+'/failure.html',await page.content());throw error}
 finally{await api.close();await browser.close()}
})().catch(error=>{console.error(error);process.exit(1)});
