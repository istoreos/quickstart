// Read-only UI comparison. Sessions supplied by storage-refresh-live.py; never persist them.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const out=process.env.QS_AUDIT_OUT,live='http://192.168.30.7',design=process.env.QS_DESIGN_BASE||'http://127.0.0.1:11000';
const report={at:new Date().toISOString(),status:'running',pages:[],details:[],errors:[],blockedWrites:[],allowedReadPosts:[],httpFailures:[],requests:[]};
const safeError=e=>String(e.stack||e).replaceAll(process.env.QS_REFRESH_SESSION||'\0','[redacted]');
const route=(tab,extra='')=>live+'/cgi-bin/luci/admin/quickstart/storage?tab='+tab+extra;
async function ready(p,tab){
 await p.waitForFunction(()=>document.querySelector('.storage-updated')?.textContent.startsWith('更新于')&&document.querySelector('[data-storage-refresh]')?.getAttribute('aria-busy')==='false');
 await p.locator({disks:'.storage-disk-heading',pools:'[data-storage-pools]',raid:'[data-storage-raid]',jobs:'#storage-tasks-title'}[tab]).first().waitFor();
	 if(tab==='jobs')await p.waitForFunction(()=>{const button=Array.from(document.querySelectorAll('button')).find(node=>node.textContent?.trim()==='刷新任务');return button&&!button.hasAttribute('disabled')});
}
async function record(p,environment,width,name,root='[data-storage-workbench]',detail=false){
 const value=await (typeof root==='string'?p.locator(root):root).first().evaluate(el=>{
  const visible=e=>e.checkVisibility()&&!e.closest('details:not([open]) :not(summary):not(summary *)');
  const rect=el.getBoundingClientRect(),buttons=Array.from(el.querySelectorAll('button,a,summary')).filter(visible);
  return {height:Math.round(rect.height),scrollHeight:el.scrollHeight,text:el.innerText,headings:Array.from(el.querySelectorAll('h1,h2,h3,h4')).filter(visible).map(e=>e.innerText),controls:buttons.map(e=>({text:e.innerText||e.getAttribute('aria-label'),tag:e.tagName,disabled:!!e.disabled,y:Math.round(e.getBoundingClientRect().y)})),overflow:document.documentElement.scrollWidth>innerWidth};
 });
 report[detail?'details':'pages'].push({environment,width,name,...value});
 await p.screenshot({path:out+'/'+environment+'-'+name+'-'+width+'.png'});
}
async function close(p){const target=p.locator('[role="dialog"]:visible').last();if(!await target.count())return;const button=target.getByRole('button',{name:/关闭/}).last();if(await button.count())await button.click();else await p.keyboard.press('Escape');await target.waitFor({state:'hidden'}).catch(()=>{});}
(async()=>{
 assert.ok(out&&process.env.QS_REFRESH_SESSION);fs.mkdirSync(out,{recursive:true});
 report.liveVersion=execFileSync('ssh',['-o','BatchMode=yes','-o','ConnectTimeout=8','root@192.168.30.7','/usr/sbin/quickstart version --more'],{encoding:'utf8',timeout:20000}).trim();
 report.designCommit=execFileSync('git',['rev-parse','HEAD'],{encoding:'utf8'}).trim();
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 try{
  const c=await browser.newContext({locale:'zh-CN'});await c.addCookies([{name:'sysauth_http',value:process.env.QS_REFRESH_SESSION,url:live}]);
  await c.addInitScript(()=>localStorage.setItem('quickstart.theme.preference','light'));
  await c.route('**/*',r=>{
   const q=r.request(),u=new URL(q.url());
   if(u.origin===live&&q.method()!=='GET'){
    // LuCI read-only RPCs and the unchanged legacy RAID detail protocol use POST.
    // Whitelist only their query semantics. Never log RPC params/session material.
    let calls=[];try{calls=[].concat(JSON.parse(q.postData()||'null')||[])}catch{}
    const readRPC=['/ubus/','/cgi-bin/luci/admin/ubus'].includes(u.pathname)&&calls.length&&calls.every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
    const readPath=['/cgi-bin/luci/istore/raid/detail/','/cgi-bin/luci/istore/app/check/'].includes(u.pathname);
    if(q.method()==='POST'&&(readRPC||readPath)){report.allowedReadPosts.push({path:u.pathname,queries:readRPC?calls.map(x=>x.method==='call'?x.params[1]+'.'+x.params[2]:'list'):[u.pathname.includes('/raid/')?'raid.detail':'app.check']});return r.continue();}
    report.blockedWrites.push({method:q.method(),path:u.pathname});return r.abort();
   }
   return r.continue();
  });
  for(const endpoint of ['inventory','attention','tasks','recovery','backups','loops']){
   const response=await c.request.get(live+'/cgi-bin/luci/istore/storage/v1/'+endpoint+'/',{timeout:60000});
   const body=await response.json();assert.equal(body.success,0,endpoint+' read');const data=body.result;
   if(endpoint==='inventory'){
    const resources=data.resources;
    report.inventory={sampledAt:data.sampledAt,readState:data.readState,resources:resources.length,kinds:Object.fromEntries([...new Set(resources.map(r=>r.kind))].map(k=>[k,resources.filter(r=>r.kind===k).length])),disks:resources.filter(r=>r.kind==='disk').map(r=>({id:r.id,path:r.currentPath,name:r.name,loop:r.details?.blockType==='loop',owner:r.owner,filesystem:r.filesystem,protected:r.protected,bytes:r.capacity.blockBytes})),capabilities:data.capabilities.map(({feature,state,message})=>({feature,state,message}))};
   }else if(endpoint==='attention')report.attention={events:data.events?.map(e=>({id:e.id,active:e.active,kind:e.kind,title:e.title,readAt:e.readAt})),deliveries:data.deliveries?.length};
   else if(endpoint==='tasks')report.tasks={count:Array.isArray(data)?data.length:data.tasks?.length};
   else if(endpoint==='recovery')report.recovery={sources:data.sources?.map(s=>({id:s.id,owner:s.owner,name:s.name})),points:data.points?.length};
   else if(endpoint==='backups')report.backups={jobs:data.state?.jobs?.length,restores:data.state?.restores?.length};
   else report.loops={items:data.items?.length};
  }
  const widths=(process.env.QS_AUDIT_WIDTHS||'1440,390').split(',').map(Number).filter(width=>width===1440||width===390);
	  const tabs=(process.env.QS_AUDIT_TABS||'disks,pools,raid,jobs').split(',').filter(tab=>['disks','pools','raid','jobs'].includes(tab));
  for(const width of widths){
	   const p=await c.newPage();p.setDefaultTimeout(20000);p.setDefaultNavigationTimeout(30000);await p.setViewportSize({width,height:width===390?844:1000});
   p.on('pageerror',e=>report.errors.push({width,message:e.message}));
   p.on('response',r=>{const u=new URL(r.url());if(r.status()>=400)report.httpFailures.push({status:r.status(),path:u.pathname});});
   p.on('request',r=>{const u=new URL(r.url());if(u.origin===live&&u.pathname.includes('/storage/'))report.requests.push({width,method:r.method(),path:u.pathname});});
	   await p.goto(live+'/cgi-bin/luci/admin/quickstart/',{waitUntil:'domcontentloaded'});await p.locator('[data-home-legacy-disks]').waitFor();await p.locator('[data-home-physical-disk]').first().waitFor();
   report.pages.push({environment:'production',width,name:'home-order',devices:await p.locator('[data-home-physical-disk]').evaluateAll(rows=>rows.map(row=>row.getAttribute('data-home-physical-disk')))});
	   for(const tab of tabs){
	    await p.goto(route(tab),{waitUntil:'domcontentloaded'});await ready(p,tab);await record(p,'production',width,tab);
    if(tab==='disks'){
     report.pages.at(-1).devices=await p.locator('[data-storage-device-path]').evaluateAll(es=>es.map(e=>e.dataset.storageDevicePath));
     report.pages.at(-1).computed=await p.locator('.storage-disk').first().evaluate(e=>{const s=getComputedStyle(e),b=e.querySelector('.storage-region'),t=e.querySelector('.storage-disk-heading strong');return {cardBackground:s.backgroundColor,fontFamily:s.fontFamily,regionBackground:b&&getComputedStyle(b).backgroundColor,titleFont:t&&getComputedStyle(t).fontSize}});
     report.assets=await p.locator('link[rel=stylesheet]').evaluateAll(es=>es.map(e=>new URL(e.href).pathname));
     await p.locator('[data-storage-device-path="/dev/sdc"] .storage-disk-heading').click();await p.locator('[data-storage-detail]').waitFor();
     await record(p,'production',width,'whole-disk-detail','[data-storage-detail]',true);
     const maintenance=p.getByRole('button',{name:'维护',exact:true});if(await maintenance.count()){await maintenance.click();await record(p,'production',width,'file-maintenance','[data-storage-detail]',true);}
     const technical=p.getByRole('button',{name:'技术信息',exact:true});if(await technical.count()){await technical.click();await record(p,'production',width,'file-technical','[data-storage-detail]',true);}
     await close(p);
     const fileRegion=p.locator('.storage-region.files').first();if(await fileRegion.count()){await fileRegion.click();await p.locator('[data-storage-detail]').waitFor();await record(p,'production',width,'file-detail','[data-storage-detail]',true);await close(p)}
     const freeRegion=p.locator('.storage-region.free').first();if(await freeRegion.count()){await freeRegion.click();await p.locator('[data-storage-detail]').waitFor();await record(p,'production',width,'unallocated-detail','[data-storage-detail]',true);await close(p)}
     const structuralRegion=p.locator('.storage-region.apps,.storage-region.hosts,.storage-region.raid').first();if(await structuralRegion.count()){await structuralRegion.click();await p.locator('[data-storage-detail]').waitFor();await record(p,'production',width,'structural-detail','[data-storage-detail]',true);await close(p)}
     await p.locator('.storage-page-more>summary').click();await record(p,'production',width,'more');
     await p.getByRole('button',{name:'能力与诊断',exact:true}).click();await p.getByRole('dialog',{name:'能力与诊断',exact:true}).waitFor();await record(p,'production',width,'diagnostics',p.getByRole('dialog',{name:'能力与诊断',exact:true}),true);await close(p);
     const alertEntry=p.locator('[data-storage-attention-summary]');if(await alertEntry.count()){
      await alertEntry.click();const alertDialog=p.getByRole('dialog',{name:/需要关注|存储提醒/});await alertDialog.waitFor();await record(p,'production',width,'alerts',alertDialog,true);
      if(await alertDialog.getByRole('button',{name:/历史/}).count()){await alertDialog.getByRole('button',{name:/历史/}).click();await record(p,'production',width,'alert-history',alertDialog,true);await alertDialog.getByRole('button',{name:'通知设置',exact:true}).click();await record(p,'production',width,'notifications',alertDialog,true)}await close(p);
     }
    }
    if(tab==='pools'){
     const group=p.locator('[data-storage-pool-row]').first();
     if(await group.count()){
      const volume=group.locator('.storage-name-button').first();if(await volume.count()){await volume.click();await p.locator('[data-storage-detail]').waitFor();await record(p,'production',width,'volume-detail','[data-storage-detail]',true);await close(p)}
      const poolMore=group.getByLabel('存储池更多操作');if(await poolMore.count()){await poolMore.click();await group.getByRole('button',{name:'容量与空间',exact:true}).click();await p.locator('[data-storage-detail]').waitFor();await record(p,'production',width,'pool-capacity','[data-storage-detail]',true);await close(p)}
     }
	     for(const entry of [{label:'LightHost 存储交接',name:'lighthost-handoff'},{label:'Docker 存储接入与迁移',name:'docker-handoff'},{label:'系统沙箱',name:'sandbox'},{label:'恢复点与备份（含离线记录）',name:'recovery-and-backup'}]){
	      // Start every auxiliary surface from a fresh route. Some flows own nested
	      // drawers, so relying on the previous Escape/close transition can leave
	      // focus inside an inactive panel and make the next menu click ambiguous.
	      await p.goto(route('pools'),{waitUntil:'domcontentloaded'});await ready(p,'pools');
	      await p.locator('.storage-page-more>summary').click();const button=p.getByRole('button',{name:entry.label,exact:true});
	      if(await button.count()){await button.click();const detail=p.locator('[role="dialog"]:visible').last();await detail.waitFor();await record(p,'production',width,entry.name,detail,true);await close(p)}else await p.keyboard.press('Escape')
     }
    }
    if(tab==='raid'){const manage=p.getByRole('button',{name:'管理阵列',exact:true}).first();if(await manage.count()){await manage.click();const detail=p.getByRole('dialog',{name:'RAID 详情',exact:true});await detail.waitFor();await record(p,'production',width,'raid-detail',detail,true);await close(p)}}
    if(tab==='jobs'){const task=p.getByText('查看执行详情',{exact:true}).first();if(await task.count()){await task.click();await record(p,'production',width,'task-expanded')}}
   }
	   for(const view of tabs.includes('disks')?['loops','inventory']:[]){
	    await p.goto(route('disks','&view='+view),{waitUntil:'domcontentloaded'});await p.getByRole('heading',{name:view==='loops'?'文件虚拟磁盘 Loop':'完整设备与结构',exact:true}).waitFor();
    await p.waitForFunction(()=>document.querySelector('.storage-updated')?.textContent.startsWith('更新于')&&document.querySelector('[data-storage-refresh]')?.getAttribute('aria-busy')==='false');
    await record(p,'production',width,view);
    if(view==='loops'){
     await p.getByRole('button',{name:'新建空白镜像',exact:true}).click();await p.getByRole('dialog',{name:'新建空白镜像',exact:true}).waitFor();await record(p,'production',width,'loop-create',p.getByRole('dialog',{name:'新建空白镜像',exact:true}),true);await close(p);
     await p.getByRole('button',{name:'关联已有镜像',exact:true}).click();await p.getByRole('dialog',{name:'关联已有镜像',exact:true}).waitFor();await record(p,'production',width,'loop-import',p.getByRole('dialog',{name:'关联已有镜像',exact:true}),true);await close(p);
    }
   }
   await p.close();
	   const d=await c.newPage();d.setDefaultTimeout(20000);d.setDefaultNavigationTimeout(30000);await d.setViewportSize({width,height:width===390?844:1000});d.on('pageerror',e=>report.errors.push({width,environment:'design',message:e.message}));
	   for(const tab of tabs){await d.goto(design+'/storage?review=original&variant=A&scene='+(['raid','jobs'].includes(tab)?'resume-task':'many')+'&presentation=1&tab='+tab,{waitUntil:'domcontentloaded'});await d.locator('[data-committed-storage]').waitFor();await record(d,'design',width,tab,'[data-committed-storage]');}
	   if(tabs.includes('disks')){await d.goto(design+'/storage?review=original&variant=A&scene=many&presentation=1',{waitUntil:'domcontentloaded'});await d.locator('[data-storage-disk="sdb"] .disk-label').click();await d.locator('[data-storage-detail]').waitFor();await record(d,'design',width,'whole-disk-detail','[data-storage-detail]',true);await close(d);
	    await d.locator('[data-storage-disk="sdb"] [data-storage-region="sdb1"]').click();await d.locator('[data-storage-detail]').waitFor();await record(d,'design',width,'file-detail','[data-storage-detail]',true);await close(d);
	    await d.locator('[data-storage-disk="sdb"] [data-storage-region="sdb-free"]').click();await d.locator('[data-storage-detail]').waitFor();await record(d,'design',width,'unallocated-detail','[data-storage-detail]',true);await close(d);}
   await d.close();
  }
  assert.deepEqual(report.blockedWrites,[]);report.status='read-only-audit-complete';
 }catch(e){report.status='incomplete';report.failure=safeError(e);throw e;}
 finally{fs.writeFileSync(out+'/review.json',JSON.stringify(report,null,2)+'\n');await browser.close();}
 console.log(JSON.stringify({status:report.status,liveVersion:report.liveVersion,pages:report.pages.length,details:report.details.length,errors:report.errors,blockedWrites:report.blockedWrites,httpFailures:report.httpFailures}));
})().catch(e=>{console.error(safeError(e));process.exitCode=1;});
