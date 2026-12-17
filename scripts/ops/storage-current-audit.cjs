// Read-only browser capture of the current storage design and installed UI.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const fs = require('node:fs')
const path = require('node:path')
const assert = require('node:assert/strict')

const out = process.env.QS_UI_OUT || '/tmp/qs-storage-current-audit'
const assets = process.env.QS_UI_ASSETS
const sid = JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid
fs.mkdirSync(out, { recursive: true })
const report = { pages: {}, inspections: [], blocked: [], errors: [] }

async function capture(page, key, label) {
  await page.screenshot({ path: path.join(out, `${key}-${label}.png`), animations: 'disabled' })
  report.pages[key][label] = await page.evaluate(() => ({
    url: location.href,
    headings: [...document.querySelectorAll('h1,h2,h3')].filter(e => e.getBoundingClientRect().width).map(e => e.textContent.trim()).slice(0, 40),
    buttons: [...document.querySelectorAll('button')].filter(e => e.getBoundingClientRect().width).map(e => ({ text: (e.innerText || e.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 90), disabled: e.disabled })).slice(0, 100),
    dialogs: [...document.querySelectorAll('[role="dialog"]')].filter(e => e.getBoundingClientRect().width && e.innerText.trim()).map(e => e.innerText.trim().slice(0, 9000)),
  }))
}

async function run(browser, key, url, origin) {
  const width = Number(process.env.QS_UI_WIDTH || 1440)
  const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 1000 }, locale: 'zh-CN', isMobile: width < 600, hasTouch: width < 600 })
  if (process.env.QS_UI_THEME) await context.addInitScript(theme => localStorage.setItem('quickstart.theme.preference', theme), process.env.QS_UI_THEME)
  if (key === 'live') await context.addCookies([{ name: 'sysauth_http', value: sid, url: origin }])
  await context.route('**/*', async route => {
    const request = route.request(), target = new URL(request.url())
    if (target.origin !== origin) { report.blocked.push(`${key}:external:${target.origin}`); return route.abort() }
    if (key === 'live' && assets && target.pathname.startsWith('/luci-static/quickstart/')) {
      const file = path.resolve(assets, target.pathname.slice('/luci-static/quickstart/'.length))
      if (file.startsWith(path.resolve(assets) + path.sep) && fs.existsSync(file) && fs.statSync(file).isFile()) {
        return route.fulfill({ path: file, contentType: file.endsWith('.js') ? 'application/javascript' : file.endsWith('.css') ? 'text/css' : undefined })
      }
    }
    if (!['GET', 'HEAD'].includes(request.method())) {
      let body
      try { body = request.postDataJSON() } catch {}
      const rpc = target.pathname.includes('ubus') && [].concat(body || []).every(x => x.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(x.params?.[1] + '.' + x.params?.[2]))
      const inspect = target.pathname === '/cgi-bin/luci/istore/storage/v1/editor/inspect/'
      if (!rpc && !inspect) { report.blocked.push(`${key}:write:${target.pathname}`); return route.abort() }
      if (inspect) {
        const response = await route.fetch(), wire = await response.json()
        report.inspections.push({ key, diskId: body?.diskId, rangeId: body?.rangeId || '', success: wire.success, preparation: wire.result?.preparation, ready: !!wire.result?.ready, unmount: !!wire.result?.unmount })
        return route.fulfill({ response })
      }
    }
    return route.continue()
  })
  const page = await context.newPage()
  const dialog = () => page.getByRole('dialog').filter({ hasText: /\S/ }).last()
  page.on('pageerror', e => report.errors.push(`${key}: ${e.message}`))
  page.setDefaultTimeout(12000)
  report.pages[key] = {}
  await page.goto(url)
  await page.waitForTimeout(1500)
  await capture(page, key, '00-list')
  const disk = key === 'design' ? page.locator('.disk-label').nth(1) : page.locator('.storage-disk-heading').first()
  await disk.click()
  await capture(page, key, '01-disk')
  const whole = dialog().getByRole('button', { name: /重新规划整块硬盘/ }).first()
  if (await whole.count() && await whole.isEnabled()) {
    await whole.click()
    if (key === 'live') await dialog().getByText('正在核验…').waitFor({ state: 'hidden' }).catch(() => {})
    await capture(page, key, '02-whole-adjust')
    const firstUnmount = dialog().getByRole('button', { name: '去卸载' }).first()
    if (await firstUnmount.count()) {
      await firstUnmount.click()
      await dialog().getByRole('button', { name: '卸载并检查' }).waitFor()
      await capture(page, key, '02a-whole-to-part')
      const returnWhole = dialog().getByRole('button', { name: '返回整盘规划' })
      if (await returnWhole.count()) {
        await returnWhole.click()
        await capture(page, key, '02b-return-whole')
      }
    }
  }
  await page.goto(url)
  await page.waitForTimeout(1200)
  const part = key === 'design' ? page.getByRole('button', { name: /sdb1 照片与下载/ }).first() : page.locator('[data-storage-region-id]').filter({ hasText: 'sda1' }).first()
  await part.click()
  await capture(page, key, '03-part')
  const adjust = dialog().getByRole('button', { name: /调整此分区/ }).first()
  if (await adjust.count() && await adjust.isEnabled()) {
    await adjust.click()
    if (key === 'live') await dialog().getByText('正在核验…').waitFor({ state: 'hidden' }).catch(() => {})
    await capture(page, key, '04-part-adjust')
    if (key === 'design') {
      const confirm = dialog().getByRole('checkbox').first()
      if (await confirm.count()) {
        await confirm.check()
        await capture(page, key, '04a-unmount-confirm')
        await dialog().getByRole('button', { name: '卸载并检查' }).click()
        await page.waitForTimeout(500)
        await capture(page, key, '04b-after-unmount')
      }
    } else {
      const confirm = dialog().getByRole('checkbox').first()
      if (await confirm.count()) {
        await confirm.check()
        await capture(page, key, '04a-unmount-confirm')
      }
      const unmount = dialog().getByRole('button', { name: '去卸载' }).first()
      if (await unmount.count()) {
        await unmount.click()
        await capture(page, key, '04a-unmount-confirm')
        await dialog().getByRole('button', { name: '返回', exact: true }).click()
      }
    }
    const back = dialog().getByRole('button', { name: /返回硬盘列表|返回分区信息/ }).last()
    if (await back.count()) {
      await back.click()
      await capture(page, key, '04c-return')
    }
  }
  await page.goto(url)
  await page.waitForTimeout(1200)
  const other = key === 'design' ? page.locator('[data-storage-region="sdb-free"]') : page.locator('[data-storage-region-id]').filter({ hasText: 'sda2' }).first()
  await other.click()
  await capture(page, key, '05-other')
  const next = dialog().getByRole('button', { name: key === 'design' ? /创建一个或多个分区/ : /调整此分区/ }).first()
  if (await next.count() && await next.isEnabled()) {
    await next.click()
    if (key === 'live') await dialog().getByText('正在核验…').waitFor({ state: 'hidden' }).catch(() => {})
    await capture(page, key, '06-other-adjust')
  }
  for (const [label, selector] of key === 'design'
    ? [['managed', '[data-storage-region="sdb2"]'], ['protected', '[data-storage-region="sda1"]'], ['empty', '[data-storage-disk="sdd"] .disk-label']]
    : [['managed', '[data-storage-device-path="/dev/sdc"] [aria-label^="sdc sdc1 "]'], ['protected', '[data-storage-device-path="/dev/sdb"] [aria-label^="sdb sdb1 "]'], ['legacy-whole', '[data-storage-device-path="/dev/sdd"] .storage-disk-heading']]) {
    await page.goto(url)
    await page.waitForTimeout(1200)
    const target = page.locator(selector).first()
    await target.click()
    await capture(page, key, `07-${label}`)
    if (key === 'design' && label === 'empty') {
      await dialog().getByRole('button', { name: /初始化并创建分区/ }).click()
      await capture(page, key, '08-empty-plan')
      await dialog().locator('.up-drafts').waitFor()
      await capture(page, key, '08a-empty-ready')
    }
  }
  await context.close()
}

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  try {
    await run(browser, 'design', 'http://192.168.9.19:11000/storage', 'http://192.168.9.19:11000')
    await run(browser, 'live', 'http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage?tab=disks', 'http://192.168.30.7')
  } finally {
    await browser.close()
    fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2))
  }
  if (process.env.QS_UI_EXPECT_CANDIDATE === '1') {
    const live = report.pages.live
    assert.match(live['04-part-adjust'].dialogs.at(-1), /卸载并检查/)
    assert.match(live['02-whole-adjust'].dialogs.at(-1), /先逐个卸载文件系统/)
    assert.match(live['02a-whole-to-part'].dialogs.at(-1), /返回整盘规划/)
    assert.match(live['02a-whole-to-part'].dialogs.at(-1), /卸载并检查/)
    assert.doesNotMatch(live['02a-whole-to-part'].dialogs.at(-1), /个模块管理区域/)
    assert.match(live['02b-return-whole'].dialogs.at(-1), /分区卸载准备|先逐个卸载文件系统/)
    assert.doesNotMatch(live['04-part-adjust'].dialogs.at(-1), /从所属模块释放/)
    assert.doesNotMatch(live['04-part-adjust'].dialogs.at(-1), /去卸载/)
    assert.match(live['04a-unmount-confirm'].dialogs.at(-1), /卸载并检查/)
    if (!assets) {
      assert.ok(report.inspections.some(item => item.key === 'live' && item.preparation?.some(part => part.state === 'needs-unmount')))
      assert.ok(report.inspections.some(item => item.key === 'live' && item.preparation?.some(part => part.state === 'ready')))
    }
    assert.equal(live['04c-return'].dialogs.filter(Boolean).length, 0)
    assert.match(live['06-other-adjust'].dialogs.at(-1), /检查并开始调整/)
    assert.match(live['07-managed'].dialogs.at(-1), /查看关联存储池/)
    assert.doesNotMatch(live['07-protected'].dialogs.at(-1), /调整此分区/)
    assert.deepEqual(report.blocked, [])
    assert.deepEqual(report.errors, [])
  }
  console.log(JSON.stringify({ out, pages: Object.fromEntries(Object.entries(report.pages).map(([k, v]) => [k, Object.keys(v)])), blocked: report.blocked, errors: report.errors }))
})().catch(e => { console.error(e); process.exitCode = 1 })
