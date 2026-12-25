// Read-only acceptance against installed LuCI. All storage POSTs are blocked.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),assert=require('node:assert/strict');
const base='http://192.168.30.7',out=process.env.QS_RECOVERY_OUT,sid=process.env.QS_REFRESH_SESSION;
const report={scope:'installed frontend and native inventory/recovery; no storage writes',checks:[],errors:[],httpFailures:[],blockedWrites:[]};
(async()=>{
 assert.ok(out&&sid);fs.mkdirSync(out,{recursive:true});
 const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let p;
 try{
  for(const width of [1440,390]){
   const c=await b.newContext({viewport:{width,height:1000},locale:'zh-CN'});
   await c.addCookies([{name:'sysauth_http',value:sid,url:base}]);
   await c.route('**/*',route=>{
    const q=route.request(),u=new URL(q.url());
    if(u.origin===base&&q.method()!=='GET'){
     let calls=[];try{calls=[].concat(JSON.parse(q.postData()||'null')||[])}catch{}
     const readRPC=['/ubus/','/cgi-bin/luci/admin/ubus'].includes(u.pathname)&&calls.length&&calls.every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
     if(q.method()==='POST'&&readRPC)return route.continue();
     report.blockedWrites.push({method:q.method(),path:u.pathname});return route.abort();
    }
    return route.continue();
   });
   p=await c.newPage();p.setDefaultTimeout(30000);
   p.on('pageerror',e=>report.errors.push(e.message));
   p.on('response',r=>{if(r.status()>=400)report.httpFailures.push({status:r.status(),path:new URL(r.url()).pathname})});
   const read=async path=>{const body=await(await c.request.get(base+'/cgi-bin/luci/istore/storage/v1/'+path)).json();assert.equal(body.success,0);return body.result};
   const inventory=await read('inventory/'),recovery=await read('recovery/');
   const sdb=inventory.resources.find(r=>r.currentPath==='/dev/sdb1'&&r.kind==='partition');
   const disk=inventory.resources.find(r=>r.currentPath==='/dev/sdc'&&r.kind==='disk');
   const plain=inventory.resources.find(r=>r.kind==='filesystem'&&r.parents.includes(disk.id));
   assert.ok(sdb.protected&&plain.filesystem==='ext4');
   const lv=inventory.resources.find(r=>r.kind==='lv'&&r.owner==='system'&&recovery.sources.some(s=>s.resourceId===r.id&&s.owner==='system'));
   const lvmFS=inventory.resources.find(r=>r.kind==='filesystem'&&r.parents.includes(lv.id));assert.ok(lvmFS);
   const expected=recovery.sources.filter(s=>s.owner==='system'&&s.resourceId===lv.id).map(s=>s.id).sort();assert.ok(expected.length);
   for(const [name,r,managed] of [['system-ext4',sdb,false],['ordinary-ext4-disk',disk,false],['ordinary-ext4-filesystem',plain,false],['managed-lv',lv,true],['managed-lv-ext4-filesystem',lvmFS,true]]){
    await p.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=disks&resource='+encodeURIComponent(r.id));
    const d=p.locator('[data-storage-detail]');await d.waitFor();
    await d.getByLabel('资源更多操作',{exact:true}).click();
    const entry=d.getByRole('button',{name:'恢复点与备份',exact:true});
    assert.equal(await entry.count(),Number(managed),name);
    await p.screenshot({path:`${out}/${name}-menu-${width}.png`});
    if(managed){
     await entry.click();await d.locator('[data-storage-recovery]').waitFor();
     await p.waitForFunction(()=>document.querySelector('[data-storage-recovery]')?.querySelector('header button')?.textContent==='重新读取恢复点与备份');
     const actual=await d.locator('[data-recovery-source-id]').evaluateAll(es=>es.map(e=>e.dataset.recoverySourceId).sort());
     assert.deepEqual(actual,expected,'only the exact managed volume recovery source');
     assert.equal(await d.getByRole('button',{name:'创建恢复点',exact:true}).count(),expected.length);
     await p.screenshot({path:`${out}/${name}-records-${width}.png`});
    }else assert.equal(recovery.sources.filter(s=>s.resourceId===r.id).length,0,'ordinary EXT4 not an owner source');
    report.checks.push({width,name,localRecoveryEntry:managed,scopedSourceCount:managed?expected.length:0});
   }
   await p.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=disks');
   await p.getByLabel('更多存储管理',{exact:true}).click();await p.getByRole('button',{name:'恢复点与备份（含离线记录）',exact:true}).click();
   const global=p.getByRole('dialog',{name:'所有恢复点与备份',exact:true});await global.waitFor();
   await p.waitForFunction(()=>document.querySelector('[data-storage-recovery]')?.querySelector('header button')?.textContent==='重新读取恢复点与备份');
   assert.ok(await global.locator('[data-recovery-source-id]').count());assert.equal(await global.getByText('目录备份记录（',{exact:false}).count(),1);
   await p.screenshot({path:`${out}/global-records-${width}.png`});report.checks.push({width,name:'global history retained'});
   assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));await c.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.httpFailures,[]);assert.deepEqual(report.blockedWrites,[]);report.status='passed';
 }catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(sid,'[redacted]');if(p&&!p.isClosed())await p.screenshot({path:out+'/failure.png'});throw e}
 finally{fs.writeFileSync(out+'/review.json',JSON.stringify(report,null,2)+'\n');await b.close()}
 console.log(JSON.stringify(report));
})().catch(e=>{console.error(String(e.message).replaceAll(sid||'\0','[redacted]'));process.exitCode=1});
