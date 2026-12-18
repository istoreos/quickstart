// Design-only acceptance: all storage operations stay in memory; CGI is blocked.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('fs'),assert=require('node:assert/strict');
const dir=process.env.OUTPUT_DIR||__dirname+'/round-1';fs.mkdirSync(dir,{recursive:true});
const report={checks:[],failures:[],errors:[],network:[],screens:[]};
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?780:900},locale:'zh-CN'});
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   await context.route('**/*',q=>{const u=new URL(q.request().url());if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){report.network.push(u.origin+u.pathname);return q.abort()}return q.continue()});
   const p=await context.newPage();p.setDefaultTimeout(6000);p.on('pageerror',e=>report.errors.push(tag+' '+e.message));
   const d=()=>p.locator('[data-pool-review-detail]'),form=()=>d().locator('#storage-create-volume'),foot=()=>d().locator(':scope > footer');
   const check=(name,value)=>{assert.ok(value,name);report.checks.push(tag+' '+name)};
   const go=async(q='')=>{await p.goto('http://127.0.0.1:5180/storage?review=pools&tab=pools&presentation=1&pool=apps&identity-scene=a&theme='+theme+q,{waitUntil:'networkidle'});await p.evaluate(()=>document.fonts.ready)};
   const open=async()=>{await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).click();await form().waitFor()};
   const category=async(v)=>form().getByRole('radio',{name:v==='files'?/^文件存储/:/^应用数据/}).check();
   const application=async()=>{await category('application')};
   const shot=async(name)=>{const file=name+'-'+tag+'.png';await p.screenshot({path:dir+'/'+file,animations:'disabled'});report.screens.push(file);check(name+' single dialog',await p.getByRole('dialog').count()===1);check(name+' no horizontal overflow',await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));check(name+' fixed footer fits',await foot().evaluate(n=>{const r=n.getBoundingClientRect();return r.top>=0&&r.bottom<=innerHeight+1}));check(name+' drawer fits',await d().evaluate(n=>n.scrollWidth<=n.clientWidth+1))};
   const step=async(name,fn)=>{try{await fn()}catch(e){report.failures.push({tag,name,error:e.message});await p.screenshot({path:dir+'/failure-'+name+'-'+tag+'.png'}).catch(()=>{});fs.writeFileSync(dir+'/failure-'+name+'-'+tag+'.txt',await p.locator('body').innerText().catch(()=>''))}};

   await step('form-and-capacity',async()=>{
    await go();const poolText=await p.locator('[data-pool-review]').innerText();
    check('pool naming and system LVM ownership',poolText.includes('文件与应用存储')&&poolText.includes('系统管理 · LVM')&&!poolText.includes('系统应用存储'));
    check('existing data-root and management data labels',poolText.includes('Docker 数据目录')&&poolText.includes('LightHost 管理数据')&&!poolText.includes('Docker 数据卷'));
    await open();check('two purpose categories and file default',await form().getByRole('radio').count()===2&&await form().getByRole('radio',{name:/^文件存储/}).isChecked());
    check('no application choices in default flow',await form().getByLabel('应用',{exact:true}).count()===0&&!(await form().innerText()).includes('Docker'));
    check('file backend and EXT4 are explicit', (await form().getByRole('status').innerText()).includes('待后端接入')&&(await form().locator('.spr-create-filesystem').innerText()).includes('EXT4'));
    check('one fixed action bar',await foot().getByRole('button').count()===2&&await form().getByRole('button',{name:/取消|加入待执行/}).count()===0);
    check('optional display name not a mount path',await form().getByLabel('卷名称',{exact:true}).getAttribute('placeholder')==='文件存储'&&(await form().innerText()).includes('不改变挂载目录'));
    check('default precision folded',await form().locator('.spr-create-precise').getAttribute('open')===null);
    await shot('file-default');
    const slider=form().getByRole('slider',{name:'卷容量',exact:true});check('default 4 of 20 GiB',await slider.inputValue()==='4096'&&await slider.getAttribute('max')==='20480');
    await form().getByRole('button',{name:'一半',exact:true}).click();check('half capacity',await slider.inputValue()==='10240');await form().getByRole('button',{name:'使用全部',exact:true}).click();check('all capacity',await slider.inputValue()==='20480');
    await slider.focus();await slider.press('Home');await slider.press('ArrowRight');check('16 MiB minimum and keyboard alternative',await slider.inputValue()==='17');
    await form().getByText('精确容量与说明',{exact:true}).click();await form().getByLabel('容量单位',{exact:true}).selectOption('MiB');await form().getByLabel('卷精确容量',{exact:true}).fill('8');check('minimum blocks',await foot().getByRole('button',{name:'加入待执行',exact:true}).isDisabled());
    await form().getByLabel('卷精确容量',{exact:true}).fill('22000');check('overbudget blocks',await foot().getByRole('button',{name:'加入待执行',exact:true}).isDisabled());await form().getByLabel('卷精确容量',{exact:true}).fill('4096');check('valid capacity recovers',await foot().getByRole('button',{name:'加入待执行',exact:true}).isEnabled());
    await form().getByLabel('卷名称',{exact:true}).fill('我的文件');await application();
    check('LightHost not offered in generic creation',!(await form().innerText()).includes('LightHost')&&await form().getByLabel('应用',{exact:true}).count()===0);
    check('category change keeps size and name',await form().getByLabel('卷名称',{exact:true}).inputValue()==='我的文件'&&await slider.inputValue()==='4096');await shot('docker-with-name');
    await category('files');check('switching back hides application without dropping input',await form().getByLabel('应用',{exact:true}).count()===0&&await form().getByLabel('卷名称',{exact:true}).inputValue()==='我的文件');
    await foot().getByRole('button',{name:'返回存储池',exact:true}).click();check('cancel no plan and no creation',await p.locator('.sw-pending').count()===0&&await p.locator('[data-review-volume]').count()===2);check('cancel releases lock and restores trigger focus',await p.evaluate(()=>document.body.style.overflow!=='hidden')&&await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).evaluate(n=>n===document.activeElement));
   });

   for(const [kind,label]of [['文件卷（LVM）','文件存储'],['Docker 数据卷','Docker 数据目录']])await step('apply-'+label,async()=>{
    await go();await open();if(kind!=='文件卷（LVM）')await application(kind);
    if(kind==='Docker 数据卷'){check('Docker data-root distinct from named volume',(await form().innerText()).includes('不是单个容器的 Docker volume'));await shot('docker-application')}
    const name='我的'+label;await form().getByLabel('卷名称',{exact:true}).fill(name);await foot().getByRole('button',{name:'加入待执行',exact:true}).click();
    check(label+' only queues',await p.locator('.sw-pending').count()===1&&await p.locator('[data-review-volume]').count()===2);
    await p.getByRole('button',{name:'检查并应用',exact:true}).click();const review=p.locator('.sw-dialog');const text=await review.innerText();
    check(label+' review preserves source name capacity purpose',text.includes('文件与应用存储')&&text.includes(name)&&text.includes('4 GiB')&&text.includes(label));
    check(label+' review uses display labels',!text.includes('Docker 数据卷')&&!text.includes('LightHost 管理卷'));
    if(kind==='文件卷（LVM）')check('file pending backend in final review',text.includes('待接入'));
    await review.getByRole('checkbox').check();await review.getByRole('button',{name:'应用操作（演示）',exact:true}).click();await p.getByRole('button',{name:'存储池与卷',exact:true}).click();await p.waitForFunction(()=>document.querySelectorAll('[data-review-volume]').length===3);
    const row=p.locator('[data-review-volume]').filter({hasText:name});check(label+' correct created display name',await row.count()===1);
    check(label+' remains unconnected or prototype',kind==='文件卷（LVM）'?(await row.innerText()).includes('待后端接入'):(await row.innerText()).includes('未接入应用'));
    await row.getByRole('button',{name,exact:true}).click();check(label+' shows purpose and filesystem separately',(await d().locator('.spr-facts').innerText()).includes('用途')&&(await d().locator('.spr-facts').innerText()).includes('EXT4'));
    if(kind==='文件卷（LVM）'){check('file mount stays blocked',await d().getByRole('button',{name:'挂载待后端接入',exact:true}).isDisabled());await shot('file-result')}
    else{await d().getByRole('button',{name:'查看接入条件',exact:true}).click();check(label+' handoff is separate',(await d().innerText()).includes('不会自动切换应用'));check(label+' recovery coverage is explicit',(await d().innerText()).includes(kind==='Docker 数据卷'?'外部绑定目录':'不包含独立主机池'))}
   });

   await step('ownership-and-capabilities',async()=>{
    await go('&capability=no-lighthost');await open();await category('application');check('LightHost creation omitted when absent',!(await form().innerText()).includes('LightHost')&&await form().getByLabel('应用',{exact:true}).count()===0);check('Docker independently allowed',await foot().getByRole('button',{name:'加入待执行',exact:true}).isEnabled());await shot('without-lighthost');
    await d().getByRole('button',{name:'关闭池与卷详情',exact:true}).click();check('existing LightHost management record preserved',await p.locator('[data-review-volume="management"]').count()===1);
    await p.locator('.spr-pool-picker').getByRole('button',{name:/LightHost 主机存储/}).click();check('Incus pool has no generic create',await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).count()===0&&await p.locator('.spr-header-actions').getByRole('button',{name:'在 LightHost 中管理',exact:true}).count()===1);check('Incus rows no generic resize',await p.locator('[data-review-volume]').getByRole('button',{name:'扩容',exact:true}).count()===0);
    await p.locator('.spr-header-actions').getByRole('button',{name:'在 LightHost 中管理',exact:true}).click();check('absent owner blocks handoff but preserves record',await d().getByRole('button',{name:'进入 LightHost 管理',exact:true}).isDisabled()&&(await d().innerText()).includes('保留此资源'));
    for(const query of ['capability=no-lvm','capability=no-thin','capability=no-ext4','capability=unknown','capability=forbidden','pool-scene=limited','pool-scene=tight','pool-scene=readonly']){await go('&'+query);check(query+' safely blocks creation',await p.locator('.spr-header-actions').getByRole('button',{name:'创建卷',exact:true}).isDisabled())}
   });

   const care=()=>p.locator('.sc-drawer:visible');
   const careShot=async(name)=>{const file=name+'-'+tag+'.png';await p.screenshot({path:dir+'/'+file,animations:'disabled'});report.screens.push(file);check(name+' one active dialog',await p.getByRole('dialog').count()===1);check(name+' no overflow',await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));check(name+' footer visible',await care().locator(':scope > footer').evaluate(n=>n.getBoundingClientRect().bottom<=innerHeight+1))};
   const owner=async(q='')=>{await go('&business=host&business-case=host-setup'+q);await care().getByRole('button',{name:'选择存储位置',exact:true}).waitFor()};
   await step('existing-management-record',async()=>{
    await go();const row=p.locator('[data-review-volume="management"]');check('existing management UUID-like id and owner state retained',(await row.innerText()).includes('LightHost 引用'));
    await row.locator('.spr-name-button').click();await d().locator('.spr-inline-more>summary').click();check('referenced management volume cannot be deleted',await d().getByRole('button',{name:'删除卷',exact:true}).isDisabled());
    await d().getByRole('button',{name:'进入 LightHost 存储设置',exact:true}).click();await care().waitFor();check('owner settings keeps source context',(await care().innerText()).includes('待核对资源：LightHost 管理数据'));
    check('active storage is not reinitialized',await care().getByRole('button',{name:'选择存储位置',exact:true}).count()===0&&await care().getByRole('button',{name:'更换存储位置 · 待迁移流程接入',exact:true}).isDisabled());await careShot('existing-owner-settings');
    await care().locator(':scope > footer').getByRole('button',{name:'返回',exact:true}).click();check('return restores original volume drawer and lock',await d().isVisible()&&await p.evaluate(()=>document.body.style.overflow==='hidden'));
    await d().getByRole('button',{name:'关闭池与卷详情',exact:true}).click();check('final close restores scroll and management record',await p.evaluate(()=>document.body.style.overflow!=='hidden')&&await p.locator('[data-review-volume="management"]').count()===1);
    await go('&capability=no-lighthost');await p.locator('[data-review-volume="management"] .spr-name-button').click();check('absent LightHost keeps record but blocks reception',await d().getByRole('button',{name:'进入 LightHost 存储设置',exact:true}).isDisabled()&&(await d().innerText()).includes('已有管理卷与引用保留'));
   });
   await step('initial-location-success-and-return',async()=>{
    await owner('&runtime=ready');check('owner module context',(await care().innerText()).includes('LightHost · 存储设置'));await care().getByRole('button',{name:'选择存储位置',exact:true}).click();
    const target=care().getByLabel('应用存储演示目标',{exact:true}),location=care().getByLabel('应用目标目录',{exact:true});check('existing EXT4 recommended by default',await target.inputValue()==='sdb1'&&await location.inputValue()==='/mnt/photos/lighthost');
    check('no imaginary LV mount or Incus target',await target.locator('option').count()===2&&!(await target.innerText()).includes('/mnt/management')&&!(await target.innerText()).includes('LVM'));
    await location.fill('/mnt/photos/lighthost-custom');await care().getByRole('button',{name:'核对操作',exact:true}).click();check('review shows preservation and no instance migration',(await care().innerText()).includes('不迁移已有主机')&&(await care().innerText()).includes('/mnt/photos/lighthost-custom'));
    await care().locator(':scope > footer').getByRole('button',{name:'返回',exact:true}).click();check('footer back returns to editable form with chosen path',await location.inputValue()==='/mnt/photos/lighthost-custom');
    await care().getByRole('button',{name:'核对操作',exact:true}).click();await care().getByLabel('业务操作确认内容',{exact:true}).fill('确认存储位置');await care().getByRole('checkbox').check();await careShot('owner-location-review');
    await care().getByRole('button',{name:'确认执行（演示）',exact:true}).click();check('only memory setup completes',(await care().innerText()).includes('只更新本次内存示例'));check('directory setup creates no new LV',await p.locator('[data-review-volume]').count()===2);
    await care().getByRole('button',{name:'返回',exact:true}).first().click();check('new configured directory preserved',(await care().innerText()).includes('/mnt/photos/lighthost-custom'));check('existing Incus pool not replaced',await care().getByRole('button',{name:'已有主机池 · 等待模块核对',exact:true}).isDisabled());
   });
   await step('missing-runtime-and-no-location',async()=>{
    await owner();await care().getByRole('button',{name:'选择存储位置',exact:true}).click();check('missing runtime blocks review',await care().getByRole('button',{name:'核对操作',exact:true}).isDisabled());await careShot('runtime-missing');
    await care().getByRole('button',{name:'查看配套运行时安装入口',exact:true}).click();check('runtime delegated to install module',(await care().innerText()).includes('LightHost 配套运行时安装'));
    await care().locator(':scope > footer').getByRole('button',{name:'返回',exact:true}).click();check('installation handoff preserves directory without inventing installed state',await care().getByLabel('应用目标目录',{exact:true}).inputValue()==='/mnt/photos/lighthost'&&await care().getByRole('button',{name:'核对操作',exact:true}).isDisabled());
    await go('&business=host&business-case=host-no-directory&runtime=ready');await care().getByRole('button',{name:'选择存储位置',exact:true}).click();check('no eligible directory blocks setup',await care().getByLabel('应用存储演示目标',{exact:true}).inputValue()===''&&await care().getByRole('button',{name:'核对操作',exact:true}).isDisabled());await careShot('no-eligible-directory');
    await care().getByRole('button',{name:'前往磁盘管理准备空间',exact:true}).click();check('prepare space enters advanced disk workspace',await p.locator('[data-storage-workbench]').isVisible()&&await care().count()===0&&await p.locator('[data-storage-disk]').count()>0);
    await go('&business=host&business-case=host-invalid');check('invalid registration not overwritten',(await care().innerText()).includes('原登记已失效')&&await care().getByRole('button',{name:'选择存储位置',exact:true}).count()===0);
    await go('&business=host&business-case=host-interrupted');check('interrupted task remains explicit',await care().getByRole('button',{name:'核对并继续原交接',exact:true}).count()===1&&(await care().innerText()).includes('原交接未完成'));
   });
   await context.close();
  }
  report.status=report.failures.length||report.errors.length||report.network.length?'failed':'passed-design-only';
 }finally{await browser.close();fs.writeFileSync(dir+'/review.json',JSON.stringify(report,null,2))}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,failures:report.failures,errors:report.errors,network:report.network}));if(report.status!=='passed-design-only')process.exitCode=1;
})().catch(e=>{console.error(e);process.exitCode=1});
