// Installed home menu destinations only. No SMART, mount, or RAID changes.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const out=process.env.QS_UI_OUT,base='http://192.168.30.7';assert.ok(out);fs.mkdirSync(out);
const secret=JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const r={status:'running',scope:'installed native menu navigation only',checks:[],screens:[],blocked:[],errors:[],storageApplyCount:0};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(r,null,2)+'\n');
(async()=>{const b=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});let p;
try{for(const width of [1440,390])for(const theme of ['light','dark']){
 const tag=width+'-'+theme,c=await b.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
 await c.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
 await c.route('**/*',async route=>{const q=route.request(),u=new URL(q.url());if(u.origin!==base)return route.abort();
  if(!['GET','HEAD'].includes(q.method())){let v;try{v=q.postDataJSON()}catch{}
   const reads=['uci.get','uci.changes','luci.getFeatures','luci.getMountPoints','luci.getBlockDevices','luci.getSwaps','luci.getMounts','file.list','file.read','file.stat','session.access','system.board'];
   const rpc=u.pathname.includes('ubus')&&[].concat(v||[]).every(x=>x.method==='list'||reads.includes(x.params?.[1]+'.'+x.params?.[2]));
   if(!rpc&&!u.pathname.endsWith('/raid/detail/')){r.blocked.push(u.pathname);return route.abort()}
  }return route.continue();});
 p=await c.newPage();p.setDefaultTimeout(15000);p.on('pageerror',e=>r.errors.push(e.message));const check=(n,v)=>{assert.ok(v,tag+' '+n);r.checks.push(tag+' '+n);save()};
 for(const [label,kind] of [['RAID管理','raid'],['S.M.A.R.T.','smart'],['挂载点','mounts']]){
  await p.goto(base+'/cgi-bin/luci/admin/quickstart/');await p.getByRole('button',{name:'磁盘信息更多操作',exact:true}).click();await p.getByRole('menuitem',{name:label,exact:true}).click();
  if(kind==='raid'){await p.waitForURL(u=>u.pathname.endsWith('/storage')&&u.searchParams.get('tab')==='raid');await p.locator('[data-storage-raid]').waitFor();check('RAID menu enters existing RAID workspace without implicit editor',await p.getByRole('button',{name:'RAID 阵列',exact:true}).getAttribute('aria-current')==='page'&&await p.locator('[data-storage-detail]').count()===0)}
  if(kind==='smart'){await p.waitForURL(u=>u.pathname.includes('/quickstart/smart'));await p.getByRole('heading',{name:'S.M.A.R.T.',exact:true}).waitFor();check('SMART menu enters existing maintenance page',await p.getByText('查看维护设备',{exact:false}).count()>0)}
  if(kind==='mounts'){await p.waitForURL(u=>u.pathname.replace(/\/$/,'')==='/cgi-bin/luci/admin/system/mounts');await p.waitForFunction(()=>/挂载点|Mount Points/.test(document.body.innerText));check('mount menu enters existing LuCI mount configuration',new URL(p.url()).pathname.startsWith('/cgi-bin/luci/admin/system/mounts'))}
  const file=tag+'-'+kind+'.png';await p.screenshot({path:path.join(out,file)});r.screens.push(file);save();
  await p.goBack();await p.getByRole('button',{name:'磁盘信息更多操作',exact:true}).waitFor();check(kind+' browser back returns original home without a dialog',await p.locator('.network-dialog').count()===0&&await p.evaluate(()=>document.body.style.overflow!=='hidden'));
 }await c.close();
}assert.deepEqual(r.blocked,[]);assert.deepEqual(r.errors,[]);r.status='passed-installed-native-other-home-destinations';save();}
catch(e){r.status='failed';r.failure=String(e.stack||e).replaceAll(secret.sid,'[redacted]');if(p&&!p.isClosed()){r.failureBody=await p.locator('body').innerText().catch(()=>'');await p.screenshot({path:path.join(out,'failure.png')}).catch(()=>{})}save();throw e}finally{await b.close()}
console.log(JSON.stringify({status:r.status,checks:r.checks.length,screens:r.screens.length,storageApplyCount:0}));})().catch(e=>{console.error(e.message);process.exitCode=1});
