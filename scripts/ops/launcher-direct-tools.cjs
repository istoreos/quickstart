const assert = require('node:assert/strict')
const fs = require('node:fs')
const http = require('node:http')
const path = require('node:path')
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright')

const dist = path.resolve(__dirname, '../../web/dist')
const executablePath = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH
const installed = [
  {name: 'demoapp', title: 'Demo app', entry: '/cgi-bin/luci/admin/services/demoapp', flags: ['entrysh'], uci: 'demoapp'},
  {name: 'staticapp', title: 'Static app', entry: '/cgi-bin/luci/admin/services/staticapp'},
  {name: 'istoreenhance', title: 'KSpeeder(原iStore增强)', title_en: 'KSpeeder (formerly iStore Enhance)', entry: '/cgi-bin/luci/admin/services/istoreenhance'},
]
const openHtml = '<!doctype html><html lang="en"><body><main data-quickstart-app-open data-open-state="loading"><h1 data-open-title>Opening application</h1><p data-open-description></p><p data-open-app-name hidden></p><p data-open-status></p><button data-open-retry hidden>Retry</button><a data-open-config hidden>Open settings</a><a data-open-reload href="">Reload page</a></main><script defer src="/luci-static/quickstart/open.js"></script></body></html>'

async function main() {
  const server = http.createServer((request, response) => {
    const pathname = new URL(request.url, 'http://localhost').pathname
    const file = path.resolve(dist, pathname === '/' ? 'index.html' : '.' + pathname)
    if (!file.startsWith(dist + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) {response.writeHead(404).end(); return}
    const type = file.endsWith('.js') ? 'application/javascript' : file.endsWith('.css') ? 'text/css' : file.endsWith('.json') ? 'application/json' : 'text/html'
    response.writeHead(200, {'Content-Type': type}).end(fs.readFileSync(file))
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  const base = `http://127.0.0.1:${server.address().port}/`
  const browser = await chromium.launch({executablePath, args: ['--no-sandbox']})
  try {
    const context = await browser.newContext()
    await context.addInitScript(() => {
      window.vue_base = '/'
      window.vue_lang = 'en'
      window.quickstart_features = ['ttyd', 'ota', 'sandbox']
      window.quickstart_configs = {ttyd: {port: 7681, ssl: false}, update: {disable: true}}
    })
    let entryshCalls = 0, tokenDenied = false
    let entryshResponse = {code: 200, status: [{app: 'demoapp', running: true, web: ':5003', protocol: 'http'}], errors: []}
    await context.route('**/*', route => {
      const url = new URL(route.request().url())
      const json = value => route.fulfill({status: 200, contentType: 'application/json', body: JSON.stringify(value)})
      if (url.port === '5003' || url.port === '7681') return route.fulfill({status: 200, contentType: 'text/html', body: '<title>Application target</title>'})
      if (url.pathname === '/cgi-bin/luci/admin/quickstart_open') return route.fulfill({status: 200, contentType: 'text/html', body: openHtml})
      if (url.pathname === '/cgi-bin/luci/admin/store/installed') return json(installed)
      if (url.pathname === '/cgi-bin/luci/admin/store/token') return tokenDenied ? route.fulfill({status: 403, body: 'Forbidden'}) : json({token: 'test-token'})
      if (url.pathname === '/cgi-bin/luci/admin/store/entrysh') {
        entryshCalls++
        const body = new URLSearchParams(route.request().postData())
        assert.deepEqual(Object.fromEntries(body), {token: 'test-token', package: 'demoapp', hostname: '127.0.0.1', update: '1'})
        return json(entryshResponse)
      }
      if (url.pathname === '/cgi-bin/luci/istore/home/v1/launcher/') return json({success: 0, result: {state: 'saved', version: 'a'.repeat(32) + ':1', value: {schemaVersion: 1, favorites: ['demoapp', 'staticapp', 'istoreenhance', 'tool-terminal', 'tool-firmware', 'tool-logs', 'tool-maintenance'], links: []}}})
      if (url.pathname.startsWith('/cgi-bin/luci/istore/home/v1/')) return json({success: 0, result: {state: 'missing', version: 'missing'}})
      if (url.pathname.startsWith('/cgi-bin/luci/admin/services/') || url.pathname === '/cgi-bin/luci/admin/status/logs' || url.pathname === '/cgi-bin/luci/admin/store/pages/maintance') return route.fulfill({status: 200, contentType: 'text/html', body: '<title>Configuration target</title>'})
      if (url.pathname.startsWith('/cgi-bin/')) return json({success: 0, result: {}, data: [], code: 200})
      return route.continue()
    })
    const page = await context.newPage()
    await page.goto(base)
    const compact = page.locator('[data-favorite-app="istoreenhance"]')
    await compact.waitFor()
    assert.equal(await compact.locator('strong').innerText(), 'KSpeeder')
    assert.equal(await compact.getAttribute('title'), 'KSpeeder (formerly iStore Enhance)')
    assert.equal(await compact.getAttribute('aria-label'), 'KSpeeder (formerly iStore Enhance)')
    const favorite = page.locator('[data-favorite-app="demoapp"]')
    await favorite.waitFor()
    assert.equal(await favorite.evaluate(node => node.tagName), 'A')
    assert.equal(await favorite.getAttribute('target'), '_blank')
    assert.equal(await favorite.getAttribute('href'), '/cgi-bin/luci/admin/quickstart_open?id=demoapp')
    assert.deepEqual(await favorite.evaluate(node => ({display: getComputedStyle(node).display, decoration: getComputedStyle(node).textDecorationLine})), {display: 'flex', decoration: 'none'})
    const [webTab] = await Promise.all([page.waitForEvent('popup'), favorite.click()])
    await webTab.waitForURL(url => url.port === '5003')
    assert.equal(entryshCalls, 1)
    assert.equal(new URL(page.url()).port, String(server.address().port))
    await webTab.close()

    const [staticTab] = await Promise.all([page.waitForEvent('popup'), page.locator('[data-favorite-app="staticapp"]').click()])
    await staticTab.waitForURL(url => url.pathname === '/cgi-bin/luci/admin/services/staticapp')
    assert.equal(entryshCalls, 1, 'static application must not call entrysh')
    await staticTab.close()

    await page.locator('[data-all-apps]').click()
    assert.equal(await page.locator('[data-open-app="istoreenhance"] strong').innerText(), 'KSpeeder (formerly iStore Enhance)')
    const library = page.locator('[data-open-app="demoapp"]')
    assert.equal(await library.evaluate(node => node.tagName), 'A')
    entryshResponse = {code: 200, status: [], errors: [{app: 'demoapp', code: 500}]}
    const [failedTab] = await Promise.all([page.waitForEvent('popup'), library.click()])
    await failedTab.locator('[data-open-retry]').waitFor({state: 'visible'})
    assert.equal(await page.locator('[data-applications-browser]').count(), 1)
    assert.equal(entryshCalls, 2)
    await failedTab.close()

    entryshResponse = {code: 200, status: [{app: 'demoapp', running: false, web: ':5003', protocol: 'http'}], errors: []}
    const [stoppedTab] = await Promise.all([page.waitForEvent('popup'), library.click()])
    await stoppedTab.waitForURL(url => url.pathname === '/cgi-bin/luci/admin/services/demoapp')
    await stoppedTab.close()

    entryshResponse = {code: 200, status: [{app: 'demoapp', running: true, web: 'javascript:alert(1)'}], errors: []}
    const [unsafeTab] = await Promise.all([page.waitForEvent('popup'), library.click()])
    await unsafeTab.locator('[data-open-retry]').waitFor({state: 'visible'})
    assert.equal(await unsafeTab.locator('[data-open-config]').isVisible(), true)
    assert.equal(new URL(unsafeTab.url()).pathname, '/cgi-bin/luci/admin/quickstart_open')
    entryshResponse = {code: 200, status: [{app: 'demoapp', running: true, web: ':5003', protocol: 'http'}], errors: []}
    await unsafeTab.locator('[data-open-retry]').click()
    await unsafeTab.waitForURL(url => url.port === '5003')
    await unsafeTab.close()

    tokenDenied = true
    const callsBeforePermission = entryshCalls
    const [permissionTab] = await Promise.all([page.waitForEvent('popup'), library.click()])
    await permissionTab.locator('[data-open-retry]').waitFor({state: 'visible'})
    assert.match(await permissionTab.locator('[data-open-status]').innerText(), /Session expired/)
    assert.equal(entryshCalls, callsBeforePermission)
    await permissionTab.close()
    tokenDenied = false

    const invalidTab = await context.newPage()
    await invalidTab.goto(base + 'cgi-bin/luci/admin/quickstart_open?id=..%2Fstore')
    await invalidTab.locator('[data-open-retry]').waitFor({state: 'visible'})
    assert.match(await invalidTab.locator('[data-open-status]').innerText(), /Invalid application ID/)
    await invalidTab.close()

    const [terminalTab] = await Promise.all([page.waitForEvent('popup'), page.locator('[data-open-app="tool-terminal"]').click()])
    await terminalTab.waitForURL(url => url.port === '7681')
    assert.equal(await page.locator('[data-launcher-action="terminal"]').count(), 0)
    await terminalTab.close()
    await page.locator('[data-open-app="tool-firmware"]').click()
    assert.equal(await page.locator('[data-launcher-action="firmware"]').count(), 1)

    console.log('New tab launch, Web/config targets, retry, permission, unsafe URL, original launcher and tools passed')
  } finally {
    await browser.close()
    await new Promise(resolve => server.close(resolve))
  }
}

main().catch(error => {console.error(error); process.exitCode = 1})
