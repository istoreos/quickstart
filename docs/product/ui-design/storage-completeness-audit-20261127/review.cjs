// Read-only design audit. Only local preview requests; no router access.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path');
const out=process.env.OUTPUT_DIR||path.join(__dirname,'browser');
fs.mkdirSync(out,{recursive:true});
const report={date:'2026-11-27',pages:[],failures:[],errors:[],blocked:[]};
(async()=>{const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
try {for(const width of [1440,390])for(const theme of ['light','dark']){
 const context=await browser.newContext({viewport:{width,height:900},locale:'zh-CN'});
 await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
 await context.route('**/*',r=>{const u=new URL(r.request().url());if(u.hostname!=='127.0.0.1'||u.port!=='5180'||u.pathname.startsWith('/cgi-bin/')){report.blocked.push(u.origin+u.pathname);return r.abort()}return r.continue()});
 const p=await context.newPage();p.setDefaultTimeout(7000);p.on('pageerror',e=>report.errors.push(e.message));
 const label=width+'-'+theme;
 async function go(query=''){await p.goto('http://127.0.0.1:5180/storage?review=pools&presentation=1&theme='+theme+'&'+query,{waitUntil:'networkidle'});await p.locator('[data-storage-workbench]').waitFor()}
 async function capture(name,selector='[data-storage-workbench]'){
  await p.screenshot({path:path.join(out,name+'-'+label+'.png')});
  const details=await p.locator(selector).first().evaluate(root=>{
   const visible=e=>e.getClientRects().length&&getComputedStyle(e).visibility!=='hidden';
   const controls=[...root.querySelectorAll('button,summary,a,input,select')].filter(visible).map(e=>({text:e.getAttribute('aria-label')||e.innerText||e.getAttribute('placeholder')||e.tagName,disabled:e.disabled||false,height:Math.round(e.getBoundingClientRect().height),font:getComputedStyle(e).fontSize}));
   return {text:root.innerText,controls,overflow:document.documentElement.scrollWidth>innerWidth+1,scroll:Math.round(root.scrollHeight),height:Math.round(root.getBoundingClientRect().height),dialogs:[...document.querySelectorAll('[role=dialog]')].filter(visible).map(e=>({label:e.getAttribute('aria-label'),width:Math.round(e.getBoundingClientRect().width),scroll:e.scrollHeight,height:Math.round(e.getBoundingClientRect().height)}))};
  });report.pages.push({name,width,theme,...details});
 }
 async function step(name,fn){try{await fn()}catch(e){report.failures.push({name,label,message:e.message})}}
 async function more(text){await p.getByRole('button',{name:text,exact:true}).count().then(async n=>{if(!n||!await p.getByRole('button',{name:text,exact:true}).first().isVisible())await p.getByRole('button',{name:'none'}).count().then(()=>p.locator('.sw-more>summary').click())});await p.getByRole('button',{name:text,exact:true}).click();await p.locator('.sc-drawer').waitFor()}
 await step('home',async()=>{await p.goto('http://127.0.0.1:5180/?presentation=1&theme='+theme,{waitUntil:'networkidle'});await capture('home','[data-home-legacy-disks]');await p.locator('[data-home-legacy-disks] button.legacy-open').first().click();await capture('home-popup','[role=dialog]')});
 await step('disks',async()=>{await go();await capture('disks')});
 for(const sample of ['file-mounted','file-unmounted','free-space','whole-mounted','app-busy','fstab-conflict','system-range'])await step(sample,async()=>{await go('detail-case='+sample);await p.locator('.sw-inspector').waitFor();await capture(sample,'.sw-inspector');if(sample==='file-mounted'){await p.getByText('更多操作',{exact:true}).click();await capture('file-more','.sw-inspector')}if(sample==='free-space'){await p.getByRole('button',{name:'调整整块硬盘',exact:false}).click();await p.locator('[data-disk-manager]').waitFor();await capture('editor','[data-disk-manager]')}});
 await step('pools',async()=>{await go('tab=pools');await capture('pools');await p.locator('[data-pool-review] .spr-volume-name').first().click();await capture('volume','[data-pool-review-detail]')});
 await step('pools-create',async()=>{await go('tab=pools');await p.getByRole('button',{name:'创建应用卷',exact:true}).click();await capture('pool-create','[data-pool-review-detail]')});
 for(const scene of ['empty','many','partial','tight'])await step('pool-'+scene,async()=>{await go('tab=pools&pool-scene='+scene);await capture('pool-'+scene)});
 for(const [name,q]of [['raid','tab=raid&scene=raid'],['jobs','tab=jobs&scene=resume-task'],['empty','scene=no-disks'],['stale','scene=read-error'],['many-loops','scene=many']])await step(name,async()=>{await go(q);if(name==='many-loops')await p.getByLabel('包含 Loop 块设备',{exact:false}).check();await capture(name)});
 for(const [key,text]of [['events','存储提醒'],['loops','文件虚拟磁盘（Loop）'],['docker','Docker 存储接入与迁移'],['host','LightHost 存储交接'],['recovery','恢复点与备份（含离线记录）'],['capabilities','能力与诊断']])await step(key,async()=>{await go();await more(text);await capture(key,'.sc-drawer');if(key==='loops'){await p.getByRole('button',{name:'新建空白镜像',exact:true}).click();await capture('loop-create','.sc-drawer')}if(key==='host'){await p.getByRole('button',{name:'接入管理目录',exact:true}).click();await capture('host-form','.sc-drawer')}});
 await step('health',async()=>{await go('detail-case=file-mounted');await p.getByRole('button',{name:'硬盘健康与检测',exact:false}).click();await capture('health','.sc-drawer')});
 await step('discovery',async()=>{await go('tab=raid&scene=raid');await p.getByRole('button',{name:'识别已有阵列',exact:true}).click();await p.locator('.sc-drawer').getByRole('button',{name:'识别已有阵列（演示）',exact:true}).click();await p.getByRole('button',{name:'核对恢复影响',exact:true}).click();await capture('raid-discovery','.sc-drawer')});
 await step('smart',async()=>{await p.goto('http://127.0.0.1:5180/smart?presentation=1&theme='+theme,{waitUntil:'networkidle'});await capture('smart','main')});
 await context.close();
}}finally{fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');await browser.close()}console.log(JSON.stringify({pages:report.pages.length,failures:report.failures,errors:report.errors,blocked:report.blocked}));})().catch(e=>{console.error(e);process.exitCode=1});
