// Candidate UI replay for a qualified free range. Real 30.7 inventory is read,
// then one range is enlarged only inside the browser so no disk can be written.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,base='http://192.168.30.7'
const sid=process.env.QS_REFRESH_SESSION
assert.ok(out&&assets&&sid)
fs.mkdirSync(out,{recursive:false})
const report={status:'running',scope:'candidate assets; real native inventory with an in-browser qualified-range replay; no storage apply',checks:[],screens:[],errors:[],blocked:[],replayed:[],storageApplyCount:0}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n')
const envelope=result=>({success:0,result})
const future=()=>new Date(Date.now()+60*60*1000).toISOString()
function replayInventory(snapshot){
 let resources=snapshot.resources.map(resource=>structuredClone(resource))
 const disk=resources.find(resource=>resource.kind==='disk'&&resource.currentPath==='/dev/sdb'&&!resource.protected)
 assert.ok(disk,'native sdb required for isolated UI replay')
 const ranges=resources.filter(resource=>resource.kind==='unallocated-range'&&resource.parents.includes(disk.id))
 assert.ok(ranges.length,'native free range required for isolated UI replay')
 const range=ranges[0],sector=BigInt(disk.details?.logicalSectorBytes||512),bytes=4n*1024n*1024n*1024n
 // Keep the replay topology internally consistent: the native sdb partitions
 // are removed in-browser before enlarging its free range. The live inventory
 // remains untouched and no apply endpoint is allowed below.
 const excluded=new Set(resources.filter(resource=>resource.id!==range.id&&resource.parents.includes(disk.id)).map(resource=>resource.id))
 let changed=true
 while(changed){
  changed=false
  for(const resource of resources)if(!excluded.has(resource.id)&&resource.parents.some(parent=>excluded.has(parent))){excluded.add(resource.id);changed=true}
 }
 resources=resources.filter(resource=>!excluded.has(resource.id))
 disk.capacity.blockBytes=String(bytes)
 range.extent={startSector:'0',lengthSectors:String(bytes/sector),logicalSectorBytes:String(sector)}
 range.capacity.blockBytes=String(bytes)
 range.revision='ui-replay-qualified-range'
 range.operations=range.operations.map(operation=>operation.name==='create-range'?{...operation,allowed:true,reasons:[]}:operation)
 return {snapshot:{...snapshot,topologyRevision:'ui-replay-qualified-range',resources},disk,range}
}
function preview(body,resources,disk){
 const sector=BigInt(disk.details?.logicalSectorBytes||512)
 const used=new Set(resources.filter(resource=>resource.kind==='partition'&&resource.parents.includes(disk.id)).map(resource=>Number(resource.details?.partitionNumber||0)))
 let next=1
 const operations=body.operations.map(draft=>{
  while(used.has(next))next++
  const number=next++,start=BigInt(draft.startSector||0),bytes=BigInt(draft.bytes||0),end=start+bytes/sector-1n
  return {id:draft.id,kind:draft.kind,bounds:{start:String(start),end:String(end)},bytes:String(bytes),number,expectedPath:'/dev/sdb'+number,oldUUIDs:[],dependsOn:[],purpose:draft.purpose||'files',alignmentMiB:draft.alignmentMiB,partitionName:draft.partitionName?.trim()||undefined,noMount:!!draft.noMount,autoMount:draft.autoMount}
 })
 return {plan:{signature:'ui-replay-review-signature',expiresAt:future()},operations,preserved:resources.filter(resource=>resource.kind==='partition'&&resource.parents.includes(disk.id)),confirmation:'SDB',initializeGPT:false,rebuildGPT:false,steps:['应用已核对的分区布局','创建 EXT4 文件系统','读取执行后实际状态']}
}
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 let page
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390})
   await context.addCookies([{name:'sysauth_http',value:sid,url:base}])
   await context.addInitScript(value=>localStorage.setItem('quickstart.theme.preference',value),theme)
   let fixture
   await context.route('**/*',async route=>{
    const request=route.request(),url=new URL(request.url())
    if(url.origin!==base)return route.abort()
    if(url.pathname.startsWith('/luci-static/quickstart/')){
     const file=path.resolve(assets,url.pathname.slice('/luci-static/quickstart/'.length))
     if(!file.startsWith(path.resolve(assets)+path.sep))return route.abort()
     if(fs.existsSync(file)&&fs.statSync(file).isFile())return route.fulfill({path:file,contentType:file.endsWith('.js')?'application/javascript':file.endsWith('.css')?'text/css':file.endsWith('.json')?'application/json':undefined})
    }
    if(url.pathname==='/cgi-bin/luci/istore/storage/v1/inventory/'&&request.method()==='GET'){
     if(!fixture){const response=await route.fetch(),wire=await response.json();fixture=replayInventory(wire.result);report.replayed.push({tag,diskId:fixture.disk.id,rangeId:fixture.range.id,bytes:fixture.range.capacity.blockBytes})}
     return route.fulfill({status:200,contentType:'application/json',body:JSON.stringify(envelope(fixture.snapshot))})
    }
    if(url.pathname==='/cgi-bin/luci/istore/storage/v1/editor/inspect/'&&request.method()==='POST'){
     const body=request.postDataJSON()
     assert.equal(body.diskId,fixture.disk.id)
     if(body.rangeId!==undefined)assert.equal(body.rangeId,fixture.range.id)
     fixture.replayedScope=body.rangeId?'explicit-range':'single-free-range-disk';report.replayed.at(-1).scope=fixture.replayedScope
     return route.fulfill({status:200,contentType:'application/json',body:JSON.stringify(envelope({scope:{diskId:body.diskId,rangeId:body.rangeId,baseline:'ui-replay-baseline'},resources:fixture.snapshot.resources,ready:{signature:'ui-replay-ready-signature',expiresAt:future()}}))})
    }
    if(url.pathname==='/cgi-bin/luci/istore/storage/v1/editor/plans/'&&request.method()==='POST'){
     const body=request.postDataJSON();assert.ok(body.operations.length>0)
     return route.fulfill({status:200,contentType:'application/json',body:JSON.stringify(envelope(preview(body,fixture.snapshot.resources,fixture.disk)))})
    }
    if(!['GET','HEAD'].includes(request.method())){
     let body;try{body=request.postDataJSON()}catch{}
     const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(item=>item.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(item.params?.[1]+'.'+item.params?.[2]))
     if(!rpc&&!url.pathname.endsWith('/raid/detail/')){report.blocked.push(url.pathname);if(url.pathname.endsWith('/layout/apply/'))report.storageApplyCount++;return route.abort()}
    }
    return route.continue()
   })
   page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',error=>report.errors.push(tag+' '+error.message))
   const check=(name,value)=>{assert.ok(value,tag+' '+name);report.checks.push(tag+' '+name);save()}
   const shot=async name=>{check(name+' has no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=tag+'-'+name+'.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);save()}
   await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=disks')
   await page.locator('.storage-disk-heading').first().waitFor();await page.evaluate(()=>document.fonts.ready)
   const target=page.locator('[data-storage-device-path="/dev/sdb"] [data-storage-region-id]').filter({hasText:'未分配'}).first()
   await target.click();const detail=page.locator('[data-storage-detail]');await detail.waitFor();await detail.getByRole('button',{name:/^创建分区/}).click()
   const editor=page.locator('[data-disk-manager]');await editor.waitFor();await editor.getByRole('button',{name:'检查并开始调整',exact:true}).click()
   const planner=editor.locator('.up-drafts');await planner.waitFor()
   check('qualified range creates one default in-memory draft',await planner.locator('[data-draft]').count()===1&&await editor.getByText('待应用 1 项修改',{exact:true}).count()===1)
   const slider=planner.getByRole('slider',{name:/新分区.*容量/}).first()
   check('capacity slider keeps 4 MiB alignment and half/all actions',await slider.getAttribute('step')==='4'&&await planner.getByRole('button',{name:'一半',exact:true}).count()===1&&await planner.getByRole('button',{name:'使用全部',exact:true}).count()===1)
   await planner.getByRole('button',{name:'增加新分区数量',exact:true}).click()
   check('plus divides the same range into two drafts without writing',await planner.locator('[data-draft]').count()===2)
   const first=planner.locator('[data-draft]').first();await first.locator('.up-select').click();const advanced=first.locator('.ac-advanced');if(!await advanced.getAttribute('open'))await advanced.locator('summary').click()
   await advanced.getByLabel('分区名称（可选）').fill('照片与下载')
   await slider.focus();await page.keyboard.press('ArrowLeft')
   check('keyboard resize and optional GPT name remain in the draft',Number(await slider.inputValue())%4===0&&await advanced.getByLabel('分区名称（可选）').inputValue()==='照片与下载')
   await shot('planning')
   await editor.getByRole('button',{name:'核对并应用',exact:true}).click();const review=editor.locator('.de-review');await review.waitFor()
   check('review lists every draft, starts disabled, and has no duplicate global footer',await review.locator('.de-operations li').count()===2&&await review.getByRole('button',{name:'应用方案',exact:true}).isDisabled()&&await editor.locator(':scope > .de-footer [data-editor-back]').count()===0)
   await shot('review')
   await review.getByRole('button',{name:'返回修改',exact:true}).click();await planner.waitFor()
   check('back from review retains name and two drafts',await planner.locator('[data-draft]').count()===2&&await advanced.getByLabel('分区名称（可选）').inputValue()==='照片与下载')
   await editor.getByRole('button',{name:'关闭硬盘管理',exact:true}).click();const exit=editor.locator('[data-exit-confirmation]');await exit.waitFor()
   check('closing a draft opens the two-action discard confirmation',await exit.getByRole('button',{name:'继续编辑',exact:true}).count()===1&&await exit.getByRole('button',{name:'放弃修改并返回',exact:true}).count()===1)
   await shot('exit-confirmation')
   await exit.getByRole('button',{name:'继续编辑',exact:true}).click();check('continue editing restores focus inside the editor',await editor.evaluate(element=>element.contains(document.activeElement)))
   await page.keyboard.press('Escape');await exit.waitFor();await exit.getByRole('button',{name:'放弃修改并返回',exact:true}).click();await editor.waitFor({state:'hidden'});await detail.waitFor()
   check('explicit discard returns to the originating storage detail',await detail.locator('#storage-detail-title').innerText()===(fixture.replayedScope==='explicit-range'?'分区空间详情':'硬盘概览'))
   await context.close()
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);assert.equal(report.storageApplyCount,0)
  report.status='passed-candidate-qualified-range-ui-replay-readonly';save()
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});save();throw error}finally{await browser.close()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storageApplyCount:report.storageApplyCount}))
})().catch(error=>{console.error(error.message);process.exitCode=1})
