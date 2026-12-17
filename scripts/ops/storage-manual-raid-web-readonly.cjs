// One authorized extra round. Read the existing array; never prepare/apply RAID.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process');
const q='docs/product/storage-production-20261130/M5/manual-20261205/r3';
const v=JSON.parse(fs.readFileSync(q+'/raid-failure-copy/started.json'));
const deployed=JSON.parse(fs.readFileSync(q+'/raid-ui-extra1/deploy/review.json'));
const helper=process.env.MANUAL_HELPER,session=process.env.MANUAL_SESSION;
assert.ok(helper&&session);assert.equal(deployed.status,'passed-RAID-Web-only-deployment');
const secret=JSON.parse(fs.readFileSync(session)),host='http://127.0.0.1:'+v.webPort,base='/cgi-bin/luci/istore/storage/v1/';
const out=q+'/raid-ui-extra1/browser-final',quote=s=>"'"+s.replaceAll("'","'\\''")+"'";
const remote=cmd=>execFileSync('python3',['-c',"import importlib.util,sys;s=importlib.util.spec_from_file_location('p',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);print(m.remote(sys.argv[2]),end='')",helper,cmd],{encoding:'utf8',timeout:30000});
(async()=>{
 fs.mkdirSync(out,{recursive:false});
 const r={status:'running',authorization:'user-RAID-Web-only-extra1-20261205',SDKQualified:false,storageApplyCount:0,raidCreateRequests:0,checks:[],screens:[],errors:[],deniedWrites:[],inventoryResponses:[],raidListResponses:0,detailReadRequests:0};
 const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(r,null,2)+'\n'),pass=x=>{r.checks.push(x);save();console.log('PASS',x)};
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+secret.sid},timeout:90000});
 const call=async p=>{const res=await api.get(base+p),body=await res.json();assert.equal(body.success,0,body.error||body.detail);return body.result};
 const proofCmd='sha256sum '+deployed.protectedFilesBefore.split('\n').filter(Boolean).map(line=>quote(line.trim().split(/\s+/)[1])).join(' ');
 const fence=()=>assert.equal(remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').trim(),v.dmi+'\n'+deployed.bootId);
 let browser,page;
 try{
  fence();r.proofBefore=remote(proofCmd);assert.equal(r.proofBefore,deployed.protectedFilesBefore);
  const s=await call('inventory/?refresh=1');assert.equal(s.readState,'fresh');
  const md=s.resources.find(x=>x.kind==='md'&&x.currentPath==='/dev/md1'),file=s.resources.find(x=>x.kind==='filesystem'&&x.parents.includes(md.id));
  assert.ok(md.identity.reliable&&file.identity.reliable);assert.equal(file.identity.uuid,'23e58913-5e2d-44af-af08-3d3c7276fa02');assert.deepEqual(file.mounts,['/mnt/data_md1']);
  const native=remote("mdadm --detail --export /dev/md1; blkid -s UUID -o value /dev/md1");assert.ok(native.includes(file.identity.uuid));
  const legacy=await(await api.get('/cgi-bin/luci/istore/raid/list/')).json();assert.equal(legacy.success??0,0);const array=legacy.result.disks.find(x=>x.path===md.currentPath);assert.ok(array);assert.equal(array.level,'raid1');assert.equal(array.members.length,2);
  r.legacyMountPoints=array.childrens.map(x=>x.mountPoint||null);r.filesystem={id:file.id,uuid:file.identity.uuid,mount:file.mounts[0]};r.nativeArray=native;
  const member=s.resources.find(x=>x.kind==='partition'&&array.members.includes(x.currentPath));assert.ok(member);
  pass('real kernel UUID, shared inventory and backend mount agree on existing RAID1');
  browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const label=width+'-'+theme,c=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
   await c.addCookies([{name:'sysauth_http',value:secret.sid,url:host}]);await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   await c.route('**/*',route=>{const req=route.request(),u=new URL(req.url());if(u.origin===host&&!['GET','HEAD'].includes(req.method())){
    if(u.pathname==='/cgi-bin/luci/istore/raid/detail/'){assert.deepEqual(req.postDataJSON(),{path:md.currentPath});r.detailReadRequests++;return route.continue()}
    let calls=[];try{calls=[].concat(JSON.parse(req.postData()||'null')||[])}catch{}
    const read=u.pathname.startsWith('/ubus')&&calls.length&&calls.every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
    if(!read){if(u.pathname.endsWith('/raid/create/'))r.raidCreateRequests++;r.deniedWrites.push(u.pathname);save();return route.abort()}
   }return route.continue()});
   page=await c.newPage();page.setDefaultTimeout(30000);page.on('pageerror',e=>r.errors.push(e.message));
   page.on('response',async res=>{const u=new URL(res.url());if(u.pathname===base+'inventory/'){try{const x=await res.json();r.inventoryResponses.push({label,success:x.success,state:x.result?.readState})}catch{}}if(u.pathname==='/cgi-bin/luci/istore/raid/list/')r.raidListResponses++});
   const contains=async(locator,text)=>{await locator.filter({hasText:text}).waitFor({state:'attached',timeout:45000});assert.ok((await locator.innerText()).includes(text))};
   const shot=async name=>{assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=label+'-'+name+'.png';await page.screenshot({path:path.join(out,file)});r.screens.push(file);save()};
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/storage?tab=raid');
   const card=page.locator('[data-array-path="'+md.currentPath+'"]'),mount=card.locator('.storage-raid-files');
   await contains(mount,file.mounts[0]);await contains(mount,'已挂载');assert.ok(!(await mount.innerText()).includes('尚未挂载'));await card.scrollIntoViewIfNeeded();
   assert.equal(await card.locator('.storage-raid-card-content>section').count(),3);assert.equal(await card.locator('.storage-raid-members button').count(),2);assert.equal(await mount.getByRole('link').getAttribute('href'),'/cgi-bin/luci/admin/system/mounts');
   await page.evaluate(({mount,path})=>{const card=document.querySelector('[data-array-path="'+path+'"]'),files=card.querySelector('.storage-raid-files');window.__raidCard=card;window.__raidFlashes=[];window.__raidObserver=new MutationObserver(()=>{if(!files.textContent.includes(mount))window.__raidFlashes.push(files.textContent)});window.__raidObserver.observe(files,{childList:true,subtree:true,characterData:true})},{mount:file.mounts[0],path:md.currentPath});
   await shot('card');pass(label+' card shows native mount and filesystem with original A three-column hierarchy');
   const manage=card.getByRole('button',{name:'管理阵列',exact:true});await manage.click();const drawer=page.locator('.storage-raid-shade .storage-drawer');await drawer.waitFor();
   assert.equal((await drawer.locator('dt').filter({hasText:'挂载位置'}).locator('+ dd').innerText()).trim(),file.mounts[0]);await drawer.getByRole('link',{name:'前往系统挂载页卸载文件系统 ›',exact:true}).waitFor();await shot('detail');
   const technical=drawer.locator('details').filter({has:page.locator('summary',{hasText:'技术信息与原始输出'})});await technical.locator('summary').click();await contains(technical.locator('pre'),'/dev/md1');
   const scroll=drawer.locator('.storage-drawer-body');await scroll.evaluate(n=>n.scrollTop=n.scrollHeight);const top=await scroll.evaluate(n=>n.scrollTop);
   const inventoryBefore=r.inventoryResponses.filter(x=>x.label===label).length,raidBefore=r.raidListResponses;
   await page.waitForTimeout(width===390&&theme==='dark'?32000:6500);
   assert.ok(r.raidListResponses>raidBefore);if(width===390&&theme==='dark')assert.ok(r.inventoryResponses.filter(x=>x.label===label).length>inventoryBefore,'natural 30-second inventory refresh');
   assert.ok(await card.evaluate(n=>n===window.__raidCard));assert.deepEqual(await page.evaluate(()=>window.__raidFlashes),[]);assert.ok(Math.abs(await scroll.evaluate(n=>n.scrollTop)-top)<=1);assert.equal((await drawer.locator('dt').filter({hasText:'挂载位置'}).locator('+ dd').innerText()).trim(),file.mounts[0]);await shot('detail-scroll');
   await page.keyboard.press('Escape');await drawer.waitFor({state:'hidden'});assert.ok(await manage.evaluate(n=>n===document.activeElement));assert.notEqual(await page.evaluate(()=>document.body.style.overflow),'hidden');
   pass(label+' native details, scroll, natural refresh, stable mount DOM and Escape focus pass');
   await card.locator('.storage-raid-members button').filter({hasText:member.currentPath.replace('/dev/','')}).click();await page.waitForURL(u=>u.searchParams.get('resource')===member.id&&u.searchParams.get('tab')==='disks');const memberDetail=page.locator('[data-storage-detail]');await contains(memberDetail.locator('.storage-overview-identity'),member.currentPath.replace('/dev/',''));await memberDetail.locator('.storage-overview-technical>summary').click();await contains(memberDetail,member.currentPath);await shot('member');
   await page.keyboard.press('Escape');await page.goBack();await contains(page.locator('[data-array-path="'+md.currentPath+'"] .storage-raid-files'),file.mounts[0]);pass(label+' member target identity and browser back retain the correct RAID');await c.close();
  }
  fence();r.proofAfter=remote(proofCmd);assert.equal(r.proofAfter,r.proofBefore);assert.deepEqual(r.deniedWrites,[]);assert.deepEqual(r.errors,[]);assert.equal(r.raidCreateRequests,0);assert.ok(r.inventoryResponses.every(x=>x.success===0&&x.state==='fresh'));
  pass('all tasks, root/points/config and program hashes unchanged; zero storage writes and zero browser errors');r.status='passed-manual-RAID-mount-Web-extra1-readonly';save();
 }catch(e){r.status='failed-preserve-existing-array';r.failure=String(e.stack||e).replaceAll(secret.sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});save();throw e}finally{save();await browser?.close();await api.dispose()}
 console.log(JSON.stringify({status:r.status,checks:r.checks.length,screens:r.screens.length,storageApplyCount:0}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
