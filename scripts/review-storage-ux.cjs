const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const live=process.env.STORAGE_UX_LIVE==='1',base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182',out=process.env.STORAGE_REVIEW_OUTPUT;
if(!out)throw Error('explicit output required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const context=await browser.newContext({viewport:{width:1440,height:1000},locale:'zh-CN'});
 if(live){assert.ok(process.env.STORAGE_UX_SESSION);await context.addCookies([{name:'sysauth_http',value:process.env.STORAGE_UX_SESSION,url:new URL(base).origin,httpOnly:true,sameSite:'Lax'}])}
 const page=await context.newPage();page.setDefaultTimeout(30000);const prefix=live?'/cgi-bin/luci/admin/quickstart':'',api='/cgi-bin/luci/istore/storage/v1/';
 const data=live?{}:JSON.parse(fs.readFileSync(process.env.STORAGE_UX_DATA,'utf8')),checks=[],errors=[],writes=[];let readonly=false;
 page.on('pageerror',e=>errors.push(e.message));
 if(live){const anonymous=await browser.newContext();const denied=await anonymous.request.get(base+api+'inventory/');assert.ok(denied.status()===403||(await denied.json()).success!==0);await anonymous.close();checks.push('无登录态不能读取正式存储 API');for(const name of ['inventory','attention','recovery','backups','tasks']){const response=await context.request.get(base+api+name+'/',{timeout:90000});const wire=await response.json();assert.equal(wire.success,0);data[name]=wire.result}}
 else await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data=''});
 await page.route('**/cgi-bin/luci/istore/**',async route=>{
  const request=route.request(),url=new URL(request.url());
  if(request.method()!=='GET'){writes.push(url.pathname);return route.abort()}
  if(live)return route.continue();
  const name=url.pathname.startsWith(api)?url.pathname.slice(api.length).replace(/\/$/,''):'';let value=structuredClone(data[name]||{});
  if(name==='inventory'){value.sampledAt=new Date().toISOString();if(readonly)value.capabilities.find(c=>c.feature==='authorization').state='missing'}
  if(url.pathname.endsWith('/raid/list/'))value={disks:data.inventory.resources.filter(r=>r.kind==='md').map(r=>({name:r.name,path:r.currentPath,level:r.details?.level||'raid1',status:'clean',members:r.parents.map(id=>data.inventory.resources.find(x=>x.id===id)?.currentPath).filter(Boolean),childrens:[],size:'fixture'}))};
  if(url.pathname.endsWith('/raid/discovery/'))value={sampledAt:new Date().toISOString(),configured:{state:'fresh',data:[]},active:{state:'fresh',data:[]},members:{state:'fresh',data:[]}};
  return route.fulfill({json:{success:0,result:value}});
 });
 const visit=async(query='')=>{await page.goto(base+prefix+'/storage'+query,{waitUntil:'domcontentloaded'});await page.locator('.storage-updated').waitFor()};
 const top=async()=>page.evaluate(()=>{scrollTo(0,0);let el=document.querySelector('[data-storage-workbench]').parentElement;for(;el;el=el.parentElement)el.scrollTop=0});
 const failures=[];const check=async(name,fn)=>{try{await fn();checks.push(name);console.log('PASS '+name)}catch(e){failures.push({name,error:String(e)});console.log('FAIL '+name+': '+e.message);await page.screenshot({path:out+'/failed-'+failures.length+'.png'});await page.keyboard.press('Escape').catch(()=>{})}};
 try{
  await check('桌面和手机首屏显示资源，提醒与能力不占列表，标题不受 LuCI 装饰覆盖',async()=>{
   for(const width of [1440,390]){await page.setViewportSize({width,height:width===390?844:1000});await visit();const resource=page.locator('[data-storage-workbench] > div > section .storage-disk-heading').first();await resource.waitFor();const box=await resource.boundingBox();assert.ok(box.y+box.height<(width===390?844:1000));assert.equal(await page.locator('.storage-metrics').count(),0);assert.equal(await page.locator('[data-storage-recovery]').count(),0);assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));assert.equal(await page.locator('.storage-page-heading').evaluate(e=>getComputedStyle(e,'::after').content),'none');await page.screenshot({path:out+'/disks-'+width+'.png'})}
  });
  await check('提醒抽屉待处理/已解除互斥、离线记录两次点击可查、关闭恢复焦点',async()=>{
   const trigger=page.locator('[data-storage-alerts-button]');await trigger.click();const dialog=page.getByRole('dialog',{name:'存储提醒',exact:true});await dialog.waitFor();assert.equal(Math.round((await dialog.boundingBox()).width),390);assert.equal(await dialog.locator('[data-alert-state="active"]').count(),data.attention.events.filter(e=>e.active).length);assert.equal(await dialog.locator('[data-alert-state="resolved"]').count(),0);
   const offline=dialog.getByText('查看离线记录',{exact:true}).first();if(await offline.count()){await offline.click();assert.match(await dialog.innerText(),/不能按复用盘符定位/)}
   await dialog.getByRole('button',{name:/^历史（/}).click();assert.equal(await dialog.locator('[data-alert-state="active"]').count(),0);assert.equal(await dialog.locator('[data-alert-state="resolved"]').count(),data.attention.events.filter(e=>!e.active).length);assert.match(await dialog.innerText(),/告警解除不代表原任务成功/);await page.screenshot({path:out+'/alerts-history-mobile.png'});
   await dialog.getByRole('button',{name:'通知设置',exact:true}).click();assert.equal(await dialog.locator('[data-alert-state]').count(),0);assert.ok(await dialog.getByRole('button',{name:'保存通知设置',exact:true}).isVisible());await page.keyboard.press('Escape');assert.equal(await trigger.evaluate(e=>document.activeElement===e),true);
  });
  await check('池按唯一 VG 归组，首屏有当前资源，恢复历史不再前置',async()=>{
   await visit('?tab=pools&scope=all');const first=page.locator('[data-storage-pools] .storage-pool-row').first();await first.waitFor();assert.ok((await first.boundingBox()).y<844);assert.equal(await page.locator('[data-storage-pool-row]').count(),data.inventory.resources.filter(r=>r.kind==='vg').length);assert.equal(await page.locator('[data-storage-recovery]').count(),0);await page.screenshot({path:out+'/pools-mobile.png'});
   await page.setViewportSize({width:1440,height:1000});await top();await page.screenshot({path:out+'/pools-desktop.png'});
   const source=data.recovery.sources.find(s=>s.owner==='system'&&data.inventory.resources.some(r=>r.id===s.resourceId));assert.ok(source);const volume=data.inventory.resources.find(r=>r.id===source.resourceId),vg=data.inventory.resources.find(r=>r.kind==='vg'&&r.identity.uuid===volume.details?.vgUUID);assert.ok(vg);
   const selected=page.locator('[data-storage-resource-id="'+vg.id+'"]');await selected.getByRole('button',{name:'管理',exact:true}).click();await page.locator('[data-storage-detail]').getByRole('button',{name:'恢复与备份',exact:true}).click();const panel=page.locator('[data-storage-recovery]');await panel.locator('[data-recovery-source-id="'+source.id+'"]').waitFor({timeout:90000});assert.ok(await panel.locator('[data-recovery-source-id]').count()<data.recovery.sources.length);await page.keyboard.press('Escape');
  });
  await check('完整历史仍可查看，全部恢复点/备份可展开且不新建请求',async()=>{
   await page.locator('[data-storage-pools] > details > summary').click();await page.getByRole('button',{name:'查看所有恢复点与备份（含离线记录）',exact:true}).click();const panel=page.locator('[data-storage-recovery]');await panel.locator('[data-recovery-source-id]').first().waitFor({timeout:90000});
   while(await panel.getByRole('button',{name:'显示更多所属资源',exact:true}).count())await panel.getByRole('button',{name:'显示更多所属资源',exact:true}).click();
   while(await panel.getByRole('button',{name:'显示更多恢复点',exact:true}).count())await panel.getByRole('button',{name:'显示更多恢复点',exact:true}).first().click();
   assert.equal(await panel.locator('[data-recovery-source-id]').count(),data.recovery.sources.length);assert.equal(await panel.locator('[data-recovery-point-id]').count(),data.recovery.points.length);
   await panel.locator(':scope > details > summary').filter({hasText:'目录备份记录'}).click();while(await panel.getByRole('button',{name:'显示更早备份记录',exact:true}).count())await panel.getByRole('button',{name:'显示更早备份记录',exact:true}).click();assert.equal(await panel.getByRole('link',{name:'查看原任务',exact:true}).count(),data.backups.state.jobs.length);const link=panel.getByRole('link',{name:'查看原任务',exact:true}).first(),taskID=new URL(await link.getAttribute('href'),base).searchParams.get('task');await link.click();await page.getByRole('dialog',{name:'所有恢复点与备份',exact:true}).waitFor({state:'detached'});await page.locator('#storage-task-'+taskID).waitFor();
  });
  await check('任务最近20条、中文名称、业务取消与原步骤、筛选/分页/指定历史直达',async()=>{
   await visit('?tab=jobs&scope=all');await page.locator('[data-storage-task]').first().waitFor();assert.equal(await page.locator('[data-storage-task]').count(),Math.min(20,data.tasks.length));assert.ok(!(await page.locator('[data-storage-task]').first().locator(':scope > .storage-row-heading').innerText()).includes('backup-create'));
   while(await page.getByRole('button',{name:/^显示更早任务/}).count())await page.getByRole('button',{name:/^显示更早任务/}).click();assert.equal(await page.locator('[data-storage-task]').count(),data.tasks.length);
   const cancelled=data.backups.state.jobs.find(j=>j.state==='cancelled'&&data.tasks.some(t=>t.id===j.id));if(cancelled){await page.getByLabel('状态',{exact:true}).selectOption('cancelled');await page.locator('.storage-task-row .storage-status').filter({hasText:/^已取消$/}).first().waitFor();assert.ok(await page.locator('#storage-task-'+cancelled.id).count());}
   const old=data.tasks.at(-1);await visit('?tab=jobs&task='+old.id);const record=page.locator('#storage-task-'+old.id);await record.waitFor();assert.equal(await record.locator(':scope > details').getAttribute('open'),'');await record.getByText('原始错误',{exact:true}).count();await page.screenshot({path:out+'/task-history.png'});
  });
  await check('阵列优先于识别/恢复工具，技术能力可查看，入口无横向溢出',async()=>{
   await visit('?tab=raid');const array=page.locator('[data-storage-raid] .storage-resource-card').first();await array.waitFor();const tools=page.locator('[data-raid-recovery-tools]');assert.equal(await tools.getAttribute('open'),null);assert.ok((await array.boundingBox()).y<(await tools.boundingBox()).y);
   await page.locator('.storage-page-more > summary').click();await page.getByRole('button',{name:'能力与诊断',exact:true}).click();await page.getByRole('dialog',{name:'能力与诊断',exact:true}).waitFor();assert.ok(await page.getByRole('button',{name:'导出脱敏诊断资料',exact:true}).isVisible());await page.keyboard.press('Escape');assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
  });
  if(!live)await check('采样未知保留原提醒；只读会话不能标记和核对',async()=>{
   data.attention.observationState='unknown';readonly=true;await visit();const trigger=page.locator('[data-storage-alerts-button]');await trigger.click();const dialog=page.getByRole('dialog',{name:'存储提醒',exact:true});assert.match(await dialog.innerText(),/采样待核实/);assert.equal(await dialog.locator('[data-alert-state="active"]').count(),data.attention.events.filter(e=>e.active).length);for(const button of await dialog.getByRole('button',{name:'标记已读',exact:true}).all())assert.equal(await button.isDisabled(),true);await page.keyboard.press('Escape');
  });
  assert.deepEqual(failures,[]);assert.deepEqual(errors,[]);assert.deepEqual(writes,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:live?'real deployed LuCI read-only':'production Vue replay of captured native GET data; writes blocked',checks,errors,writes},null,2)+'\n');
 }catch(e){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(e),checks,errors,writes},null,2)+'\n');await page.screenshot({path:out+'/failure.png'});throw e}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
