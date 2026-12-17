// Installed, read-only comparison of the real pool page with the approved design.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path')
const actual='http://192.168.30.7',design='http://192.168.98.2:11000',sid=process.env.QS_REFRESH_SESSION,out=process.env.QS_UI_OUT
assert.ok(sid&&out);fs.mkdirSync(out,{recursive:false})
const report={status:'running',checks:[],screens:[],errors:[],blocked:[],geometry:{}}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n')
const metricGeometry=locator=>locator.evaluate(element=>{const rect=element.getBoundingClientRect(),style=getComputedStyle(element),progress=element.querySelector('progress')?.getBoundingClientRect();return{display:style.display,width:rect.width,height:rect.height,borderTop:style.borderTopWidth,borderBottom:style.borderBottomWidth,progressWidth:progress?.width||0}})
;(async()=>{const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let page
 try{
  for(const width of [1440,390]){
   const tag=String(width),context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390})
   await context.addCookies([{name:'sysauth_http',value:sid,url:actual}]);await context.addInitScript(()=>localStorage.setItem('quickstart.theme.preference','light'))
   await context.route('**/*',route=>{const request=route.request(),url=new URL(request.url());if(url.origin!==actual)return route.continue();if(!['GET','HEAD'].includes(request.method())){let body;try{body=request.postDataJSON()}catch{}const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(item=>item.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(item.params?.[1]+'.'+item.params?.[2]));if(!rpc&&!url.pathname.endsWith('/raid/detail/')){report.blocked.push(request.method()+' '+url.pathname);save();return route.abort()}}return route.continue()})
   page=await context.newPage();page.setDefaultTimeout(30000);page.on('pageerror',error=>report.errors.push(tag+' '+error.message))
   await page.goto(actual+'/cgi-bin/luci/admin/quickstart/storage?tab=pools');const pools=page.locator('[data-storage-pools]');await pools.waitFor();await page.evaluate(()=>document.fonts.ready)
   const body=await page.locator('body').innerText(),metrics=pools.locator('.storage-pool-metrics');await metrics.waitFor();const actualGeometry=await metricGeometry(metrics)
   assert.doesNotMatch(body,/incus:\s*exit status 1/i);assert.ok(!body.includes('LightHost 尚未启用，Incus 存储来源未读取'),'optional disabled owner leaked into the global warning')
   assert.equal(actualGeometry.display,'flex');assert.equal(actualGeometry.borderTop,'1px');assert.equal(actualGeometry.borderBottom,'1px');assert.ok(actualGeometry.height<=60,JSON.stringify(actualGeometry))
   assert.equal(await pools.locator('.storage-pool-selector button[aria-pressed=true]').count(),1);assert.equal(await pools.locator('[data-storage-pool-row]').count(),1);assert.match(await pools.locator('.storage-pool-selector button[aria-pressed=true]').innerText(),/系统管理 · LVM/);assert.match(await pools.locator('.storage-eyebrow').innerText(),/系统管理 · LVM/)
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const actualShot=tag+'-actual.png';await page.screenshot({path:path.join(out,actualShot),fullPage:true});report.screens.push(actualShot)
   const designPage=await context.newPage();designPage.on('pageerror',error=>report.errors.push(tag+' design '+error.message));await designPage.goto(design+'/storage?review=pools&presentation=1&tab=pools');const designMetrics=designPage.locator('.spr-capacity');await designMetrics.waitFor();await designPage.evaluate(()=>document.fonts.ready);const designGeometry=await metricGeometry(designMetrics)
   assert.ok(Math.abs(actualGeometry.height-designGeometry.height)<=4,JSON.stringify({actualGeometry,designGeometry}));assert.ok(Math.abs(actualGeometry.progressWidth-designGeometry.progressWidth)<=12,JSON.stringify({actualGeometry,designGeometry}))
   const designShot=tag+'-design.png';await designPage.screenshot({path:path.join(out,designShot),fullPage:true});report.screens.push(designShot);report.geometry[tag]={actual:actualGeometry,design:designGeometry};report.checks.push(tag+' disabled optional owner is quiet; one real pool remains truthful; compact metrics match approved design; no overflow');save();await designPage.close();await context.close()
  }
  assert.deepEqual(report.blocked,[]);assert.deepEqual(report.errors,[]);report.status='passed-installed-real-data-product-alignment-readonly';save();console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,blocked:report.blocked.length,geometry:report.geometry}))
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png'),fullPage:true}).catch(()=>{});save();throw error}finally{await browser.close()}
})().catch(error=>{console.error(error.message);process.exitCode=1})
