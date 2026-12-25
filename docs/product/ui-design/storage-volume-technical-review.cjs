// Read-only visual regression for the independent volume technical-information drawer.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const base = process.env.QS_DESIGN_BASE || 'http://192.168.9.19:11000'
const out = path.resolve(process.env.QS_UI_OUT || '/tmp/qs-volume-technical-review')
fs.mkdirSync(out, { recursive: true })

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  const report = { url: base + '/storage?tab=pools&scenario=normal', screens: [], errors: [], writes: [] }
  try {
    for (const width of [1440, 390]) {
      const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 1000 }, locale: 'zh-CN', isMobile: width < 600, hasTouch: width < 600 })
      const page = await context.newPage()
      page.on('pageerror', e => report.errors.push(e.message))
      page.on('request', request => { if (new URL(request.url()).pathname.startsWith('/cgi-bin/') && !['GET', 'HEAD'].includes(request.method())) report.writes.push(request.url()) })
      await page.goto(report.url)
      await page.locator('[data-review-volume="management"]').waitFor()
      const row = page.locator('[data-review-volume="management"]')
      await row.locator('.spr-name-button').click()
      const drawer = page.locator('[data-pool-review-detail]')
      await drawer.waitFor()
      assert.equal(await drawer.locator('summary').filter({ hasText: '技术信息与显示名称' }).count(), 0)
      assert.equal(await drawer.getByLabel('卷显示别名').count(), 0)
      const detailFile = `volume-detail-${width}.png`
      await drawer.screenshot({ path: path.join(out, detailFile) })
      report.screens.push(detailFile)
      await drawer.getByRole('button', { name: '关闭池与卷详情' }).click()
      await row.locator('.spr-menu summary').click()
      await row.getByRole('button', { name: '技术信息' }).click()
      await drawer.locator('[data-volume-technical]').waitFor()
      assert.equal(await drawer.locator('input').count(), 0)
      assert.equal(await drawer.locator('[data-volume-technical] button').count(), 0)
      assert.match(await drawer.innerText(), /卷用途 \/ 接入状态|块容量|discard 状态/)
      assert.match(await drawer.innerText(), /尚未核实|尚未取得/)
      const technicalFile = `volume-technical-${width}.png`
      await drawer.screenshot({ path: path.join(out, technicalFile) })
      report.screens.push(technicalFile)
      await drawer.locator('.spr-volume-tech-internals summary').click()
      assert.match(await drawer.locator('.spr-volume-tech-internals').innerText(), /内部卷标识|文件系统 UUID|实际范围/)
      const internalFile = `volume-technical-expanded-${width}.png`
      await drawer.screenshot({ path: path.join(out, internalFile) })
      report.screens.push(internalFile)
      await drawer.getByRole('button', { name: '返回卷详情' }).click()
      assert.equal(await drawer.locator('.spr-volume-detail-identity').count(), 1)
      await drawer.getByRole('button', { name: '关闭池与卷详情' }).click()
      await page.locator('.spr-pool-tab').filter({ hasText: 'LightHost 主机存储' }).click()
      const hostRow = page.locator('[data-review-volume="vm-data"]')
      await hostRow.locator('.spr-menu summary').click()
      await hostRow.getByRole('button', { name: '技术信息' }).click()
      await drawer.locator('[data-volume-technical]').waitFor()
      assert.match(await drawer.innerText(), /由 LightHost 管理/)
      assert.equal(await drawer.locator('input').count(), 0)
      const hostFile = `lighthost-volume-technical-${width}.png`
      await drawer.screenshot({ path: path.join(out, hostFile) })
      report.screens.push(hostFile)
      await context.close()
    }
    assert.deepEqual(report.errors, [])
    assert.deepEqual(report.writes, [])
    report.status = 'passed'
  } finally {
    await browser.close()
    fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
  }
  console.log(JSON.stringify({ status: report.status, screens: report.screens.length, errors: report.errors.length, writes: report.writes.length }))
})().catch(error => { console.error(error.stack || error.message); process.exitCode = 1 })
