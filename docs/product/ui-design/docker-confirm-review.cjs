const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {chromium} = require('/config/playwright-runner/node_modules/playwright')

const url = process.env.DOCKER_REVIEW_URL || 'http://127.0.0.1:11000/'
const session = process.env.DOCKER_REVIEW_SESSION
const output = process.env.DOCKER_REVIEW_SCREENSHOT || '/tmp/quickstart-docker-confirm.png'

;(async () => {
  const browser = await chromium.launch({
    executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell',
    args: ['--no-sandbox'],
  })
  try {
    const context = await browser.newContext({viewport: {width: 1200, height: 900}, locale: 'zh-CN'})
    if (session) await context.addCookies([{name: 'sysauth_http', value: session, url: new URL(url).origin}])
    const page = await context.newPage()
    await page.goto(url, {waitUntil: 'domcontentloaded'})
    await page.getByRole('button', {name: '数据迁移', exact: true}).first().click()
    const panel = page.locator('[data-docker-classic]')
    await panel.getByLabel('迁移到').waitFor()
    await page.waitForFunction(() => !!document.querySelector('[data-docker-classic] select')?.value)
    const scenarioTarget = await panel.getByLabel('迁移到').locator('option').evaluateAll(options => options.find(option => option.textContent?.includes('/mnt/vio2-1/docker'))?.value)
    if (scenarioTarget) await panel.getByLabel('迁移到').selectOption(scenarioTarget)
    await panel.getByRole('button', {name: '确定', exact: true}).click()
    await panel.getByRole('heading', {name: '确认迁移位置'}).waitFor({timeout: 30000})
    assert.equal(await panel.getByText('输入迁移目标路径确认').count(), 0)
    assert.equal(await panel.locator('input:not([type=checkbox])').count(), 0)
    const confirm = panel.getByRole('button', {name: '确定迁移'})
    assert.equal(await confirm.isDisabled(), true, 'acknowledgement must still gate execution')
    await panel.locator('input[type=checkbox]').check()
    assert.equal(await confirm.isEnabled(), true, 'one acknowledgement must enable confirmation')
    fs.mkdirSync(path.dirname(output), {recursive: true})
    await panel.screenshot({path: output, animations: 'disabled'})
    console.log(JSON.stringify({url, target: await panel.locator('.classic-summary dd').nth(1).innerText(), screenshot: output, passed: true}))
  } finally {
    await browser.close()
  }
})().catch(error => {console.error(error); process.exitCode = 1})
