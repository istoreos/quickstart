// Read-only product-fidelity check for the physical disk detail drawers.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,base='http://192.168.30.7',design=process.env.QS_DESIGN_BASE||'http://127.0.0.1:11000'
assert.ok(out&&assets);fs.mkdirSync(out,{recursive:true})
const sid=process.env.QS_REFRESH_SESSION||JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid
const result={status:'running',checks:[],screens:[],comparisons:[],errors:[],blocked:[],storageApplyCount:0}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(result,null,2)+'\n')
;(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 try{
  const context=await browser.newContext({viewport:{width:1280,height:900},locale:'zh-CN'})
  await context.addCookies([{name:'sysauth_http',value:sid,url:base}])
  await context.route('**/*',async route=>{
   const request=route.request(),url=new URL(request.url())
   if(url.origin===design)return route.continue()
   if(url.origin!==base)return route.abort()
   if(url.pathname.startsWith('/luci-static/quickstart/')){
    const rel=url.pathname.slice('/luci-static/quickstart/'.length),file=path.resolve(assets,rel),root=path.resolve(assets)+path.sep
    if(file.startsWith(root)&&fs.existsSync(file)&&fs.statSync(file).isFile())return route.fulfill({path:file,contentType:file.endsWith('.js')?'application/javascript':file.endsWith('.css')?'text/css':file.endsWith('.json')?'application/json':undefined})
   }
   if(!['GET','HEAD'].includes(request.method())){let body;try{body=request.postDataJSON()}catch{}const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(call=>call.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(call.params?.[1]+'.'+call.params?.[2]));if(!rpc){result.blocked.push(url.pathname);return route.abort()}}
   return route.continue()
  })
  const page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',e=>result.errors.push(e.message))
  const check=(name,value)=>{assert.ok(value,name);result.checks.push(name);save()}
  const shot=async name=>{const file=name+'.png';await page.locator('[data-storage-detail]').screenshot({path:path.join(out,file)});result.screens.push(file);save()}
  const detailMetrics=async(target,body,card,row)=>({drawer:await target.boundingBox(),bodyPadding:await body.evaluate(e=>getComputedStyle(e).padding),summary:await target.locator('[data-storage-disk-summary],.disk-layout-summary').first().evaluate(e=>({height:e.getBoundingClientRect().height,background:getComputedStyle(e).backgroundColor,borderRadius:getComputedStyle(e).borderRadius})),primary:await card.evaluate(e=>({height:e.getBoundingClientRect().height,padding:getComputedStyle(e).padding,borderRadius:getComputedStyle(e).borderRadius})),rows:await row.evaluateAll(es=>es.map(e=>e.innerText.trim().split('\n')[0]))})
  await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=disks');await page.locator('.storage-disk-heading').first().waitFor();await page.evaluate(()=>document.fonts.ready)
  const drawer=page.locator('[data-storage-detail]')
  const whole=page.locator('[data-storage-device-path="/dev/sdc"] .storage-disk-heading').or(page.locator('.storage-disk-heading').first()).first()
  await whole.click();await drawer.locator('[data-storage-disk-overview]').waitFor()
  const wholeText=await drawer.innerText()
  check('whole disk uses the product heading',await drawer.locator('#storage-detail-title').innerText()==='硬盘操作')
  check('whole disk keeps one compact layout summary',await drawer.locator('[data-storage-disk-summary]').count()===1&&/个分区|整盘文件系统/.test(wholeText))
  check('whole disk exposes the single recommended planning card',await drawer.locator('.storage-whole-task-card').count()===1&&/使用未分配空间|重新规划整块硬盘|创建分区|初始化并创建分区/.test(await drawer.locator('.storage-whole-task-card').innerText()))
  const hasUsableFree=/未分配/.test(await drawer.locator('[data-storage-disk-summary]').innerText())
  check('whole disk actions follow the usable aligned range',hasUsableFree?await drawer.getByRole('button',{name:/使用未分配空间/}).count()===1&&await drawer.getByRole('button',{name:/重新规划整块硬盘/}).count()===1:await drawer.getByRole('button',{name:/使用未分配空间/}).count()===0&&await drawer.getByRole('button',{name:/重新规划整块硬盘/}).count()===1)
  check('whole disk keeps health and technical entry without repeated partition list',await drawer.getByRole('button',{name:/硬盘健康与检测/}).count()===1&&await drawer.locator('.storage-disk-part').count()===0)
  check('whole disk footer only returns to the list',await drawer.locator('footer button').count()===1&&await drawer.locator('footer button').innerText()==='返回硬盘列表')
  await shot('whole-disk-product')
  const actualMetrics=await detailMetrics(drawer,drawer.locator('.storage-drawer-body'),drawer.locator('.storage-whole-task-card'),drawer.locator('.storage-section-link'))

  const designPage=await context.newPage();designPage.setDefaultTimeout(20000);designPage.on('pageerror',e=>result.errors.push('design: '+e.message));await designPage.goto(design+'/storage?review=original&variant=A&scene=many&presentation=1');await designPage.locator('[data-storage-disk="sdb"] .disk-label').click();const designDrawer=designPage.locator('[data-storage-detail]');await designDrawer.waitFor();await designDrawer.screenshot({path:path.join(out,'whole-disk-design.png')});result.screens.push('whole-disk-design.png');const designMetrics=await detailMetrics(designDrawer,designDrawer.locator('.detail-body'),designDrawer.locator('.whole-task-card'),designDrawer.locator('.detail-row'))
  result.comparisons.push({name:'whole-disk',design:designMetrics,actual:actualMetrics});check('whole disk drawer geometry follows the product design',Math.abs(designMetrics.drawer.width-actualMetrics.drawer.width)<=1&&designMetrics.bodyPadding===actualMetrics.bodyPadding&&Math.abs(designMetrics.primary.height-actualMetrics.primary.height)<=3);await designPage.close()
  await drawer.locator('footer button').click();await drawer.waitFor({state:'hidden'})

  const wholeFilesystem=page.locator('[data-storage-device-path="/dev/sdd"] [data-storage-region-id]').first()
  if(await wholeFilesystem.count()){
   await wholeFilesystem.click();await drawer.locator('[data-storage-overview]').waitFor()
   const wholeFilesystemText=await drawer.innerText()
   check('whole filesystem remains reachable and visibly selected from the graphical disk region',await wholeFilesystem.getAttribute('aria-pressed')==='true'&&await wholeFilesystem.getByText('已选中',{exact:false}).count()===1)
   check('whole filesystem is identified as a compatibility layout, not a partition',await drawer.locator('#storage-detail-title').innerText()==='整盘文件系统'&&wholeFilesystemText.includes('整盘文件系统')&&wholeFilesystemText.includes('兼容旧布局')&&await drawer.locator('.storage-resource-capacity').count()===0)
   check('whole filesystem keeps the approved compatibility and whole-disk actions',await drawer.getByRole('button',{name:/调整此分区/}).count()===1&&await drawer.getByRole('button',{name:/重新规划整块硬盘/}).count()===1&&await drawer.getByRole('button',{name:/硬盘健康与检测/}).count()===1&&await drawer.getByRole('button',{name:/其他存储用途/}).count()===0)
   check('whole filesystem keeps its file or mount action in the body',await drawer.locator('.storage-primary-link').count()>=1&&await drawer.locator('footer .storage-primary-link').count()===0)
   await shot('whole-filesystem-product');await drawer.locator('footer button').click();await drawer.waitFor({state:'hidden'})
  }

  const ordinaryPartition=page.locator('[data-storage-device-path="/dev/sda"] .storage-region.files').first()
  if(await ordinaryPartition.count()){
   await ordinaryPartition.click();await drawer.locator('[data-storage-overview]').waitFor();const text=await drawer.innerText()
   check('ordinary partition uses the approved partition facts',text.includes('所选空间')&&text.includes('所在硬盘')&&text.includes('管理归属')&&text.includes('挂载位置')&&await drawer.locator('.storage-resource-capacity').count()===0)
   for(const label of ['调整此分区','其他存储用途','硬盘健康与检测','重新规划整块硬盘'])check('ordinary partition exposes '+label,await drawer.getByRole('button',{name:new RegExp(label)}).count()===1)
   check('ordinary partition does not hide its normal actions in a more menu',await drawer.getByRole('button',{name:/资源更多操作/}).count()===0&&await drawer.getByText('文件位置与共享',{exact:true}).count()===0)
   await shot('ordinary-partition-product');await drawer.locator('footer button').click();await drawer.waitFor({state:'hidden'})
  }

  const free=page.locator('[data-storage-region-id]').filter({hasText:'未分配'}).first();await free.click();await drawer.locator('[data-storage-overview]').waitFor()
  const freeText=await drawer.innerText()
  check('unallocated detail uses the approved identity and facts',await drawer.locator('#storage-detail-title').innerText()==='分区空间详情'&&freeText.includes('所选空间')&&freeText.includes('所在硬盘')&&freeText.includes('管理归属'))
  for(const label of ['格式化并挂载','创建一个或多个分区','其他存储用途','硬盘健康与检测','重新规划整块硬盘'])check('unallocated exposes '+label,await drawer.getByRole('button',{name:new RegExp(label)}).count()===1)
  check('unallocated footer has no competing primary action',await drawer.locator('footer button').count()===1&&await drawer.locator('footer .storage-primary-link').count()===0)
  await shot('unallocated-product')
  await drawer.locator('footer button').click();await drawer.waitFor({state:'hidden'})

  const structural=page.locator('[data-storage-device-path="/dev/sdc"] [data-storage-region-id]').filter({hasNotText:'未分配'}).first()
  if(await structural.count()){
   await structural.click();await drawer.locator('[data-storage-overview]').waitFor();const text=await drawer.innerText()
   check('structural partition uses facts instead of the oversized capacity block',text.includes('所选空间')&&text.includes('管理归属')&&await drawer.locator('.storage-resource-capacity').count()===0)
   check('structural partition keeps the return action full width',await drawer.locator('footer button').count()===1&&await drawer.locator('footer .storage-primary-link').count()===0)
   await shot('structural-partition-product')
  }
  assert.deepEqual(result.errors,[]);assert.deepEqual(result.blocked,[]);result.status='passed-candidate-native-readonly';save();await context.close()
 }finally{await browser.close()}
 console.log(JSON.stringify({status:result.status,checks:result.checks.length,screens:result.screens.length,storageApplyCount:0}))
})().catch(error=>{result.status='failed';result.failure=String(error.stack||error);save();console.error(error.message);process.exitCode=1})
