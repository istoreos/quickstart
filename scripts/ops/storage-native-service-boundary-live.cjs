// Installed UI read-only acceptance; session supplied through environment only.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path');
(async()=>{
 const sid=process.env.QS_BOUNDARY_SESSION,out=path.resolve('docs/product/evidence/storage-native-service-boundary-20261125');assert.ok(sid);
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 const report={status:'running',checks:[],errors:[],httpFailures:[],blockedWrites:[]};let p;
 try{
  for(const width of [1440,390]){
   const c=await browser.newContext({viewport:{width,height:1000},locale:'zh-CN'});await c.addCookies([{name:'sysauth_http',value:sid,url:'http://192.168.30.7'}]);
   await c.route('**/*',route=>{const q=route.request(),u=new URL(q.url());if(u.origin==='http://192.168.30.7'&&q.method()!=='GET'){let calls=[];try{calls=[].concat(JSON.parse(q.postData()||'null')||[])}catch{};const readRPC=['/ubus/','/cgi-bin/luci/admin/ubus'].includes(u.pathname)&&calls.length&&calls.every(x=>x.method==='list'||x.method==='call'&&['uci.get','uci.changes','luci.getFeatures','file.list','session.access'].includes(x.params?.[1]+'.'+x.params?.[2]));if(q.method()==='POST'&&readRPC)return route.continue();report.blockedWrites.push({method:q.method(),path:u.pathname});return route.abort()}return route.continue()});
   p=await c.newPage();p.setDefaultTimeout(30000);p.on('pageerror',e=>report.errors.push(e.message));p.on('response',r=>{if(r.status()>=400)report.httpFailures.push({status:r.status(),path:new URL(r.url()).pathname})});
   await p.goto('http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage');await p.locator('[data-storage-workbench]').waitFor();
   for(const [app,label] of [['docker','Docker 存储接入与迁移'],['host','LightHost 存储交接']]){
    await p.getByLabel('更多存储管理',{exact:true}).click();await p.getByRole('button',{name:label,exact:true}).click();const panel=p.locator(`[data-storage-${app}]`);await panel.waitFor();await panel.getByText(/REGISTRATION_INVALID/).waitFor();assert.match(await panel.innerText(),/保留当前配置、全部数据和任务记录/);
    if(app==='docker')assert.match(await panel.innerText(),/\/mnt\/mise-runtime\/docker/);
    assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));await p.screenshot({path:path.join(out,`${app}-invalid-registration-${width}.png`)});report.checks.push({app,width,invalidRegistrationVisible:true,nativeSettingsPreserved:true});await p.getByLabel('关闭存储详情',{exact:true}).click();
   }
   await c.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.httpFailures,[]);assert.deepEqual(report.blockedWrites,[]);report.status='passed';
 }catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(sid,'[redacted]');if(p&&!p.isClosed())await p.screenshot({path:path.join(out,'ui-failure.png')});throw e}
 finally{fs.writeFileSync(path.join(out,'ui.json'),JSON.stringify(report,null,2)+'\n');await browser.close()}
 console.log(JSON.stringify(report));
})().catch(e=>{console.error(String(e.message).replaceAll(process.env.QS_BOUNDARY_SESSION||'\0','[redacted]'));process.exitCode=1});
