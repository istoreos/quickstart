// Read-only homepage mount-form acceptance. The mount-point recommendation is a POST-shaped read.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const out=process.env.QS_UI_OUT,base='http://192.168.30.7',sid=process.env.QS_REFRESH_SESSION
assert.ok(out&&sid);fs.mkdirSync(out,{recursive:false})
const report={status:'running',checks:[],screens:[],blocked:[],errors:[],storageApplyCount:0}
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n')
;(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390})
   await context.addCookies([{name:'sysauth_http',value:sid,url:base}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme)
   await context.route('**/*',route=>{const request=route.request(),url=new URL(request.url());if(url.origin!==base)return route.abort();if(['GET','HEAD'].includes(request.method()))return route.continue();let body;try{body=request.postDataJSON()}catch{}const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(item=>item.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(item.params?.[1]+'.'+item.params?.[2])),packageRead=url.pathname==='/cgi-bin/luci/istore/app/check/',mountName=url.pathname.endsWith('/editor/mount-point/');if(request.method()==='POST'&&(rpc||packageRead||mountName))return route.continue();report.blocked.push(request.method()+' '+url.pathname);save();return route.abort()})
   const page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',error=>report.errors.push(tag+' '+error.message))
   const inventory=await(await context.request.get(base+'/cgi-bin/luci/istore/storage/v1/inventory/')).json(),resources=inventory.result.resources
   const byId=new Map(resources.map(resource=>[resource.id,resource])),ancestor=(resource,kind)=>{const queue=[...(resource.parents||[])],seen=new Set;while(queue.length){const id=queue.shift();if(seen.has(id))continue;seen.add(id);const parent=byId.get(id);if(!parent)continue;if(parent.kind===kind)return parent;queue.push(...(parent.parents||[]))}}
   const target=resources.map(filesystem=>({filesystem,block:filesystem.kind==='partition'?filesystem:ancestor(filesystem,'partition')})).map(item=>({...item,disk:item.block&&ancestor(item.block,'disk')})).find(item=>item.filesystem.filesystem==='ext4'&&!item.filesystem.mounts.length&&item.block&&!item.block.protected&&!['incus','raid'].includes(item.block.owner)&&item.disk&&!item.disk.protected)
   assert.ok(target,tag+' requires one ordinary unmounted EXT4 fixture');const diskName=target.disk.currentPath.split('/').pop()
   await page.goto(base+'/cgi-bin/luci/admin/quickstart/');let opener=page.getByRole('button',{name:'查看硬盘 '+diskName,exact:true});if(!await opener.count()){const expand=page.getByRole('button',{name:'展开其余',exact:false});if(await expand.count())await expand.click();opener=page.getByRole('button',{name:'查看硬盘 '+diskName,exact:true})}await opener.click()
   const dialog=page.locator('[data-home-disk-dialog]'),row=dialog.locator('[data-quick-part="'+target.block.id.replaceAll('"','\\"')+'"]');await row.getByRole('button',{name:'手动挂载',exact:true}).click()
   const form=dialog.locator('[data-storage-mount-flow]');await form.waitFor();await form.locator('.storage-mount-recommended').filter({hasText:'/mnt/'}).waitFor()
   const check=(name,value)=>{assert.ok(value,tag+' '+name);report.checks.push(tag+' '+name);save()}
   check('recommended directory is the default',await form.getByRole('radio',{name:'自动生成（推荐）',exact:true}).isChecked())
   const boot=form.getByRole('checkbox',{name:/开机自动挂载/});check('boot mount defaults enabled',await boot.isChecked())
   check('mount and boot groups share content edges',await form.evaluate(root=>{const location=root.querySelector('.storage-mount-location').getBoundingClientRect(),boot=root.querySelector('.storage-mount-boot').getBoundingClientRect();return Math.abs(location.left-boot.left)<=1&&Math.abs(location.right-boot.right)<=1}))
   check('mount form fits the viewport',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))
   await boot.uncheck();check('boot mount remains an explicit opt-out',!await boot.isChecked());await boot.check()
   await form.getByRole('radio',{name:'手动设置',exact:true}).check();check('manual directory remains available',await form.getByLabel('挂载目录',{exact:true}).isVisible());await form.getByRole('radio',{name:'自动生成（推荐）',exact:true}).check()
   const screenshot=tag+'-home-mount.png';await page.screenshot({path:path.join(out,screenshot)});report.screens.push(screenshot);save();await context.close()
  }
  assert.deepEqual(report.blocked,[]);assert.deepEqual(report.errors,[]);report.status='passed-installed-native-home-mount-readonly';save();console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storageApplyCount:0}))
 }finally{await browser.close()}
})().catch(error=>{report.status='failed';report.failure=String(error.stack||error).replaceAll(sid,'[redacted]');save();console.error(error.message);process.exitCode=1})
