// Candidate task-list state replay. All task facts stay in the browser and no
// reconcile or other storage write is forwarded to the device.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,base='http://192.168.30.7',sid=process.env.QS_REFRESH_SESSION
assert.ok(out&&assets&&sid);fs.mkdirSync(out,{recursive:false})
const report={status:'running',scope:'candidate assets; browser-only task-list state replay; no storage writes',checks:[],screens:[],errors:[],blocked:[],forwardedStorageWrites:0}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n')
const now=new Date().toISOString(),resource={id:'disk:task-replay',name:'SDB',currentPath:'/dev/sdb'}
const make=(index,state,error,observedTopology)=>({id:index.toString(16).repeat(64),state,createdAt:now,updatedAt:now,...(error?{error}:{}),...(observedTopology?{observedTopology}:{}),plan:{request:{action:'apply-disk-layout'},check:{resources:[resource]}},steps:[{name:'核对并应用磁盘布局',state:state==='queued'?'pending':state==='awaiting-reboot'?'waiting':state==='interrupted'?'unknown':state,...(error?{error}:{})}]})
const tasks=[make(1,'queued'),make(2,'running'),make(3,'awaiting-reboot'),make(4,'failed','示例失败：未完成文件系统准备'),make(5,'interrupted','示例中断：结果待核实'),make(6,'interrupted','示例中断：已读取实际状态','topology-replay'),make(7,'succeeded')]
const expected=[
 '等待系统开始执行；长时间没有变化时读取原任务状态，不要重复提交。',
 '等待当前步骤完成；可以读取实际状态，关闭页面不会取消任务。',
 '完成设备重启后返回本页刷新，并核实原任务与实际资源。',
 '查看失败步骤并保留现场；处理原因后从原业务重新预检，不直接重放。',
 '先读取中断后的实际状态，不要重复提交。',
 '当前实际状态已读取；确认核对后，从原业务重新预检。',
 '返回对应业务核对实际资源、挂载与文件。'
]
;(async()=>{const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let page
 try{for(const width of [1440,390])for(const theme of ['light','dark']){const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});await context.addCookies([{name:'sysauth_http',value:sid,url:base}]);await context.addInitScript(value=>localStorage.setItem('quickstart.theme.preference',value),theme)
  await context.route('**/*',async route=>{const request=route.request(),url=new URL(request.url());if(url.origin!==base)return route.abort();if(url.pathname.startsWith('/luci-static/quickstart/')){const file=path.resolve(assets,url.pathname.slice('/luci-static/quickstart/'.length));if(!file.startsWith(path.resolve(assets)+path.sep))return route.abort();if(fs.existsSync(file)&&fs.statSync(file).isFile())return route.fulfill({path:file,contentType:file.endsWith('.js')?'application/javascript':file.endsWith('.css')?'text/css':undefined})}
   if(url.pathname==='/cgi-bin/luci/istore/storage/v1/tasks/'&&request.method()==='GET')return route.fulfill({status:200,contentType:'application/json',body:JSON.stringify({success:0,result:tasks})})
   if(!['GET','HEAD'].includes(request.method())){let body;try{body=request.postDataJSON()}catch{}const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(item=>item.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(item.params?.[1]+'.'+item.params?.[2]));if(!rpc&&!url.pathname.endsWith('/raid/detail/')){report.blocked.push({tag,path:url.pathname});report.forwardedStorageWrites++;return route.abort()}}
   return route.continue()})
  page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',error=>report.errors.push(tag+' '+error.message));const check=(name,value)=>{assert.ok(value,tag+' '+name);report.checks.push(tag+' '+name);save()}
  await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=jobs');const rows=page.locator('[data-storage-task]');await rows.first().waitFor();await page.evaluate(()=>document.fonts.ready);check('all seven task states remain visible',await rows.count()===7);check('every task exposes one always-visible next action',await page.locator('.storage-task-next').count()===7)
  for(const text of expected)check('next action: '+text,await page.locator('.storage-task-next').filter({hasText:text}).count()===1)
  await rows.locator('details').evaluateAll(items=>items.forEach(item=>item.open=true));check('active and interrupted tasks expose only status reconciliation',await page.getByRole('button',{name:'读取中断后的实际状态',exact:true}).count()===4&&await page.getByRole('button',{name:'确认已核对，后续重新预检',exact:true}).count()===1)
  check('task list has no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=tag+'-task-next-actions.png';await page.screenshot({path:path.join(out,file),fullPage:true});report.screens.push(file);save();await context.close()}
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);assert.equal(report.forwardedStorageWrites,0);report.status='passed-candidate-task-list-next-action-readonly';save()
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png'),fullPage:true}).catch(()=>{});save();throw error}finally{await browser.close()}console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,forwardedStorageWrites:report.forwardedStorageWrites}))})().catch(error=>{console.error(error.message);process.exitCode=1})
