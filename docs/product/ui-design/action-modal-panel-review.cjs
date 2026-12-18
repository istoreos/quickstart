const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { chromium } = require('/config/playwright-runner/node_modules/playwright')

const url = process.env.ACTION_REVIEW_URL || 'http://127.0.0.1:11000/'
const session = process.env.ACTION_REVIEW_SESSION
const prefix = process.env.ACTION_REVIEW_PREFIX || '/tmp/action-modal-panel'

;(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH || '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',
    args: ['--no-sandbox'],
  })
  try {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
    if (session) await context.addCookies([{ name: 'sysauth_http', value: session, url: new URL(url).origin }])
    const page = await context.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    fs.mkdirSync(path.dirname(prefix), { recursive: true })
    for (const [label, kind, panelClass] of [
      ['数据迁移', 'action-docker', '.action'],
      ['下载管理', 'action-download', '.action'],
      ['域名配置', 'action-domain', '.action-main'],
    ]) {
      await page.goto(url)
      await page.getByRole('button', { name: label, exact: true }).first().click()
      const panel = page.locator(`#actioner ${panelClass}`).first()
      await panel.waitFor()
      if (kind === 'action-docker') {
        await page.waitForFunction(() => !document.querySelector('[data-storage-docker]')?.textContent?.includes('正在读取 Docker 状态'), undefined, { timeout: 15000 })
      }
      const state = await panel.evaluate(element => {
        const style = getComputedStyle(element)
        const rect = element.getBoundingClientRect()
        const button = Array.from(element.querySelectorAll('button')).find(item => item.getClientRects().length && !item.disabled)
        const bounds = button?.getBoundingClientRect()
        const hit = bounds ? document.elementFromPoint(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2) : null
        return {
          background: style.backgroundColor,
          x: rect.x, y: rect.y, width: rect.width, height: rect.height,
          button: button?.textContent?.trim(),
          hitButton: !button || hit === button || button.contains(hit),
        }
      })
      console.log(JSON.stringify({ kind, ...state }))
      assert.notEqual(state.background, 'rgba(0, 0, 0, 0)', `${kind} panel is transparent`)
      assert.ok(state.x >= 0 && state.y >= 0 && state.x + state.width <= 1440 && state.y + state.height <= 900, `${kind} panel is outside viewport`)
      assert.ok(state.hitButton, `${kind} button is covered by the backdrop`)
      if (kind === 'action-docker') {
        await page.screenshot({ path: `${prefix}-docker-desktop.png`, animations: 'disabled' })
        await panel.getByRole('heading', { name: 'Docker迁移向导' }).waitFor()
        await panel.getByLabel('迁移到').waitFor()
        assert.ok(await panel.getByText('Docker根目录：').count(), 'classic current path is missing')
        const options = await panel.getByLabel('迁移到').locator('option').count()
        if (process.env.ACTION_REVIEW_REQUIRE_TARGET === '1') assert.ok(options > 1, 'eligible Docker target is missing')
        if (options === 1) {
          assert.equal(await panel.getByRole('button', { name: '确定', exact: true }).isEnabled(), true)
          assert.equal(await panel.getByRole('button', { name: '取消' }).count(), 0)
        } else {
          await page.waitForFunction(() => !!document.querySelector('[data-docker-classic] select')?.value)
          const target = panel.getByLabel('迁移到')
          assert.equal(await target.inputValue(), await target.locator('option').nth(1).getAttribute('value'), 'first eligible path was not displayed automatically')
          await target.selectOption({ index: options > 2 ? 2 : 1 })
          await panel.getByRole('button', { name: '取消' }).waitFor()
          await page.waitForFunction(() => {
            const button = document.querySelector('[data-docker-classic] button.primary')
            return button && !button.disabled
          }, undefined, { timeout: 20000 })
          await page.screenshot({ path: `${prefix}-docker-target.png`, animations: 'disabled' })
          await panel.getByRole('button', { name: '确定', exact: true }).click()
          await panel.getByRole('heading', { name: '确认迁移位置' }).waitFor({ timeout: 30000 })
          await page.screenshot({ path: `${prefix}-docker-review.png`, animations: 'disabled' })
        }
        await panel.getByRole('button', { name: '关闭' }).click()
        await panel.waitFor({ state: 'detached' })
        await page.setViewportSize({ width: 390, height: 844 })
        await page.goto(url)
        await page.getByRole('button', { name: label, exact: true }).first().click()
        const mobilePanel = page.locator('#actioner .action').first()
        await mobilePanel.waitFor()
        await page.waitForFunction(() => !document.querySelector('[data-storage-docker]')?.textContent?.includes('正在读取 Docker 状态'), undefined, { timeout: 15000 })
        const mobile = await mobilePanel.boundingBox()
        assert.ok(mobile && mobile.x >= 0 && mobile.x + mobile.width <= 390, 'Docker panel overflows mobile viewport')
        await page.screenshot({ path: `${prefix}-docker-mobile.png`, animations: 'disabled' })
        await page.setViewportSize({ width: 1440, height: 900 })
      }
    }
    assert.deepEqual(errors, [])
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })
