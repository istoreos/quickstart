// Exercise the installed empty-disk flow on the dedicated disposable VM data disk.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const { execFileSync } = require('node:child_process')
const fs = require('node:fs'), path = require('node:path'), assert = require('node:assert/strict')
const mode = process.argv[2]
const apply = mode === 'apply' || mode === 'replan-apply'
const replan = mode === 'replan-inspect' || mode === 'replan-apply'
assert.ok(['inspect', 'apply', 'replan-inspect', 'replan-apply'].includes(mode))
const base = 'http://192.168.30.7'
const out = path.resolve(process.env.QS_UI_OUT || `/tmp/qs-storage-native-${mode}`)
const sid = JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid
const remote = cmd => execFileSync('ssh', ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7', cmd], { encoding: 'utf8', timeout: 30000 })
fs.mkdirSync(out, { recursive: false })
const report = { mode, status: 'started', blocked: [], errors: [], checks: [], applies: [] }
const save = () => fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
const redact = error => String(error.stack || error).replaceAll(sid, '[redacted]')

async function taskState(id) {
  const deadline = Date.now() + 120000
  while (Date.now() < deadline) {
    const response = await fetch(base + '/cgi-bin/luci/istore/storage/v1/task/?id=' + id, { headers: { Cookie: 'sysauth_http=' + sid }, cache: 'no-store' })
    const wire = await response.json(), task = wire.result
    if (!task) throw Error('task read failed: HTTP ' + response.status + ', success ' + wire.success)
    if (!['queued', 'running'].includes(task.state)) return task
    await new Promise(resolve => setTimeout(resolve, 1000))
  }
  throw Error('accepted task did not reach a terminal state')
}

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'zh-CN' })
  await context.addCookies([{ name: 'sysauth_http', value: sid, url: base }])
  const page = await context.newPage(); page.setDefaultTimeout(25000)
  page.on('pageerror', error => { report.errors.push(error.message); save() })
  let finishApply
  const applyResponse = new Promise(resolve => { finishApply = resolve })
  try {
    report.bootId = remote('cat /proc/sys/kernel/random/boot_id').trim()
    assert.equal(remote('findmnt -n -o SOURCE /').trim(), 'overlayfs:/overlay')
    assert.equal(remote('lsblk -dn -o SIZE /dev/sda').trim(), '16G')
    assert.equal(remote('lsblk -dn -o PTTYPE /dev/sda').trim(), 'gpt')
    if (replan) {
      assert.match(remote('lsblk -n -o NAME /dev/sda'), /sda1/)
      assert.doesNotMatch(remote('lsblk -n -o NAME /dev/sda'), /sda2/)
      assert.equal(remote('lsblk -n -o MOUNTPOINT /dev/sda1').trim(), '')
    } else assert.equal(remote('lsblk -n -o NAME /dev/sda').trim(), 'sda')
    report.before = remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT /dev/sda')
    save()
    await context.route('**/*', async route => {
      const request = route.request(), url = new URL(request.url())
      if (url.origin !== base) { report.blocked.push('external:' + url.origin); save(); return route.abort() }
      if (['GET', 'HEAD'].includes(request.method())) return route.continue()
      let body; try { body = request.postDataJSON() } catch {}
      const rpc = url.pathname.includes('ubus') && [].concat(body || []).every(item => item.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(item.params?.[1] + '.' + item.params?.[2]))
      if (rpc || url.pathname.endsWith('/editor/inspect/') || url.pathname.endsWith('/editor/plans/') || url.pathname.endsWith('/editor/mount-point/') || url.pathname.endsWith('/plans/')) return route.continue()
      if (apply && url.pathname.endsWith('/layout/apply/') && report.applies.length === 0) {
        const params = body?.plan?.request?.parameters, operations = params?.operations
        try {
          assert.equal(params?.parent?.currentPath, '/dev/sda')
          assert.ok(Array.isArray(operations) && operations.length >= 1)
          if (replan) {
            assert.equal(operations.filter(op => op.kind === 'delete' && op.original?.currentPath === '/dev/sda1').length, 1)
            assert.deepEqual(operations.filter(op => op.kind === 'create').map(op => op.expectedPath).sort(), ['/dev/sda1', '/dev/sda2'])
          } else assert.ok(operations.every(op => op.kind === 'create' && /^\/dev\/sda\d+$/.test(op.expectedPath) && !op.original))
          assert.ok(Array.isArray(params.original) && params.original.every(resource => !resource.currentPath || resource.currentPath.startsWith('/dev/sda')))
          report.applies.push({ kinds: operations.map(op => op.kind), paths: operations.map(op => op.expectedPath), originalKinds: params.original.map(resource => resource.kind), accepted: 'unknown' })
          fs.writeFileSync(path.join(out, 'idempotency-key.private'), String(body?.idempotencyKey || ''), { mode: 0o600 })
          save()
          const response = await route.fetch(), wire = await response.json()
          report.applies[0].accepted = wire.result?.id || 'rejected'; report.applies[0].responseSuccess = wire.success; save()
          await route.fulfill({ response })
        } catch (error) {
          report.applyFailure = redact(error); save()
          try { await route.abort() } catch {}
        } finally { finishApply() }
        return
      }
      report.blocked.push(request.method() + ':' + url.pathname); save(); return route.abort()
    })
    await page.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks')
    const disk = page.locator('[data-storage-device-path="/dev/sda"]')
    await disk.locator('.storage-disk-heading').click()
    const detail = page.locator('[data-storage-detail]'); await detail.waitFor()
    assert.match(await detail.innerText(), replan ? /重新规划整块硬盘/ : /初始化并创建分区/)
    await detail.getByRole('button', { name: replan ? /重新规划整块硬盘/ : /初始化并创建分区/ }).click()
    const editor = page.locator('[data-disk-manager]'); await editor.waitFor()
    if (replan) await editor.getByRole('button', { name: '检查并进入安排分区' }).click()
    await editor.locator('.up-drafts').waitFor({ timeout: 60000 })
    if (replan) {
      await editor.locator('[data-release-all]').click()
      await editor.getByRole('group', { name: '释放全部分区确认' }).getByRole('button', { name: '确认释放全部' }).click()
      await editor.getByRole('group', { name: '新建分区数量快捷选择' }).getByRole('button', { name: '2' }).click()
      assert.equal(await editor.locator('[data-draft]').count(), 2)
      report.checks.push('whole disk release confirmation leads to two editable replacement drafts')
    } else {
      assert.ok(await editor.locator('[data-draft]').count() >= 1)
      report.checks.push('real blank GPT disk automatically reaches an editable partition draft')
    }
    await page.screenshot({ path: path.join(out, 'blank-plan.png') })
    await editor.getByRole('button', { name: replan ? '核对并应用' : '核对方案' }).click()
    const review = editor.locator('.de-review'); await review.waitFor()
    report.reviewText = (await review.innerText()).slice(0, 3000); save()
    assert.match(report.reviewText, /新建|格式化/)
    await page.screenshot({ path: path.join(out, 'blank-review.png') })
    if (apply) {
      const typed = review.getByLabel('输入硬盘名称确认')
      if (await typed.count()) await typed.fill('sda')
      await review.getByRole('checkbox').check()
      const button = review.getByRole('button', { name: /应用方案|确认覆盖并应用/ })
      assert.equal(await button.isEnabled(), true)
      report.checks.push('review requires acknowledgement and is scoped to sda')
      await button.click()
      await Promise.race([applyResponse, new Promise((_, reject) => setTimeout(() => reject(Error('apply response timed out; reconcile task before retry')), 30000))])
      assert.equal(report.applies.length, 1)
      assert.match(report.applies[0].accepted, /^[a-f0-9]{64}$/)
      const task = await taskState(report.applies[0].accepted)
      report.task = { id: task.id, state: task.state, error: task.error || '', steps: task.steps }; save()
      assert.equal(task.state, 'succeeded', task.error || 'blank disk apply failed')
      report.after = remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT /dev/sda')
      assert.match(remote('blkid -p -o value -s TYPE /dev/sda1'), /ext4/)
      if (replan) assert.match(remote('blkid -p -o value -s TYPE /dev/sda2'), /ext4/)
      report.checks.push(replan ? 'two actual replacement partitions and EXT4 filesystems exist on sda' : 'actual partition and EXT4 filesystem exist on sda')
      report.status = replan ? 'passed-native-whole-replan' : 'passed-native-blank-create'
    } else report.status = replan ? 'previewed-native-whole-replan' : 'previewed-native-blank-create'
    assert.deepEqual(report.blocked, []); assert.deepEqual(report.errors, [])
    save()
  } catch (error) {
    report.status = 'stopped-original-task-preserved'; report.failure = redact(error); save(); throw new Error(String(error.message || error).replaceAll(sid, '[redacted]'))
  } finally { await context.close(); await browser.close() }
  console.log(JSON.stringify({ status: report.status, task: report.task?.id, checks: report.checks.length }))
})().catch(error => { console.error(error.message); process.exitCode = 1 })
