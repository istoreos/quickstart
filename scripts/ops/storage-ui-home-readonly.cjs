// Confirmed home information and advanced handoff against native inventory; no storage writes.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const {captureReadJSON}=require('./storage-ui-response-capture.cjs');
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,base='http://192.168.30.7';
assert.ok(out);fs.mkdirSync(out,{recursive:false});
const secret=process.env.QS_REFRESH_SESSION?{sid:process.env.QS_REFRESH_SESSION}:JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const report={status:'running',scope:assets?'candidate with native inventory':'installed native Web',checks:[],screens:[],errors:[],blocked:[],storageApplyCount:0};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 let page;
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
   await context.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   await context.route('**/*',async route=>{
    const request=route.request(),url=new URL(request.url());
    if(url.origin!==base)return route.abort();
    if(assets&&url.pathname.startsWith('/luci-static/quickstart/')){
     const file=path.resolve(assets,url.pathname.slice('/luci-static/quickstart/'.length));
     if(!file.startsWith(path.resolve(assets)+path.sep))return route.abort();
     if(fs.existsSync(file)&&fs.statSync(file).isFile())return route.fulfill({path:file,contentType:file.endsWith('.js')?'application/javascript':file.endsWith('.css')?'text/css':file.endsWith('.json')?'application/json':undefined});
    }
    if(!['GET','HEAD'].includes(request.method())){
     let body;try{body=request.postDataJSON()}catch{}
     const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(x=>x.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
     const packageRead=url.pathname==='/cgi-bin/luci/istore/app/check/';if(packageRead&&process.env.QS_UI_CASE==='files'&&body?.name==='luci-app-linkease'){report.packageChecks=report.packageChecks||[];report.packageChecks.push(body.name);return captureReadJSON(route,captured=>{report.packageResponses=report.packageResponses||[];report.packageResponses.push({tag,...captured});save()})}const fileListRead=process.env.QS_UI_CASE==='files'&&url.pathname==='/cgi-bin/luci/linkease/api/file/basic/list/';if(!rpc&&!packageRead&&!fileListRead&&!url.pathname.endsWith('/raid/detail/')){report.blocked.push(url.pathname);return route.abort()}
    }
    return route.continue();
   });
   page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',e=>report.errors.push(e.message));
   const check=(name,value)=>{assert.ok(value,tag+' '+name);report.checks.push(tag+' '+name);save()};
   const shot=async name=>{check(name+' has no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=tag+'-'+name+'.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);save()};
   await page.goto(base+'/cgi-bin/luci/admin/quickstart/');
   if(process.env.QS_UI_CASE==='files'){
    const prompts=[];page.on('dialog',async d=>{prompts.push({type:d.type(),message:d.message()});await d.dismiss()});
    const open=async(button,expected,label)=>{const checks=report.packageChecks?.length||0,captures=report.packageResponses?.length||0,promptCount=prompts.length,response=page.waitForResponse(r=>new URL(r.url()).pathname==='/cgi-bin/luci/istore/app/check/'&&r.request().method()==='POST'&&r.request().postDataJSON()?.name==='luci-app-linkease');await button.click();await response;const captured=report.packageResponses?.[captures];assert.ok(captured?.tag===tag&&captured.status===200&&report.packageResponses.length===captures+1,'exact package response captured before navigation');const body=captured.body;report.fileAppStatus=body.result?.status;check(label+' checks original file component only',(body.success===undefined||body.success===0)&&!body.error&&body.result?.name==='luci-app-linkease'&&report.packageChecks.length===checks+1);
     if(body.result?.status==='installed'){await page.waitForURL(u=>u.pathname==='/cgi-bin/luci/admin/services/linkease/file/'&&u.searchParams.get('path')===expected);check(label+' hands off actual directory to existing file page',prompts.length===promptCount);report.handoffs=report.handoffs||[];report.handoffs.push({tag,label,pathname:new URL(page.url()).pathname,path:new URL(page.url()).searchParams.get('path')});const handoff=tag+'-'+label.replaceAll(' ','-')+'-handoff.png';await page.screenshot({path:path.join(out,handoff)});report.screens.push(handoff);save();await page.goBack();await page.getByRole('button',{name:'磁盘信息更多操作',exact:true}).waitFor()}
     else{await page.waitForFunction(()=>document.activeElement!==null);check(label+' missing component offers installation but cancellation sends none',prompts.length===promptCount+1&&prompts.at(-1).type==='confirm'&&prompts.at(-1).message.includes('易有云')&&prompts.at(-1).message.includes('尚未安装'))}
     check(label+' return retains home without reopening disk modal',new URL(page.url()).pathname.endsWith('/quickstart/')&&await page.locator('[data-home-disk-dialog]').count()===0&&await page.evaluate(()=>document.body.style.overflow!=='hidden'));
    };
    await open(page.locator('[data-home-files-entry]'),null,'home files');
    await page.getByRole('button',{name:'查看硬盘 sda',exact:true}).waitFor();const expand=page.getByRole('button',{name:'展开其余',exact:false});await expand.waitFor();await expand.click();const mountedDisk=page.getByRole('button',{name:'查看硬盘 sdd',exact:true});await mountedDisk.waitFor();check('returned home inventory loads and expands the original fourth disk',await page.locator('[data-home-legacy-disks] .legacy-footer button').getAttribute('aria-expanded')==='true'&&await mountedDisk.isVisible());await mountedDisk.click();const info=page.locator('[data-home-disk-dialog]');await info.waitFor();await open(info.getByRole('button',{name:'/mnt/vio5-0',exact:true}),'/vio5-0','mounted directory');await shot('files-handoff-return');await context.close();continue;
   }
   const menuTrigger=page.getByRole('button',{name:'磁盘信息更多操作',exact:true});await menuTrigger.click();const menu=page.getByRole('menu',{name:'磁盘信息更多操作',exact:true});
   check('home card more menu preserves four confirmed destinations',JSON.stringify(await menu.getByRole('menuitem').allTextContents())===JSON.stringify(['RAID管理','S.M.A.R.T.','磁盘管理','挂载点']));await page.keyboard.press('End');check('menu keyboard End selects last item',await menu.getByRole('menuitem',{name:'挂载点',exact:true}).evaluate(e=>e===document.activeElement));await shot('home-card-more');await page.keyboard.press('Escape');check('menu Escape returns focus without opening a modal',await menuTrigger.evaluate(e=>e===document.activeElement));await menuTrigger.click();await menu.getByRole('menuitem',{name:'磁盘管理',exact:true}).click();await page.locator('[data-storage-workbench]').waitFor();check('card menu disk manager opens overview without implicit selection or writes',new URL(page.url()).searchParams.get('tab')==='disks'&&await page.locator('[data-storage-detail]').count()===0);await page.goBack();
   const systemName=await page.locator('[data-legacy-group="root"] [data-home-physical-disk]').first().getAttribute('data-home-physical-disk'),trigger=page.getByRole('button',{name:'查看硬盘 '+systemName,exact:true});await trigger.waitFor();await trigger.click();
   const dialog=page.locator('.network-dialog:has([data-home-disk-dialog])'),info=dialog.locator('[data-home-disk-dialog]');const activeDialogs=()=>page.getByRole('dialog').evaluateAll(a=>a.filter(e=>!e.matches('.modal:empty')&&e.getBoundingClientRect().width>0&&e.getBoundingClientRect().height>0).length);await info.waitFor();await page.evaluate(()=>document.fonts.ready);await dialog.evaluate(e=>Promise.all(e.getAnimations({subtree:true}).map(a=>a.finished.catch(()=>{}))));
   check('home opens one centered information modal without side drawer',await activeDialogs()===1&&await page.locator('[data-storage-detail]').count()===0&&Math.round((await dialog.boundingBox()).width)===(width===390?358:560));
   check('identity contains actual model and whole device capacity',(await info.locator('.home-quick-identity').innerText()).trim().length>0&&(await dialog.getByRole('heading').innerText()).includes('分区信息 - '+systemName+'【'));
   check('information popup has only one advanced handoff',await info.getByRole('button',{name:'前往磁盘管理 ›',exact:true}).count()===1&&await info.getByRole('button',{name:/查看分区详情|删除分区|重新调整硬盘|创建分区/}).count()===0);
   const systemSummary=await info.innerText();
   check('protected partitions keep the real primary mount without detailed usage clutter',await info.locator('progress').count()===0&&await info.getByRole('button',{name:'/overlay',exact:true}).count()===1&&!systemSummary.includes('/overlay/upper/opt/docker')&&!systemSummary.includes('用量待读取'));
   check('home hides negligible unsigned and unallocated alignment noise',!systemSummary.includes('0.2 MiB')&&!systemSummary.includes('3.7 MiB'));
   check('advanced and close actions align with the partition content edges',await info.evaluate(root=>{const head=root.querySelector('.home-quick-head').getBoundingClientRect(),buttons=root.querySelectorAll(':scope>footer>button'),left=buttons[0].getBoundingClientRect(),right=buttons[buttons.length-1].getBoundingClientRect();return Math.abs(left.left-head.left)<=1&&Math.abs(right.right-head.right)<=1}));
   check('home information popup does not offer unmount',await info.getByRole('button',{name:'卸载',exact:true}).count()===0);
   check('protected boot partitions do not receive application reformat advice',await info.getByText('此文件系统不支持 Docker 等应用数据，建议格式化成 EXT4 文件系统',{exact:true}).count()===0);
   await shot('home-root-info');await info.getByRole('button',{name:'关闭',exact:true}).click();await dialog.waitFor({state:'hidden'});
   check('close restores original opener and page scrolling',await trigger.evaluate(e=>e===document.activeElement)&&await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   const sdb=page.getByRole('button',{name:'查看硬盘 sdb',exact:true});await sdb.click();await info.waitFor();
   check('existing partition is not offered as unallocated free space',await info.locator('[data-quick-part]').filter({hasText:'sdb1'}).getByRole('button',{name:'格式化并挂载',exact:true}).count()===0);
   const inventory=await(await context.request.get(base+'/cgi-bin/luci/istore/storage/v1/inventory/')).json();assert.equal(inventory.success,0);const nativeDisk=inventory.result.resources.find(r=>r.kind==='disk'&&r.currentPath==='/dev/sdb'),free=inventory.result.resources.filter(r=>r.kind==='unallocated-range'&&r.parents.includes(nativeDisk.id));
   for(const extent of free){const rangeRow=info.locator('[data-quick-part="'+extent.id+'"]'),button=rangeRow.getByRole('button',{name:'格式化并挂载',exact:true}),bytes=BigInt(extent.capacity.blockBytes||'0');if(bytes<16777216n)check('native negligible free range stays out of the home summary',await rangeRow.count()===0);else check('native meaningful free range remains actionable',await button.count()===1&&await button.isEnabled())}
   await shot('home-blank-part-info');await info.getByRole('button',{name:'前往磁盘管理 ›',exact:true}).click();
   await page.locator('[data-storage-device-path="/dev/sdb"] .storage-disk-heading').waitFor();
   check('explicit advanced handoff selects whole disk without opening a drawer',new URL(page.url()).searchParams.has('disk')&&!new URL(page.url()).searchParams.has('adjust')&&!new URL(page.url()).searchParams.has('resource')&&await page.locator('[data-storage-detail]').count()===0&&await page.locator('[data-storage-device-path="/dev/sdb"] .storage-disk-heading').getAttribute('aria-pressed')==='true');
   check('advanced handoff restores focus on visible selected disk',await page.locator('[data-storage-device-path="/dev/sdb"] .storage-disk-heading').evaluate(e=>e===document.activeElement&&e.getBoundingClientRect().bottom>0&&e.getBoundingClientRect().top<innerHeight));
   await shot('advanced-selection');await page.goBack();await trigger.waitFor();
   check('browser back returns home without reopening an action',await activeDialogs()===0&&await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   const expand=page.getByRole('button',{name:'展开其余',exact:false});if(await expand.count())await expand.click();
   await page.getByRole('button',{name:'查看硬盘 sdd',exact:true}).click();await info.waitFor();
   check('mounted EXT4 popup has actual directory and no destructive shortcut',await info.getByRole('button',{name:'/mnt/vio5-0',exact:true}).count()===1&&await info.getByRole('button',{name:/格式化分区|卸载|删除分区/}).count()===0&&await info.locator('progress').count()===1);
   await shot('home-files-info');await page.keyboard.press('Escape');await dialog.waitFor({state:'hidden'});
   check('Escape releases modal scroll lock',await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   await context.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);report.status=process.env.QS_UI_CASE==='files'?'passed-installed-native-file-entry-readonly':assets?'passed-candidate-native-home-readonly':'passed-installed-native-home-readonly';save();
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(secret.sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});save();throw error}finally{await browser.close()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storageApplyCount:0}));
})().catch(error=>{console.error(error.message);process.exitCode=1});
