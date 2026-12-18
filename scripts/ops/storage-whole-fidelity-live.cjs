const {chromium} = require('/config/playwright-runner/node_modules/playwright')
const fs = require('node:fs')
const assert = require('node:assert/strict')
const path = require('node:path')
const base = process.env.QS_STORAGE_BASE || 'http://192.168.30.7'
const design = process.env.QS_DESIGN_BASE || 'http://192.168.9.19:11000'
const sid = JSON.parse(fs.readFileSync(process.env.QS_STORAGE_SESSION_FILE || '/tmp/qs-storage-whole-session.json')).sid
const assets = process.env.QS_UI_ASSETS
const out = process.env.QS_UI_OUT || '/tmp/storage-whole-fidelity'
fs.mkdirSync(out, {recursive: true})
const report = {screens: [], states: {}, blocked: [], errors: [], applyCount: 0}

;(async () => {
  const browser = await chromium.launch({executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox']})
  const width = Number(process.env.QS_UI_WIDTH || 1440)
  const context = await browser.newContext({viewport: {width, height: width < 600 ? 844 : 1000}, locale: 'zh-CN', isMobile: width < 600, hasTouch: width < 600})
  try {
    await context.addCookies([{name: 'sysauth_http', value: sid, url: base}])
    await context.route('**/*', async route => {
      const request = route.request(), url = new URL(request.url())
      if (url.origin === design) return route.continue()
      if (url.origin !== base) return route.abort()
      if (assets && url.pathname.startsWith('/luci-static/quickstart/')) {
        const file = path.resolve(assets, url.pathname.slice('/luci-static/quickstart/'.length))
        if (file.startsWith(path.resolve(assets) + '/') && fs.existsSync(file)) return route.fulfill({path: file, contentType: file.endsWith('.js') ? 'application/javascript' : file.endsWith('.css') ? 'text/css' : undefined})
      }
      if (!['GET', 'HEAD'].includes(request.method())) {
        let body; try { body = request.postDataJSON() } catch {}
        const rpc = url.pathname.includes('ubus') && [].concat(body || []).every(item => item.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(item.params?.[1] + '.' + item.params?.[2]))
        const preflight = ['/editor/inspect/', '/editor/plans/'].some(suffix => url.pathname.endsWith(suffix))
        if (!rpc && !preflight) { report.blocked.push(url.pathname); if (url.pathname.endsWith('/editor/apply/')) report.applyCount++; return route.abort() }
      }
      return route.continue()
    })
    async function shot(page, manager, name) {
      const file = name + '.png'
      await manager.screenshot({path: path.join(out, file)})
      report.screens.push(file)
      report.states[name] = {buttons: await manager.getByRole('button').allInnerTexts(), summary: (await manager.innerText()).slice(0, 750), preview: await manager.locator('.de-preview').count(), existing: await manager.locator('.global-existing-list').count()}
    }
    const dp = await context.newPage()
    dp.on('pageerror', error => report.errors.push('design:' + error.message))
    dp.setDefaultTimeout(20000)
    await dp.goto(design + '/storage', {waitUntil: 'networkidle'})
    await dp.waitForTimeout(350)
    await dp.screenshot({path: path.join(out, 'design-overview.png')})
    report.screens.push('design-overview.png')
    await dp.goto(design + '/storage?scenario=partition-scope&disk=sdd&operation=adjust', {waitUntil: 'domcontentloaded'})
    const dm = dp.locator('[data-disk-manager]')
    await dm.waitFor()
    await shot(dp, dm, 'design-open')
    const dPrepare = dm.getByRole('button', {name: /检查并进入安排分区|全部就绪|检查并开始调整/})
    if (await dPrepare.count()) await dPrepare.first().click()
    await dm.locator('.de-preview').waitFor()
    await shot(dp, dm, 'design-plan')
    await dm.locator('[data-global-part]').first().getByRole('button').first().click()
    await shot(dp, dm, 'design-selected')
    await dm.locator('[data-global-part]').first().getByRole('button', {name: '释放空间'}).click()
    await shot(dp, dm, 'design-released')
    const dpreset = dm.locator('.global-count-row button').filter({hasText: '1'}).first()
    if (await dpreset.count()) {await dpreset.click(); await shot(dp, dm, 'design-draft')}
    const dr = dm.getByRole('button', {name: '核对并应用'})
    if (await dr.count() && await dr.isEnabled()) {await dr.click(); await dm.locator('.de-review').waitFor(); await shot(dp, dm, 'design-review')}

    const lp = await context.newPage()
    lp.on('pageerror', error => report.errors.push('live:' + error.message))
    lp.setDefaultTimeout(20000)
    await lp.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks', {waitUntil: 'domcontentloaded'})
    await lp.locator('[data-storage-device-path="/dev/sda"]').waitFor()
    await lp.screenshot({path: path.join(out, 'live-overview.png')})
    report.screens.push('live-overview.png')
    await lp.locator('[data-storage-device-path="/dev/sda"] .storage-disk-heading').click()
    const detail = lp.locator('[data-storage-detail]')
    await detail.waitFor()
    await lp.screenshot({path: path.join(out, 'live-detail.png')})
    report.screens.push('live-detail.png')
    await detail.getByRole('button', {name: /重新规划整块硬盘/}).click()
    const lm = lp.locator('[data-disk-manager]')
    await lm.waitFor()
    await shot(lp, lm, 'live-open')
    const lPrepare = lm.getByRole('button', {name: '检查并进入安排分区'})
    await lPrepare.waitFor()
    await shot(lp, lm, 'live-ready-to-check')
    await lPrepare.click()
    await lm.locator('.de-preview').waitFor()
    await shot(lp, lm, 'live-plan')
    assert.equal(await lm.locator('.up-modes').count(), 0)
    assert.equal(await lm.locator('.up-count-presets').count(), 0)
    assert.match(await lm.innerText(), /先从下方现有分区选择/)
    assert.equal(await lm.locator('.global-existing-part').count(), 4)
    const cardStyle = await lm.locator('.global-existing-part').first().evaluate(el => ({radius: parseFloat(getComputedStyle(el).borderTopLeftRadius), border: getComputedStyle(el).borderTopWidth}))
    assert.ok(cardStyle.radius >= 7 && cardStyle.border !== '0px')
    assert.equal(await lm.locator('.global-part-state').first().innerText(), '保留文件')
    await lm.locator('[data-global-part]').first().getByRole('button').first().click()
    await shot(lp, lm, 'live-selected')
    await lm.locator('[data-global-part]').first().getByRole('button', {name: '释放空间'}).click()
    await shot(lp, lm, 'live-released')
    assert.equal(await lm.locator('.up-modes').count(), 1)
    assert.equal(await lm.locator('.global-existing-part.released').count(), 1)
    assert.match(await lm.locator('[data-unified-layout-preview]').innerText(), /未分配/)
    assert.equal(await lm.locator('[data-unified-layout-preview] [data-preview-selected]').count(), 0)
    const lpreset = lm.locator('.up-count-presets button').filter({hasText: '1'}).first()
    if (await lpreset.count()) {await lpreset.click(); await shot(lp, lm, 'live-draft'); assert.equal(await lm.locator('[data-unified-layout-preview] [data-preview-selected]').count(), 1)}
    const lr = lm.getByRole('button', {name: '核对并应用'})
    if (await lr.count() && await lr.isEnabled()) {await lr.click(); await lm.locator('.de-review').waitFor(); await shot(lp, lm, 'live-review'); assert.equal(await lm.locator('[data-global-review] article').count(), 3); assert.match(await lm.locator('.de-review h3').innerText(), /核对整盘一次性计划/)}
  } finally {
    await browser.close()
    assert.deepEqual(report.blocked, [])
    assert.deepEqual(report.errors, [])
    assert.equal(report.applyCount, 0)
    fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
  }
  console.log(JSON.stringify({screens: report.screens, blocked: report.blocked, errors: report.errors, applyCount: report.applyCount}))
})().catch(error => {console.error(error.stack || error.message); process.exitCode = 1})
