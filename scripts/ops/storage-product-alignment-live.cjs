// Installed Quickstart Web smoke against the real storage API. The browser may
// issue the read-only editor inspection POST, but every apply endpoint is
// blocked and the task list must remain unchanged.
const {chromium,request}=require('/config/playwright-runner/node_modules/playwright')
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path')
const host=process.env.QS_LIVE_HOST||'http://192.168.30.7',sid=process.env.QS_LIVE_SESSION,out=process.env.QS_LIVE_OUT
assert.ok(sid&&out,'temporary authorized session and output directory are required')
fs.mkdirSync(out,{recursive:false})
const report={status:'running',target:host,checks:[],errors:[],storagePosts:[],screens:[],inventory:{},sandbox:{}}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n')
const pass=message=>{report.checks.push(message);save()}
;(async()=>{
 const api=await request.newContext({baseURL:host,extraHTTPHeaders:{cookie:'sysauth_http='+sid},timeout:90000})
 const get=async endpoint=>{const response=await api.get('/cgi-bin/luci/istore/storage/v1/'+endpoint),wire=await response.json();assert.equal(wire.success,0,wire.detail||wire.error);return wire.result}
 const initialTasks=await get('tasks/'),inventory=await get('inventory/?refresh=1'),sandbox=await get('sandbox/')
 assert.equal(inventory.readState,'fresh');assert.ok(inventory.resources.some(resource=>resource.kind==='disk'))
 report.inventory={resources:inventory.resources.length,disks:inventory.resources.filter(resource=>resource.kind==='disk').length,tasks:initialTasks.length}
 report.sandbox={state:sandbox.state,readState:sandbox.readState,candidates:sandbox.candidates.length,associated:!!sandbox.association}
 pass('真实库存、任务与沙箱状态可读，库存为 fresh')
 // A mounted non-system disk is the useful installed smoke target: opening it
 // must show explicit per-partition readiness without granting layout apply.
 const adjustable=inventory.resources.find(resource=>resource.kind==='disk'&&!resource.protected&&resource.operations?.some(operation=>operation.name==='prepare-purpose-layout'))
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 try{
  for(const width of[1440,390]){
   const context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390})
   await context.addCookies([{name:'sysauth_http',value:sid,url:host}]);await context.addInitScript(theme=>localStorage.setItem('quickstart.theme.preference',theme),width===390?'dark':'light')
   await context.route('**/cgi-bin/luci/istore/storage/v1/**',route=>{const request=route.request(),url=new URL(request.url());if(request.method()==='POST'){report.storagePosts.push(url.pathname);save();if(!url.pathname.endsWith('/editor/inspect/'))return route.abort('blockedbyclient')}return route.continue()})
   const page=await context.newPage();page.setDefaultTimeout(45000);page.on('pageerror',error=>report.errors.push(width+' '+error.message))
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/',{waitUntil:'domcontentloaded'});const home=page.locator('[data-home-legacy-disks]');await home.waitFor();assert.ok(await home.locator('[data-home-physical-disk]').count()>0);assert.equal(await home.getByText('格式化并挂载',{exact:true}).count(),0)
   const opener=home.locator('.legacy-open').first();await opener.click();const diskDialog=page.locator('[data-home-disk-dialog]');await diskDialog.waitFor();assert.ok((await diskDialog.innerText()).length>20);await page.screenshot({path:path.join(out,'home-disk-'+width+'.png')});report.screens.push('home-disk-'+width+'.png');await page.getByRole('dialog').getByRole('button',{name:'关闭详情',exact:true}).click();pass(width+' 首页磁盘卡保持简洁，详情弹窗可读')
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/storage?tab=pools',{waitUntil:'domcontentloaded'});await page.locator('[data-storage-pools]').waitFor();const create=page.getByRole('button',{name:'创建卷',exact:true}).first();if(await create.count()&&await create.isEnabled()){await create.click();const form=page.locator('[data-storage-volume-form]');await form.waitFor();assert.equal(await form.getByRole('button',{name:'下一步：核对',exact:true}).count(),1);await form.getByRole('button',{name:'返回存储池',exact:true}).click()}pass(width+' 存储池与卷页面及单抽屉创建入口可用')
   if(adjustable){await page.goto(host+'/cgi-bin/luci/admin/quickstart/storage?tab=disks&resource='+encodeURIComponent(adjustable.id)+'&adjust=1',{waitUntil:'domcontentloaded'});const editor=page.locator('[data-disk-manager]');await editor.waitFor();await editor.getByText('这里不会批量卸载。',{exact:false}).waitFor();assert.equal(await editor.getByRole('checkbox',{name:/卸载以上文件系统/}).count(),0);await page.screenshot({path:path.join(out,'whole-disk-readiness-'+width+'.png')});report.screens.push('whole-disk-readiness-'+width+'.png');await editor.getByRole('button',{name:'关闭硬盘管理',exact:true}).click();pass(width+' 整盘入口使用逐分区准备，不提供批量卸载')}
   await page.goto(host+'/cgi-bin/luci/admin/quickstart/',{waitUntil:'domcontentloaded'});let sandboxEntry=page.locator('[data-favorite-app="tool-sandbox"]');if(!await sandboxEntry.count()){await page.locator('[data-all-apps]').click();sandboxEntry=page.locator('[data-open-app="tool-sandbox"]')}await sandboxEntry.waitFor();await sandboxEntry.click();const sandboxDialog=page.getByRole('dialog',{name:'沙箱模式'});await sandboxDialog.waitFor();await sandboxDialog.locator('[data-storage-sandbox]').waitFor();assert.ok((await sandboxDialog.innerText()).length>20);await page.screenshot({path:path.join(out,'sandbox-'+width+'.png')});report.screens.push('sandbox-'+width+'.png');await sandboxDialog.getByRole('button',{name:'关闭详情',exact:true}).click();pass(width+' 首页沙箱入口读取真实单例状态且未提交')
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);await context.close()
  }
  assert.deepEqual(report.errors,[]);assert.ok(report.storagePosts.every(endpoint=>endpoint.endsWith('/editor/inspect/')));assert.deepEqual((await get('tasks/')).map(task=>task.id),initialTasks.map(task=>task.id));report.status='passed-installed-readonly';save();console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storagePosts:report.storagePosts,inventory:report.inventory,sandbox:report.sandbox}))
 }finally{await browser.close();await api.dispose()}
})().catch(error=>{report.status='failed';report.failure=String(error.stack||error).replaceAll(sid,'[redacted]');save();console.error(error.message);process.exitCode=1})
