const assert = require('node:assert/strict')
const fs = require('node:fs')
const { chromium } = require('/config/playwright-runner/node_modules/playwright')

const url = process.env.SHARING_REVIEW_URL || 'http://127.0.0.1:11000/filesharing?tools=0&variant=sharing-list&scenario=sharing-empty'
const prefix = process.env.SHARING_REVIEW_PREFIX || '/tmp/sharing-wizard-design'
const session = process.env.SHARING_REVIEW_SESSION

;(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH || '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',
    args: ['--no-sandbox'],
  })
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  if (session) await context.addCookies([{ name: 'sysauth_http', value: session, url: new URL(url).origin }])
  const page = await context.newPage()
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  fs.mkdirSync(require('node:path').dirname(prefix), { recursive: true })
  try {
    await page.goto(url)
    await page.locator('[data-file-sharing-page]').waitFor()
    await page.getByRole('button', { name: /创建第一个共享|添加共享/ }).first().click()
    const wizard = page.locator('[data-home-share-wizard]')
    const dialog = page.locator('section.network-dialog')
    await wizard.locator('[data-location-group=ready] .location-choice').first().waitFor()
    await dialog.screenshot({ path: `${prefix}-location.png`, animations: 'disabled' })
    const diskColor = await wizard.locator('.disk-glyph').first().evaluate(node => getComputedStyle(node).color)
    await wizard.locator('[data-location-group=ready] .location-choice').first().click()
    await wizard.getByRole('button', { name: /下一步：共享目录/ }).click()
    await dialog.screenshot({ path: `${prefix}-folder.png`, animations: 'disabled' })
    await wizard.getByRole('button', { name: /下一步：访问用户/ }).click()
    await wizard.locator('[data-share-user-form]').waitFor()
    await dialog.screenshot({ path: `${prefix}-user.png`, animations: 'disabled' })
    const password = await wizard.getByLabel('密码', { exact: true }).boundingBox()
    const confirmation = await wizard.getByLabel('确认密码').boundingBox()
    assert.ok(password && confirmation)
    assert.ok(Math.abs(password.y - confirmation.y) <= 1, `password fields have different vertical positions: ${password.y}, ${confirmation.y}`)
    assert.ok(Math.abs(password.height - confirmation.height) <= 1, 'password fields have different heights')
    assert.ok(Math.abs(password.width - confirmation.width) <= 1, 'password fields have different widths')
    await wizard.getByLabel('用户名').fill('qstestuser')
    await wizard.getByLabel('密码', { exact: true }).fill('test1234')
    await wizard.getByLabel('确认密码').fill('different')
    assert.match(await wizard.locator('.wizard-validation').innerText(), /两次输入的密码不一致/)
    assert.equal(await wizard.getByRole('button', { name: /下一步：核对/ }).isEnabled(), false)
    await wizard.getByLabel('确认密码').fill('test1234')
    assert.equal(await wizard.getByRole('button', { name: /下一步：核对/ }).isEnabled(), true)
    await page.setViewportSize({ width: 390, height: 844 })
    await dialog.screenshot({ path: `${prefix}-user-mobile.png`, animations: 'disabled' })
    const width = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: document.documentElement.clientWidth }))
    assert.ok(width.document <= width.viewport, `mobile horizontal overflow: ${JSON.stringify(width)}`)
    assert.deepEqual(errors, [])
    console.log(JSON.stringify({ result: 'ok', passwordAligned: true, validation: true, mobileOverflow: false, diskColor }))
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })
