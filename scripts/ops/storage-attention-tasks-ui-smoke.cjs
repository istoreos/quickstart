const { chromium } = require('playwright')
const fs = require('node:fs')

const target = process.env.M40_UI_URL
const output = process.env.M40_UI_OUTPUT
const cookie = process.env.M40_LUCI_COOKIE
if (!target || !output || !cookie) throw new Error('UI smoke environment is incomplete')

;(async () => {
  fs.mkdirSync(output, { recursive: true })
  const browser = await chromium.launch({ headless: true, args: ['--no-proxy-server'] })
  try {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    await context.addCookies([{ name: 'sysauth_http', value: cookie, domain: new URL(target).hostname, path: '/cgi-bin/luci/' }])
    const page = await context.newPage()
    await page.goto(target, { waitUntil: 'domcontentloaded', timeout: 30000 })
    await page.locator('[data-storage-attention-summary]').waitFor({ timeout: 30000 })
    await page.locator('[data-storage-attention-summary]').click()
    const drawer = page.getByRole('dialog', { name: '存储提醒' })
    await drawer.waitFor()
    const group = drawer.locator('.storage-alert-group')
    await page.screenshot({ path: output + '/attention.png' })
    const groupCount = await group.count()
    const attentionText = await drawer.innerText()
    if (!attentionText.includes('已读只表示看过提醒')) throw new Error('Read semantics are missing')
    if (groupCount && !(await group.innerText()).includes('已登记硬盘未连接')) throw new Error('Offline group is unclear')
    if (groupCount) {
      await group.locator('summary').first().click()
      if (!(await group.innerText()).includes('离线记录')) throw new Error('Offline records cannot be expanded')
      await page.screenshot({ path: output + '/attention-expanded.png' })
    }
    await drawer.getByRole('button', { name: '关闭存储提醒' }).click()

    const tasksUrl = new URL(target)
    tasksUrl.searchParams.set('tab', 'jobs')
    await page.goto(tasksUrl.href, { waitUntil: 'domcontentloaded', timeout: 30000 })
    await page.locator('#storage-tasks-title').waitFor({ timeout: 30000 })
    await page.getByRole('button', { name: /历史记录/ }).click()
    await page.locator('[data-storage-task]').first().waitFor({ timeout: 30000 })
    await page.screenshot({ path: output + '/task-history.png' })
    const historyCount = await page.locator('[data-storage-task]').count()
    const visibleNext = await page.locator('.storage-task-next').count()
    if (visibleNext) throw new Error('Completed task list still shows repetitive next-step banners')
    const firstTaskId = await page.locator('[data-storage-task]').first().getAttribute('id')
    const deepLink = new URL(tasksUrl.href)
    deepLink.searchParams.set('task', firstTaskId.replace('storage-task-', ''))
    await page.goto(deepLink.href, { waitUntil: 'domcontentloaded', timeout: 30000 })
    await page.locator('#' + firstTaskId).waitFor({ timeout: 30000 })
    if (await page.getByRole('button', { name: /历史记录/ }).getAttribute('aria-pressed') !== 'true') throw new Error('Task deep link did not select history')
    const sample = await page.evaluate(async () => {
      const reply = await fetch('/cgi-bin/luci/istore/storage/v1/tasks/', { credentials: 'same-origin' }).then(r => r.json())
      return (reply.result || []).filter(task => task.plan?.request?.action === 'system-lvm').slice(0, 3).map(task => ({
        action: task.plan.request.action,
        operations: (task.plan.request.parameters?.operations || []).map(op => ({ kind: op.kind, label: op.label, volumeName: op.volume?.name, alias: op.volume?.initialAlias }))
      }))
    })
    fs.writeFileSync(output + '/report.json', JSON.stringify({ groupCount, historyCount, visibleNext, sample }, null, 2))
    await context.close()
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })
