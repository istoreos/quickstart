// A create-volume presentation against native inventory; never submit a draft.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,base='http://192.168.30.7';
assert.ok(out);fs.mkdirSync(out,{recursive:false});
const secret=process.env.QS_REFRESH_SESSION?{sid:process.env.QS_REFRESH_SESSION}:JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const report={status:'running',scope:assets?'candidate with native inventory':'installed native Web',checks:[],screens:[],errors:[],blocked:[],storageApplyCount:0};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 let page;
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN',isMobile:width===390,hasTouch:width===390});
   await context.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);
   await context.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
   await context.route('**/*',async route=>{
    const request=route.request(),url=new URL(request.url());
    if(url.origin!==base)return route.abort();
    if(assets&&url.pathname.startsWith('/luci-static/quickstart/')){
     const file=path.resolve(assets,url.pathname.slice('/luci-static/quickstart/'.length));
     if(!file.startsWith(path.resolve(assets)+path.sep))return route.abort();
     if(fs.existsSync(file)&&fs.statSync(file).isFile())return route.fulfill({path:file,contentType:file.endsWith('.js')?'application/javascript':file.endsWith('.css')?'text/css':file.endsWith('.json')?'application/json':undefined});
    }
    if(!['GET','HEAD'].includes(request.method())){
     let body;try{body=request.postDataJSON()}catch{}
     const rpc=url.pathname.includes('ubus')&&[].concat(body||[]).every(x=>x.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
     if(!rpc&&!url.pathname.endsWith('/raid/detail/')){report.blocked.push(url.pathname);return route.abort()}
    }
    return route.continue();
   });
   page=await context.newPage();page.setDefaultTimeout(20000);page.on('pageerror',e=>report.errors.push(e.message));
   const check=(name,value)=>{assert.ok(value,tag+' '+name);report.checks.push(tag+' '+name);save()};
   const shot=async name=>{check(name+' has no horizontal overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));const file=tag+'-'+name+'.png';await page.screenshot({path:path.join(out,file)});report.screens.push(file);save()};
   await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=pools');
   const create=page.getByRole('button',{name:'创建卷',exact:true});await create.waitFor();await create.click();
   const drawer=page.locator('[data-storage-detail]'),form=drawer.locator('[data-storage-volume-form]');await form.waitFor();await page.evaluate(()=>document.fonts.ready);
   check('pool drawer keeps confirmed 440px / full mobile width',Math.round((await drawer.boundingBox()).width)===(width===390?390:440));
   check('optional hint shares the name label row',await form.locator('.volume-name').evaluate(e=>{const small=e.querySelector('small').getBoundingClientRect(),input=e.querySelector('input').getBoundingClientRect(),label=e.getBoundingClientRect();return small.top-label.top<6&&input.top>small.bottom}));
   check('capacity and amount stay together',await form.locator('.volume-capacity label').evaluate(e=>{const range=document.createRange();range.selectNodeContents(e.firstChild);const label=range.getBoundingClientRect(),amount=e.querySelector('strong').getBoundingClientRect();return Math.abs(label.bottom-amount.bottom)<8&&amount.left>=label.right&&amount.left-label.right<20}));
   check('advanced settings start folded and automatic directory is truthful',await form.locator('.volume-advanced[open]').count()===0&&(await form.innerText()).includes('统一核对时显示后端生成的实际目录'));
   await shot('create');
   const slider=form.getByRole('slider',{name:'卷容量',exact:true});await form.getByRole('button',{name:'一半',exact:true}).click();const half=Number(await slider.inputValue());await form.getByRole('button',{name:'使用全部',exact:true}).click();const all=Number(await slider.inputValue());
   check('half/all retain 4MiB backend alignment and available limit',half%4===0&&all%4===0&&half<all&&all<=Number(await slider.getAttribute('max')));
   await form.getByText('手动设置',{exact:true}).click();await form.getByRole('textbox',{name:'挂载目录',exact:true}).fill('/etc/unsafe');
   check('invalid manual mount prevents adding draft',await form.getByRole('button',{name:'加入待执行',exact:true}).isDisabled());
   await form.getByRole('textbox',{name:'挂载目录',exact:true}).fill('/mnt/ui-review-only');
   check('valid manual mount can be reviewed without submitting',await form.getByRole('button',{name:'加入待执行',exact:true}).isEnabled());
   await form.locator('.volume-advanced>summary').click();await form.getByRole('combobox',{name:'创建后处理',exact:true}).selectOption('raw');
   check('raw volume hides independent mount settings',await form.locator('.volume-mount-fields').count()===0&&(await form.innerText()).includes('只创建存储空间'));
   await form.getByRole('combobox',{name:'创建后处理',exact:true}).selectOption('format');
   check('format-only does not imply mounting',await form.locator('.volume-mount-fields').count()===0&&(await form.innerText()).includes('暂不挂载'));
   await form.getByRole('combobox',{name:'创建后处理',exact:true}).selectOption('mount');
   check('returning to mounted volume preserves independent manual path',await form.getByRole('textbox',{name:'挂载目录',exact:true}).inputValue()==='/mnt/ui-review-only');
   await shot('advanced');
   await form.getByRole('button',{name:'返回存储池',exact:true}).click();await drawer.waitFor({state:'hidden'});
   check('cancel restores create trigger and page scroll',await create.evaluate(e=>e===document.activeElement)&&await page.evaluate(()=>document.body.style.overflow!=='hidden'));
   await context.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);report.status=assets?'passed-candidate-native-pool-readonly':'passed-installed-native-pool-readonly';save();
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(secret.sid,'[redacted]');if(page&&!page.isClosed())await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});save();throw error}finally{await browser.close()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,screens:report.screens.length,storageApplyCount:0}));
})().catch(error=>{console.error(error.message);process.exitCode=1});
