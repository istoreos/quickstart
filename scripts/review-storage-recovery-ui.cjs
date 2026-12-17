// Production Vue interaction fixtures; no VM writes are forwarded.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const out=process.env.STORAGE_REVIEW_OUTPUT;
if(!out)throw Error('explicit evidence output required');
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 const inventory=JSON.parse(fs.readFileSync(process.env.STORAGE_UX_INVENTORY||'docs/archive/evidence/storage-production/deploy-a4b9e6d-20261123/smoke-final/inventory-.json','utf8'));
 for(const capability of inventory.capabilities)if(capability.feature==='authorization')capability.state='ready';
 const home=JSON.parse(fs.readFileSync('docs/contracts/home-config.json','utf8'));
 const now=new Date().toISOString(),system={owner:'system',id:'system-fixture',resourceId:'lv:fixture',name:'M10 测试系统卷',kind:'system_ext4',generation:1,consistency:'filesystem',coverage:['所选系统应用卷全部 EXT4 数据'],exclusions:['外部 bind mount、跨卷数据库'],blockedActions:{restore:'先停止应用并卸载卷',clone:'系统卷克隆尚未开放'}};
 const host={...system,owner:'lighthost',id:'host-fixture',name:'M10 测试主机',kind:'system_container',consistency:'stopped',blockedActions:{}};
 const virtual={...host,id:'virtual-fixture',name:'M10 测试虚拟机',kind:'virtual_machine'};
 const point=(source,id,state='available')=>({id,sourceId:source.id,owner:source.owner,name:'恢复点 '+id,state,consistency:source.consistency,scope:source.owner==='system'?'filesystem_ext4':'legacy_root_config',createdAt:now});
 const binding={resourceId:'fs:fixture',path:'/mnt/fixture/independent',uuid:'fixture-uuid'};
 const job={id:'b'.repeat(64),state:'succeeded',parameters:{source:host,point:point(host,'host-point'),roots:['data','sbin'],workspace:binding,repository:{...binding,path:'/mnt/fixture/repository'}},result:{repositoryId:'repo',revisionId:'revision',repositoryVerified:true},createdAt:now,updatedAt:now};
 let status={sources:[system,host,virtual],points:[point(system,'system-point'),point(system,'unknown-point','unknown'),point(host,'host-point'),point(virtual,'vm-point')],partial:false,retention:'手动保留，不自动删除；快照不能代替独立备份。'};
 const backups={available:true,coverage:'所选目录文件备份；仓库校验与独立恢复校验分别记录。',state:{version:1,jobs:[job],restores:[{id:'c'.repeat(64),backupId:job.id,state:'succeeded',destination:binding,updatedAt:now,proof:{files:3,directories:2,symlinks:0,bytes:'1024',method:'independent-readback-blake3-256'}}]}};
 let readonly=false,malformed=false,lostResponse=false,lookupFound=false,lastKey='';
 const posts=[],checks=[],errors=[];
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',headless:true,args:['--no-sandbox']});
 const page=await browser.newPage({viewport:{width:390,height:900}});page.setDefaultTimeout(15000);
 page.on('pageerror',e=>errors.push(e.message));
 await page.addInitScript(()=>{window.vue_base='/';window.vue_lang='zh-cn';window.vue_lang_data='';if(!localStorage.getItem('quickstart.theme.preference'))localStorage.setItem('quickstart.theme.preference','dark')});
 await page.route('**/cgi-bin/luci/istore/**',async route=>{
  const request=route.request(),path=new URL(request.url()).pathname,body=request.method()==='POST'?request.postDataJSON():undefined;
  if(body)posts.push({path,body});
  let value={};
  if(path.endsWith('/inventory/')){value={...structuredClone(inventory),sampledAt:new Date().toISOString()};if(readonly)value.capabilities.find(c=>c.feature==='authorization').state='missing'}
  else if(path.endsWith('/recovery/'))value=malformed?{...status,sources:[null]}:status;
  else if(path.endsWith('/backups/'))value=backups;
  else if(path.endsWith('/recovery/plans/'))value={plan:{signature:'fixture-signed-review',request:{action:'recovery-'+body.action}},source:system,confirmation:'确认创建恢复点',impact:'LVM 冻结文件系统创建；不承诺数据库静默或跨卷一致性。',retention:status.retention};
  else if(path.endsWith('/recovery/apply/')){lastKey=body.idempotencyKey;if(lostResponse)return route.abort('failed');value={id:'a'.repeat(64)}}
  else if(path.endsWith('/task-by-key/'))value=lookupFound?{state:'found',task:{id:'a'.repeat(64),plan:{request:{action:'recovery-create'}}}}:{state:'not-found'};
  else if(path.endsWith('/tasks/'))value=[];
  else if(path.includes('/attention/'))value={version:1,channel:{enabled:false,configured:false,hasSecret:false,destination:''},events:[],aliases:[],deliveries:[],observationState:'fresh'};
  else if(path.endsWith('/maintenance/'))value={version:1,schedules:[],active:[],samples:[],events:[]};
  else {const domain=path.match(/\/home\/v1\/(layout|launcher)\//)?.[1];if(domain)value={state:'saved',version:'11111111111111111111111111111111:1',value:home[domain]}}
  await route.fulfill({json:{success:0,result:value}});
 });
 const panel=()=>page.locator('[data-storage-recovery]');
 const openPanel=async()=>{await page.locator('.storage-secondary-records > summary').filter({hasText:'其他记录与完整库存'}).click();await page.getByRole('button',{name:'查看所有恢复点与备份（含离线记录）',exact:true}).click();await panel().getByRole('heading',{name:/M10 测试系统卷/}).waitFor();for(const text of ['目录备份记录','独立恢复记录']){const summary=panel().locator(':scope > details > summary').filter({hasText:text});await summary.click()}};
 const card=name=>panel().locator(':scope > article').filter({has:page.getByRole('heading',{name:new RegExp('^'+name+' · (系统应用存储|LightHost / Incus)$')})});
 const dialog=()=>page.getByRole('dialog',{name:'创建恢复点',exact:true});
 const open=async()=>{await page.goto((process.env.STORAGE_PRODUCTION_URL||'http://127.0.0.1:5182')+'/storage?tab=pools');await openPanel()};
 const check=async(name,fn)=>{await fn();checks.push(name);console.log('PASS '+name)};
 try{
  await check('归属、范围、一致性和验证状态分别展示；VM 不把原盘当目录',async()=>{await open();assert.match(await panel().innerText(),/普通直连 EXT4 不提供 LVM 恢复点/);assert.match(await card('M10 测试系统卷').innerText(),/LVM 冻结文件系统后创建/);assert.match(await panel().innerText(),/仓库数据校验通过/);assert.match(await panel().innerText(),/文件读回校验通过/);assert.match(await panel().innerText(),/应用运行尚需在所属模块验证/);assert.ok(await card('M10 测试虚拟机').getByRole('button',{name:'备份所选目录',exact:true}).isEnabled());assert.match(await card('M10 测试虚拟机').innerText(),/先识别单盘 Linux EXT4/)});
  await check('VM 识别能力缺失及已识别的不支持布局直接置灰，失败记录仍可查看',async()=>{
   virtual.blockedActions={backup:'GUEST_QEMU_IMG_MISSING: 缺少镜像转换工具'};await open();assert.ok(await card('M10 测试虚拟机').getByRole('button',{name:'备份所选目录',exact:true}).isDisabled());assert.match(await card('M10 测试虚拟机').innerText(),/缺少镜像转换工具/);
   virtual.blockedActions={};const rejected={...structuredClone(job),id:'d'.repeat(64),state:'failed',error:'GUEST_LAYOUT_UNSUPPORTED: NTFS；首轮仅支持单盘 EXT4',parameters:{...structuredClone(job.parameters),source:virtual,point:point(virtual,'vm-point'),guestPolicy:'single-disk-ext4-v1'}};backups.state.jobs.push(rejected);await open();assert.ok(await card('M10 测试虚拟机').getByRole('button',{name:'备份所选目录',exact:true}).isDisabled());assert.match(await card('M10 测试虚拟机').innerText(),/NTFS/);assert.ok(await panel().getByRole('link',{name:'查看原任务',exact:true}).count()>=2);backups.state.jobs.pop();await open();assert.ok(await card('M10 测试虚拟机').getByRole('button',{name:'备份所选目录',exact:true}).isEnabled());
  });
  await check('逐操作能力直接说明原因；未知点保留并可核对',async()=>{const systemCard=card('M10 测试系统卷');assert.ok(await systemCard.getByRole('button',{name:'创建恢复点',exact:true}).isEnabled());assert.ok(await systemCard.getByRole('button',{name:'使用恢复点',exact:true}).first().isDisabled());assert.match(await systemCard.innerText(),/先停止应用并卸载卷/);assert.ok(await systemCard.getByRole('button',{name:'核对原恢复点',exact:true}).isEnabled());assert.ok(await systemCard.getByRole('button',{name:'备份所选目录',exact:true}).first().isEnabled())});
  await check('手机全宽确认抽屉、焦点与滚动恢复，错误确认不能执行',async()=>{const trigger=card('M10 测试系统卷').getByRole('button',{name:'创建恢复点',exact:true});await trigger.click();assert.equal(Math.round((await dialog().boundingBox()).width),390);await dialog().getByRole('button',{name:'核对范围与执行计划',exact:true}).click();await dialog().getByLabel('已核对覆盖、停机、保留与失败影响',{exact:true}).check();await dialog().getByLabel('输入“确认创建恢复点”',{exact:true}).fill('错误');assert.ok(await dialog().getByRole('button',{name:'确认执行',exact:true}).isDisabled());await page.screenshot({path:out+'/confirm-dark-390.png'});await page.keyboard.press('Escape');await dialog().waitFor({state:'detached'});assert.equal(await trigger.evaluate(e=>e===document.activeElement),true);assert.equal(await page.evaluate(()=>document.body.style.overflow),'hidden')});
  await check('坏响应保留旧恢复点；读取失败不会显示空成功',async()=>{malformed=true;await panel().getByRole('button',{name:'重新读取恢复点与备份',exact:true}).click();await panel().getByRole('alert').filter({hasText:'响应不完整'}).waitFor();assert.match(await panel().innerText(),/恢复点 system-point/);malformed=false});
  await check('接收响应丢失后刷新只查询原标识，不重复提交',async()=>{lostResponse=true;await card('M10 测试系统卷').getByRole('button',{name:'创建恢复点',exact:true}).click();await dialog().getByRole('button',{name:'核对范围与执行计划',exact:true}).click();await dialog().getByLabel('输入“确认创建恢复点”',{exact:true}).fill('确认创建恢复点');await dialog().getByLabel('已核对覆盖、停机、保留与失败影响',{exact:true}).check();await dialog().getByRole('button',{name:'确认执行',exact:true}).click();await panel().getByRole('button',{name:'查询原任务',exact:true}).waitFor();assert.ok(lastKey);assert.equal(await page.evaluate(()=>sessionStorage.getItem('quickstart.recovery.pending')),lastKey);lookupFound=true;await page.reload();await openPanel();await panel().getByText('请求已接收，',{exact:false}).waitFor();assert.equal(await page.evaluate(()=>sessionStorage.getItem('quickstart.recovery.pending')),null);assert.equal(posts.filter(p=>p.path.endsWith('/recovery/apply/')).length,1)});
  await check('只读权限和引擎缺失独立禁用；明暗及三种宽度无溢出',async()=>{readonly=true;backups.available=false;backups.reason='备份引擎尚未安装';for(const width of [390,768,1600])for(const theme of ['light','dark']){await page.setViewportSize({width,height:1000});await page.evaluate(theme=>localStorage.setItem('quickstart.theme.preference',theme),theme);await open();assert.ok(await card('M10 测试系统卷').getByRole('button',{name:'创建恢复点',exact:true}).isDisabled());assert.ok(await card('M10 测试主机').getByRole('button',{name:'备份所选目录',exact:true}).isDisabled());assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));if(width===390||width===1600)await page.screenshot({path:out+`/readonly-${theme}-${width}.png`})}});
  assert.deepEqual(errors,[]);fs.writeFileSync(out+'/review.json',JSON.stringify({status:'passed',scope:'production Vue with explicit fixtures; no VM writes',checks,posts,errors},null,2)+'\n');
 }catch(e){fs.writeFileSync(out+'/failure.json',JSON.stringify({error:String(e),checks,posts,errors},null,2));await page.screenshot({path:out+'/failure.png'});throw e}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
