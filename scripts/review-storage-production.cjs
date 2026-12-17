const {chromium} = require(process.env.PLAYWRIGHT_MODULE || '/config/playwright-runner/node_modules/playwright');
const assert = require('node:assert/strict'), fs = require('node:fs');
const base = process.env.STORAGE_PRODUCTION_URL || 'http://127.0.0.1:5182';
const fixture = JSON.parse(fs.readFileSync(process.env.STORAGE_INVENTORY_FIXTURE || 'docs/archive/evidence/storage-production/M01/vm-inventory-initial.json', 'utf8'));
const taskFixture = process.env.STORAGE_TASK_FIXTURE ? JSON.parse(fs.readFileSync(process.env.STORAGE_TASK_FIXTURE,'utf8')) : [];
const homeConfig = JSON.parse(fs.readFileSync('docs/contracts/home-config.json', 'utf8'));
const out = process.env.STORAGE_REVIEW_OUTPUT || 'docs/archive/evidence/storage-production/M01/browser';
(async () => {
  fs.mkdirSync(out, {recursive: true});
  const browser = await chromium.launch({executablePath: process.env.PLAYWRIGHT_CHROMIUM || '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', headless: true, args: ['--no-sandbox']});
  const page = await browser.newPage({viewport: {width: 390, height: 900}});
  page.setDefaultTimeout(15000);
  const errors = [], writes = [], checks = [];
  let unavailable = false, malformed = false;
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => {window.vue_base = '/'; window.vue_lang = 'zh-cn'; window.vue_lang_data = ''; localStorage.setItem('quickstart.theme.preference', new URL(location.href).searchParams.get('theme') || 'light');});
  await page.route('**/*', async route => {
    const request = route.request(), url = new URL(request.url());
    if (url.pathname.startsWith('/cgi-bin/luci/istore/')) {
      if (request.method() !== 'GET') writes.push({method: request.method(), path: url.pathname});
      if (url.pathname.includes('/storage/v1/tasks/')) return route.fulfill({json:{success:0,result:taskFixture}});
      if (url.pathname.includes('/storage/v1/inventory/')) {
        if (unavailable) return route.fulfill({status: 503, body: 'unavailable'});
        return route.fulfill({json: {success: 0, result: malformed ? {...fixture, capabilities: [null]} : fixture}});
      }
      const domain = url.pathname.match(/\/home\/v1\/(layout|launcher)\//)?.[1];
      if (domain) return route.fulfill({json: {success: 0, result: {state: 'saved', version: '11111111111111111111111111111111:1', value: homeConfig[domain]}}});
      return route.fulfill({json: {success: 0, result: {}}});
    }
    if (url.origin !== base && url.protocol.startsWith('http')) return route.abort();
    return route.continue();
  });
  const check = async (name, fn) => {await fn(); checks.push(name); console.log('PASS ' + name);};
  try {
    await check('正式首页保留管理硬盘按钮和无重复底链，并进入同源工作台', async () => {
      await page.goto(base + '/');
      const entry = page.locator('[data-home-storage-entry]'); await entry.waitFor();
      assert.equal(await entry.innerText(), '管理硬盘');
      assert.equal(await page.locator('[data-home-storage-all]').count(), 0);
      await entry.click(); await page.locator('[data-storage-workbench]').waitFor();
    });
    await check('正式入口读取 VM 库存，系统与扩展 overlay 硬盘都可见', async () => {
      await page.goto(base + '/storage'); await page.locator('[data-storage-workbench]').waitFor();
      await page.locator('.storage-disk').first().waitFor();
      assert.equal(await page.locator('.storage-disk').count(), fixture.resources.filter(r => r.kind === 'disk').length);
      assert.match(await page.locator('[data-storage-workbench]').innerText(), /sda/);
      assert.match(await page.locator('[data-storage-workbench]').innerText(), /sdb/);
    });
    await check('手机四短标签、全宽详情、焦点/背景/滚动恢复', async () => {
      const nav = page.getByRole('navigation', {name: '存储工作区'});
      assert.equal(await nav.getByRole('button').count(), 4);
      const button = page.locator('.storage-disk-heading').first(); await button.click();
      const drawer = page.locator('[data-storage-detail]'); await drawer.waitFor();
      assert.equal(Math.round((await drawer.boundingBox()).width), 390);
      assert.equal(await page.locator('[data-storage-workbench]>div').first().evaluate(e => e.inert), true);
      assert.match(await drawer.innerText(), /受保护/);
      await page.keyboard.press('Escape'); await drawer.waitFor({state: 'detached'});
      assert.equal(await button.evaluate(e => e === document.activeElement), true);
      assert.equal(await page.evaluate(() => document.body.style.overflow), '');
    });
    await check('池、RAID、任务工作区与浏览器返回使用正式路由', async () => {
      const nav = page.getByRole('navigation', {name: '存储工作区'});
      for (const [name, tab] of [['存储池与卷', 'pools'], ['RAID 阵列', 'raid'], ['任务记录', 'jobs']]) {
        await nav.getByRole('button', {name, exact: true}).click(); await page.waitForURL(new RegExp('tab=' + tab));
      }
      await page.goBack(); await page.waitForURL(/tab=raid/);
      await page.locator('[data-storage-raid]').waitFor();
      assert.equal(await page.getByRole('button', {name: '创建 RAID', exact:true}).count(), 1);
    });
    if (taskFixture.length) await check('正式任务工作区展示VM中断前逐步记录且无写请求', async () => {
      await page.getByRole('button', {name:'任务记录',exact:true}).click();
      const record=page.locator('[data-storage-task]').first();await record.waitFor();
      assert.match(await record.innerText(), /synthetic-journal-crash-test/);
      assert.match(await record.innerText(), /write-exclusive-marker/);
      assert.match(await record.innerText(), /must-not-run/);
      await page.getByRole('button', {name:'硬盘与分区',exact:true}).click();
    });
    await check('读取失败保留上次库存并标为过期', async () => {
      await page.getByRole('button', {name: '硬盘与分区', exact: true}).click(); unavailable = true;
      await page.getByRole('button', {name: '重新检测', exact: true}).click();
      await page.getByRole('status').filter({hasText: /查询失败/}).waitFor();
      assert.equal(await page.locator('.storage-disk').count(), fixture.resources.filter(r => r.kind === 'disk').length);
      unavailable = false;
    });
    await check('坏能力成员保留旧库存，不破坏正式页面', async () => {
      malformed = true;
      await page.getByRole('button', {name: '重新检测', exact: true}).click();
      await page.getByRole('status').filter({hasText: /数据不完整/}).waitFor();
      assert.equal(await page.locator('.storage-disk').count(), fixture.resources.filter(r => r.kind === 'disk').length);
      malformed = false;
    });
    await check('390/768/1600 明暗主题无页面溢出', async () => {
      for (const width of [390, 768, 1600]) for (const theme of ['light', 'dark']) {
        await page.setViewportSize({width, height: 900});
        await page.goto(base + '/storage?theme=' + theme); await page.locator('.storage-disk').first().waitFor();
        assert.equal(await page.evaluate(() => document.documentElement.dataset.quickstartTheme), theme);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), width + ' ' + theme);
        if (width === 390 || width === 1600) await page.screenshot({path: out + '/' + width + '-' + theme + '.png'});
      }
    });
    assert.deepEqual(errors, []); assert.deepEqual(writes, []);
    fs.writeFileSync(out + '/review.json', JSON.stringify({status: 'passed', checks, errors, writes, scope: 'Formal production Vue entry; transport replays actual VM read-only inventory, no device writes'}, null, 2) + '\n');
  } catch (error) {
    fs.writeFileSync(out + '/failure.json', JSON.stringify({error: String(error), errors, writes, checks}, null, 2));
    fs.writeFileSync(out + '/failure.html', await page.content());
    await page.screenshot({path: out + '/failure.png'});
    throw error;
  } finally {await browser.close();}
})().catch(error => {console.error(error); process.exit(1);});
