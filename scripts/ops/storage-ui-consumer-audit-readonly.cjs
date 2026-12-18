// Native unavailable capabilities only; visual observations are gaps, not A acceptance.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const out=process.env.QS_UI_OUT,base='http://192.168.30.7';assert.ok(out);fs.mkdirSync(out);
const secret=JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const report={status:'running',scope:'installed native Docker/LightHost unavailable-state audit; NOT positive migration or full A acceptance',checks:[],screens:[],visualObservations:[],errors:[],blocked:[],storageApplyCount:0};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
(async()=>{const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let page;
try{for(const width of [1440,390])for(const theme of ['light','dark']){
 const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
 await context.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
 await context.route('**/*',async route=>{const q=route.request(),u=new URL(q.url());if(u.origin!==base)return route.abort();
  if(!['GET','HEAD'].includes(q.method())){let b;try{b=q.postDataJSON()}catch{}const rpc=u.pathname.includes('ubus')&&[].concat(b||[]).every(x=>x.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));if(!rpc&&!u.pathname.endsWith('/raid/detail/')){report.blocked.push(u.pathname);return route.abort()}}
  return route.continue();});
 page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',e=>report.errors.push(e.message));
 const check=(n,v)=>{assert.ok(v,tag+' '+n);report.checks.push(tag+' '+n);save()};
 await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=pools');await page.waitForFunction(()=>document.querySelector('.storage-updated')?.textContent.startsWith('更新于')&&document.querySelector('[data-storage-refresh]')?.getAttribute('aria-busy')==='false');
 for(const [kind,label,reason,plan] of [['docker','Docker 存储接入与迁移','APP_PATH_UNTRUSTED','核对迁移计划'],['host','LightHost 存储交接','LIGHTHOST_RUNTIME_NOT_INSTALLED','核对接收计划']]){
  await page.getByLabel('更多存储管理',{exact:true}).click();await page.getByRole('button',{name:label,exact:true}).click();
  const drawer=page.locator('[data-storage-detail]'),flow=drawer.locator('[data-storage-'+kind+']');await flow.getByText(reason,{exact:false}).waitFor();
  check(kind+' shows actual unavailable reason without claiming readiness',(await flow.innerText()).includes(reason)&&!(await flow.innerText()).includes('已由所有者核实就绪'));
  if(kind==='docker'){await flow.getByRole('button',{name:'接入 Docker 存储',exact:true}).click();await flow.getByRole('combobox',{name:'目标 EXT4 文件系统',exact:true}).waitFor()}
  check(kind+' original planning remains disabled',await flow.getByRole('button',{name:plan,exact:true}).isDisabled());
  check(kind+' offers no final write confirmation',await flow.getByRole('button',{name:/^确认执行 Docker 迁移$|^确认交给 LightHost$/}).count()===0);
  if(kind==='host')check('LightHost retains owner link and does not operate internal Incus volumes',await flow.getByRole('link',{name:'在新窗口进入 LightHost 管理主机和存储',exact:true}).getAttribute('href')==='/apps/lighthost/');
  report.visualObservations.push({tag,kind,...await flow.evaluate(e=>({headingBackground:getComputedStyle(e.querySelector('h3')).backgroundColor,buttons:[...e.querySelectorAll('button')].filter(b=>b.getClientRects().length).map(b=>({text:b.textContent,height:b.getBoundingClientRect().height})),hasPageOverflow:document.documentElement.scrollWidth>innerWidth+1}))});
  const file=tag+'-'+kind+'-unavailable.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);save();
  await page.keyboard.press('Escape');await drawer.waitFor({state:'hidden'});check(kind+' close releases the original page scroll',await page.evaluate(()=>document.body.style.overflow!=='hidden'));
 }await context.close();
}assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);report.status='passed-native-consumer-capability-readonly-audit';save();}
catch(e){report.status='failed';report.failure=String(e.stack||e).replaceAll(secret.sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});save();throw e}finally{await browser.close()}
console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storageApplyCount:0}));})().catch(e=>{console.error(e.message);process.exitCode=1});
