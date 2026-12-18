// PROPOSAL ONLY. Fixed A layout, memory state, no device requests.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const base='http://127.0.0.1:5181',out=process.env.OUTPUT_DIR||path.join(__dirname,'round-1');fs.mkdirSync(out,{recursive:true});
const report={status:'running-proposal-only',checks:[],screens:[],failures:[],errors:[],network:[]};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2));
(async()=>{const health=await(await fetch(base+'/health')).json();assert.equal(health.owner,path.resolve(__dirname,'..'));report.health=health;
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 try{for(const width of [1440,390])for(const theme of ['light','dark'])for(const entry of ['home','advanced','normal-A']){
  const tag=[width,theme,entry].join('-'),context=await browser.newContext({viewport:{width,height:width===390?780:900},hasTouch:width===390,isMobile:width===390,locale:'zh-CN'});await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
  await context.route('**/*',route=>{const u=new URL(route.request().url());if(u.origin!==base||u.pathname.startsWith('/cgi-bin/')){report.network.push({tag,path:u.origin+u.pathname,method:route.request().method()});return route.abort()}return route.continue()});
  const page=await context.newPage();page.setDefaultTimeout(8000);page.on('pageerror',e=>report.errors.push({tag,error:e.message}));
  const flow=()=>page.locator('[data-sandbox-prototype]'),dialog=()=>page.getByRole('dialog').filter({has:flow()}),foot=()=>dialog().locator('footer').last(),main=()=>foot().locator('button.primary'),body=()=>flow().locator('xpath=ancestor::*[contains(@class,"sc-body") or contains(@class,"ssb-modal-body")][1]');
  const check=(name,ok)=>{assert.ok(ok,name);report.checks.push(tag+' '+name);save()};
  const shot=async(name)=>{const file=tag+'-'+name+'.png';await page.screenshot({path:path.join(out,file),animations:'disabled'});report.screens.push(file);check(name+' single dialog',await page.getByRole('dialog').count()===1);check(name+' no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));check(name+' footer within viewport',await foot().evaluate(n=>{const r=n.getBoundingClientRect();return r.top>=0&&r.bottom<=innerHeight+1}));save()};
  const more=async()=>{const el=flow().locator('[data-sandbox-more]');if(!await el.evaluate(n=>n.open))await el.locator('summary').click()};
  try{
   const scene=entry==='normal-A'?'sandbox-running':'sandbox-reset-mount-config';
   const url=entry==='home'?base+'/?sandbox-demo=1&pool-scene='+scene+'&presentation=1':base+'/storage?review=pools&tab=pools&pool=apps&business=sandbox&pool-scene='+scene+'&presentation=1';
   await page.goto(url,{waitUntil:'networkidle'});await flow().waitFor();await page.evaluate(()=>document.fonts.ready);
   const expectedPoints=entry==='normal-A'?1:2;
   check('running same selected sandbox',await flow().locator('.ssb-state').innerText()==='使用中'&&(await flow().innerText()).includes('我的沙箱')&&(await flow().innerText()).includes('EXT4'));
   check('original point rows present',await flow().locator('.ssb-point').count()===expectedPoints);
   const row=page.locator('[data-review-volume=sandbox-space]'),rowBefore=await row.count()?await row.innerText():null;
   await more();await flow().locator('[data-reset-maintenance-entry]').scrollIntoViewIfNeeded();
   const scrollBefore=await body().evaluate(n=>n.scrollTop);
   await flow().locator('[data-reset-maintenance-entry]').click();
   check('exact normal A target and impact retained',(await flow().innerText()).includes('我的沙箱')&&(await flow().innerText()).includes('清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。'));
   check('review has not submitted or rebooted',await flow().getAttribute('data-reset-submissions')==='0'&&await flow().getAttribute('data-reset-reboots')==='0');
   if(entry!=='normal-A'){
    check('mount difference explains why reset stops',await flow().locator('[data-reset-config-blocked]').count()===1&&(await flow().innerText()).includes('可能无法自动挂载')&&(await flow().innerText()).includes('不会自动改写挂载配置'));
    check('no continue or automatic repair affordance',await main().innerText()==='暂不能重置'&&await main().isDisabled()&&await flow().getByRole('button',{name:/忽略|仍然重置|自动修复|同步配置/}).count()===0);
    const original=await main().elementHandle();await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));await page.waitForTimeout(650);
    check('visibility refresh preserves blocked flow and button node',await original.evaluate(n=>n.isConnected&&n===document.querySelector('[data-sandbox-prototype]').closest('[role="dialog"]').querySelector('footer button.primary'))&&await main().isDisabled());
    await flow().focus();await page.keyboard.press('Enter');check('keyboard cannot submit blocked reset',await flow().getAttribute('data-reset-submissions')==='0'&&await flow().getAttribute('data-reset-reboots')==='0');
   }else check('normal A reset remains available',await main().isEnabled()&&await main().innerText()==='重置沙箱并重启（演示）'&&await flow().locator('[data-reset-config-blocked]').count()===0);
   await shot('review');
   await foot().getByRole('button',{name:'返回',exact:true}).click();await flow().locator('[data-reset-maintenance-entry]').waitFor();
   check('return restores entry focus',await flow().locator('[data-reset-maintenance-entry]').evaluate(n=>n===document.activeElement));
   check('return restores inner scroll',Math.abs(await body().evaluate(n=>n.scrollTop)-scrollBefore)<=2);
   check('return preserves points and other actions',await flow().locator('.ssb-point').count()===expectedPoints&&await flow().locator('.ssb-point').first().getByRole('button',{name:'恢复',exact:true}).isEnabled());
   check('return does not change target or create reset job',await flow().getAttribute('data-reset-submissions')==='0'&&(rowBefore===null||await row.innerText()===rowBefore));
   if(entry==='normal-A'){
    await flow().locator('[data-reset-maintenance-entry]').click();await main().click();await page.waitForFunction(()=>document.querySelector('[data-sandbox-prototype]')?.textContent.includes('已重置并模拟重启'));
    check('normal A explicit confirmation runs exactly once',await flow().getAttribute('data-reset-submissions')==='1'&&await flow().getAttribute('data-reset-reboots')==='1');
    check('normal A keeps original point',await flow().locator('.ssb-point').count()===1&&(await flow().innerText()).includes('安装软件前'));
   }
   await shot('returned');await foot().getByRole('button',{name:'返回',exact:true}).click();await page.waitForTimeout(100);
   check('close unlocks original page',await flow().count()===0&&await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   check('close preserves page route',new URL(page.url()).pathname===(entry==='home'?'/':'/storage'));
  }catch(e){report.failures.push({tag,error:e.message});await page.screenshot({path:path.join(out,tag+'-failure.png')}).catch(()=>{});save()}finally{await context.close()}
 }}finally{await browser.close();report.status=report.failures.length||report.errors.length||report.network.length?'failed-proposal':'passed-proposal-only';save()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,failures:report.failures,errors:report.errors,network:report.network}));if(report.status!=='passed-proposal-only')process.exitCode=1;
})().catch(e=>{report.status='failed-proposal';report.failures.push({error:e.message});save();console.error(e);process.exitCode=1});
