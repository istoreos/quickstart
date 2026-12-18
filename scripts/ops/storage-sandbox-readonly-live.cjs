// Production read-only gate. Never invokes a sandbox, volume or reboot action.
const { chromium, request } = require('/config/playwright-runner/node_modules/playwright');
const fs = require('node:fs'), path = require('node:path'), assert = require('node:assert/strict');
const out = process.env.M4_OUT, sessionFile = process.env.M4_SESSION;
if (!out || !sessionFile) throw Error('explicit evidence directory and private session file required');

(async () => {
 fs.mkdirSync(out, { recursive: true });
 const sid = fs.readFileSync(sessionFile, 'utf8').trim(), host = process.env.M4_HOST || 'http://192.168.30.7';
 const scenario = process.env.M4_STATE || 'ordinary-ext4', expected = scenario === 'failed-history' ? 'failed' : scenario;
 if (!['http://192.168.30.7', 'http://127.0.0.1:24080'].includes(host) || !['ordinary-ext4','failed','running','failed-history'].includes(scenario)) throw Error('fixed owned host and explicit supported state required');
 if (expected !== 'ordinary-ext4' && (host !== 'http://127.0.0.1:24080' || !/^[a-f0-9-]{36}$/.test(process.env.M4_BOOT || '') || !/^[a-f0-9]{64}$/.test(process.env.M4_TASK || ''))) throw Error('exact owned guest boot and accepted task required');
 const endpoint = '/cgi-bin/luci/istore/storage/v1/sandbox/';
 const api = await request.newContext({ baseURL: host, extraHTTPHeaders: { cookie: 'sysauth_http=' + sid }, timeout: 120000 });
 const report = { status: 'running', scenario, checks: [], screens: [], errors: [], mutations: [] };
 const save = () => fs.writeFileSync(path.join(out, 'review.json'), JSON.stringify(report, null, 2) + '\n');
 const pass = text => { report.checks.push(text); save(); console.log('PASS', text); };
 async function status() {
  const response = await api.get(endpoint), envelope = await response.json();
  assert.equal(envelope.success, 0);
  return envelope.result;
 }
 function checkCurrent(s) {
  assert.equal(s.readState, 'fresh', s.reason);
  if (expected !== 'ordinary-ext4') {
   assert.equal(s.state, expected); assert.equal(s.bootId, process.env.M4_BOOT);
   assert.equal(s.current.kind, expected === 'running' ? 'managed-lv' : 'base');
   assert.equal(s.current.uuid, expected === 'running' ? '27842762-2031-43fa-86d8-03c2c07672fb' : 'aeff47af-c4e3-43a2-a78b-92f13cfe5655');
   assert.equal(s.current.root.upper, expected === 'running' ? '/ext_overlay/upper' : '/overlay/upper');
   assert.equal(s.association.taskId, process.env.M4_TASK);
   assert.equal(s.association.resourceId, 'lv:Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7');
   assert.equal(s.association.taskState, expected === 'running' || scenario === 'failed-history' ? 'succeeded' : 'failed');
   if (scenario === 'failed-history') assert.match(s.association.reason, /历史开启任务已成功.*当前启动未启用原沙箱/);
   assert.equal(s.association.phase, expected === 'running' ? 'active' : (process.env.M4_PHASE || 'boot-failed'));
   assert.ok(s.pointReason); assert.ok(s.maintenanceReason); return;
  }
  assert.equal(s.bootId, '6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807');
  assert.equal(s.current.kind, 'ordinary-ext4');
  assert.equal(s.current.path, '/dev/sdc1');
  assert.equal(s.current.name, 'sdc1');
  assert.equal(s.current.uuid, '8fa0b1ff-56ab-4296-8796-87e776f3f19d');
  assert.equal(s.current.root.upper, '/ext_overlay/upper');
  assert.equal(s.current.root.work, '/ext_overlay/work');
  assert.equal(s.current.identityReliable, false);
  assert.match(s.enableReason, /EXISTING_ROOT/);
  assert.match(s.pointReason, /ORDINARY_EXT4_NO_LVM_POINTS/);
  assert.ok(s.maintenanceReason);
 }
 let browser, page;
 try {
  report.before = await status(); checkCurrent(report.before);
  pass('actual root UUID, upper/work, boot and owning task/state verified; unverified point and maintenance actions remain closed');
  browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] });
  for (const width of [1440, 390]) for (const theme of ['light', 'dark']) {
   const context = await browser.newContext({ viewport: { width, height: width === 390 ? 780 : 900 }, locale: 'zh-CN' });
   await context.addCookies([{ name: 'sysauth_http', value: sid, url: host }]);
   await context.addInitScript(value => localStorage.setItem('quickstart.theme.preference', value), theme);
   page = await context.newPage(); page.setDefaultTimeout(120000);
   page.on('pageerror', error => report.errors.push(error.message));
   page.on('request', req => { if (req.method() !== 'GET' && new URL(req.url()).pathname.startsWith('/cgi-bin/luci/istore/storage/')) report.mutations.push({ method: req.method(), path: new URL(req.url()).pathname }); });
   let reads = 0;
   page.on('response', response => { if (new URL(response.url()).pathname === endpoint && response.ok()) reads++; });
   await page.goto(host + '/cgi-bin/luci/admin/quickstart/storage?tab=pools');
   const trigger = page.getByLabel('更多存储管理', { exact: true });
   await trigger.click(); await page.getByRole('button', { name: '系统沙箱', exact: true }).click();
   const panel = page.locator('[data-storage-detail]'), content = panel.locator('[data-storage-sandbox]');
   await content.getByText(expected === 'ordinary-ext4' ? '普通 EXT4 沙箱' : expected === 'running' ? '应用存储 LV' : '开启未完成', { exact: true }).waitFor();
   const titleHits = await panel.locator('#storage-detail-title').evaluate(title => {
    const r = title.getBoundingClientRect();
    return [12,28,44].map(dx => {
     const top = document.elementFromPoint(r.left + Math.min(dx,r.width/2),r.top+r.height/2);
     return {inside:!!top&&(title===top||title.contains(top)),tag:top?.tagName,id:top?.id,className:typeof top?.className==='string'?top.className:'',zIndex:top?getComputedStyle(top).zIndex:''};
    });
   });
   report.titleHits ||= []; report.titleHits.push({width,theme,hits:titleHits}); save();
   assert.ok(titleHits.every(hit=>hit.inside),'dialog title is covered by an outside element');
   if (expected === 'ordinary-ext4') assert.match(await content.innerText(), /sdc1/);
   else assert.match(await content.innerText(), /系统沙箱 M4/);
   assert.doesNotMatch(await content.innerText(), /partition:[a-f0-9]{32}/);
   assert.doesNotMatch(await content.innerText(), /vol_[a-f0-9]{24}/);
   if (expected === 'ordinary-ext4') assert.match(await content.innerText(), /普通 EXT4 沙箱不支持 LVM 恢复点/);
   if (expected === 'failed') assert.equal(await content.getByRole('button', { name: '继续开启', exact: true }).isDisabled(), true);
   else assert.equal(await content.getByRole('button', { name: '创建恢复点', exact: true }).isDisabled(), true);
   if (expected !== 'failed') assert.equal(await content.getByRole('button', { name: /开启|重启|格式化/ }).count(), 0);
   await content.locator('summary').filter({ hasText: '保护范围与技术信息' }).click();
   assert.ok((await content.innerText()).includes(report.before.current.uuid));
   if (expected === 'ordinary-ext4') assert.match(await content.innerText(), /未核实 · 仅显示当前根挂载，不开放变更/);
   assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
   const screenshot = `sandbox-${width}-${theme}.png`;
   await page.screenshot({ path: path.join(out, screenshot) }); report.screens.push(screenshot);
   pass(`${width} ${theme}: real ${expected} state, preserved volume name, closed actions and layout`);
   if (width === 390 && theme === 'dark') {
    await content.evaluate(node => node.dataset.retained = 'same-node');
    const body = panel.locator('.storage-drawer-body');
    await body.evaluate(node => { node.scrollTop = 80; });
    const before = await body.evaluate(node => node.scrollTop), firstReads = reads;
    await page.waitForTimeout(32500);
    assert.ok(reads > firstReads, 'real periodic status response');
    assert.equal(await content.getAttribute('data-retained'), 'same-node');
    assert.equal(await content.locator('details').last().getAttribute('open'), '');
    assert.ok(Math.abs(await body.evaluate(node => node.scrollTop) - before) <= 1);
    pass('actual background status response retains component, expanded details and mobile scroll');
   }
   await panel.getByRole('button', { name: '返回', exact: true }).click();
   assert.equal(await page.evaluate(() => document.body.style.overflow !== 'hidden'), true);
   assert.equal(await trigger.evaluate(node => document.activeElement === node), true);
   await context.close();
  }
  report.after = await status(); checkCurrent(report.after);
  assert.deepEqual(report.mutations, []); assert.deepEqual(report.errors, []);
  pass('return restores focus/scroll in all views; zero mutation requests; root source and boot remain unchanged');
  report.status = 'passed';
 } catch (error) {
  report.status = 'failed'; report.failure = String(error.stack || error).replaceAll(sid, '[redacted]');
  if (page && !page.isClosed()) await page.screenshot({ path: path.join(out, 'failure.png') }).catch(() => {});
  throw error;
 } finally { save(); await browser?.close(); await api.dispose(); }
 console.log(JSON.stringify({ status: report.status, checks: report.checks.length, screens: report.screens.length }));
})().catch(error => { console.error(error.message); process.exitCode = 1; });
