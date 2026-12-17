// Read-only browser regression for the actual homepage free-range flow.
// Every storage apply, format, unmount and other non-preview write is blocked.
const { chromium } = require('/config/playwright-runner/node_modules/playwright');
const fs = require('fs'), assert = require('assert/strict');
const out = process.env.QS_UI_OUT;
assert.ok(out); fs.mkdirSync(out);
const base = 'http://192.168.30.7', api = '/cgi-bin/luci/istore/storage/v1/';
const secret = JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json'));
const r = {status:'running', scope:'native homepage automatic mount recommendation, preflight and cancel only', checks:[], screens:[], errors:[], blocked:[], storageApplies:0, formats:0, unmounts:0};
const save = () => fs.writeFileSync(out+'/review.json', JSON.stringify(r,null,2)+'\n');
(async () => {
  const browser = await chromium.launch({executablePath:'/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args:['--no-sandbox']});
  let page;
  try {
    for (const width of [1440,390]) for (const theme of ['light','dark']) {
      const tag = width+'-'+theme;
      const c = await browser.newContext({viewport:{width,height:width===390?844:1000},isMobile:width===390,hasTouch:width===390,locale:'zh-CN'});
      await c.addCookies([{name:'sysauth_http',value:secret.sid,url:base}]);
      await c.addInitScript(t=>localStorage.setItem('quickstart.theme.preference',t),theme);
      await c.route('**/*', route => {
        const q=route.request(),u=new URL(q.url());
        if(u.origin!==base) return route.abort();
        if(!['GET','HEAD'].includes(q.method())) {
          let body; try{body=q.postDataJSON()}catch{}
          const rpc=u.pathname.includes('ubus')&&[].concat(body||[]).every(x=>x.method==='list'||['uci.get','uci.changes','luci.getFeatures','file.list'].includes(x.params?.[1]+'.'+x.params?.[2]));
          const preview=['editor/inspect/','editor/mount-point/','editor/plans/'].some(x=>u.pathname===api+x);
          if(!rpc&&!preview&&!u.pathname.endsWith('/raid/detail/')) {r.blocked.push({path:u.pathname});save();return route.abort()}
        }
        return route.continue();
      });
      const native = async suffix => {
        const wire=await(await c.request.get(base+api+suffix)).json();
        assert.equal(wire.success,0,wire.detail||wire.error); return wire.result;
      };
      const check=(name,value)=>{assert.ok(value,tag+' '+name);r.checks.push(tag+' '+name);save()};
      const inventory=await native('inventory/?refresh=1');
      const disk=inventory.resources.find(x=>x.kind==='disk'&&x.currentPath==='/dev/sdb');
      assert.ok(disk&&!disk.protected);
      const target=inventory.resources.filter(x=>x.kind==='unallocated-range'&&x.parents.includes(disk.id)).sort((a,b)=>Number(BigInt(b.capacity.blockBytes)-BigInt(a.capacity.blockBytes)))[0];
      assert.ok(target);
      const tasks=await native('tasks/'); assert.equal(tasks.length,36);
      const original=JSON.stringify(tasks.map(x=>[x.id,x.state]).sort());
      page=await c.newPage(); page.setDefaultTimeout(30000);
      page.on('pageerror',e=>r.errors.push(e.message));
      await page.goto(base+'/cgi-bin/luci/admin/quickstart/');
      const trigger=page.getByRole('button',{name:'查看硬盘 sdb',exact:true});await trigger.click();
      const info=page.locator('[data-home-disk-dialog]');
      const row=info.locator('[data-quick-part="'+target.id+'"]');
      const entry=row.getByRole('button',{name:'格式化并挂载',exact:true});await entry.click();
      const form=info.locator('[data-file-partition]');await form.waitFor();
      await page.waitForFunction(()=>document.querySelector('[data-file-partition] .qf-path')?.textContent.includes('预计 /mnt/vio3-3'));
      check('automatic recommendation uses actual next partition sdb3', (await form.locator('.qf-path').innerText()).includes('/mnt/vio3-3'));
      // Keep the user's default full capacity and default boot mount policy.
      const response=page.waitForResponse(x=>new URL(x.url()).pathname===api+'editor/plans/');
      await form.getByRole('button',{name:'核对方案',exact:true}).click();
      const wire=await(await response).json();assert.equal(wire.success,0,wire.detail||wire.error);
      const preview=wire.result; const op=preview.operations[0];
      check('native default full-size preflight passes',preview.operations.length===1&&op.kind==='create'&&BigInt(op.bytes)>16_000_000_000n);
      // The existing API omits autoMount for its enabled default; false is explicit.
      r.lastPlan={expectedPath:op.expectedPath,mountPoint:op.mountPoint,bytes:op.bytes,autoMountField:op.autoMount??'omitted-enabled-default'};save();
      check('same plan uses correct actual path and directory',op.expectedPath==='/dev/sdb3'&&op.mountPoint==='/mnt/vio3-3'&&op.autoMount!==false);
      const preserved=inventory.resources.filter(x=>x.kind==='partition'&&['/dev/sdb1','/dev/sdb2'].includes(x.currentPath));
      check('both existing partitions remain preserved',preserved.length===2&&preserved.every(x=>preview.preserved.some(y=>y.id===x.id)));
      await form.getByRole('button',{name:'创建并挂载',exact:true}).waitFor();
      check('confirmation shows backend directory', (await form.innerText()).includes('/mnt/vio3-3'));
      check('no horizontal page overflow',await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
      const file=tag+'-native-confirm.png';await page.screenshot({path:out+'/'+file});r.screens.push(file);save();
      await form.getByRole('button',{name:'返回修改',exact:true}).click();
      check('return retains default mount and original form',(await form.locator('.qf-path').innerText()).includes('/mnt/vio3-3'));
      await form.getByRole('button',{name:'取消',exact:true}).click();await row.waitFor();
      check('cancel restores focus to original free range',await entry.evaluate(e=>e===document.activeElement));
      check('no task admitted',JSON.stringify((await native('tasks/')).map(x=>[x.id,x.state]).sort())===original);
      await c.close();
    }
    assert.deepEqual(r.errors,[]); assert.deepEqual(r.blocked,[]);
    r.status='passed-native-mount-recommendation-and-default-full-size-review';save();
  } catch(e) {
    r.status='failed-read-only-review';r.failure=String(e.stack||e).replaceAll(secret.sid,'[redacted]');
    if(page&&!page.isClosed()) await page.screenshot({path:out+'/failure.png'}).catch(()=>{});
    save();throw e;
  } finally {await browser.close()}
  console.log(JSON.stringify({status:r.status,checks:r.checks.length,screens:r.screens.length,storageApplies:0}));
})().catch(e=>{console.error(e.message);process.exitCode=1});
