// DESIGN ONLY: purpose-free volume creation and optional consumers; real CGI is blocked.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('fs'),assert=require('node:assert/strict'),dir=process.env.OUTPUT_DIR||__dirname+'/round-1';fs.mkdirSync(dir,{recursive:true});
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const report={checks:[],failures:[],errors:[],network:[],screens:[]};
 try{for(const width of [1440,390])for(const theme of ['light','dark']){
  const tag=width+'-'+theme,c=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN'});
  await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  await c.route('**/*',r=>{const u=new URL(r.request().url());if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){report.network.push(u.origin+u.pathname);return r.abort()}return r.continue()});
  const p=await c.newPage();p.setDefaultTimeout(6000);p.on('pageerror',e=>report.errors.push(tag+' '+e.message));
  const d=()=>p.locator('[data-pool-review-detail]'),form=()=>d().locator('#storage-create-volume'),footer=()=>d().locator(':scope > footer');
  const check=(name,v)=>{assert.ok(v,name);report.checks.push(tag+' '+name)};
  const go=async(q='')=>{await p.goto('http://127.0.0.1:5180/storage?review=pools&tab=pools&pool=apps&identity-scene=a&presentation=1&theme='+theme+q,{waitUntil:'networkidle'});await p.evaluate(()=>document.fonts.ready)};
  const open=async()=>{await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).click();await form().waitFor()};
  const shot=async(name)=>{const file=name+'-'+tag+'.png';await p.screenshot({path:dir+'/'+file,animations:'disabled'});report.screens.push(file);check(name+' one active dialog',await p.getByRole('dialog').count()===1);check(name+' no horizontal overflow',await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));check(name+' fixed footer visible',await footer().evaluate(n=>n.getBoundingClientRect().bottom<=innerHeight+1));check(name+' drawer content fits',await d().evaluate(n=>n.scrollWidth<=n.clientWidth+1))};
  const step=async(name,fn)=>{try{await fn()}catch(e){report.failures.push({tag,name,error:e.message});await p.screenshot({path:dir+'/failure-'+name+'-'+tag+'.png'}).catch(()=>{});fs.writeFileSync(dir+'/failure-'+name+'-'+tag+'.txt',await p.locator('body').innerText().catch(()=>''))}};

  await step('purpose-free-creation',async()=>{
   await go();await open();check('no purpose or application selection',await form().getByRole('radio').count()===0&&await form().locator('fieldset').count()===0&&await form().getByLabel('应用',{exact:true}).count()===0);
   check('only optional name capacity and fixed filesystem',(await form().innerText()).includes('不绑定应用')&&(await form().locator('.spr-create-filesystem').innerText()).includes('EXT4'));
   check('real backend boundary retained',(await form().getByRole('status').innerText()).includes('真实创建、挂载'));
   check('one action bar',await footer().getByRole('button').count()===2&&await form().getByRole('button',{name:/返回|取消|加入待执行/}).count()===0);
   await shot('create-volume');const slider=form().getByRole('slider',{name:'卷容量',exact:true});check('default 4 of 20 GiB',await slider.inputValue()==='4096'&&await slider.getAttribute('max')==='20480');
   await form().getByRole('button',{name:'一半',exact:true}).click();check('half capacity',await slider.inputValue()==='10240');await form().getByRole('button',{name:'使用全部',exact:true}).click();check('all capacity',await slider.inputValue()==='20480');await slider.focus();await slider.press('Home');await slider.press('ArrowRight');check('keyboard minimum and step',await slider.inputValue()==='17');
   await form().getByText('精确容量与说明',{exact:true}).click();await form().getByLabel('容量单位',{exact:true}).selectOption('MiB');await form().getByLabel('卷精确容量',{exact:true}).fill('8');check('below minimum rejected',await footer().getByRole('button',{name:'加入待执行',exact:true}).isDisabled());await form().getByLabel('卷精确容量',{exact:true}).fill('22000');check('over budget rejected',await footer().getByRole('button',{name:'加入待执行',exact:true}).isDisabled());await form().getByLabel('卷精确容量',{exact:true}).fill('4096');check('corrected value accepted',await footer().getByRole('button',{name:'加入待执行',exact:true}).isEnabled());
   await footer().getByRole('button',{name:'返回存储池',exact:true}).click();check('cancel no pending or new volume',await p.locator('.sw-pending').count()===0&&await p.locator('[data-review-volume]').count()===2);check('cancel restores lock and trigger',await p.evaluate(()=>document.body.style.overflow!=='hidden')&&await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).evaluate(n=>n===document.activeElement));
   const originalDocker=await p.locator('[data-review-volume=docker]').innerText(),originalHost=await p.locator('[data-review-volume=management]').innerText();await open();await form().getByLabel('卷名称',{exact:true}).fill('我的空间');await footer().getByRole('button',{name:'加入待执行',exact:true}).click();check('queue does not create volume',await p.locator('[data-review-volume]').count()===2);
   await p.getByRole('button',{name:'检查并应用',exact:true}).click();const review=p.locator('.sw-dialog'),text=await review.innerText();check('review only creates storage',text.includes('创建卷')&&text.includes('我的空间')&&text.includes('不绑定应用')&&text.includes('不迁移 Docker')&&text.includes('不创建沙箱')&&!text.includes('创建应用数据卷'));
   await review.getByRole('checkbox').check();await review.getByRole('button',{name:'应用操作（演示）',exact:true}).click();await p.getByRole('button',{name:'存储池与卷',exact:true}).click();await p.waitForFunction(()=>document.querySelectorAll('[data-review-volume]').length===3);
   check('old bindings untouched',await p.locator('[data-review-volume=docker]').innerText()===originalDocker&&await p.locator('[data-review-volume=management]').innerText()===originalHost);
   const row=p.locator('[data-review-volume]').filter({hasText:'我的空间'});check('generic record not application readiness',(await row.innerText()).includes('待后端接入')&&!(await row.innerText()).includes('未接入应用'));
   await row.locator('.spr-name-button').click();check('unmounted storage does not promote application writes',await d().locator('[data-use-suggestion]').count()===0&&(await d().locator('[data-volume-uses]').innerText()).includes('先完成文件系统创建与挂载'));
   check('not forced to bind an app',!(await d().innerText()).includes('尚未接入应用')&&await d().getByRole('button',{name:'挂载待后端接入',exact:true}).isDisabled());await shot('new-generic-volume');await d().getByRole('button',{name:'关闭池与卷详情',exact:true}).click();await row.locator('.spr-menu>summary').click();await row.getByRole('button',{name:'使用说明',exact:true}).click();check('generic usage explanation does not require application handoff',(await d().innerText()).includes('挂载后即可保存文件')&&await d().getByRole('button',{name:'查看应用接入与挂载检查',exact:true}).count()===0);
  });

  await step('optional-consumers',async()=>{
   await go('&pool-scene=usage-ready');await p.locator('[data-review-volume=usage-files] .spr-name-button').click();check('two optional uses of same filesystem',await d().locator('[data-use-suggestion]').count()===2&&(await d().innerText()).includes('后续使用'));
   check('fixture mounting is explicitly an example',(await d().innerText()).includes('接入后场景示例')&&(await d().innerText()).includes('/mnt/volume-example'));
   check('Docker integration blocked with reason',await d().getByRole('button',{name:'迁移 Docker',exact:true}).isDisabled()&&(await d().locator('[data-use-suggestion=docker]').innerText()).includes('待后端支持'));
   check('sandbox creation blocked instead of destructive legacy flow',await d().getByRole('button',{name:'创建沙箱',exact:true}).isDisabled()&&(await d().locator('[data-use-suggestion=sandbox]').innerText()).includes('不会调用原有清空硬盘'));
   await d().locator('[data-volume-uses]').scrollIntoViewIfNeeded();await shot('optional-uses');await d().getByRole('button',{name:'关闭池与卷详情',exact:true}).click();check('suggestions do not create pending tasks',await p.locator('.sw-pending').count()===0&&await p.evaluate(()=>document.body.style.overflow!=='hidden'));
   for(const [scene,ids,fragment]of [
    ['usage-complete',[],''],['usage-docker-done',['sandbox'],''],['usage-sandbox-done',['docker'],''],
    ['usage-unmounted',[],'先完成文件系统创建与挂载'],['usage-unknown',[],'尚未核实'],['usage-missing',[],'未安装'],['usage-error',[],'读取失败'],['usage-checking',[],'正在检查'],['usage-unsupported',[],'不支持'],['usage-readonly',[],'只读'],['usage-untrusted',[],'身份尚未核实']]){
    await go('&pool-scene='+scene);await p.locator('[data-review-volume=usage-files] .spr-name-button').click();const actual=await d().locator('[data-use-suggestion]').evaluateAll(ns=>ns.map(n=>n.dataset.useSuggestion));check(scene+' independent recommendation eligibility',JSON.stringify(actual)===JSON.stringify(ids));
    if(fragment)check(scene+' clear state instead of false recommendation',(await d().innerText()).includes(fragment));if(scene==='usage-complete')check('configured applications have no repeated suggestions',await d().locator('[data-volume-uses]').count()===0);
    if(['usage-unknown','usage-readonly'].includes(scene))await shot(scene);
   }
  });

  await step('capabilities-and-owner-regression',async()=>{
   for(const state of ['no-lvm','no-thin','no-ext4','unknown','forbidden']){await go('&capability='+state);check(state+' blocks new allocation',await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).isDisabled())}
   await go('&pool-scene=usage-ready&capability=forbidden');await p.locator('[data-review-volume=usage-files] .spr-name-button').click();check('read-only account not invited to app writes',await d().locator('[data-use-suggestion]').count()===0);
   await go();await p.locator('[data-review-volume=management] .spr-name-button').click();await d().getByRole('button',{name:'进入 LightHost 存储设置',exact:true}).click();const care=p.locator('.sc-drawer:visible');check('existing LightHost context preserved',(await care.innerText()).includes('待核对资源：LightHost 管理数据'));await care.locator(':scope > footer').getByRole('button',{name:'返回',exact:true}).click();check('owner return restores volume detail',await d().isVisible()&&await p.evaluate(()=>document.body.style.overflow==='hidden'));
   await d().getByRole('button',{name:'关闭池与卷详情',exact:true}).click();await p.locator('.spr-pool-picker').getByRole('button',{name:/LightHost 主机存储/}).click();check('Incus ownership still isolated',await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).count()===0);
  });
  await c.close();
 }}finally{await browser.close();report.status=report.failures.length||report.errors.length||report.network.length?'failed':'passed-design-only';fs.writeFileSync(dir+'/review.json',JSON.stringify(report,null,2))}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,failures:report.failures,errors:report.errors,network:report.network}));if(report.status!=='passed-design-only')process.exitCode=1;
})().catch(e=>{console.error(e);process.exitCode=1});
