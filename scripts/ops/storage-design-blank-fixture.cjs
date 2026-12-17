// Replay a genuinely empty GPT disk in the browser; all storage writes are blocked.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const fs = require('node:fs'), path = require('node:path'), assert = require('node:assert/strict')
const out = process.env.QS_UI_OUT || '/tmp/qs-storage-blank-fixture'
const assets = process.env.QS_UI_ASSETS
const base = 'http://192.168.30.7'
const sid = JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid
const report = { checks: [], blocked: [], errors: [], cases: [] }
fs.mkdirSync(out, { recursive: true })
const envelope = result => ({ success: 0, result })
const future = () => new Date(Date.now() + 3600000).toISOString()

function blank(snapshot) {
  const resources = structuredClone(snapshot.resources)
  const disk = resources.find(item => item.kind === 'disk' && item.currentPath === '/dev/sda' && !item.protected)
  const range = resources.find(item => item.kind === 'unallocated-range' && item.parents.includes(disk?.id))
  assert.ok(disk && range, 'native disk and free range are required')
  const excluded = new Set(resources.filter(item => item.id !== range.id && item.parents.includes(disk.id)).map(item => item.id))
  for (let changed = true; changed;) {
    changed = false
    for (const item of resources) if (!excluded.has(item.id) && item.parents.some(id => excluded.has(id))) { excluded.add(item.id); changed = true }
  }
  const kept = resources.filter(item => !excluded.has(item.id) && (item.id === disk.id || item.id === range.id || !item.parents.includes(disk.id)))
  const sector = BigInt(disk.details.logicalSectorBytes || 512), total = BigInt(disk.capacity.blockBytes), edge = 4n * 1048576n / sector
  disk.partitionTable = 'gpt'; disk.filesystem = undefined; disk.mounts = []; disk.consumers = []; disk.owner = 'system'; disk.revision = 'blank-ui-fixture'
  range.extent = { startSector: String(edge), lengthSectors: String(total / sector - 2n * edge), logicalSectorBytes: String(sector) }
  range.capacity.blockBytes = String((total / sector - 2n * edge) * sector)
  range.mounts = []; range.consumers = []; range.revision = 'blank-ui-fixture'
  range.operations = range.operations.map(item => item.name === 'create-range' ? { ...item, allowed: true, reasons: [] } : item)
  return { snapshot: { ...snapshot, topologyRevision: 'blank-ui-fixture', readState: 'fresh', resources: kept }, disk, range }
}

async function run(browser, width, theme) {
  const tag = `${width}-${theme}`
  const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 1000 }, locale: 'zh-CN', isMobile: width < 600, hasTouch: width < 600 })
  await context.addCookies([{ name: 'sysauth_http', value: sid, url: base }])
  await context.addInitScript(value => localStorage.setItem('quickstart.theme.preference', value), theme)
  let fixture
  await context.route('**/*', async route => {
    const request = route.request(), url = new URL(request.url())
    if (url.origin !== base) return route.abort()
    if (assets && url.pathname.startsWith('/luci-static/quickstart/')) {
      const file = path.resolve(assets, url.pathname.slice('/luci-static/quickstart/'.length))
      if (file.startsWith(path.resolve(assets) + path.sep) && fs.existsSync(file) && fs.statSync(file).isFile()) return route.fulfill({ path: file, contentType: file.endsWith('.js') ? 'application/javascript' : file.endsWith('.css') ? 'text/css' : undefined })
    }
    if (url.pathname === '/cgi-bin/luci/istore/storage/v1/inventory/' && request.method() === 'GET') {
      if (!fixture) { const wire = await (await route.fetch()).json(); fixture = blank(wire.result) }
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(envelope(fixture.snapshot)) })
    }
    if (url.pathname === '/cgi-bin/luci/istore/storage/v1/editor/inspect/' && request.method() === 'POST') {
      const body = request.postDataJSON()
      assert.equal(body.diskId, fixture.disk.id)
      assert.ok(!body.rangeId || body.rangeId === fixture.range.id)
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(envelope({ scope: { diskId: body.diskId, rangeId: body.rangeId, baseline: 'blank-ui-fixture' }, resources: fixture.snapshot.resources, preparation: [{ resourceId: fixture.range.id, state: 'ready' }], ready: { signature: 'blank-ui-fixture-ready', expiresAt: future() } })) })
    }
    if (!['GET', 'HEAD'].includes(request.method())) {
      let body; try { body = request.postDataJSON() } catch {}
      const rpc = url.pathname.includes('ubus') && [].concat(body || []).every(item => item.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(item.params?.[1] + '.' + item.params?.[2]))
      if (!rpc) { report.blocked.push(`${tag}:${url.pathname}`); return route.abort() }
    }
    return route.continue()
  })
  const page = await context.newPage()
  page.on('pageerror', error => report.errors.push(`${tag}:${error.message}`))
  page.setDefaultTimeout(20000)
  await page.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks')
  const disk = page.locator('[data-storage-device-path="/dev/sda"]')
  await disk.locator('.storage-disk-heading').click()
  const detail = page.locator('[data-storage-detail]')
  await detail.waitFor()
  assert.match(await detail.innerText(), /初始化并创建分区/)
  report.checks.push(`${tag}:blank disk offers initialization`)
  await detail.getByRole('button', { name: /初始化并创建分区/ }).click()
  const editor = page.locator('[data-disk-manager]')
  await editor.waitFor()
  report.cases.push({ tag, stage: 'editor', text: (await editor.innerText()).slice(0, 2500) })
  await page.screenshot({ path: path.join(out, `${tag}-blank-entry.png`) })
  assert.doesNotMatch(await editor.innerText(), /去卸载|从所属模块释放/)
  await editor.locator('.up-drafts').waitFor()
  assert.ok(await editor.locator('[data-draft]').count() >= 1)
  assert.ok(await editor.getByRole('group', { name: '新建分区数量设置' }).count())
  assert.equal(await editor.getByRole('group', { name: '新建分区数量快捷选择' }).count(), 0)
  assert.ok(await editor.getByRole('button', { name: '核对方案' }).count())
  report.checks.push(`${tag}:blank disk reaches in-memory partition plan`)
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
  report.checks.push(`${tag}:no horizontal overflow`)
  await page.screenshot({ path: path.join(out, `${tag}-blank-plan.png`) })
  await editor.getByRole('button', { name: '关闭硬盘管理' }).click()
  const exit = editor.locator('[data-exit-confirmation]')
  await exit.waitFor()
  assert.ok(await exit.getByRole('button', { name: '继续编辑' }).count())
  assert.ok(await exit.getByRole('button', { name: '放弃修改并返回' }).count())
  report.checks.push(`${tag}:draft exit requires explicit discard`)
  await page.screenshot({ path: path.join(out, `${tag}-blank-exit.png`) })
  await exit.getByRole('button', { name: '放弃修改并返回' }).click()
  await editor.waitFor({ state: 'hidden' })
  report.checks.push(`${tag}:discard returns to disk list without apply`)
  report.cases.push({ tag, disk: fixture.disk.currentPath, range: fixture.range.id, bytes: fixture.range.capacity.blockBytes })
  await context.close()
}

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  try {
    for (const [width, theme] of [[1440, 'light'], [390, 'dark']]) await run(browser, width, theme)
    assert.deepEqual(report.blocked, []); assert.deepEqual(report.errors, [])
  } finally {
    await browser.close()
    fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
  }
  console.log(JSON.stringify({ checks: report.checks.length, cases: report.cases.length, blocked: report.blocked, errors: report.errors }))
})().catch(error => { console.error(error); process.exitCode = 1 })
