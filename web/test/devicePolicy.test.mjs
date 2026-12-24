import assert from 'node:assert/strict'
import test from 'node:test'

import { readFile } from 'node:fs/promises'
import { normalizeDhcpHostname, internetPathStateLabel, policyAvailable, policyErrorLabel, policyLabelsFromPolicy, policyMacSuffix, policyUnavailableReason, validDhcpHostname } from '../src/pages/device/devicePolicy.ts'

const policy = {
    deviceId: 'mac:aa:bb:cc:dd:ee:ff', mac: 'AA:BB:CC:DD:EE:FF', currentIPv4: '192.168.100.20',
    static: { enabled: true, assignedIP: '192.168.100.20', bindIP: true, hostname: '', tagName: '' },
    speed: { enabled: true, uploadSpeed: 100, downloadSpeed: 1000 },
    access: { networkAccess: false },
    capabilities: {
        static: { state: 'available' },
        speed: { state: 'not_installed', reason: 'dependency_not_installed' },
        access: { state: 'disabled', reason: '此设备没有可识别的 MAC 地址' },
    },
}

test('policy capabilities gate only their own controls', () => {
    assert.equal(policyAvailable(policy, 'static'), true)
    assert.equal(policyAvailable(policy, 'speed'), false)
    assert.equal(policyUnavailableReason(policy, 'speed'), '所需组件尚未安装')
    assert.equal(policyUnavailableReason(policy, 'access'), '此设备没有可识别的 MAC 地址')
})

test('installed alternative does not present the selected missing provider as an install task', () => {
    const current = { ...policy, capabilities: { ...policy.capabilities, speed: { state: 'error', reason: 'selected_provider_unavailable' } } }
    assert.equal(policyAvailable(current, 'speed'), false)
    assert.equal(policyUnavailableReason(current, 'speed'), '已安装限速服务，但当前执行方式不可用；请到局域网设置选择并预览。')
    assert.equal(policyAvailable(current, 'static'), true)
})

test('policy summaries and dangerous confirmation suffix are deterministic', () => {
    assert.deepEqual(policyLabelsFromPolicy(policy), ['static', 'blocked'])
    assert.equal(policyMacSuffix(policy.mac), 'EEFF')
})

test('policy error codes map to actionable messages', () => {
    assert.equal(policyErrorLabel('conflict'), '该设置与现有规则冲突')
    assert.equal(policyErrorLabel('apply_failed'), '应用失败，原设置已恢复')
    assert.equal(policyErrorLabel('rolled_back'), '应用失败，原设置已恢复，可以重试')
    assert.equal(policyErrorLabel('recovery_required'), '自动恢复未完成，请按提示处理')
    assert.equal(policyErrorLabel('unknown', 'details'), 'details')
})

test('DHCP hostname accepts one portable ASCII label and rejects display names', () => {
    assert.equal(normalizeDhcpHostname(' Living-Room-TV '), 'living-room-tv')
    assert.equal(validDhcpHostname('living-room-tv'), true)
    assert.equal(validDhcpHostname(''), true)
    for (const value of ['客厅电视', 'living room', 'living_room', '-router', 'router-', 'router.local', "router'", 'a'.repeat(64), '😀']) {
        assert.equal(validDhcpHostname(value), false, value)
    }
})

test('internet path effect states use user-facing language', () => {
    assert.equal(internetPathStateLabel('pending_renewal'), '配置已写入，等待设备重新获取 IPv4 地址')
    assert.equal(internetPathStateLabel('lease_observed_unverifiable'), '已观察到新 IPv4 租约；路由器无法确认终端实际使用的网关与 DNS')
    assert.equal(internetPathStateLabel('unverifiable'), '配置已写入；路由器无法确认终端实际使用的网关与 DNS')
    assert.equal(internetPathStateLabel('observation_error'), '暂时无法读取续租状态')
    assert.equal(internetPathStateLabel('failed'), '配置应用失败')
    assert.notEqual(internetPathStateLabel('active'), '已生效')
})

test('device policy panel exposes internet paths without raw DHCP tags', async () => {
    const source = await readFile(new URL('../src/pages/device/components/devicePolicyPanel.vue', import.meta.url), 'utf8')
    assert.match(source, /上网路线/)
    assert.match(source, /deviceNetworkPolicyV2/)
    for (const message of [
        '当前仅检测到 IPv6',
        '可先手动预留 IPv4',
        '不会修改 IPv6 默认路由',
        '默认路线会跟随局域网默认网关',
        '本机路由会固定通过这台路由器',
        'PPPoE、DHCP 或静态 WAN',
    ]) assert.match(source, new RegExp(message))
    assert.match(source, /routeUnavailable/)
    assert.doesNotMatch(source, /请先在全局设置中启用该能力/)
    assert.doesNotMatch(source, /DHCP 标签|tagName|dhcpOption/)
})
