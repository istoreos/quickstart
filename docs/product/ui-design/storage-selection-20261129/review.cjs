// DESIGN ONLY: resource selection and detail navigation; no disk operations.
const {chromium}=require('/config/playwright-runner/node_modules/playwright')
const fs=require('fs'),path=require('path'),assert=require('node:assert/strict')
const dir=process.env.OUTPUT_DIR||__dirname+'/round-1'
fs.mkdirSync(dir,{recursive:true})
;(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 const result={checks:[],failures:[],errors:[],network:[],screens:[]}
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme
   const context=await browser.newContext({viewport:{width,height:1000},locale:'zh-CN'})
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme)
   await context.route('**/*',route=>{
    const u=new URL(route.request().url())
    if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){result.network.push(u.origin+u.pathname);return route.abort()}
    return route.continue()
   })
   const page=await context.newPage()
   page.setDefaultTimeout(6500)
   page.on('pageerror',e=>result.errors.push(tag+' '+e.message))
   const row=id=>page.locator('[data-storage-disk="'+id+'"]')
   const part=id=>page.locator('[data-storage-part="'+id+'"]')
   const flow=()=>page.locator('[data-disk-flow]')
   const active=()=>page.locator('.sw-disk-maps [aria-pressed=true]')
   const check=(name,value)=>{assert.ok(value,name);result.checks.push(tag+' '+name)}
   const storage=async(query='')=>page.goto('http://127.0.0.1:5180/storage?review=pools&presentation=1&identity-scene=a&theme='+theme+'&'+query,{waitUntil:'networkidle'})
   const close=async()=>{await flow().getByRole('button',{name:'关闭硬盘操作',exact:true}).click();await flow().waitFor({state:'detached'})}
   const selectedDisk=async(id)=>{
    check('one whole selection '+id,await active().count()===1&&await row(id).locator('.sw-disk-label').getAttribute('aria-pressed')==='true')
    check('whole card state '+id,await row(id).evaluate(e=>e.classList.contains('whole-selected')&&!e.classList.contains('contains-selection')))
    check('whole visible label '+id,await row(id).locator('[data-whole-selected]').count()===1)
    check('no child falsely selected '+id,await row(id).locator('.sw-part[aria-pressed=true]').count()===0)
   }
   const selectedPart=async(id,disk)=>{
    check('one part selection '+id,await active().count()===1&&await part(id).getAttribute('aria-pressed')==='true')
    check('parent softly identified '+id,await row(disk).evaluate(e=>e.classList.contains('contains-selection')&&!e.classList.contains('whole-selected')))
    check('whole button not pressed '+id,await row(disk).locator('.sw-disk-label').getAttribute('aria-pressed')==='false')
    check('selected marker visible '+id,await part(id).locator('.sw-part-selection').count()===1)
    check('selected block has visible inset border '+id,await part(id).evaluate(e=>getComputedStyle(e).boxShadow!=='none'))
   }
   const screenshot=async(name)=>{
    const file=name+'-'+tag+'.png'
    await page.screenshot({path:path.join(dir,file),animations:'disabled'})
    result.screens.push(file)
    check(name+' no document overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))
   }
   const step=async(name,work)=>{
    try{await work()}catch(e){result.failures.push({tag,name,error:e.message});await page.screenshot({path:path.join(dir,'failure-'+name+'-'+tag+'.png')}).catch(()=>{});fs.writeFileSync(path.join(dir,'failure-'+name+'-'+tag+'.txt'),await page.locator('body').innerText().catch(()=>''))}
   }
   await step('plain-entry',async()=>{
    await storage()
    check('ordinary entry has no default selection',await active().count()===0)
    check('ordinary entry no detail drawer',await flow().count()===0)
    await screenshot('plain-entry')
   })
   await step('home-disk-and-detail-sync',async()=>{
    await page.goto('http://127.0.0.1:5180/?presentation=1&identity-scene=a&theme='+theme,{waitUntil:'networkidle'})
    await page.getByRole('button',{name:'查看硬盘 sdb',exact:true}).click()
    await page.locator('[data-home-disk-dialog]').getByRole('button',{name:'前往磁盘管理',exact:false}).click()
    await row('sdb').locator('[data-whole-selected]').waitFor()
    await selectedDisk('sdb')
    check('handoff does not open drawer',await flow().count()===0)
    check('handoff scroll exposes selected header',await row('sdb').locator('.sw-disk-label').evaluate(e=>{const b=e.getBoundingClientRect();return b.bottom>0&&b.top<innerHeight}))
    check('visible whole card border',await row('sdb').evaluate(e=>{const s=getComputedStyle(e);return s.borderTopColor===s.getPropertyValue('--sw-accent').trim()||s.boxShadow!=='none'}))
    const colors=await row('sdb').locator('.sw-part').evaluateAll(es=>es.map(e=>getComputedStyle(e).background))
    await screenshot('home-whole-selected')
    await row('sdb').locator('.sw-disk-label').click()
    await flow().locator('[data-whole-disk]').waitFor()
    await selectedDisk('sdb')
    await flow().locator('[data-disk-part=sdb1]').click()
    await selectedPart('sdb1','sdb')
    check('detail points at same partition',(await flow().innerText()).includes('sdb1'))
    await flow().getByRole('button',{name:'返回硬盘概览',exact:true}).click()
    await flow().locator('[data-whole-disk]').waitFor()
    await selectedDisk('sdb')
    await flow().locator('[data-disk-part=sdb-free]').click()
    await selectedPart('sdb-free','sdb')
    await close()
    await selectedPart('sdb-free','sdb')
    check('free stripe preserved',await part('sdb-free').evaluate(e=>getComputedStyle(e).backgroundImage.includes('repeating-linear-gradient')))
    check('purpose colors unchanged',JSON.stringify(await row('sdb').locator('.sw-part').evaluateAll(es=>es.map(e=>getComputedStyle(e).background)))===JSON.stringify(colors))
    check('free range context names disk',(await row('sdb').locator('.sw-selected-context').innerText()).includes('SDB · 未分配空间 · 32 GiB'))
    await screenshot('free-selected')
    await part('sdb1').click();await close();await selectedPart('sdb1','sdb')
    check('close focuses current selected control',await part('sdb1').evaluate(e=>document.activeElement===e))
    await screenshot('partition-selected')
    await row('sdc').locator('.sw-disk-label').click();await close();await selectedDisk('sdc')
    check('old inbound disk not highlighted',await row('sdb').evaluate(e=>!e.classList.contains('whole-selected')&&!e.classList.contains('contains-selection')))
    check('old location badge removed',await page.getByText('当前定位',{exact:true}).count()===0)
    await screenshot('another-disk-selected')
    await part('sda1').focus();await part('sda1').press('Enter');await close();await selectedPart('sda1','sda')
    check('system protection remains visible',(await row('sda').innerText()).includes('系统分区受保护'))
    await screenshot('system-part-selected')
    check('selection creates no pending writes',await page.locator('.sw-pending').count()===0)
   })
   await step('replaced-free-resource',async()=>{
    await storage('part=sdd-free')
    await flow().getByRole('button',{name:'创建分区',exact:true}).click()
    const editor=flow().locator('[data-disk-manager]')
    await editor.locator('[data-draft]').first().waitFor()
    check('opening a plan does not write',await editor.getAttribute('data-layout-writes')==='0')
    await editor.getByRole('button',{name:'核对方案',exact:true}).click()
    await editor.getByText('我已核对来源、容量、用途，以及新建后不自动挂载。',{exact:true}).locator('input').check()
    await editor.getByRole('button',{name:'应用方案',exact:true}).click()
    await editor.getByRole('heading',{name:'调整已完成',exact:true}).waitFor()
    check('removed free resource not falsely selected',await part('sdd-free').count()===0)
    await selectedDisk('sdd')
    await editor.getByRole('button',{name:'完成并返回',exact:true}).click()
    await flow().locator('[data-whole-disk]').waitFor()
    await selectedDisk('sdd')
    await flow().locator('[data-disk-part=sdd1]').click();await selectedPart('sdd1','sdd')
    await close();await selectedPart('sdd1','sdd')
    await screenshot('new-part-selected')
   })
   await step('direct-links-and-navigation',async()=>{
    await storage('disk=sdb&part=sdc1')
    await flow().waitFor();await selectedPart('sdc1','sdc')
    check('actual partition wins over conflicting inbound disk',await row('sdb').locator('[aria-pressed=true]').count()===0)
    await flow().getByRole('button',{name:'返回硬盘概览',exact:true}).click()
    await selectedDisk('sdc');await close()
    await storage('disk=sdb');await selectedDisk('sdb')
    await page.reload({waitUntil:'networkidle'});await selectedDisk('sdb')
    check('reloaded whole deep link no drawer',await flow().count()===0)
    await page.getByRole('button',{name:'任务记录',exact:true}).click()
    await page.getByRole('button',{name:'硬盘与分区',exact:true}).click();await selectedDisk('sdb')
    await screenshot('whole-deep-link')
    await storage('disk=not-present')
    check('missing disk no fallback selection',await active().count()===0&&await flow().count()===0)
    check('missing disk explained',(await page.locator('body').innerText()).includes('未找到所选硬盘'))
    await storage('disk=sdb&part=not-present')
    check('missing part no fallback selection',await active().count()===0&&await flow().count()===0)
    await screenshot('missing-resource')
   })
   await context.close()
  }
  result.status=result.failures.length||result.errors.length||result.network.length?'failed':'passed-design-only'
 }finally{await browser.close();fs.writeFileSync(dir+'/review.json',JSON.stringify(result,null,2))}
 console.log(JSON.stringify({status:result.status,checks:result.checks.length,screens:result.screens.length,failures:result.failures,errors:result.errors,network:result.network}))
 if(result.status!=='passed-design-only')process.exitCode=1
})().catch(e=>{console.error(e);process.exitCode=1})
