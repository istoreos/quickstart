// DESIGN ONLY: selected-resource information and action scope, no device I/O.
const {chromium}=require('/config/playwright-runner/node_modules/playwright'),fs=require('fs'),path=require('path'),assert=require('node:assert/strict')
const dir=process.env.OUTPUT_DIR||__dirname+'/round-1';fs.mkdirSync(dir,{recursive:true})
;(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']})
 const result={checks:[],failures:[],errors:[],network:[],screens:[]}
 try{
 for(const width of [1440,390])for(const theme of ['light','dark']){
  const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:1000},locale:'zh-CN'})
  await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme)
  await context.route('**/*',r=>{const u=new URL(r.request().url());if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){result.network.push(u.origin+u.pathname);return r.abort()}return r.continue()})
  const page=await context.newPage();page.setDefaultTimeout(6500);page.on('pageerror',e=>result.errors.push(tag+' '+e.message))
  const flow=()=>page.locator('[data-disk-flow]'),resource=()=>flow().locator('[data-resource-id]'),check=(n,v)=>{assert.ok(v,n);result.checks.push(tag+' '+n)}
  const go=async(part,extra='')=>{await page.goto('http://127.0.0.1:5180/storage?review=pools&presentation=1&identity-scene=a&part='+part+'&theme='+theme+extra,{waitUntil:'networkidle'});await resource().waitFor()}
  const shot=async n=>{const f=n+'-'+tag+'.png';await page.screenshot({path:path.join(dir,f),animations:'disabled'});result.screens.push(f);check(n+' one dialog',await page.getByRole('dialog').count()===1);check(n+' no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))}
  const scoped=async id=>{check('detail bound to '+id,await resource().getAttribute('data-resource-id')===id);check('no whole-disk actions in '+id,await resource().getByRole('button',{name:/调整整块硬盘|硬盘健康与检测/}).count()===0)}
  const step=async(n,f)=>{try{await f()}catch(e){result.failures.push({tag,name:n,error:e.message});await page.screenshot({path:path.join(dir,'failure-'+n+'-'+tag+'.png')}).catch(()=>{});fs.writeFileSync(path.join(dir,'failure-'+n+'-'+tag+'.txt'),await page.locator('body').innerText().catch(()=>''))}}
  await step('free-range',async()=>{
   await go('sdb-free');await scoped('sdb-free')
   check('free header names actual object',await flow().getByRole('heading',{name:'未分配空间',exact:true}).count()===1)
   check('header does not use whole capacity',(await flow().locator(':scope > header').innerText()).includes('所在硬盘：SDB')&&!(await flow().locator(':scope > header').innerText()).includes('128 GiB'))
   check('selected capacity primary',await resource().getByRole('heading',{name:'32 GiB 可用',exact:true}).count()===1)
   check('precise free range',(await resource().locator('.spr-facts').innerText()).includes('96 GiB – 128 GiB'))
   check('free only offers scoped create',await resource().getByRole('button',{name:'创建分区',exact:true}).isEnabled()&&await resource().getByRole('button',{name:/格式化|删除|挂载/}).count()===0)
   await shot('free-scope')
   await resource().getByText('技术信息',{exact:true}).click()
   check('free has no invented block node',(await resource().innerText()).includes('/dev/sdb')&&!(await resource().innerText()).includes('/dev/sdb-free'))
   await resource().getByRole('button',{name:'创建分区',exact:true}).click()
   const editor=flow().locator('[data-disk-manager]');await editor.locator('[data-draft]').first().waitFor()
   check('create remains in 32 GiB range',(await editor.innerText()).includes('所选范围 32 GiB'))
   check('opening does not write',await editor.getAttribute('data-layout-writes')==='0')
  })
  await step('mounted-partition',async()=>{
   await go('sdb1');await scoped('sdb1')
   check('partition header',await flow().getByRole('heading',{name:'分区信息',exact:true}).count()===1)
   check('partition identity primary',(await resource().locator('h2').innerText()).includes('sdb1 · 照片与下载'))
   const facts=await resource().locator('.spr-facts').innerText()
   check('partition facts include fs size usage and mount',facts.includes('文件系统')&&facts.includes('EXT4')&&facts.includes('32 GiB')&&facts.includes('12 GiB / 32 GiB')&&facts.includes('/mnt/photos'))
   check('main action opens selected files',await resource().getByRole('button',{name:'打开文件',exact:true}).isEnabled())
   await shot('mounted-partition')
   await resource().getByText('更多分区操作',{exact:true}).click()
   check('partition maintenance available',await resource().getByRole('button',{name:'卸载',exact:true}).count()===1&&await resource().getByRole('button',{name:'格式化',exact:true}).count()===1&&await resource().getByRole('button',{name:'删除分区',exact:true}).count()===1)
   await flow().getByRole('button',{name:'返回硬盘概览',exact:true}).click()
   check('whole operations remain on overview',await flow().getByRole('button',{name:'调整分区',exact:false}).count()===1&&await flow().getByRole('button',{name:'硬盘健康与检测',exact:false}).count()===1)
  })
  await step('unmounted-partition',async()=>{
   await go('sdc1');await scoped('sdc1')
   check('existing filesystem primary action preserves files',await resource().getByRole('button',{name:'挂载并保留文件',exact:true}).isEnabled())
   check('unmounted use is not reported as live',(await resource().locator('.spr-facts').innerText()).includes('挂载后查看用量')&&!(await resource().locator('.spr-facts').innerText()).includes('24 GiB /'))
   await shot('unmounted-partition')
   await resource().getByRole('button',{name:'挂载并保留文件',exact:true}).click()
   check('mount flow uses selected partition',(await flow().innerText()).includes('sdc1')&&(await flow().innerText()).includes('保留'))
  })
  await step('owned-partition',async()=>{
   await go('sdb2');await scoped('sdb2')
   check('owned partition fs and owner visible',(await resource().locator('.spr-facts').innerText()).includes('LVM2_member')&&(await resource().innerText()).includes('LightHost'))
   check('owned partition only module handoff',await resource().getByRole('button',{name:'查看关联存储池',exact:true}).count()===1&&await resource().getByRole('button',{name:/格式化|删除|挂载/}).count()===0)
   await shot('owned-partition')
  })
  await step('system-partition',async()=>{
   await go('sda1');await scoped('sda1')
   check('protected partition identifiable',(await resource().locator('h2').innerText()).includes('sda1')&&(await resource().innerText()).includes('系统保护'))
   check('protected partition no destructive actions',await resource().getByRole('button',{name:/格式化|删除|创建/}).count()===0)
   await shot('protected-partition')
  })
  await step('whole-filesystem',async()=>{
   await go('sdc','&detail-case=whole-mounted')
   check('whole filesystem distinguished from partition',await flow().getByRole('heading',{name:'文件系统信息',exact:true}).count()===1)
   check('whole filesystem not falsely editable partition',await resource().getByRole('button',{name:/删除分区|格式化/}).count()===0)
   await shot('whole-filesystem')
  })
  await context.close()
 }
 result.status=result.failures.length||result.errors.length||result.network.length?'failed':'passed-design-only'
 }finally{await browser.close();fs.writeFileSync(dir+'/review.json',JSON.stringify(result,null,2))}
 console.log(JSON.stringify({status:result.status,checks:result.checks.length,screens:result.screens.length,failures:result.failures,errors:result.errors,network:result.network}));if(result.status!=='passed-design-only')process.exitCode=1
})().catch(e=>{console.error(e);process.exitCode=1})
