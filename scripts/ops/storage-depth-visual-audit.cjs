const { chromium } = require('playwright')
const fs = require('node:fs')

const realUrl = process.env.M40_UI_URL
const output = process.env.M40_UI_OUTPUT
const cookie = process.env.M40_LUCI_COOKIE
if (!realUrl || !output || !cookie) throw new Error('UI audit environment is incomplete')

;(async () => {
  fs.mkdirSync(output, { recursive: true })
  const browser = await chromium.launch({ headless: true, args: ['--no-proxy-server'] })
  try {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
    await context.addCookies([{ name: 'sysauth_http', value: cookie, domain: new URL(realUrl).hostname, path: '/cgi-bin/luci/' }])
    const design = await context.newPage()
    const real = await context.newPage()
    const report = {}
    const route = (url, tab) => { const u = new URL(url); u.searchParams.set('tab', tab); return u.href }
    for (const [name, page, url] of [['design', design, 'http://127.0.0.1:11000/storage'], ['real', real, realUrl]]) {
      await page.goto(route(url, 'jobs'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      if (name === 'design') await page.locator('.jobs-view .job-summary').waitFor({ timeout: 30000 })
      else {
        await page.locator('#storage-tasks-title').waitFor({ timeout: 30000 })
        await page.getByRole('button', { name: /历史记录/ }).click()
        await page.locator('[data-storage-task]').first().waitFor({ timeout: 30000 })
      }
      await page.screenshot({ path: `${output}/${name}-tasks.png` })
      const first = name === 'design' ? page.locator('.jobs-view article').first() : page.locator('[data-storage-task]').first()
      await first.locator('summary').first().click()
      await page.screenshot({ path: `${output}/${name}-task-detail.png` })
      report[`${name}Task`] = { title: await first.locator('strong').first().innerText(), height: Math.round((await first.boundingBox()).height) }
      if (name === 'real') {
        await page.locator('.storage-task-filters').getByRole('button', { name: /需核对/ }).click()
        await page.screenshot({ path: `${output}/real-task-attention.png` })
      }

      await page.goto(route(url, 'disks'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      const disk = name === 'design' ? page.locator('[data-storage-disk="sda"] .disk-label') : page.locator('[data-storage-disk-list] .storage-disk-heading').first()
      await disk.waitFor({ timeout: 30000 })
      await disk.click()
      const drawer = page.locator('[data-storage-detail]')
      await drawer.waitFor({ timeout: 10000 })
      await page.screenshot({ path: `${output}/${name}-disk-detail.png` })
      report[`${name}Disk`] = (await drawer.innerText()).slice(0, 700)

      await page.goto(route(url, 'disks'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      if (name === 'real') await page.locator('[data-storage-disk-list] .storage-disk').first().waitFor({ timeout: 30000 })
      const partition = name === 'design' ? page.locator('[data-storage-region="sdb1"]') : page.locator('[data-storage-disk-list] .storage-disk').first().locator('[data-storage-region-id]').nth(1)
      if (await partition.count()) {
        await partition.click()
        const partDrawer = page.locator('[data-storage-detail]')
        await partDrawer.waitFor({ timeout: 10000 })
        await page.screenshot({ path: `${output}/${name}-partition-detail.png` })
        report[`${name}Partition`] = (await partDrawer.innerText()).slice(0, 750)
        const adjust = partDrawer.getByRole('button', { name: '调整此分区' }).first()
        if (await adjust.count() && await adjust.isEnabled()) {
          await adjust.click()
          if (name === 'real') await page.getByText('正在核验…').waitFor({ state: 'hidden', timeout: 15000 }).catch(() => {})
          await page.screenshot({ path: `${output}/${name}-partition-editor.png` })
          report[`${name}Editor`] = (await page.locator('body').innerText()).slice(-1100)
        }
      }

      await page.goto(route(url, 'pools'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      const pool = name === 'design' ? page.locator('[data-committed-pools]') : page.locator('[data-storage-pools]')
      await pool.waitFor({ timeout: 30000 })
      if (name === 'real') await page.locator('.storage-inventory-status').waitFor({ state: 'hidden', timeout: 30000 })
      await page.screenshot({ path: `${output}/${name}-pools.png` })
      const volume = name === 'design' ? page.locator('[data-review-volume] .spr-name-button').first() : page.locator('[data-storage-volume] .storage-name-button').first()
      if (name === 'real' && !(await volume.count())) {
        const tabs = page.locator('.storage-pool-selector button')
        for (let i = 0; i < await tabs.count(); i++) {
          await tabs.nth(i).click()
          if (await volume.count()) break
        }
      }
      if (await volume.count()) {
        await volume.click()
        const volumeDrawer = name === 'design' ? page.locator('[data-pool-review-detail]') : page.locator('[data-storage-detail]')
        await volumeDrawer.waitFor({ timeout: 10000 })
        await page.screenshot({ path: `${output}/${name}-volume-detail.png` })
        report[`${name}Volume`] = (await volumeDrawer.innerText()).slice(0, 1000)
        const recovery = volumeDrawer.getByRole('button', { name: /恢复点与备份/ }).first()
        if (await recovery.count()) {
          await recovery.click()
          await page.screenshot({ path: `${output}/${name}-volume-recovery.png` })
          report[`${name}Recovery`] = (await volumeDrawer.innerText()).slice(0, 1100)
          const manage = volumeDrawer.getByRole('button', { name: '管理恢复点与备份' }).first()
          if (await manage.count() && await manage.isEnabled()) {
            await manage.click()
            if (name === 'real') await volumeDrawer.getByText('正在读取恢复点').waitFor({ state: 'hidden', timeout: 15000 }).catch(() => {})
            await page.screenshot({ path: `${output}/${name}-recovery-manage.png` })
            report[`${name}RecoveryManage`] = (await volumeDrawer.innerText()).slice(0, 1100)
          }
        }
        await page.goto(route(url, 'pools'), { waitUntil: 'domcontentloaded', timeout: 30000 })
        if (name === 'real') await page.locator('.storage-inventory-status').waitFor({ state: 'hidden', timeout: 30000 })
        const rows = name === 'design' ? page.locator('[data-review-volume]') : page.locator('[data-storage-volume]')
        if (name === 'real' && !(await rows.count())) {
          const tabs = page.locator('.storage-pool-selector button')
          for (let i = 0; i < await tabs.count(); i++) { await tabs.nth(i).click(); if (await rows.count()) break }
        }
        const menu = rows.first().locator('summary').first()
        await menu.click()
        await rows.first().getByRole('button', { name: '技术信息' }).click()
        const techDrawer = name === 'design' ? page.locator('[data-pool-review-detail]') : page.locator('[data-storage-detail]')
        await techDrawer.waitFor({ timeout: 10000 })
        await page.screenshot({ path: `${output}/${name}-volume-technical.png` })
        report[`${name}Technical`] = (await techDrawer.innerText()).slice(0, 1200)
      } else report[`${name}Volume`] = 'No volume in current fixture'

      await page.goto(route(url, 'pools'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      if (name === 'real') await page.locator('.storage-inventory-status').waitFor({ state: 'hidden', timeout: 30000 })
      const poolMenu = page.locator('summary[aria-label="存储池更多操作"]').first()
      if (await poolMenu.count()) {
        await poolMenu.click()
        await page.getByRole('button', { name: '容量与空间' }).first().click()
        if (name === 'real') await page.locator('[data-storage-pool-capacity]').waitFor({ timeout: 10000 })
        await page.screenshot({ path: `${output}/${name}-pool-capacity.png` })
        report[`${name}PoolCapacity`] = (await page.getByRole('dialog').last().innerText()).slice(0, 1100)
        if (name === 'real') {
          await page.locator('[data-storage-pool-capacity]').getByRole('button', { name: '技术信息' }).click()
          await page.screenshot({ path: `${output}/real-pool-technical.png` })
          report.realPoolTechnical = (await page.getByRole('dialog').last().innerText()).slice(0, 1100)
          await page.getByRole('button', { name: '返回容量与空间' }).first().click()
          await page.locator('[data-storage-pool-capacity]').waitFor({ timeout: 10000 })
        } else {
          await page.getByRole('dialog').last().getByRole('button', { name: '技术信息' }).click()
          await page.screenshot({ path: `${output}/design-pool-technical.png` })
        }
      }

      await page.goto(route(url, 'raid'), { waitUntil: 'domcontentloaded', timeout: 30000 })
      if (name === 'real') {
        await page.locator('[data-storage-raid] h2').first().waitFor({ timeout: 30000 })
        await page.getByText('正在读取阵列…').waitFor({ state: 'hidden', timeout: 30000 })
      }
      await page.screenshot({ path: `${output}/${name}-raid.png` })
      report[`${name}Raid`] = (await page.locator('main').innerText()).slice(0, 700)
      const raidCreate = page.locator(name === 'design' ? '[data-committed-raid] .rr-heading-actions .primary' : '[data-storage-raid] .storage-section-title .storage-primary-link')
      if (await raidCreate.count() && await raidCreate.isEnabled()) {
        await raidCreate.click()
        if (name === 'real') await page.getByText('正在读取候选成员…').waitFor({ state: 'hidden', timeout: 30000 })
        await page.screenshot({ path: `${output}/${name}-raid-create.png` })
        report[`${name}RaidCreate`] = (await page.locator('body').innerText()).slice(-1100)
      }
    }
    fs.writeFileSync(`${output}/report.json`, JSON.stringify(report, null, 2))
    await context.close()
  } finally {
    await browser.close()
  }
})().catch(error => { console.error(error); process.exitCode = 1 })
