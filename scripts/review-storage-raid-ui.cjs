const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base=process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182';
const out=process.env.STORAGE_REVIEW_OUTPUT||'docs/archive/evidence/storage-production/M04/initial/raid-ui';
(async()=>{
 fs.mkdirSync(out,{recursive:true});const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const page=await browser.newPage({viewport:{width:390,height:900}});page.setDefaultTimeout(15000);
 const inventory=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M01/vm-inventory-initial.json','utf8'));
 for(const cap of inventory.capabilities)cap.state='ready';
 for(const feature of ['authorization','partition','ext4','mount','ext4-mount','persistent-mount','raid','raid:linear','raid:raid0','raid:raid1','raid:raid5','raid:raid6','raid:raid10']){const cap=inventory.capabilities.find(c=>c.feature===feature);if(!cap)inventory.capabilities.push({feature,state:'ready',reasonCode:'MOCK_ONLY',message:'browser fixture',sampledAt:inventory.sampledAt})}
 const member={...structuredClone(inventory.resources.find(r=>r.kind==='disk')),id:'mock-disk',name:'测试镜像',model:'QEMU fixture',currentPath:'/dev/test-a',identity:{key:'test:a',serial:'TEST-A',reliable:true},kind:'disk',parents:[],mounts:[],capacity:{...structuredClone(inventory.resources[0].capacity),blockBytes:'100663296'},filesystem:''};
 const array=(path,level,status,childrens=[])=>({name:path.split('/').at(-1),path,level,status,members:['/dev/test-a1','/dev/test-b1','/dev/test-c1'],childrens,size:'192 MiB',rebuildStatus:status.includes('resyncing')?'35%':''});
 const arrays=[array('/dev/md120','raid5','clean'),array('/dev/md121','raid0','clean'),array('/dev/md122','raid5','clean, degraded'),array('/dev/md123','raid5','clean, resyncing(35%)'),array('/dev/md124','raid1','clean',[{path:'/dev/md124',filesystem:'ext4',mountPoint:'/mnt/test'}])];
 const errors=[],posts=[],lookups=[],checks=[];let listFailed=false,lastKey='';
 page.on('pageerror',e=>errors.push(e.message));await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data='';if(!localStorage.getItem('quickstart.theme.preference'))localStorage.setItem('quickstart.theme.preference','dark')});
 await page.route('**/*',async route=>{
  const r=route.request(),url=new URL(r.url());if(!url.pathname.startsWith('/cgi-bin/luci/istore/'))return route.continue();
  if(r.method()==='POST')posts.push({path:url.pathname,body:r.postData()?r.postDataJSON():null,headers:r.headers()});
  if(url.pathname.endsWith('/inventory/'))return route.fulfill({json:{success:0,result:{...inventory,sampledAt:new Date().toISOString()}}});
  if(url.pathname.endsWith('/raid/list/'))return route.fulfill({json:listFailed?{success:-1000,error:'scan failed'}:{success:0,result:{disks:arrays}}});
  if(url.pathname.endsWith('/raid/create/list/'))return route.fulfill({json:{success:0,result:{members:['a','b','c'].map(n=>({name:'test-'+n,path:'/dev/test-'+n,model:'QEMU',sizeStr:'96 MiB'}))}}});
  if(url.pathname.endsWith('/raid/discovery/'))return route.fulfill({json:{success:0,result:{sampledAt:new Date().toISOString(),configured:{state:'fresh',data:[{device:'/dev/md0',uuid:'11111111:22222222:33333333:44444444'}]},active:{state:'fresh',data:[]},members:{state:'fresh',data:[]}}}});
  if(url.pathname.endsWith('/raid/prepare/'))return route.fulfill({json:{success:0,result:{ticket:'c'.repeat(64),effect:r.postDataJSON().action,expiresAt:new Date(Date.now()+300000).toISOString(),check:{resources:[member]}}}});
  if(url.pathname.endsWith('/raid/create/')){lastKey=r.headers()['idempotency-key'];return route.abort('failed')}
  if(url.pathname.endsWith('/raid/detail/'))return route.fulfill({json:{success:0,result:{detail:'State : clean\nActive Devices : 3'}}});
  if(url.pathname.endsWith('/task-by-key/')){lookups.push(url.searchParams.get('key'));return route.fulfill({json:{success:0,result:{state:'not-found'}}})}
  if(url.pathname.endsWith('/submission/cancel/'))return route.fulfill({json:{success:0,result:{id:'a'.repeat(64),plan:{request:{action:'cancelled-submission'}}}}});
  if(url.pathname.endsWith('/tasks/'))return route.fulfill({json:{success:0,result:[]}});
  return route.fulfill({json:{success:0,result:{}}});
 });
 const writes=()=>posts.filter(p=>/\/raid\/(create|add|remove|recover|delete|autofix)\/$/.test(p.path));
 const drawer=()=>page.getByRole('dialog',{name:'创建 RAID',exact:true});
 const createButton=()=>page.getByRole('button',{name:/创建阵列/}).first();
 const arrayDialog=()=>page.getByRole('dialog',{name:'阵列详情',exact:true});
 async function check(name,fn){await fn();checks.push(name);console.log('PASS '+name)}
 try{
  await check('新旧入口共用真实组件、原禁用规则与未卸载删除限制',async()=>{
   await page.goto(base+'/storage?tab=raid');await page.locator('[data-storage-raid] .storage-raid-card').last().waitFor();
   const manage=async path=>{await page.locator('[data-array-path="'+path+'"]').getByRole('button',{name:'管理阵列',exact:true}).click();return arrayDialog()};
   for(const path of ['/dev/md121','/dev/md122','/dev/md123']){const d=await manage(path);assert.equal(await d.getByRole('button',{name:/^扩充成员/}).isDisabled(),true);assert.equal(await d.getByRole('button',{name:/^移除成员/}).isDisabled(),true);await page.keyboard.press('Escape');await d.waitFor({state:'detached'})}
   const mounted=await manage('/dev/md124');assert.equal(await mounted.getByRole('button',{name:'删除 RAID',exact:true}).isDisabled(),true);await page.keyboard.press('Escape');await mounted.waitFor({state:'detached'});
   const recover=page.locator('[data-array-path="/dev/md122"]').getByRole('button',{name:'恢复成员',exact:true});assert.equal(await recover.evaluate(element=>element.scrollWidth<=element.clientWidth),true);
   await page.goto(base+'/raid');await page.locator('[data-storage-raid]').waitFor();assert.equal(await createButton().count(),1);assert.equal(writes().length,0);
  });
  await check('成员与文件存储详情保留阵列上下文，仅显式动作跨模块',async()=>{
   await page.setViewportSize({width:1440,height:900});await page.evaluate(()=>localStorage.setItem('quickstart.theme.preference','light'));await page.goto(base+'/storage?tab=raid');const card=page.locator('[data-array-path="/dev/md124"]');await card.waitFor();assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);await page.screenshot({path:out+'/overview-light-1440.png',fullPage:true});
   await card.locator('.storage-raid-members button').first().click();const memberDialog=page.getByRole('dialog',{name:'成员详情',exact:true});await memberDialog.getByText('物理硬盘',{exact:true}).waitFor();assert.match(await memberDialog.innerText(),/仍在 RAID 阵列上下文中/);assert.match(page.url(),/tab=raid/);assert.equal(writes().length,0);await memberDialog.getByRole('button',{name:'返回阵列详情',exact:true}).click();await arrayDialog().waitFor();await page.keyboard.press('Escape');
   await card.locator('.storage-raid-files').getByRole('button',{name:/查看文件存储/}).click();const storageDialog=page.getByRole('dialog',{name:'文件存储',exact:true});await storageDialog.getByText('RAID 阵列',{exact:true}).waitFor();assert.match(await storageDialog.innerText(),/阵列和成员操作仍在本页完成/);assert.match(page.url(),/tab=raid/);assert.equal(writes().length,0);await storageDialog.getByRole('button',{name:'返回阵列详情',exact:true}).click();await arrayDialog().waitFor();await page.keyboard.press('Escape');
   await page.setViewportSize({width:390,height:900});await page.evaluate(()=>localStorage.setItem('quickstart.theme.preference','dark'));await page.reload();await page.locator('[data-storage-raid]').waitFor();
  });
  await check('手机创建流程保留默认级别候选、一次最终确认和返回失效',async()=>{
   const create=createButton();await create.click();await drawer().getByRole('radio',{name:'RAID 5',exact:true}).waitFor();assert.equal(await drawer().getByRole('radio',{name:'RAID 5',exact:true}).isChecked(),true);assert.equal(await drawer().getByRole('radio').count(),6);
   for(const candidate of ['test-a','test-b','test-c'])await drawer().getByRole('checkbox',{name:new RegExp(candidate)}).check();
   await drawer().getByRole('button',{name:/核对配置/}).click();await drawer().getByRole('checkbox',{name:'我已核对上述来源与影响，确认执行本次操作。',exact:true}).waitFor();assert.match(await drawer().innerText(),/TEST-A/);assert.match(await drawer().innerText(),/原硬盘文件将丢失/);assert.equal(await drawer().getByRole('button',{name:'确认执行',exact:true}).isDisabled(),true);
   assert.equal(Math.round((await drawer().boundingBox()).width),390);assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);await page.screenshot({path:out+'/confirmation-dark-390.png'});
   await drawer().getByRole('checkbox',{name:'我已核对上述来源与影响，确认执行本次操作。',exact:true}).check();await drawer().getByRole('button',{name:'返回修改',exact:true}).click();assert.equal(await drawer().getByRole('button',{name:'确认执行',exact:true}).count(),0);assert.equal(writes().length,0);
   await page.keyboard.press('Escape');await drawer().waitFor({state:'detached'});assert.equal(await create.evaluate(e=>e===document.activeElement),true);assert.equal(await page.evaluate(()=>document.body.style.overflow),'');
  });
  await check('删除名称与勾选共同确认，轮询成员变化使原确认失效',async()=>{
   await page.locator('[data-array-path="/dev/md120"]').getByRole('button',{name:'管理阵列',exact:true}).click();await arrayDialog().getByRole('button',{name:'删除 RAID',exact:true}).click();
   const deletion=page.getByRole('dialog',{name:'删除 RAID',exact:true});
   await deletion.getByRole('button',{name:'核对操作与影响',exact:true}).click();
   await deletion.getByRole('checkbox',{name:'我已核对上述来源与影响，确认执行本次操作。',exact:true}).check();
   await deletion.getByLabel('阵列名称确认',{exact:true}).fill('wrong-name');assert.equal(await deletion.getByRole('button',{name:'确认执行',exact:true}).isDisabled(),true);
   await deletion.getByLabel('阵列名称确认',{exact:true}).fill('md120');assert.equal(await deletion.getByRole('button',{name:'确认执行',exact:true}).isEnabled(),true);
   arrays[0].members.push('/dev/test-d1');await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
   await deletion.getByRole('alert').filter({hasText:'阵列成员、状态或读取结果已变化'}).waitFor();assert.equal(await deletion.getByRole('button',{name:'确认执行',exact:true}).count(),0);assert.equal(writes().length,0);
   await deletion.getByRole('button',{name:'核对操作与影响',exact:true}).click();assert.equal(await deletion.getByLabel('阵列名称确认',{exact:true}).inputValue(),'');assert.equal(await deletion.getByRole('checkbox',{name:'我已核对上述来源与影响，确认执行本次操作。',exact:true}).isChecked(),false);
   arrays[0].status='clean, degraded';await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await deletion.getByRole('alert').filter({hasText:'阵列成员、状态或读取结果已变化'}).waitFor();assert.equal(await deletion.getByRole('button',{name:'确认执行',exact:true}).count(),0);
   await page.keyboard.press('Escape');await arrayDialog().waitFor();await page.keyboard.press('Escape');arrays[0].members.pop();arrays[0].status='clean';await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
  });
  await check('确认后沿用原POST、凭证和持久提交标识，响应丢失刷新不重放',async()=>{
   await createButton().click();for(const candidate of ['test-a','test-b','test-c'])await drawer().getByRole('checkbox',{name:new RegExp(candidate)}).check();
   await drawer().getByRole('button',{name:/核对配置/}).click();await drawer().getByRole('checkbox',{name:'我已核对上述来源与影响，确认执行本次操作。',exact:true}).check();await drawer().getByRole('button',{name:'确认执行',exact:true}).click();await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor();assert.equal(writes().length,1);assert.match(lastKey,/^[a-f0-9]{32}$/);assert.equal(writes()[0].headers['x-storage-confirmation'],'c'.repeat(64));assert.deepEqual(writes()[0].body,{level:'raid5',devicePaths:['/dev/test-a','/dev/test-b','/dev/test-c']});
   await page.reload();await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor();assert.ok(lookups.includes(lastKey));assert.equal(writes().length,1);await page.getByRole('button',{name:'撤销尚未接收的提交',exact:true}).click();await page.getByRole('button',{name:'查询原任务',exact:true}).waitFor({state:'detached'});
  });
  await check('扫描失败保留已有阵列且暂停修改，只读识别保留未激活配置',async()=>{
   listFailed=true;await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await page.getByRole('status').filter({hasText:'scan failed'}).waitFor();assert.equal(await page.locator('[data-storage-raid] .storage-raid-card').count(),5);assert.equal(await createButton().isDisabled(),true);
   await page.locator('[data-raid-recovery-tools] > summary').click();await page.getByText('已保存配置与只读识别',{exact:true}).click();await page.getByText(/当前未激活；保留已有配置/).waitFor();assert.equal(writes().length,1);
  });
  await check('某一级别缺失仍可打开创建并选择其他可用级别',async()=>{
   listFailed=false;const cap=inventory.capabilities.find(c=>c.feature==='raid:raid5');cap.state='missing';cap.message='fixture: RAID5 内核能力缺失';await page.reload();const create=createButton();await create.waitFor();assert.equal(await create.isEnabled(),true);await create.click();assert.equal(await drawer().getByRole('radio',{name:'RAID 5',exact:true}).isChecked(),true);assert.equal(await drawer().getByRole('radio',{name:'RAID 5',exact:true}).isDisabled(),true);assert.equal(await drawer().getByRole('button',{name:/核对配置/}).isDisabled(),true);await drawer().getByRole('radio',{name:'RAID 1',exact:true}).check();for(const candidate of ['test-a','test-b'])await drawer().getByRole('checkbox',{name:new RegExp(candidate)}).check();assert.equal(await drawer().getByRole('button',{name:/核对配置/}).isEnabled(),true);await page.keyboard.press('Escape');assert.equal(writes().length,1);
  });
  assert.deepEqual(errors,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:'production Vue; mocked inventory, capabilities and RAID API; no VM writes',checks,errors,writes:writes(),lookups},null,2)+'\n');
 }catch(error){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(error),checks,errors},null,2));await page.screenshot({path:out+'/failure.png'});fs.writeFileSync(out+'/failure.html',await page.content());throw error}
 finally{await browser.close()}
})().catch(error=>{console.error(error);process.exit(1)});
