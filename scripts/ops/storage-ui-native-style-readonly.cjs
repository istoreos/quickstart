// Minimal CSS cascade regression under real LuCI styles. This is a DOM-only
// fixture, not a storage flow or a replacement for installed browser checks.
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const out=process.env.QS_UI_OUT,assets=process.env.QS_UI_ASSETS,classProbe=process.env.QS_UI_CLASS_PROBE==='1',base='http://192.168.30.7';
const component=fs.readFileSync('web/src/storage/StorageDiskEditor.vue','utf8');
const discardMarkup=component.match(/<button[^>]*>放弃修改并返回<\/button>/)?.[0];
assert.ok(discardMarkup,'real editor discard control must exist');
assert.ok(out);fs.mkdirSync(out,{recursive:false});
const secret={sid:process.env.QS_REFRESH_SESSION||JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid};
const report={status:'running',scope:'DOM-only editor CSS fixture under native LuCI; no storage preparation',classRemovalDiagnostic:classProbe,checks:[],views:[],errors:[],blocked:[],storageApplyCount:0};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
(async()=>{
 const browser=await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',args:['--no-sandbox']});
 try{
  for(const width of [1440,390])for(const theme of ['light','dark']){
   const tag=width+'-'+theme,context=await browser.newContext({viewport:{width,height:width===390?844:1000},locale:'zh-CN'});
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
   const page=await context.newPage();page.on('pageerror',e=>report.errors.push(e.message));
   await page.goto(base+'/cgi-bin/luci/admin/quickstart/storage?tab=disks');
   await page.locator('.storage-disk-heading').first().waitFor();await page.evaluate(()=>document.fonts.ready);
   await page.evaluate(discard=>{
    const root=document.createElement('div');root.className='dm-shade';root.dataset.readonlyStyleFixture='';
    root.innerHTML='<aside class="disk-manager"><header class="dm-header"><h2>退出确认样式核对</h2><button aria-label="取消退出">×</button></header><div class="dm-body" inert>只读 DOM 样式夹具；未调用磁盘调整。</div><footer class="dm-footer de-footer"><section class="de-exit-confirmation"><h3>放弃这 1 项尚未应用的修改？</h3><p>这些修改尚未写入，现有分区和文件保持不变。</p><div><button class="primary">继续编辑</button>'+discard+'</div></section></footer></aside>';
    root.querySelector('.de-exit-confirmation button:last-child').setAttribute('data-exit-discard','');
    // Retain the SFC scope carried by Vue's real editor elements. Without it
    // this fixture would test an unstyled generic button, not this component.
    const scopes=new Set();
    const discover=list=>{for(const rule of list){if(rule.selectorText)for(const match of rule.selectorText.matchAll(/\.dm-shade\[(data-v-[a-f0-9]+)\]/g))scopes.add(match[1]);if(rule.cssRules)discover(rule.cssRules)}};
    for(const sheet of document.styleSheets){try{discover(sheet.cssRules)}catch{}}
    if(scopes.size!==1)throw Error('Cannot identify the unique production editor CSS scope');
    for(const element of [root,...root.querySelectorAll('*')])for(const scope of scopes)element.setAttribute(scope,'');
    document.body.append(root);
   },discardMarkup);
   const fixture=page.locator('[data-readonly-style-fixture]');
   if(classProbe)await fixture.locator('[data-exit-discard]').evaluate(e=>e.classList.remove('danger'));
   const capture=()=>fixture.evaluate(root=>{
    const drawer=root.querySelector('.disk-manager'),section=root.querySelector('.de-exit-confirmation'),danger=section.querySelector('[data-exit-discard]'),close=root.querySelector('.dm-header>button'),body=root.querySelector('.dm-body');
    const style=getComputedStyle(danger),rules=[];
    const visit=(list,sheet)=>{for(const rule of list){if(rule.type===CSSRule.STYLE_RULE){let matched=false;try{matched=danger.matches(rule.selectorText)}catch{}if(!matched)continue;const declarations={};for(const key of ['background','background-color','background-image','border-color','color']){const value=rule.style.getPropertyValue(key);if(value)declarations[key]={value,priority:rule.style.getPropertyPriority(key)}}if(Object.keys(declarations).length)rules.push({sheet,selector:rule.selectorText,declarations})}else if(rule.cssRules&&(!rule.media||matchMedia(rule.conditionText).matches)){visit(rule.cssRules,sheet)}}};
    for(const sheet of document.styleSheets){try{visit(sheet.cssRules,sheet.href?new URL(sheet.href).pathname:'inline')}catch{}}
    const reference=document.createElement('span');reference.style.color='var(--c-danger)';drawer.append(reference);const expectedDanger=getComputedStyle(reference).color;reference.remove();
    return {background:style.backgroundColor,image:style.backgroundImage,color:style.color,expectedDanger,panel:getComputedStyle(drawer).backgroundColor,alignment:getComputedStyle(section).textAlign,buttons:getComputedStyle(section.querySelector('div')).justifyContent,closeBorder:getComputedStyle(close).borderTopWidth,bodyOpacity:getComputedStyle(body).opacity,rules};
   });
   const states={default:await capture()};
   await fixture.locator('[data-exit-discard]').hover();states.hover=await capture();
   await fixture.locator('.primary').focus();await page.keyboard.press('Tab');states.focus=await capture();
   const file=tag+'.png';await page.screenshot({path:path.join(out,file)});report.views.push({tag,file,states});save();
   for(const [name,state] of Object.entries(states)){
    assert.equal(state.background,state.panel,tag+' '+name+' danger must retain panel background');
    assert.equal(state.image,'none',tag+' '+name+' danger must not inherit a gradient');
    if(!classProbe)assert.equal(state.color,state.expectedDanger,tag+' '+name+' discard keeps danger text semantics');
    assert.equal(state.alignment,'left');assert.equal(state.buttons,'flex-end');assert.notEqual(state.closeBorder,'0px');assert.ok(Number(state.bodyOpacity)<1);
    report.checks.push(tag+' '+name+' danger/readability/alignment');
   }
   save();await context.close();
  }
  assert.deepEqual(report.errors,[]);assert.deepEqual(report.blocked,[]);report.status=classProbe?'passed-danger-class-removal-diagnostic':'passed-native-css-cascade-fixture';save();
 }catch(error){report.status='failed';report.failure=String(error.stack||error).replaceAll(secret.sid,'[redacted]');save();throw error}finally{await browser.close()}
 console.log(JSON.stringify({status:report.status,checks:report.checks.length,views:report.views.length,storageApplyCount:0}));
})().catch(error=>{console.error(error.message);process.exitCode=1});
