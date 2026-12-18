const assert = require('node:assert/strict')
const fs = require('node:fs')
const { chromium } = require('/config/playwright-runner/node_modules/playwright')

const url = process.env.DOCKER_REVIEW_URL || 'http://127.0.0.1:11000/'
const out = process.env.DOCKER_REVIEW_OUT || '/tmp/docker-mode-review'

;(async () => {
  fs.mkdirSync(out, { recursive: true })
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  try {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    for (const mode of ['copy', 'switch', 'replace']) {
      await page.goto(url)
      await page.getByRole('button', { name: '数据迁移', exact: true }).first().click()
      const panel = page.locator('[data-docker-classic]')
      const path=mode==='copy'?'/mnt/vio2-1/docker':'/mnt/vio4-1/docker'
      const target=await panel.getByLabel('迁移到').locator('option',{hasText:path}).getAttribute('value')
      assert.ok(target)
      await panel.getByLabel('迁移到').selectOption(target)
      await panel.locator(`input[type=radio][value=${mode}]`).check()
      await panel.getByRole('button', { name: '确定', exact: true }).click()
      await panel.getByRole('heading', { name: '确认迁移位置' }).waitFor()
      assert.equal(await panel.locator('input[type=radio]:checked').count(), 0)
      const content = await panel.innerText()
      assert.ok(content.includes(mode === 'switch' ? '不复制当前数据' : mode === 'replace' ? '目标旧数据保留在' : '复制当前数据'))
      await page.screenshot({ path: `${out}/${mode}-desktop.png`, animations: 'disabled' })
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(url)
    await page.getByRole('button', { name: '数据迁移', exact: true }).first().click()
    await page.locator('[data-docker-classic]').locator('input[type=radio][value=replace]').check()
    await page.screenshot({ path: `${out}/replace-mobile.png`, animations: 'disabled' })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false)
    assert.deepEqual(errors, [])
    console.log(JSON.stringify({ out, modes: ['copy','switch','replace'], mobile: true, pageErrors: errors.length }))
  } finally { await browser.close() }
})().catch(error => { console.error(error); process.exitCode = 1 })
