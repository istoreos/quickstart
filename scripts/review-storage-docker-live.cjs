const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182',backend=process.env.STORAGE_DOCKER_LAB_URL||'http://127.0.0.1:15186';
const out=process.env.STORAGE_REVIEW_OUTPUT;if(!out)throw Error('explicit new STORAGE_REVIEW_OUTPUT required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const page=await browser.newPage({viewport:{width:390,height:900}});page.setDefaultTimeout(30000);
 const errors=[],requests=[],checks=[];let readOnly=false,loseResponse=false,acceptedID='',initialRoot='';
 page.on('pageerror',e=>errors.push(e.message));await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data='';localStorage.setItem('quickstart.theme.preference','dark')});
 await page.route('**/cgi-bin/luci/istore/**',async route=>{
  const request=route.request(),url=new URL(request.url());if(!url.pathname.startsWith('/cgi-bin/luci/istore/storage/'))return route.fulfill({json:{success:0,result:{}}});
  const body=request.method()==='GET'?undefined:request.postData();requests.push({path:url.pathname,method:request.method(),body:body?JSON.parse(body):null});
  const response=await fetch(backend+url.pathname+url.search,{method:request.method(),headers:{'Content-Type':'application/json','X-Quickstart-Storage-Lab':'3d0a'},body});
  const text=await response.text();let json;try{json=JSON.parse(text)}catch{return route.fulfill({status:response.status,body:text})}
  if(readOnly&&url.pathname.endsWith('/inventory/')){const auth=json.result.capabilities.find(c=>c.feature==='authorization');auth.state='forbidden';auth.message='browser read-only capability fixture'}
  if(loseResponse&&url.pathname.endsWith('/docker/apply/')&&json.success===0){loseResponse=false;acceptedID=json.result.id;return route.abort('failed')}
  return route.fulfill({status:response.status,json});
 });
 const panel=()=>page.locator('[data-storage-docker]'),dialog=()=>page.getByRole('dialog',{name:'Docker 存储',exact:true});
 const writes=()=>requests.filter(r=>r.path.endsWith('/docker/apply/'));
 async function open(){await page.getByRole('button',{name:'Docker 存储接入与迁移',exact:true}).click();await panel().getByText('已核实当前接入',{exact:true}).waitFor()}
 async function choose(mount,path){const result=await fetch(backend+'/cgi-bin/luci/istore/storage/v1/inventory/');const inventory=(await result.json()).result;const resource=inventory.resources.find(r=>r.kind==='filesystem'&&r.mounts.includes(mount));assert.ok(resource);await panel().getByRole('combobox').selectOption(resource.id);await panel().getByLabel('新的空 data-root 目录',{exact:true}).fill(path)}
 async function check(name,fn){await fn();checks.push(name);console.log('PASS '+name)}
 try{
  await check('实际Docker目录、挂载就绪、手机抽屉和受保护目标说明',async()=>{
   const data=await fetch(backend+'/cgi-bin/luci/istore/storage/v1/docker/');const status=(await data.json()).result;assert.equal(status.ready,true);initialRoot=status.runtime.path;
   await page.goto(base+'/storage?tab=pools');await open();assert.match(await panel().innerText(),new RegExp(initialRoot.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')));
   assert.ok(await panel().getByRole('option').filter({hasText:'系统使用中'}).count());assert.equal(Math.round((await dialog().boundingBox()).width),390);assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);
   await page.screenshot({path:out+'/docker-ready-dark-390.png'});assert.equal(writes().length,0);
  });
  await check('真实只读预检、旧新UUID与容量确认、修改失效和取消不提交',async()=>{
   const mount='/mnt/m05-3d0a-purpose-layout-512',path=mount+'/docker browser cancel';await choose(mount,path);await panel().getByRole('button',{name:'核对迁移计划',exact:true}).click();await panel().getByRole('heading',{name:'统一核对',exact:true}).waitFor();assert.match(await panel().innerText(),/UUID|[0-9a-f]{8}-[0-9a-f-]{27}/);
   const confirm=panel().getByRole('button',{name:'确认执行 Docker 迁移',exact:true});assert.equal(await confirm.isDisabled(),true);await panel().getByLabel('输入新目录确认',{exact:true}).fill('wrong');await panel().getByRole('checkbox').check();assert.equal(await confirm.isDisabled(),true);await panel().getByLabel('输入新目录确认',{exact:true}).fill(path);assert.equal(await confirm.isEnabled(),true);
   await panel().getByLabel('新的空 data-root 目录',{exact:true}).fill(path+' changed');assert.equal(await confirm.count(),0);await page.keyboard.press('Escape');assert.equal(await dialog().count(),0);assert.equal(writes().length,0);
  });
  await check('只读权限保留当前状态并禁用提交，关闭再开无旧确认',async()=>{
   readOnly=true;await page.reload();await open();await panel().getByText('当前会话没有存储操作权限。',{exact:true}).waitFor();assert.equal(await panel().getByRole('button',{name:'核对迁移计划',exact:true}).isDisabled(),true);assert.equal(writes().length,0);await page.keyboard.press('Escape');readOnly=false;await page.reload();await open();assert.equal(await panel().getByRole('heading',{name:'统一核对',exact:true}).count(),0);
  });
  await check('正式页面实际迁移、接收响应丢失查原任务、刷新不重复复制',async()=>{
   if(process.env.STORAGE_DOCKER_ACCEPTED_EVIDENCE){
    const prior=JSON.parse(fs.readFileSync(process.env.STORAGE_DOCKER_ACCEPTED_EVIDENCE,'utf8'));assert.equal(prior.writes.length,1);const key=prior.writes[0].body.idempotencyKey;
    const found=await fetch(backend+'/cgi-bin/luci/istore/storage/v1/task-by-key/?key='+encodeURIComponent(key));const result=(await found.json()).result;assert.equal(result.state,'found');assert.equal(result.task.state,'succeeded');acceptedID=result.task.id;
    assert.equal(result.task.plan.request.parameters.target.path,'/mnt/m05-3d0a-purpose-free-4k/docker ui handoff');assert.equal(writes().length,0);
    await page.goto(base+'/storage?tab=jobs&task='+acceptedID);const record=page.locator('#storage-task-'+acceptedID);await record.getByRole('heading',{name:/Docker存储接入与迁移 · 执行完成/}).waitFor();await page.screenshot({path:out+'/docker-native-task-dark-390.png'});await page.reload();await record.waitFor();assert.equal(writes().length,0);
   }else{
   const mount='/mnt/m05-3d0a-purpose-free-4k',path=mount+'/docker ui handoff';await choose(mount,path);await panel().getByRole('button',{name:'核对迁移计划',exact:true}).click();await panel().getByRole('heading',{name:'统一核对',exact:true}).waitFor();await panel().getByLabel('输入新目录确认',{exact:true}).fill(path);await panel().getByRole('checkbox').check();loseResponse=true;await panel().getByRole('button',{name:'确认执行 Docker 迁移',exact:true}).click();await panel().getByRole('link',{name:'查看原迁移任务',exact:true}).waitFor({timeout:45000});assert.match(acceptedID,/^[a-f0-9]{64}$/);assert.equal(writes().length,1);
   await panel().getByRole('link',{name:'查看原迁移任务',exact:true}).click();const record=page.locator('#storage-task-'+acceptedID);await record.waitFor();await page.waitForFunction(id=>document.getElementById('storage-task-'+id)?.querySelector('h3')?.innerText.includes('执行完成'),acceptedID,{timeout:90000});assert.match(await record.innerText(),/Docker存储接入与迁移/);await page.screenshot({path:out+'/docker-native-task-dark-390.png'});await page.reload();await record.waitFor();assert.equal(writes().length,1);
   }
   await page.goto(base+'/storage?tab=pools');await open();assert.match(await panel().innerText(),/docker ui handoff/);await page.setViewportSize({width:1600,height:1050});await page.evaluate(()=>localStorage.setItem('quickstart.theme.preference','light'));await page.screenshot({path:out+'/docker-ready-light-1600.png'});
  });
  assert.deepEqual(errors,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:'production Vue and actual VM production Docker use case via enrolled-image harness; read-only permission display mocked, production auth tested separately; one deliberate actual migration',checks,errors,initialRoot,acceptedID,writes:writes(),priorAcceptedEvidence:process.env.STORAGE_DOCKER_ACCEPTED_EVIDENCE||null,readRequests:requests.filter(r=>r.method==='GET').length},null,2)+'\n');
 }catch(error){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(error),checks,errors,writes:writes()},null,2));await page.screenshot({path:out+'/failure.png'});fs.writeFileSync(out+'/failure.html',await page.content());throw error}
 finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
