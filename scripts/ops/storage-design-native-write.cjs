// Authorized product UI writes on the dedicated 30.7 VM data disk.
const { chromium } = require('/config/playwright-runner/node_modules/playwright')
const { execFileSync } = require('node:child_process')
const fs = require('node:fs'), path = require('node:path'), assert = require('node:assert/strict')
const mode = process.argv[2]
assert.ok(['unmount-sda1', 'mount-sda1', 'format-sda2'].includes(mode))
const base = 'http://192.168.30.7', out = path.resolve(process.env.QS_UI_OUT || `/tmp/qs-storage-native-${mode}`)
const sid = JSON.parse(fs.readFileSync('/tmp/qs-storage-api-30-7-private-session.json')).sid
const ssh = ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7']
const remote = cmd => execFileSync('ssh', [...ssh, cmd], { encoding: 'utf8', timeout: 30000 })
fs.mkdirSync(out, { recursive: false })
const report = { mode, status: 'started', bootId: remote('cat /proc/sys/kernel/random/boot_id').trim(), applies: [], errors: [], blocked: [], checks: [] }
const save = () => fs.writeFileSync(path.join(out, 'report.json'), JSON.stringify(report, null, 2) + '\n')
const capture = async (page, label) => { await page.screenshot({ path: path.join(out, `${label}.png`) }); report[label] = (await page.locator(mode === 'mount-sda1' ? '[data-storage-detail]' : '[data-disk-manager]').innerText()).slice(0, 4500); save() }

async function taskState(id) {
  assert.match(id, /^[a-f0-9]{64}$/)
  const deadline = Date.now() + 120000
  while (Date.now() < deadline) {
    const response = await fetch(base + '/cgi-bin/luci/istore/storage/v1/task/?id=' + encodeURIComponent(id), { headers: { Cookie: 'sysauth_http=' + sid }, cache: 'no-store' })
    const wire = await response.json()
    const task = wire.result
    if (task && !['queued', 'running'].includes(task.state)) return task
    if (!task) throw Error('original task read failed: HTTP ' + response.status + ', success ' + wire.success)
    await new Promise(resolve => setTimeout(resolve, 1000))
  }
  throw Error('original task did not reach a terminal state')
}

;(async () => {
  const browser = await chromium.launch({ executablePath: '/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox'] })
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'zh-CN' })
  await context.addCookies([{ name: 'sysauth_http', value: sid, url: base }])
  const page = await context.newPage(); page.setDefaultTimeout(20000)
  page.on('pageerror', error => { report.errors.push(error.message); save() })
  try {
    assert.equal(remote('cat /proc/sys/kernel/random/boot_id').trim(), report.bootId)
    assert.match(remote('findmnt -n -o SOURCE /'), /overlayfs/)
    if (mode === 'unmount-sda1') {
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      report.marker = '/mnt/quickstart-ext4-smoke/.qs-design-real-' + report.bootId.slice(0, 8)
      remote('set -eu; test ! -e ' + report.marker + '; umask 077; printf %s design-native-' + report.bootId + ' > ' + report.marker + '; sync')
      report.markerSHA256 = remote('sha256sum ' + report.marker).split()[0]
    } else if (mode === 'mount-sda1') {
      assert.doesNotMatch(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      const unmount = JSON.parse(fs.readFileSync('/tmp/qs-storage-native-unmount-sda1/report.json'))
      assert.equal(unmount.applies.length, 1)
      report.marker = unmount.marker; report.markerSHA256 = unmount.markerSHA256
    } else {
      report.oldUUID = remote('blkid -p -o value -s UUID /dev/sda2').trim()
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda3'), /vio3-3/)
    }
    report.before = remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT')
    save()
    let targetId = ''
    let finishApply
    const applyResponse = new Promise(resolve => { finishApply = resolve })
    const acceptApply = async (route, body, kind) => {
      const item = { kind, targetId, accepted: 'unknown' }
      report.applies.push(item)
      fs.writeFileSync(path.join(out, 'idempotency-key.private'), String(body?.idempotencyKey || ''), { mode: 0o600 })
      save()
      try {
        const response = await route.fetch()
        const wire = await response.json()
        item.accepted = wire.result?.id || 'rejected'
        item.responseSuccess = wire.success
        save()
        await route.fulfill({ response })
      } catch (error) {
        item.failure = String(error.message || error).replaceAll(sid, '[redacted]')
        save()
        try { await route.abort() } catch {}
      } finally { finishApply() }
    }
    await context.route('**/*', async route => {
      const request = route.request(), url = new URL(request.url())
      if (url.origin !== base) { report.blocked.push('external:' + url.origin); save(); return route.abort() }
      if (['GET', 'HEAD'].includes(request.method())) return route.continue()
      let body; try { body = request.postDataJSON() } catch {}
      const rpc = url.pathname.includes('ubus') && [].concat(body || []).every(item => item.method === 'list' || ['uci.get', 'uci.changes', 'luci.getFeatures', 'file.list'].includes(item.params?.[1] + '.' + item.params?.[2]))
      if (rpc || url.pathname.endsWith('/editor/inspect/') || url.pathname.endsWith('/editor/plans/') || url.pathname.endsWith('/editor/mount-point/') || url.pathname.endsWith('/plans/')) return route.continue()
      if (url.pathname.endsWith('/plans/apply/') && report.applies.length === 0) {
        const operations = body?.plan?.request?.parameters?.operations
        assert.equal(operations?.length, 1)
        assert.equal(operations[0].kind, mode === 'unmount-sda1' ? 'unmount' : 'mount-existing-ext4')
        assert.equal(operations[0].resource.id, targetId)
        return acceptApply(route, body, operations[0].kind)
      }
      if (url.pathname.endsWith('/layout/apply/') && mode === 'format-sda2' && report.applies.length === 0) {
        const operations = body?.plan?.request?.parameters?.operations
        assert.equal(operations?.length, 1)
        assert.equal(operations[0].kind, 'format')
        assert.equal(operations[0].original.id, targetId)
        return acceptApply(route, body, 'format')
      }
      report.blocked.push(request.method() + ':' + url.pathname); save(); return route.abort()
    })
    await page.goto(base + '/cgi-bin/luci/admin/quickstart/storage?tab=disks')
    const region = page.locator('[data-storage-device-path="/dev/sda"] [data-storage-region-id]').filter({ hasText: mode === 'format-sda2' ? 'sda2' : 'sda1' }).first()
    targetId = await region.getAttribute('data-storage-region-id')
    assert.ok(targetId)
    await region.click()
    if (mode === 'unmount-sda1') {
      await page.locator('[data-storage-detail]').getByRole('button', { name: '调整此分区' }).click()
      const editor = page.locator('[data-disk-manager]'); await editor.waitFor()
      await editor.getByRole('button', { name: '卸载并检查' }).waitFor()
      assert.equal(await editor.getByRole('button', { name: '卸载并检查' }).isDisabled(), true)
      await capture(page, 'before-confirm')
      await editor.getByRole('checkbox').check()
      assert.equal(await editor.getByRole('button', { name: '卸载并检查' }).isEnabled(), true)
      report.checks.push('explicit inline confirmation enables the signed unmount')
      save()
      await editor.getByRole('button', { name: '卸载并检查' }).click()
    } else if (mode === 'mount-sda1') {
      const detail = page.locator('[data-storage-detail]')
      await detail.getByRole('button', { name: '挂载并保留文件' }).click()
      const flow = detail.locator('[data-storage-mount-flow]')
      await flow.getByRole('button', { name: /沿用原目录/ }).click()
      await capture(page, 'before-check')
      await flow.getByRole('button', { name: '核对挂载' }).click()
      await flow.getByRole('button', { name: '确认挂载' }).waitFor()
      await flow.getByRole('checkbox').check()
      report.checks.push('mount review retains the original directory and requires confirmation')
      await capture(page, 'before-confirm')
      await flow.getByRole('button', { name: '确认挂载' }).click()
    } else {
      await page.locator('[data-storage-detail]').getByRole('button', { name: '调整此分区' }).click()
      const editor = page.locator('[data-disk-manager]'); await editor.waitFor()
      await editor.getByRole('button', { name: '检查并开始调整' }).click()
      await editor.getByRole('button', { name: '安排格式化' }).waitFor()
      await editor.getByRole('button', { name: '安排格式化' }).click()
      assert.match(await editor.innerText(), /最终应用时清除该分区内全部文件/)
      await editor.getByRole('button', { name: '加入方案' }).click()
      await editor.getByRole('button', { name: '核对方案' }).click()
      await editor.locator('.de-review').waitFor()
      assert.match(await editor.locator('.de-review').innerText(), /格式化 sda2 为 EXT4/)
      await capture(page, 'before-confirm')
      await editor.getByLabel('输入硬盘名称确认').fill('sda')
      await editor.locator('.de-review').getByRole('checkbox').check()
      report.checks.push('format review is scoped to sda2 and requires typed disk plus backup acknowledgement')
      save()
      await editor.getByRole('button', { name: /确认覆盖并应用/ }).click()
    }
    await Promise.race([applyResponse, new Promise((_, reject) => setTimeout(() => reject(Error('apply response timed out; reconcile task before retry')), 30000))])
    assert.equal(report.applies.length, 1)
    assert.match(report.applies[0].accepted, /^[a-f0-9]{64}$/)
    const task = await taskState(report.applies[0].accepted)
    report.task = { id: task.id, state: task.state, error: task.error || '', steps: task.steps }
    save()
    assert.equal(task.state, 'succeeded', task.error || 'native operation failed')
    if (mode === 'unmount-sda1') {
      const editor = page.locator('[data-disk-manager]')
      await editor.getByRole('button', { name: '检查并开始调整' }).waitFor({ timeout: 90000 })
      await capture(page, 'after-unmount')
      assert.doesNotMatch(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      report.checks.push('actual sda1 is unmounted and its EXT4 remains')
    } else if (mode === 'mount-sda1') {
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      assert.equal(remote('sha256sum ' + report.marker).split()[0], report.markerSHA256)
      await capture(page, 'after-mount')
      report.checks.push('actual sda1 remount retains the original sentinel file')
    } else {
      report.newUUID = remote('blkid -p -o value -s UUID /dev/sda2').trim()
      assert.notEqual(report.newUUID, report.oldUUID)
      assert.match(remote('blkid -p -o value -s TYPE /dev/sda2'), /ext4/)
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda1'), /quickstart-ext4-smoke/)
      assert.match(remote('lsblk -n -o MOUNTPOINT /dev/sda3'), /vio3-3/)
      report.checks.push('sda2 has a new EXT4 UUID; sibling mounts remain')
    }
    if (mode !== 'format-sda2') assert.match(remote('blkid -p -o value -s TYPE /dev/sda1'), /ext4/)
    assert.deepEqual(report.blocked, []); assert.deepEqual(report.errors, [])
    report.status = mode === 'unmount-sda1' ? 'passed-native-inline-unmount' : mode === 'mount-sda1' ? 'passed-native-retained-remount' : 'passed-native-scoped-format'; save()
  } catch (error) {
    report.status = 'stopped-original-task-preserved'; report.failure = String(error.stack || error).replaceAll(sid, '[redacted]'); save(); throw new Error(String(error.message || error).replaceAll(sid, '[redacted]'))
  } finally { await context.close(); await browser.close() }
  console.log(JSON.stringify({ status: report.status, task: report.task?.id, checks: report.checks.length, blocked: report.blocked }))
})().catch(error => { console.error(error.message); process.exitCode = 1 })
