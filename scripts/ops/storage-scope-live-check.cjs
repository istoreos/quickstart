// Read-only check of the real test VM inventory using the candidate Web assets.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const assert = require('node:assert/strict')
const fs = require('node:fs'), path = require('node:path')
const base = 'http://192.168.30.7'
const sid = JSON.parse(fs.readFileSync('/tmp/qs-storage-scope-session.json')).sid
const assets = process.env.QS_UI_ASSETS
const out = path.resolve(process.env.QS_UI_OUT || '/tmp/qs-storage-scope-live')
if (assets) assert.ok(fs.existsSync(path.join(assets, 'app.js')))
fs.mkdirSync(out, { recursive: true })
const report = { checks: [], blocked: [], errors: [], allowedPreflights: [], storageApplyCount: 0 }

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'zh-CN' })
  await context.addCookies([{ name: 'sysauth_http', value: sid, url: base }])
  await context.route('**/*', async route => {
    const request = route.request(), url = new URL(request.url())
    if (url.origin !== base) { report.blocked.push('external:' + url.origin); return route.abort() }
    if (assets && url.pathname.startsWith('/luci-static/quickstart/')) {
      const file = path.resolve(assets, url.pathname.slice('/luci-static/quickstart/'.length))
      if (file.startsWith(path.resolve(assets) + path.sep) && fs.existsSync(file) && fs.statSync(file).isFile()) return route.fulfill({ path: file, contentType: file.endsWith('.js') ? 'application/javascript' : file.endsWith('.css') ? 'text/css' : undefined })
    }
    if (!['GET', 'HEAD'].includes(request.method())) {
      let body; try { body = request.postDataJSON() } catch {}
      const rpc = url.pathname.includes('ubus') && [].concat(body || []).every(item => item.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(item.params?.[1] + '.' + item.params?.[2]))
      const preflight = ['/editor/inspect/', '/editor/plans/'].some(suffix => url.pathname.endsWith(suffix))
      if (!rpc && !preflight) { report.blocked.push('write:' + url.pathname); if (url.pathname.endsWith('/editor/apply/')) report.storageApplyCount++; return route.abort() }
      if (preflight) report.allowedPreflights.push(url.pathname.split('/').at(-2))
    }
    return route.continue()
  })
  const page = await context.newPage()
  page.on('pageerror', error => report.errors.push(error.message))
  page.setDefaultTimeout(20000)
  try {
    await page.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks')
    await page.locator('[data-storage-region-id]').filter({ hasText: 'sda3' }).first().click()
    const detail = page.locator('[data-storage-detail]'); await detail.waitFor()
    await detail.getByRole('button', { name: /调整此分区/ }).click()
    const manager = page.locator('[data-disk-manager]'); await manager.waitFor()
    await manager.locator('.de-current summary').click()
    assert.equal(await manager.locator('.de-map button.compact-gap').count(), 2)
    assert.equal(await manager.locator('.de-map').evaluate(element => element.scrollWidth <= element.clientWidth), true)
    assert.equal(await manager.locator('[data-current-part]').count(), 3)
    assert.match(await manager.locator('.de-alignment-note').innerText(), /2 处微小对齐空间.*8 MiB.*锁定并保留/)
    report.checks.push('tiny reserved alignment gaps remain visible without extra cards or map overflow')
    const rows = Object.fromEntries(await manager.locator('[data-current-part]').evaluateAll(items => items.filter(item => /sda[123]/.test(item.textContent || '')).map(item => [(item.textContent || '').match(/sda[123]/)?.[0], item.getAttribute('data-scope-locked')])))
    assert.equal(rows.sda1, 'true'); assert.equal(rows.sda2, 'true'); assert.equal(rows.sda3, null)
    for (const id of ['sda1', 'sda2']) {
      const row = manager.locator('[data-current-part]').filter({ hasText: id })
      assert.match(await row.textContent(), /本次锁定并保留/)
      assert.equal(await row.getByRole('button', { name: '选择此分区' }).count(), 0)
      const mapCell = manager.locator('.de-map button').filter({ hasText: id })
      assert.equal(await mapCell.isDisabled(), true)
      assert.match(await mapCell.innerText(), /🔒 锁定/)
      assert.equal(await mapCell.evaluate(element => element.querySelector('.de-map-state').getBoundingClientRect().bottom <= element.getBoundingClientRect().bottom), true)
    }
    const selectedMap = manager.locator('.de-map button').filter({ hasText: 'sda3' })
    assert.equal(await selectedMap.getAttribute('aria-pressed'), 'true')
    assert.match(await selectedMap.innerText(), /✓ 已选中/)
    assert.equal(await selectedMap.evaluate(element => element.querySelector('.de-map-state').getBoundingClientRect().bottom <= element.getBoundingClientRect().bottom), true)
    report.checks.push('real sda3 scope locks and preserves sda1/sda2 in the candidate UI')
    await page.screenshot({ path: path.join(out, 'selected-sda3.png') })

    await manager.getByRole('button', { name: '检查并开始调整' }).click()
    const deleteButton = manager.getByRole('button', { name: '安排删除' })
    assert.equal(await deleteButton.evaluate(element => getComputedStyle(element).backgroundColor), 'rgb(255, 255, 255)')
    report.checks.push('destructive action uses the outlined design treatment')
    await manager.locator('[data-current-part]').filter({ hasText: 'sda3' }).getByRole('button', { name: '安排删除' }).click()
    await manager.locator('[data-unified-layout-preview]').waitFor()
    assert.equal(await manager.locator('.de-current').evaluate(element => element.open), false)
    await manager.locator('.de-current summary').click()
    const currentMap = manager.locator('.de-map button').filter({ hasText: 'sda3' })
    assert.match(await currentMap.innerText(), /sda3.*已选中/s)
    assert.doesNotMatch(await manager.locator('.de-map').innerText(), /应用后释放|新分区/)
    report.checks.push('current layout retains the original selected partition while the plan changes below')
    for (const id of ['sda1', 'sda2']) {
      const cell = manager.locator('.de-preview .up-map-cell').filter({ hasText: id })
      assert.match(await cell.innerText(), /本次锁定并保留/)
      assert.equal(await cell.locator('button').first().isDisabled(), true)
    }
    report.checks.push('real sibling ranges remain locked after sda3 is staged for deletion')

    await manager.getByRole('button', { name: '增加新分区数量' }).click()
    await manager.getByRole('button', { name: '增加新分区数量' }).click()
    assert.equal(await manager.locator('[data-draft]').count(), 2)
    assert.equal(await manager.locator('.de-preview').getByText('新建草稿 · 可编辑').count(), 2)
    assert.equal(await currentMap.getAttribute('aria-pressed'), 'true')
    assert.doesNotMatch(await manager.locator('.de-map').innerText(), /新分区/)
    report.checks.push('two new drafts are editable only in the selected extent')
    await page.screenshot({ path: path.join(out, 'two-editable-drafts.png') })

    await manager.getByRole('button', { name: '核对方案' }).click()
    const review = manager.locator('.de-review'); await review.waitFor()
    for (const id of ['sda1', 'sda2']) assert.match(await review.innerText(), new RegExp(id + '.*本次锁定并保留'))
    assert.match(await review.innerText(), /删除 sda3/)
    report.checks.push('native preflight review preserves both siblings and changes sda3 only')
    await page.screenshot({ path: path.join(out, 'review.png') })

    const second = await context.newPage()
    second.on('pageerror', error => report.errors.push(error.message))
    second.setDefaultTimeout(20000)
    await second.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks')
    await second.locator('[data-storage-region-id]').filter({ hasText: 'sda2' }).first().click()
    await second.locator('[data-storage-detail]').getByRole('button', { name: /调整此分区/ }).click()
    const sda2 = second.locator('[data-disk-manager]')
    await sda2.getByRole('button', { name: '检查并开始调整' }).click()
    if (!await sda2.locator('.de-current').evaluate(element => element.open)) await sda2.locator('.de-current summary').click()
    assert.equal(await sda2.locator('[data-current-part]').count(), 3)
    assert.equal(await sda2.locator('.de-map button.compact-gap').count(), 2)
    assert.equal(await sda2.getByRole('button', { name: '安排删除' }).evaluate(element => getComputedStyle(element).backgroundColor), 'rgb(255, 255, 255)')
    await sda2.screenshot({ path: path.join(out, 'ready-sda2.png') })
    report.checks.push('real sda2 editor matches the compact three-partition design layout')
    await sda2.locator('[data-current-part]').filter({ hasText: 'sda2' }).getByRole('button', { name: '安排删除' }).click()
    await sda2.getByRole('button', { name: '增加新分区数量' }).click()
    await sda2.getByRole('button', { name: '增加新分区数量' }).click()
    const firstDraft = sda2.locator('[data-draft]').first()
    await firstDraft.locator('.ac-advanced summary').click()
    const journal = firstDraft.getByRole('checkbox', { name: /启用 EXT4 日志/ })
    assert.equal(await journal.isChecked(), true)
    assert.equal(await journal.evaluate(element => getComputedStyle(element).appearance), 'auto')
    await firstDraft.screenshot({ path: path.join(out, 'journal-sda2-checked.png') })
    await journal.uncheck()
    assert.match(await firstDraft.innerText(), /关闭日志会降低断电后的恢复能力/)
    await firstDraft.screenshot({ path: path.join(out, 'journal-sda2-unchecked.png') })
    await journal.check()
    assert.equal(await journal.isChecked(), true)
    report.checks.push('sda2 EXT4 journal checkbox visibly toggles and restores the recommended default')
    assert.deepEqual(report.blocked, []); assert.deepEqual(report.errors, []); assert.equal(report.storageApplyCount, 0)
    report.status = 'passed'
  } finally {
    await browser.close()
    fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
  }
  console.log(JSON.stringify({ status: report.status, checks: report.checks.length, blocked: report.blocked, errors: report.errors, storageApplyCount: report.storageApplyCount }))
})().catch(error => { console.error(error.message); process.exitCode = 1 })
