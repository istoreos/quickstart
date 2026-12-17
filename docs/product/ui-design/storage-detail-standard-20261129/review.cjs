// DESIGN ONLY: object hierarchy, capacity, action scope, navigation and accessible detail tokens.
const {chromium}=require('/config/playwright-runner/node_modules/playwright'),fs=require('fs'),path=require('path'),assert=require('node:assert/strict')
const dir=process.env.OUTPUT_DIR||__dirname+'/round-1';fs.mkdirSync(dir,{recursive:true})
;(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 const result={checks:[],failures:[],errors:[],network:[],screens:[]}
 try{for(const width of [1440,390])for(const theme of ['light','dark']){
  const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:900},locale:'zh-CN',permissions:['clipboard-read','clipboard-write']})
  await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme)
  await context.route('**/*',r=>{const u=new URL(r.request().url());if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){result.network.push(u.origin+u.pathname);return r.abort()}return r.continue()})
  const page=await context.newPage();page.setDefaultTimeout(6000);page.on('pageerror',e=>result.errors.push(tag+' '+e.message))
  const flow=()=>page.locator('[data-disk-flow]'),resource=()=>flow().locator('[data-resource-id]:visible'),footer=()=>flow().locator(':scope > footer'),check=(n,v)=>{assert.ok(v,n);result.checks.push(tag+' '+n)}
  const go=async(q='part=sdb1')=>{await page.goto('http://127.0.0.1:5180/storage?review=pools&presentation=1&identity-scene=a&theme='+theme+'&'+q,{waitUntil:'networkidle'});await resource().waitFor()}
  const shot=async n=>{const f=n+'-'+tag+'.png';await page.screenshot({path:path.join(dir,f),animations:'disabled'});result.screens.push(f);check(n+' one dialog',await page.getByRole('dialog').count()===1);check(n+' document fits',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));check(n+' drawer fits',await flow().evaluate(e=>e.scrollWidth<=e.clientWidth+1))}
  const step=async(n,f)=>{try{await f()}catch(e){result.failures.push({tag,name:n,error:e.message});await page.screenshot({path:path.join(dir,'failure-'+n+'-'+tag+'.png')}).catch(()=>{});fs.writeFileSync(path.join(dir,'failure-'+n+'-'+tag+'.txt'),await flow().innerText().catch(()=>''))}}
  const primary=()=>footer().locator('.sd-primary')
  await step('mounted-summary',async()=>{
   await go();check('single resource title',await flow().getByRole('heading',{level:2}).count()===1&&(await flow().getByRole('heading',{level:2}).innerText())==='sdb1 · 照片与下载')
   check('parent identity remains compact',(await flow().locator(':scope > header').innerText()).includes('所在硬盘：SDB · 应用 SSD'))
   check('capacity bar uses measured values',await resource().getByRole('progressbar').getAttribute('value')==='12'&&await resource().getByRole('progressbar').getAttribute('max')==='32')
   check('used total and measured available visible',(await resource().innerText()).includes('已使用 12 GiB / 总计 32 GiB')&&(await resource().innerText()).includes('可用 18.4 GiB'))
   check('mounted path shown only once',(await resource().innerText()).split('/mnt/photos').length===2)
   check('boot binding not duplicated',(await resource().innerText()).includes('已配置'))
   check('only two collapsed groups',await resource().locator('details').count()===2&&await resource().locator('details[open]').count()===0)
   check('only one primary in fixed footer',await flow().locator('button.primary:visible').count()===1&&await primary().innerText()==='打开文件'&&await footer().getByRole('button').count()===2)
   check('no permanent LVM tutorial',!(await resource().innerText()).includes('无需创建池'))
   check('no whole disk actions',await resource().getByRole('button',{name:/调整整块硬盘|硬盘健康/}).count()===0)
   await resource().getByRole('button',{name:'复制挂载目录',exact:true}).click();check('copy feedback visible',(await resource().getByRole('status').innerText()).includes('已复制'));check('clipboard matches selected partition',await page.evaluate(()=>navigator.clipboard.readText())==='/mnt/photos')
   const dimensions=await flow().evaluate(e=>({width:e.getBoundingClientRect().width,buttons:[...e.querySelectorAll('button,summary')].filter(n=>n.getClientRects().length).map(n=>({text:n.textContent.trim(),h:n.getBoundingClientRect().height,w:n.getBoundingClientRect().width})),font:getComputedStyle(e.querySelector('.sd-usage')).fontSize,helper:getComputedStyle(e.querySelector('.sd-hint')).fontSize}))
   check('detail drawer size matches viewport',Math.abs(dimensions.width-(width<600?width:480))<2)
   check('visible interaction targets at least 44px',dimensions.buttons.every(n=>n.h>=43.5&&n.w>=43.5))
   check('body and helper type sizes',dimensions.font==='14px'&&dimensions.helper==='12px')
   const contrast=await flow().evaluate(e=>{const rgb=c=>c.match(/[\d.]+/g).slice(0,3).map(Number),lum=c=>rgb(c).map(x=>{x/=255;return x<=.04045?x/12.92:((x+.055)/1.055)**2.4}).reduce((s,x,i)=>s+x*[.2126,.7152,.0722][i],0),ratio=(a,b)=>{const x=lum(a),y=lum(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05)},bg=getComputedStyle(e).backgroundColor;return [...e.querySelectorAll('.sd-usage,.sd-hint,.sd-facts dt,.sd-status .spr-state,.sd-fs,.sd-primary,header small')].filter(n=>n.getClientRects().length).map(n=>{const s=getComputedStyle(n);return {text:n.textContent.trim(),ratio:ratio(s.color,s.backgroundColor==='rgba(0, 0, 0, 0)'?bg:s.backgroundColor)}})})
   fs.writeFileSync(path.join(dir,'contrast-'+tag+'.json'),JSON.stringify(contrast,null,2));check('detail text and primary contrast at least 4.5',contrast.every(n=>n.ratio>=4.5))
   await shot('mounted-summary')
   await primary().click();check('file handoff retains selected directory',(await page.locator('body').innerText()).includes('/mnt/photos'))
  })
  await step('maintenance-navigation',async()=>{
   await go();await resource().getByText('维护操作',{exact:true}).click();await resource().getByText('技术信息',{exact:true}).click()
   for(const n of ['卸载','格式化','重新规划用途','删除分区','设置文件共享 ›','系统挂载设置 ›','名称与提醒 ›'])check('maintenance entry '+n,await resource().getByRole('button',{name:n,exact:true}).count()===1)
   check('technical path is actual partition',(await resource().innerText()).includes('/dev/sdb1'))
   const body=flow().locator('.up-flow-body');await body.evaluate(e=>e.scrollTop=210);const scroll=await body.evaluate(e=>e.scrollTop),before=await footer().boundingBox()
   check('footer stays in viewport',before.y+before.height<=901)
   await resource().getByRole('button',{name:'卸载',exact:true}).click();check('same drawer enters unmount',await page.getByRole('dialog').count()===1&&(await flow().getByRole('heading',{level:2}).first().innerText())==='卸载文件系统')
   await footer().getByRole('button',{name:'返回',exact:true}).click();await resource().waitFor()
   check('return keeps selected object',await resource().getAttribute('data-resource-id')==='sdb1')
   check('return keeps both groups expanded',await resource().locator('details[open]').count()===2)
   check('return restores scroll',Math.abs(await body.evaluate(e=>e.scrollTop)-scroll)<2)
   check('return restores origin focus',await resource().getByRole('button',{name:'卸载',exact:true}).evaluate(e=>e===document.activeElement))
   await shot('maintenance-expanded')
   await primary().focus();await page.keyboard.press('Tab');check('Tab wraps within drawer',await flow().getByRole('button',{name:'关闭硬盘操作',exact:true}).evaluate(e=>e===document.activeElement));await page.keyboard.press('Shift+Tab');check('Shift Tab wraps to footer',await primary().evaluate(e=>e===document.activeElement))
   await footer().getByRole('button',{name:'返回硬盘概览',exact:true}).click();check('whole disk operations stay in overview',await flow().getByRole('button',{name:'调整分区',exact:false}).count()===1)
  })
  await step('existing-files-unmounted',async()=>{
   await go('part=sdc1');check('existing EXT4 primary preserves files',await primary().innerText()==='挂载并保留文件'&&await primary().isEnabled());check('no fabricated live usage',await resource().getByRole('progressbar').count()===0&&(await resource().innerText()).includes('挂载后查看用量')&&!(await resource().innerText()).includes('已使用 24'))
   await shot('existing-files-unmounted');await primary().click();check('same object enters preserve mount',(await flow().innerText()).includes('sdc1')&&await flow().getByRole('heading',{name:'挂载并保留文件',exact:true}).count()===1&&await page.getByRole('dialog').count()===1)
   check('mount default automatic',await flow().getByRole('radio',{name:'自动生成（推荐）',exact:true}).isChecked());await footer().getByRole('button',{name:'返回',exact:true}).click();await resource().waitFor();check('mount return same object',await resource().getAttribute('data-resource-id')==='sdc1')
  })
  await step('free-space',async()=>{
   await go('part=sdb-free');check('free capacity and exact range',(await resource().innerText()).includes('32 GiB 可用')&&(await resource().innerText()).includes('96 GiB – 128 GiB'));check('only scoped create primary',await primary().innerText()==='创建分区'&&await resource().getByRole('button',{name:/格式化|删除|挂载/}).count()===0)
   await resource().getByText('技术信息',{exact:true}).click();check('free has no invented device node',(await resource().innerText()).includes('/dev/sdb')&&!(await resource().innerText()).includes('/dev/sdb-free'))
   await shot('free-space');await primary().click();const editor=flow().locator('[data-disk-manager]');await editor.locator('[data-draft]').first().waitFor();check('planner stays in selected free range',(await editor.innerText()).includes('所选范围 32 GiB')&&await editor.getAttribute('data-layout-writes')==='0')
  })
  await step('protected-and-owned',async()=>{
   for(const id of ['sda1','sdb2','sdc2']){await go('part='+id);check('title identifies '+id,(await flow().locator(':scope > header h2').innerText()).startsWith(id+' · '));check('protected/owned has no destructive actions '+id,await resource().getByRole('button',{name:/格式化|删除|创建|卸载/}).count()===0);if(id==='sda1')check('system has no primary',await primary().count()===0);else {check('managed only pool handoff '+id,await primary().innerText()==='查看关联存储池');await primary().click();check('owned handoff same dialog',await page.getByRole('dialog').count()===1&&(await flow().innerText()).includes('关联存储池'))}if(id==='sda1')await shot('protected-partition')}
  })
  await step('edge-cases',async()=>{
   const cases=[['usage-unknown','nvme0n1p1'],['filesystem-size-different','nvme0n1p1'],['fstab-path-different','nvme0n1p1'],['long-mount-path','nvme0n1p1'],['whole-mounted','sdc'],['whole-unmounted','sdc'],['uuid-duplicate','sdc'],['proof-unknown','sdc'],['offline','sdc1'],['read-error','sdc1'],['read-only','nvme0n1p1'],['tools-missing','nvme0n1p1'],['fstab-conflict','nvme0n1p1'],['fstab-unknown','nvme0n1p1'],['unsupported-fs','nvme0n1p1'],['foreign','sda1'],['app-busy','sdc']]
   for(const [c,id] of cases){await go('detail-case='+c+'&part='+id);check('edge identity '+c,await resource().getAttribute('data-resource-id')===id)
    if(['usage-unknown','offline','read-error'].includes(c))check('no stale/unknown progress '+c,await resource().getByRole('progressbar').count()===0)
    if(c==='usage-unknown')check('unknown usage explained',(await resource().innerText()).includes('用量待读取')&&!(await resource().innerText()).includes('可用 0'))
    if(c==='filesystem-size-different')check('partition and filesystem sizes distinct',(await resource().innerText()).includes('总计 96 GiB')&&(await resource().innerText()).includes('分区容量 119.2 GiB'))
    if(c==='fstab-path-different')check('different boot path retained',(await resource().innerText()).includes('/mnt/nvme')&&(await resource().innerText()).includes('/mnt/next-boot'))
    if(c==='fstab-conflict'||c==='fstab-unknown')check('boot status explicit '+c,(await resource().innerText()).includes(c==='fstab-conflict'?'存在冲突':'尚未核实'))
    if(['offline','read-error','unsupported-fs','tools-missing'].includes(c))check('unsafe primary disabled with reason '+c,await primary().isDisabled()&&await resource().locator('#sd-action-reason').isVisible())
    if(c==='whole-mounted'||c==='whole-unmounted'){check('whole filesystem not exposed as partition deletion',await resource().getByRole('button',{name:'删除分区',exact:true}).count()===0);if(c==='whole-unmounted')check('unique EXT4 without hardware serial can mount',await primary().isEnabled())}
    if(c==='uuid-duplicate'||c==='proof-unknown'){check('mounted directory can still be viewed '+c,await primary().innerText()==='打开文件'&&await primary().isEnabled());await resource().getByText('维护操作',{exact:true}).click();check('unverified identity blocks mount changes '+c,await resource().getByRole('button',{name:'卸载',exact:true}).isDisabled()&&(await resource().innerText()).includes(c==='uuid-duplicate'?'重复 UUID':'尚未核实'))}
    if(c==='tools-missing'){await resource().getByText('维护操作',{exact:true}).click();check('missing components installation entry',await resource().getByRole('button',{name:'从 iStore 安装组件 ›',exact:true}).isEnabled())}
    if(c==='read-only'||c==='app-busy'){await resource().getByText('维护操作',{exact:true}).click();if(c==='read-only')check('readonly blocks format/delete',await resource().getByRole('button',{name:'格式化',exact:true}).isDisabled()&&await resource().getByRole('button',{name:'删除分区',exact:true}).isDisabled());else check('app usage blocks unmount',await resource().getByRole('button',{name:'卸载',exact:true}).isDisabled()&&(await resource().innerText()).includes('Samba'))}
    if(c==='foreign')check('foreign structure no write primary',await primary().count()===0)
    if(['usage-unknown','filesystem-size-different','long-mount-path','offline','tools-missing','uuid-duplicate'].includes(c))await shot(c)
   }
  })
  await context.close()
 }
 result.status=result.failures.length||result.errors.length||result.network.length?'failed':'passed-design-only'
 }finally{await browser.close();fs.writeFileSync(dir+'/review.json',JSON.stringify(result,null,2))}
 console.log(JSON.stringify({status:result.status,checks:result.checks.length,screens:result.screens.length,failures:result.failures,errors:result.errors,network:result.network}));if(result.status!=='passed-design-only')process.exitCode=1
})().catch(e=>{console.error(e);process.exitCode=1})
