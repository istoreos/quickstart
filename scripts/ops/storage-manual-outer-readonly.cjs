// Actual authorized server, no fixtures and no storage writes.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const root='docs/product/storage-production-20261130/M5/manual-20261205/outer-deploy-20261205',out=root+'/browser',host='http://192.168.30.7',base='/cgi-bin/luci/istore/storage/v1/';
const session=JSON.parse(fs.readFileSync('/tmp/qs-storage-manual-outer-private-session.json')),deployment=JSON.parse(fs.readFileSync(root+'/review.json'));
assert.equal(deployment.status,'passed-paired-manual-outer-deployment');
const remote=cmd=>execFileSync('ssh',['-o','BatchMode=yes','-o','ConnectTimeout=8','root@192.168.30.7',cmd],{encoding:'utf8',timeout:30000});
const controls='sha256sum /etc/quickstart/*.json /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/config/dhcp /etc/config/firewall';
(async()=>{
 fs.mkdirSync(out,{recursive:false});const r={status:'running',target:host,SDKQualified:false,storageApplyCount:0,rebootRequests:0,checks:[],screens:[],errors:[],deniedWrites:[],apiErrors:[]};
 const save=()=>fs.writeFileSync(out+'/review.json',JSON.stringify(r,null,2)+'\n'),pass=x=>{r.checks.push(x);save();console.log('PASS',x)};
 let browser,page;const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+session.sid},timeout:90000});
 const call=async p=>{const x=await(await api.get(base+p)).json();assert.equal(x.success,0,x.error||x.detail);return x.result};
 try{
  assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),deployment.bootId);assert.equal(remote(controls),deployment.controlsBefore);
  const inventory=await call('inventory/?refresh=1');assert.equal(inventory.readState,'fresh');assert.equal((await call('tasks/')).length,0);
  const sandbox=await call('sandbox/');assert.notEqual(sandbox.state,'running');r.sandbox={state:sandbox.state,reason:sandbox.reason,readState:sandbox.readState};
  const arrays=await(await api.get('/cgi-bin/luci/istore/raid/list/')).json();assert.equal(arrays.success??0,0);assert.equal(arrays.result.disks.length,0);
  pass('authenticated real API, fresh inventory, zero tasks and actual empty RAID; old firmware sandbox stays closed');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const label=width+'-'+theme,c=await browser.newContext({viewport:{width,height:width===390?844:1000},isMobile:width===390,hasTouch:width===390,locale:'zh-CN'});
   await c.addCookies([{name:'sysauth_http',value:session.sid,url:host}]);await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   await c.route('**/*',route=>{const q=route.request(),u=new URL(q.url());if(u.origin===host&&!['GET','HEAD'].includes(q.method())){
    let calls=[];try{calls=[].concat(JSON.parse(q.postData()||'null')||[])}catch{}
    const read=['/ubus/','/cgi-bin/luci/admin/ubus'].includes(u.pathname)&&calls.length&&calls.every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list','session.access'].includes(x.params?.[1]+'.'+x.params?.[2]));
    if(!read){r.deniedWrites.push({method:q.method(),path:u.pathname});save();return route.abort()}
   }return route.continue()});
   page=await c.newPage();page.setDefaultTimeout(45000);page.on('pageerror',e=>r.errors.push(e.message));page.on('response',async res=>{const u=new URL(res.url());if(u.pathname.startsWith(base)){try{const x=await res.json();if(x.success!==0)r.apiErrors.push({path:u.pathname,success:x.success,error:x.error||x.detail})}catch{}}});
   const shot=async name=>{assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=label+'-'+name+'.png';await page.screenshot({path:path.join(out,file)});r.screens.push(file);save()};
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/');await page.locator('[data-home-physical-disk]').first().waitFor();await shot('home');
   const diskName=await page.locator('[data-home-physical-disk]').first().getAttribute('data-home-physical-disk'),opener=page.getByRole('button',{name:'查看硬盘 '+diskName,exact:true});await opener.click();const popup=page.locator('[data-home-disk-dialog]');await popup.waitFor();await shot('home-disk');await popup.getByRole('button',{name:'返回',exact:true}).click();await popup.waitFor({state:'hidden'});assert.ok(await opener.evaluate(n=>n===document.activeElement));pass(label+' actual compact homepage/disk popup, return and focus');
   for(const tab of ['disks','pools','raid','jobs']){
    await page.goto(host+'/cgi-bin/luci/admin/quickstart/storage?tab='+tab);await page.locator('[data-storage-workbench]').waitFor();assert.equal(await page.locator('.storage-tabs button').count(),4);
    if(tab==='disks')await page.locator('[data-storage-device-path]').first().waitFor();
    if(tab==='raid'){await page.locator('[data-storage-raid]').waitFor();await page.locator('[data-storage-raid] button').filter({hasText:'刷新阵列'}).waitFor();assert.equal(await page.locator('[data-array-path]').count(),0)}
    if(tab==='jobs')await page.getByRole('button',{name:'刷新任务',exact:true}).waitFor();
    await shot(tab);
   }
   pass(label+' four real storage workspaces, empty RAID/tasks and no horizontal overflow');await c.close();
  }
  assert.deepEqual(r.errors,[]);assert.deepEqual(r.deniedWrites,[]);assert.deepEqual(r.apiErrors,[]);assert.equal((await call('tasks/')).length,0);assert.equal(remote(controls),deployment.controlsBefore);assert.equal(remote('cat /proc/self/mountinfo'),deployment.mountinfoBefore);assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(),deployment.bootId);
  pass('all browser/API errors and storage writes zero; original config/mounts/boot and zero tasks retained');r.status='passed-outer-deployment-readonly-browser';save();
 }catch(e){r.status='failed-preserve-deployed-server';r.failure=String(e.stack||e).replaceAll(session.sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:out+'/failure.png'}).catch(()=>{});save();throw e}finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:r.status,checks:r.checks.length,screens:r.screens.length,storageApplyCount:0}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
