// Installed LuCI UI acceptance. Only GETs and explicitly enumerated legacy read RPCs pass.
const { chromium } = require('/config/playwright-runner/node_modules/playwright');
const fs = require('node:fs'), assert = require('node:assert/strict');
const out = process.env.QS_A_IMPLEMENTATION_LIVE_OUT, base = 'http://192.168.30.7';
const report = { status: 'running', checks: [], views: [], errors: [], httpFailures: [], blockedWrites: [], readPosts: [] };
const safe = e => String(e.stack || e).replaceAll(process.env.QS_REFRESH_SESSION || '\0', '[redacted]');
const pass = x => report.checks.push(x);
(async () => {
 assert.ok(out && process.env.QS_REFRESH_SESSION); fs.mkdirSync(out, { recursive: true });
 const b = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] });
 let active;
 try {
  for (const width of [1440, 390]) for (const theme of ['light', 'dark']) {
   const c = await b.newContext({ viewport: { width, height: width === 390 ? 844 : 1000 }, locale: 'zh-CN' });
   await c.addCookies([{ name: 'sysauth_http', value: process.env.QS_REFRESH_SESSION, url: base }]);
   await c.addInitScript(t => localStorage.setItem('quickstart.theme.preference', t), theme);
   await c.route('**/*', r => {
    const q = r.request(), u = new URL(q.url());
    if (u.origin === base && q.method() !== 'GET') {
     let calls = []; try { calls = [].concat(JSON.parse(q.postData() || 'null') || []); } catch {}
     const rpc = ['/ubus/', '/cgi-bin/luci/admin/ubus'].includes(u.pathname) && calls.length && calls.every(x => x.method === 'list' || x.method === 'call' && ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(x.params?.[1] + '.' + x.params?.[2]));
     if (q.method() === 'POST' && (rpc || u.pathname === '/cgi-bin/luci/istore/raid/detail/')) { report.readPosts.push(u.pathname); return r.continue(); }
     report.blockedWrites.push({ method: q.method(), path: u.pathname }); return r.abort();
    }
    return r.continue();
   });
   const p = active = await c.newPage(); p.setDefaultTimeout(20000);
   p.on('pageerror', e => report.errors.push(e.message)); p.on('response', r => { if (r.status() >= 400) report.httpFailures.push({ status: r.status(), path: new URL(r.url()).pathname }); });
   const url = (extra = '') => base + '/cgi-bin/luci/admin/quickstart/storage?' + extra;
   const ready = async () => p.waitForFunction(() => document.querySelector('.storage-updated')?.textContent.startsWith('更新于') && document.querySelector('[data-storage-refresh]')?.getAttribute('aria-busy') === 'false');
   const capture = async name => {
    assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name + ' page overflow');
    report.views.push({ width, theme, name }); await p.screenshot({ path: out + '/' + name + '-' + theme + '-' + width + '.png' });
   };
   const close = async () => { await p.keyboard.press('Escape'); await p.locator('.storage-drawer:visible').waitFor({ state: 'hidden' }); };
   await p.goto(base + '/cgi-bin/luci/admin/quickstart/'); await p.locator('.storage-home-drive').first().waitFor();
   const homeNames = await p.locator('.storage-home-drive strong').evaluateAll(es => es.map(e => e.childNodes[0].textContent.trim()));
   await p.goto(url()); await ready();
   const names = await p.locator('.storage-disk-heading strong').allTextContents(); assert.deepEqual(names, ['SDA', 'SDB', 'SDC', 'SDD']); assert.deepEqual(homeNames, names.slice(0, 3));
   assert.equal(await p.locator('.storage-loop-summary').count(), 0); assert.equal(await p.getByText('日常使用', { exact: true }).count(), 0); assert.equal(await p.getByText('测试来源', { exact: true }).count(), 0);
   assert.ok((await p.locator('.storage-region strong').evaluateAll(es => es.every(e => e.checkVisibility() && e.textContent.trim()))));
   report.assets = await p.locator('script[src*="quickstart/index.js"]').evaluateAll(es => es.map(e => new URL(e.src).search));
   await capture('disks'); pass(width + '/' + theme + ': home order, A geometry, visible identities/regions and optional Loop');
   await p.locator('.storage-attention-summary').click(); await p.getByRole('dialog', { name: '需要关注', exact: true }).waitFor(); assert.equal(await p.getByRole('button', { name: '通知设置', exact: true }).count(), 0); await capture('attention'); await p.getByRole('button', { name: '刷新提醒', exact: true }).click(); await p.waitForFunction(() => Array.from(document.querySelectorAll('button')).some(e => e.textContent === '刷新提醒' && !e.disabled)); await p.evaluate(() => document.activeElement.blur()); await p.keyboard.press('Tab'); assert.ok(await p.getByRole('dialog', { name: '需要关注', exact: true }).evaluate(e => e.contains(document.activeElement))); await close();
   await p.locator('.storage-page-more>summary').click(); await p.getByRole('button', { name: '存储提醒', exact: true }).click(); await p.getByRole('dialog', { name: '存储提醒', exact: true }).waitFor(); await p.getByRole('button', { name: '通知设置', exact: true }).click(); await capture('notifications'); await close();
   await p.locator('.storage-page-more>summary').click(); await p.getByRole('button', { name: '能力与诊断', exact: true }).click(); await p.getByRole('dialog', { name: '能力与诊断', exact: true }).waitFor(); await capture('diagnostics'); await p.getByRole('button', { name: '完整设备与结构', exact: true }).click(); await p.getByRole('heading', { name: '完整设备与结构', exact: true }).waitFor(); await capture('inventory');
   await p.locator('.storage-page-more>summary').click(); await p.getByRole('button', { name: '文件虚拟磁盘（Loop）', exact: true }).click(); await p.getByRole('heading', { name: '文件虚拟磁盘 Loop', exact: true }).waitFor(); await p.getByText('原有与外部映射（38）', { exact: true }).waitFor(); await capture('loops');
   for (const action of ['新建空白镜像', '关联已有镜像']) { await p.getByRole('button', { name: action, exact: true }).click(); await p.getByRole('dialog', { name: action, exact: true }).waitFor(); await capture(action === '新建空白镜像' ? 'loop-create' : 'loop-import'); await close(); }
   await p.getByRole('button', { name: '‹ 返回硬盘与存储', exact: true }).click(); await p.getByRole('checkbox', { name: /包含 Loop 块设备/ }).check(); assert.equal(await p.locator('.storage-loop-summary').count(), 10); await p.getByRole('button', { name: '显示更多 Loop', exact: true }).click(); assert.deepEqual((await p.locator('.storage-loop-summary strong').allTextContents()).slice(8, 12), ['LOOP8', 'LOOP9', 'LOOP10', 'LOOP11']);
   await p.locator('[data-storage-device-path="/dev/sdc"] .storage-disk-heading').click(); await p.locator('[data-storage-detail]').waitFor(); await capture('file-detail'); const rect = await p.locator('[data-storage-detail]').boundingBox(); if (width === 390) assert.ok(rect.width >= 389);
   if (width === 1440 && theme === 'light') {
    await close();
    const inventory = (await (await c.request.get(base + '/cgi-bin/luci/istore/storage/v1/inventory/')).json()).result;
    const target = inventory.resources.find(r => r.kind === 'unallocated-range' && BigInt(r.capacity.blockBytes || 0) > 67108864n && r.operations.some(o => o.name === 'prepare-purpose-layout' && o.allowed)); assert.ok(target, 'qualified test range for non-writing planner');
    await p.goto(url('resource=' + encodeURIComponent(target.id))); await ready(); await p.locator('[data-storage-detail]').waitFor();
    await p.getByRole('button', { name: '设置存储用途', exact: true }).click(); await p.getByRole('button', { name: '下一步', exact: true }).click();
    const input = p.getByLabel('普通文件区挂载目录', { exact: true }); await input.fill('/mnt/ui-retained');
    await input.evaluate(e => { e.focus(); e.setSelectionRange(5, 9); window.__retained = e; window.__drawer = document.querySelector('[data-storage-detail]'); });
    const before = await input.boundingBox(); const response = p.waitForResponse(r => r.url().includes('/storage/v1/inventory/'), { timeout: 45000 }); await response;
    assert.equal(await input.inputValue(), '/mnt/ui-retained'); assert.ok(await input.evaluate(e => e === window.__retained && e === document.activeElement && e.selectionStart === 5 && e.selectionEnd === 9 && document.querySelector('[data-storage-detail]') === window.__drawer)); assert.deepEqual(await input.boundingBox(), before); pass('live background inventory poll retains form, selection, focus, nodes and geometry'); await capture('quiet-refresh');
   }
   await close(); pass(width + '/' + theme + ': More, diagnostics, Loop basic dialogs, pagination and full-width resource drawer');
   await p.goto(url('tab=pools')); await ready(); await p.locator('.storage-pool-selector button').first().waitFor(); assert.equal(await p.locator('.storage-pool-selector button').count(), 10);
   let found = false; for (const entry of await p.locator('.storage-pool-selector button').filter({ hasText: '系统应用存储' }).all()) { await entry.click(); if (await p.locator('.storage-volume-row').count()) { found = true; break; } } assert.ok(found); await capture('pools');
   for (const [action, title] of [['Docker 存储接入与迁移', 'Docker 存储'], ['LightHost 存储交接', 'LightHost 存储']]) {
    await p.locator('.storage-add-menu>summary').click(); await p.getByRole('button', { name: action, exact: true }).click(); await p.getByRole('dialog', { name: title, exact: true }).waitFor();
    if (title === 'Docker 存储') { await p.getByRole('button', { name: '更换 Docker 存储', exact: true }).waitFor(); assert.equal(await p.getByLabel('目标 EXT4 文件系统', { exact: true }).count(), 0); await capture('docker'); await p.getByRole('button', { name: '更换 Docker 存储', exact: true }).click(); await p.getByLabel('目标 EXT4 文件系统', { exact: true }).waitFor(); }
    else { await p.getByText('已由所有者核实就绪', { exact: true }).waitFor(); await capture('lighthost'); }
    await close(); assert.ok(await p.locator('.storage-add-menu>summary').evaluate(e => e === document.activeElement));
   }
   await p.getByRole('button', { name: '恢复点与备份（含离线记录）', exact: true }).click(); await p.getByLabel('恢复点所属对象', { exact: true }).waitFor(); assert.equal(await p.locator('[data-recovery-source-id]').count(), 1); await capture('recovery'); await p.getByLabel('恢复点所属对象', { exact: true }).selectOption('all'); await p.getByText('目录备份记录（15）', { exact: true }).waitFor(); await close(); pass(width + '/' + theme + ': all pools, owner status/configuration separation and scoped recovery with all history reachable');
   await p.goto(url('tab=raid')); await ready(); await p.getByRole('button', { name: '管理阵列', exact: true }).first().waitFor(); await capture('raid'); await p.getByRole('button', { name: '管理阵列', exact: true }).first().click(); await p.getByRole('dialog', { name: 'RAID 详情', exact: true }).waitFor(); await capture('raid-detail'); await close();
   await p.goto(url('tab=jobs')); await ready(); await p.locator('[data-storage-task]').first().waitFor(); await capture('tasks'); pass(width + '/' + theme + ': existing RAID protocol/details and task history reachable without writes');
   await c.close();
  }
  assert.deepEqual(report.errors, []); assert.deepEqual(report.httpFailures, []); assert.deepEqual(report.blockedWrites, []); report.status = 'passed';
 } catch (e) { report.status = 'failed'; report.failure = safe(e); if (active && !active.isClosed()) await active.screenshot({ path: out + '/failure.png' }); throw e; }
 finally { fs.writeFileSync(out + '/review.json', JSON.stringify(report, null, 2) + '\n'); await b.close(); }
 console.log(JSON.stringify({ status: report.status, checks: report.checks, views: report.views.length, errors: report.errors, blockedWrites: report.blockedWrites }));
})().catch(e => { console.error(safe(e)); process.exitCode = 1; });
