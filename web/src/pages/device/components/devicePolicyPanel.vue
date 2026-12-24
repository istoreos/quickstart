<template>
    <div class="policy-panel">
        <PageState v-if="loading" kind="loading" :title="$gettext('正在读取设备策略')" />
        <PageState v-else-if="loadError" kind="error" :title="$gettext('策略读取失败')" :description="loadError"
            :action-label="$gettext('重新加载')" @action="load" />
        <template v-else-if="policy">
            <div v-if="feedback" class="policy-feedback" :class="feedbackKind" role="status">{{ feedback }}</div>
            <section v-if="pendingPlan" class="policy-plan" aria-live="polite">
                <div><strong>{{ $gettext('确认这次修改') }}</strong><small>{{ planSummary }}</small></div>
                <ul><li v-for="change in pendingPlan.changes" :key="change.kind">{{ planChangeLabel(change.kind) }}</li></ul>
                <p v-if="pendingPlan.requiresRenewal">{{ $gettext('保存后设备需要重新获取地址，实际生效前会保持等待状态。') }}</p>
                <p>{{ $gettext('预计重载') }}：{{ pendingPlan.reloadServices.join('、') || $gettext('无需重载服务') }} · {{ $gettext('失败时恢复原设置') }}</p>
                <div><button type="button" class="secondary" @click="cancelPlan">{{ $gettext('取消') }}</button><button type="button" :disabled="saving !== ''" @click="applyPlannedChange">{{ saving ? $gettext('正在应用…') : $gettext('确认应用') }}</button></div>
            </section>

            <section v-if="mode === 'all' || mode === 'network'" class="policy-card">
                <div class="policy-card__heading"><div><strong>{{ $gettext('地址与上网路线') }}</strong><small>{{ $gettext('分别设置 IPv4 地址预留和设备上网路线') }}</small></div></div>

                <div class="policy-subsection">
                    <div class="policy-subsection__heading"><div><strong>{{ $gettext('IPv4 地址预留') }}</strong><small>{{ $gettext('为设备预留固定的 IPv4 地址') }}</small></div>
                        <label class="policy-toggle"><input v-model="staticForm.enabled" type="checkbox" :disabled="!available('static') || routeLocked" /><span>{{ staticForm.enabled ? $gettext('已启用') : $gettext('未启用') }}</span></label>
                    </div>
                    <p v-if="ipv6Only" class="policy-guidance">{{ $gettext('当前仅检测到 IPv6。本功能仅配置 IPv4 DHCP；可先手动预留 IPv4，设备下次获取 IPv4 时生效，不会修改 IPv6 默认路由。') }}</p>
                    <p v-if="reason('static')" class="policy-reason">{{ reason('static') }}</p>
                    <template v-if="available('static') && staticForm.enabled">
                        <label><span>{{ $gettext('要预留的 IPv4 地址') }}</span><input v-model.trim="staticForm.assignedIP" inputmode="decimal" placeholder="192.168.100.50" :disabled="routeLocked" /></label>
                        <small v-if="addressMissing" class="field-error" role="alert">{{ $gettext('请输入要预留的 IPv4 地址') }}</small>
                        <details>
                            <summary>{{ $gettext('高级选项') }}</summary>
                            <label><span>{{ $gettext('DHCP 主机名（可选）') }}</span><input v-model.trim="staticForm.hostname"
                                maxlength="63" autocomplete="off" autocapitalize="none" spellcheck="false" /></label>
                            <small class="field-hint">{{ $gettext('用于局域网名称解析，仅支持英文、数字和中间连字符；与可使用中文的设备备注名分开保存') }}</small>
                            <small v-if="hostnameInvalid" class="field-error" role="alert">{{ $gettext('请输入 1～63 位英文、数字或中间连字符，不能以连字符开头或结尾') }}</small>
                            <label class="checkbox-line"><input v-model="staticForm.bindIP" type="checkbox" />{{ $gettext('绑定 MAC 与 IPv4') }}</label>
                        </details>
                    </template>
                </div>

                <div class="policy-subsection">
                    <div class="policy-subsection__heading"><div><strong>{{ $gettext('上网路线') }}</strong><small>{{ $gettext('选择设备通过哪台路由器上网；当前仅通过 IPv4 DHCP 下发') }}</small></div></div>
                    <p v-if="routeLocked" class="policy-reason">{{ routeLockGuidance }}</p>
                    <p v-else-if="routeUnavailable" class="policy-reason">{{ routeUnavailableGuidance }}</p>
                    <template v-else>
                        <label><span>{{ $gettext('上网路线') }}</span>
                            <select v-model="staticForm.targetId" :disabled="routeLocked || routeUnavailable || networkPolicy.targets.length === 0">
                                <option v-for="target in networkPolicy.targets" :key="target.id" :value="target.id" :disabled="!target.supported">
                                    {{ gatewayTargetLabel(target) }}{{ target.gateway ? ` · ${target.gateway}` : '' }}{{ target.supported ? '' : $gettext('（不可用）') }}
                                </option>
                            </select>
                        </label>
                        <small v-if="routeTargetGuidance" class="field-hint route-guidance">{{ routeTargetGuidance }}</small>
                        <div class="effect-flow" :aria-label="$gettext('上网路线状态')"><span><small>{{ $gettext('想要的路线') }}</small>{{ desiredPathText }}</span><span><small>{{ $gettext('路由器配置') }}</small>{{ appliedPathText }}</span><span><small>{{ $gettext('实际生效情况') }}</small>{{ pathStateText }}</span></div>
                        <small v-if="networkPolicy.path.effect.needsAttention" class="attention" role="status">{{ $gettext('配置已写入；设备重新获取 IPv4 地址或重新连接后才会使用新路线。') }}</small>
                    </template>
                </div>
                <button type="button" :disabled="routeLocked || routeUnavailable || saving !== '' || hostnameInvalid || addressMissing || !staticForm.targetId" @click="saveNetworkPolicy">{{ saving === 'network-plan' ? $gettext('正在检查…') : $gettext('预览地址与上网路线') }}</button>
            </section>

            <section v-if="mode === 'all' || mode === 'restrictions'" class="policy-card">
                <div class="policy-card__heading"><div><strong>{{ $gettext('设备限速') }}</strong><small>{{ $gettext('限制这台设备的最高速率') }}</small></div>
                    <label class="policy-toggle"><input v-model="speedForm.enabled" type="checkbox" :disabled="!available('speed')" /><span>{{ speedForm.enabled ? $gettext('已启用') : $gettext('未启用') }}</span></label>
                </div>
                <button type="button" class="policy-components-entry" :disabled="saving !== ''" @click="prepareSpeedService" data-device-components>{{ $gettext('管理限速组件') }}</button>
                <div v-if="reason('speed')" class="policy-reason"><span>{{ reason('speed') }}</span></div>
                <template v-else>
                    <div v-if="policy.rateLimit" class="enforcement-card" :class="policy.rateLimit.state">
                        <div><strong>{{ rateLimitStateLabel }}</strong><small>{{ rateLimitExecutionLabel }}</small></div>
                        <ul v-if="rateLimitHints.length"><li v-for="hint in rateLimitHints" :key="hint">{{ hint }}</li></ul>
                    </div>
                    <div v-if="speedForm.enabled" class="field-grid">
                        <label><span>{{ $gettext('上传上限（Mbit/s）') }}</span><input v-model.number="speedForm.uploadSpeed" type="number" min="1" /></label>
                        <label><span>{{ $gettext('下载上限（Mbit/s）') }}</span><input v-model.number="speedForm.downloadSpeed" type="number" min="1" /></label>
                    </div>
                    <button type="button" :disabled="saving !== '' || (speedForm.enabled && policy.rateLimit && !policy.rateLimit.canApply)" @click="saveSpeed">{{ saving === 'restriction-plan' ? $gettext('正在检查…') : $gettext('预览限速') }}</button>
                </template>
            </section>

            <section v-if="mode === 'all' || mode === 'restrictions'" class="policy-card">
                <div class="policy-card__heading"><div><strong>{{ $gettext('联网权限') }}</strong><small>{{ policy.access.networkAccess ? $gettext('当前允许访问互联网') : $gettext('当前已断开互联网') }}</small></div>
                    <span class="access-state" :class="policy.access.networkAccess ? 'allowed' : 'blocked'">{{ policy.access.networkAccess ? $gettext('允许') : $gettext('已断网') }}</span>
                </div>
                <p v-if="reason('access')" class="policy-reason">{{ reason('access') }}</p>
                <button v-else type="button" :class="{ danger: policy.access.networkAccess }" :disabled="saving !== ''" @click="toggleAccess">
                    {{ saving === 'restriction-plan' ? $gettext('正在检查…') : policy.access.networkAccess ? $gettext('预览断开网络') : $gettext('预览恢复联网') }}
                </button>
            </section>
        </template>
        <FeatureComponentsDrawer :open="componentsOpen" focus-id="quickstart-native" :allow-configure="false" @close="componentsOpen=false" @updated="refreshComponentObservations"/>
    </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useGettext } from '/@/plugins/i18n'
import baseRequest from '/@/request'
import { useLANClient } from '../lanContext'
const request = { ...baseRequest, DeviceMangement: useLANClient() }
import PageState from './pageState.vue'
import FeatureComponentsDrawer from './featureComponentsDrawer.vue'
import type { DeviceListItem } from '../deviceInventory'
import {
    policyAvailable,
    policyErrorLabel,
    policyLabelsFromPolicy,
    policyUnavailableReason,
    normalizeDhcpHostname,
    validDhcpHostname,
    internetPathStateLabel,
    type DevicePolicy,
    type DeviceNetworkPolicy,
    type PolicyPlan,
} from '../devicePolicy'

const props = withDefaults(defineProps<{ device: DeviceListItem; mode?: 'all' | 'network' | 'restrictions' }>(), { mode: 'all' })
const mode = computed(() => props.mode)
const emit = defineEmits<{ (event: 'saved', labels: string[]): void }>()
const { $gettext } = useGettext()
const componentsOpen=ref(false)

const translatePolicyMessage = (message: string): string => ({
    '已安装限速服务，但当前执行方式不可用；请到局域网设置选择并预览。': $gettext('已安装限速服务，但当前执行方式不可用；请到局域网设置选择并预览。'),
    '所需组件尚未安装': $gettext('所需组件尚未安装'),
    '需要可识别的 MAC 地址': $gettext('需要可识别的 MAC 地址'),
    '当前暂不可用': $gettext('当前暂不可用'),
    '该设置与现有规则冲突': $gettext('该设置与现有规则冲突'),
    '请检查填写内容': $gettext('请检查填写内容'),
    '应用失败，原设置已恢复': $gettext('应用失败，原设置已恢复'),
    '应用失败，原设置已恢复，可以重试': $gettext('应用失败，原设置已恢复，可以重试'),
    '自动恢复未完成，请按提示处理': $gettext('自动恢复未完成，请按提示处理'),
    '暂时无法安全保存，请稍后重试': $gettext('暂时无法安全保存，请稍后重试'),
    '配置已写入，但状态记录需要恢复': $gettext('配置已写入，但状态记录需要恢复'),
    '保存失败': $gettext('保存失败'),
    '配置已写入，等待设备重新获取 IPv4 地址': $gettext('配置已写入，等待设备重新获取 IPv4 地址'),
    '已观察到新 IPv4 租约；路由器无法确认终端实际使用的网关与 DNS': $gettext('已观察到新 IPv4 租约；路由器无法确认终端实际使用的网关与 DNS'),
    '配置已写入；路由器无法确认终端实际使用的网关与 DNS': $gettext('配置已写入；路由器无法确认终端实际使用的网关与 DNS'),
    '暂时无法读取续租状态': $gettext('暂时无法读取续租状态'),
    '配置应用失败': $gettext('配置应用失败'),
    '状态未知': $gettext('状态未知'),
	'该地址已分配给其他设备，请选择一个未占用地址后重试': $gettext('该地址已分配给其他设备，请选择一个未占用地址后重试'),
	'该网关不在当前局域网，请检查网关 IP 或选择其他路线': $gettext('该网关不在当前局域网，请检查网关 IP 或选择其他路线'),
	'暂时无法连接该网关，请确认设备已开机并接入当前局域网后重试': $gettext('暂时无法连接该网关，请确认设备已开机并接入当前局域网后重试'),
} as Record<string, string>)[message] || message

const loading = ref(true)
const loadError = ref('')
const saving = ref('')
const feedback = ref('')
const feedbackKind = ref<'success' | 'error'>('success')
const policy = ref<DevicePolicy | null>(null)
const pendingPlan = ref<PolicyPlan>()
const pendingRequest = ref<Record<string, unknown>>()
const pendingTask = ref<'network' | 'restrictions'>()
const emptyAddress = { enabled: false, assignedIP: '', bindIP: false, hostname: '' }
const networkPolicy = ref<DeviceNetworkPolicy>({
    deviceId: '', static: { ...emptyAddress },
    path: { targetId: '', effect: {
        desired: { targetId: '', static: { ...emptyAddress } },
        applied: { targetId: '', configVersion: '', state: 'server_configuration_observed' },
        observed: { state: 'unverifiable', reason: 'not_loaded' }, needsAttention: false,
    } },
    targets: [], version: '',
})
const routerContext = ref<any>(null)
const staticForm = reactive({ enabled: false, assignedIP: '', bindIP: false, hostname: '', targetId: '' })
const speedForm = reactive({ enabled: false, uploadSpeed: 100, downloadSpeed: 1000 })

const syncForms = () => {
    if (!policy.value) return
    Object.assign(staticForm, {
        enabled: networkPolicy.value.static.enabled,
        assignedIP: networkPolicy.value.static.assignedIP || policy.value.currentIPv4 || '',
        bindIP: networkPolicy.value.static.enabled ? networkPolicy.value.static.bindIP : true,
        hostname: networkPolicy.value.static.hostname || '',
        targetId: networkPolicy.value.path.targetId,
    })
    Object.assign(speedForm, {
        enabled: policy.value.speed.enabled,
        uploadSpeed: policy.value.speed.uploadSpeed || 100,
        downloadSpeed: policy.value.speed.downloadSpeed || 1000,
    })
}
const load = async () => {
    loading.value = true
    loadError.value = ''
    feedback.value = ''
    try {
        const [policyResponse, networkResponse, contextResponse] = await Promise.all([
            request.DeviceMangement.devicePolicyV2.GET(props.device.deviceId),
            request.DeviceMangement.deviceNetworkPolicyV2.GET(props.device.deviceId),
            request.DeviceMangement.routerContextV2.GET().catch(() => null),
        ])
        if (policyResponse.data?.result?.error) throw new Error(policyResponse.data.result.error.message)
        if (networkResponse.data?.result?.error) throw new Error(networkResponse.data.result.error.message)
        if (!policyResponse.data?.result?.policy || !networkResponse.data?.result?.policy) throw new Error($gettext('设备策略不可用'))
        policy.value = policyResponse.data.result.policy
        networkPolicy.value = networkResponse.data.result.policy
        routerContext.value = contextResponse?.data?.result || null
        syncForms()
        restoreDraft()
    } catch (error: any) {
        loadError.value = error?.response?.data?.error || error?.message || $gettext('读取结果失败')
    } finally {
        loading.value = false
    }
}
const available = (kind: 'static' | 'speed' | 'access') => policyAvailable(policy.value, kind)
const reason = (kind: 'static' | 'speed' | 'access') => translatePolicyMessage(policyUnavailableReason(policy.value, kind))
const hostnameInvalid = computed(() => !validDhcpHostname(staticForm.hostname))
const addressMissing = computed(() => staticForm.enabled && staticForm.bindIP && !staticForm.assignedIP)
const ipv6Only = computed(() => {
    const addresses = props.device.addresses?.current || []
    return addresses.some(item => item.family === 6) && !addresses.some(item => item.family === 4) && !policy.value?.currentIPv4
})
const routeLocked = computed(() => routerContext.value?.routeEditability?.editable === false)
const routeUnavailable = computed(() => !policy.value?.mac || networkPolicy.value.targets.length === 0)
const routeUnavailableGuidance = computed(() => !policy.value?.mac
    ? $gettext('这台设备没有可识别的 MAC 地址，无法保存 IPv4 上网路线。')
    : $gettext('当前没有可用的上网路线。'))
const rateLimitStateLabel = computed(() => ({
    verified: $gettext('限速已生效'), loaded_unverified: $gettext('限速已加载，效果待验证'),
    configured_not_loaded: $gettext('限速已保存，服务尚未加载'), configured_unstable: $gettext('限速地址不稳定'),
    configured_wrong_node: $gettext('限速规则不在实际上网节点'), needs_address_reservation: $gettext('需先预留当前地址'),
    unavailable: $gettext('当前节点无法执行限速'), ready: $gettext('可以设置限速'), inactive: $gettext('未设置限速'),
} as Record<string,string>)[policy.value?.rateLimit?.state || 'inactive'] || $gettext('限速状态待确认'))
const rateLimitExecutionLabel = computed(() => policy.value?.rateLimit?.executionNode === 'local'
    ? $gettext('由本机执行')
    : policy.value?.rateLimit?.gateway ? `${$gettext('应由上网网关执行')} · ${policy.value.rateLimit.gateway}` : $gettext('执行节点待确认'))
const rateLimitHints = computed(() => {
    const status = policy.value?.rateLimit
    if (!status) return []
    const hints: string[] = []
    if (!['stable','stable_identity'].includes(status.addressState)) hints.push($gettext('当前实现按 IPv4 限速，预留当前地址后规则才不会漂移。'))
    if (status.ipv6State === 'unsupported') hints.push($gettext('这台设备的 IPv6 流量暂不受此限速约束。'))
    if (status.offloadState === 'risk') hints.push($gettext('检测到流量卸载，部分流量可能绕过限速。'))
    return hints
})
const routeLockGuidance = computed(() => ({
    external_dhcp_authority: $gettext('本机当前不负责地址分配，请到实际分配地址的路由器上修改。'),
    multiple_dhcp_evidence: $gettext('局域网角色需要确认'),
    multiple_external_dhcp_servers: $gettext('局域网角色需要确认'),
    dhcp_authority_not_detected: $gettext('当前仅提供查看与引导，不会自动修改其他设备。'),
    local_dhcp_unhealthy: $gettext('当前无法读取地址分配状态，其他设置仍可使用。'),
    router_context_unavailable: $gettext('暂时无法判断局域网角色'),
} as Record<string,string>)[routerContext.value?.routeEditability?.reason] || $gettext('本机当前不负责地址分配，请到实际分配地址的路由器上修改。'))
const gatewayTargetLabel = (target: any) => {
    if (target.kind === 'default' || target.name === '跟随网络默认') return $gettext('默认路线')
    if (target.kind === 'self' && target.name === '本机路由') return $gettext('本机路由')
    if (target.kind === 'bypass' && target.name === '旁路由') return $gettext('旁路由')
    if (target.kind === 'floating' && target.name === '浮动网关') return $gettext('浮动网关')
    if (target.name === '自定义网关') return $gettext('自定义网关')
    return target.name
}
const routeTargetGuidance = computed(() => {
    const target = networkPolicy.value.targets.find(item => item.id === staticForm.targetId)
    if (target?.kind === 'default') return $gettext('默认路线会跟随局域网默认网关。如果默认网关是本机，将通过本机当前 PPPoE、DHCP 或静态 WAN 上网。')
    if (target?.kind === 'self') return $gettext('本机路由会固定通过这台路由器；本机切换 PPPoE、DHCP 或静态 WAN 后仍保持此选择。')
    return ''
})
const pathStateText = computed(() => translatePolicyMessage(internetPathStateLabel(networkPolicy.value.path.effect.observed.state)))
const desiredPathText = computed(() => {
    const target = networkPolicy.value.targets.find(item => item.id === networkPolicy.value.path.effect.desired?.targetId)
    return target ? gatewayTargetLabel(target) : $gettext('默认路线')
})
const currentPolicyLabels = () => {
    if (!policy.value) return []
    const labels = policyLabelsFromPolicy(policy.value)
    if (networkPolicy.value.path.targetId && networkPolicy.value.path.targetId !== 'default' && !labels.includes('route')) labels.splice(policy.value.static.enabled ? 1 : 0, 0, 'route')
    return labels
}
const appliedPathText = computed(() => networkPolicy.value.path.effect.applied?.state === 'apply_failed'
    ? $gettext('写入失败')
    : $gettext('已写入'))
const draftKey = computed(() => `quickstart.device-policy-draft.${props.device.deviceId}`)
const rememberDraft = () => sessionStorage.setItem(draftKey.value, JSON.stringify({ speed: { ...speedForm } }))
const restoreDraft = () => { try { const draft = JSON.parse(sessionStorage.getItem(draftKey.value) || '{}'); if (draft.speed) Object.assign(speedForm, draft.speed) } catch (_) {} }
const planSummary = computed(() => pendingTask.value === 'network'
    ? $gettext('将同时检查地址、上网路线、DNS 和 DHCP 分配权。')
    : pendingRequest.value?.kind === 'access' ? $gettext('将修改这台设备的联网权限。') : $gettext('将修改这台设备的最高速度。'))
const planChangeLabel = (kind:string) => ({address:$gettext('地址预留'),internet_path:$gettext('上网路线'),speed:$gettext('设备限速'),access:$gettext('联网权限')} as Record<string,string>)[kind] || kind
const cancelPlan = () => { pendingPlan.value=undefined;pendingRequest.value=undefined;pendingTask.value=undefined }
const planRestriction = async (kind: 'speed' | 'access', value: Record<string, unknown>) => {
    saving.value = 'restriction-plan'
    feedback.value = ''
    try {
        const payload = {
            deviceId: props.device.deviceId,
            kind,
            idempotencyKey: `${props.device.deviceId}:${kind}:${Date.now()}`,
            [kind]: value,
        }
        const plan = (await request.DeviceMangement.deviceRestrictionsV2.PLAN(payload)).data?.result as PolicyPlan
        if (plan?.error) throw Object.assign(new Error(plan.error.message), { code: plan.error.code })
        if (!plan?.canApply) throw new Error($gettext('当前不能应用这项修改'))
        pendingPlan.value=plan;pendingRequest.value=payload;pendingTask.value='restrictions'
    } catch (error: any) {
        feedbackKind.value = 'error'
        feedback.value = translatePolicyMessage(policyErrorLabel(error?.code, error?.message))
    } finally {
        saving.value = ''
    }
}
const saveNetworkPolicy = async () => {
    if (hostnameInvalid.value || addressMissing.value) return
    saving.value = 'network-plan'
    feedback.value = ''
    try {
        const payload = {
            deviceId: props.device.deviceId,
            idempotencyKey: `${props.device.deviceId}:network:${Date.now()}`,
            static: {
                enabled: staticForm.enabled,
                assignedIP: staticForm.enabled ? staticForm.assignedIP : '',
                bindIP: staticForm.enabled && staticForm.bindIP,
                hostname: staticForm.enabled ? normalizeDhcpHostname(staticForm.hostname) : '',
            },
            targetId: staticForm.targetId,
        }
        const plan = (await request.DeviceMangement.deviceNetworkPolicyV2.PLAN(payload)).data?.result as PolicyPlan
        if (plan?.error) throw Object.assign(new Error(plan.error.message), { code: plan.error.code })
        if (!plan?.canApply) throw new Error($gettext('当前不能应用这项修改'))
        pendingPlan.value=plan;pendingRequest.value=payload;pendingTask.value='network'
    } catch (error: any) {
        feedbackKind.value = 'error'
        feedback.value = translatePolicyMessage(policyErrorLabel(error?.code, error?.message))
    } finally {
        saving.value = ''
    }
}
const applyPlannedChange = async () => {
    if(!pendingPlan.value||!pendingRequest.value||!pendingTask.value)return
    saving.value='apply';feedback.value=''
    try{
        const payload={...pendingRequest.value,expectedVersion:pendingPlan.value.version}
        if(pendingTask.value==='network'){
            const result=(await request.DeviceMangement.deviceNetworkPolicyV2.APPLY(payload)).data?.result
            if(result?.error)throw Object.assign(new Error(result.error.message),{code:result.error.code})
            if(!result?.policy)throw new Error($gettext('设备策略不可用'))
            networkPolicy.value=result.policy
            if(policy.value)Object.assign(policy.value.static,result.policy.static)
            feedback.value=result.changed?$gettext('配置已保存，等待设备重新获取 IPv4 地址'):$gettext('设置没有变化')
        }else{
            const result=(await request.DeviceMangement.deviceRestrictionsV2.APPLY(payload)).data?.result
            if(result?.error)throw Object.assign(new Error(result.error.message),{code:result.error.code})
            if(!result?.policy)throw new Error($gettext('设备策略不可用'))
            policy.value=result.policy
            feedback.value=result.changed?$gettext('已保存并生效'):$gettext('设置没有变化')
        }
        feedbackKind.value='success';cancelPlan();syncForms()
        if(policy.value)emit('saved',currentPolicyLabels())
    }catch(error:any){feedbackKind.value='error';feedback.value=translatePolicyMessage(policyErrorLabel(error?.code,error?.message))}finally{saving.value=''}
}
const saveSpeed = () => planRestriction('speed', { ...speedForm })
const prepareSpeedService = () => { componentsOpen.value=true }
const refreshComponentObservations = async () => {
    try {
        const response=await request.DeviceMangement.devicePolicyV2.GET(props.device.deviceId)
        const observed=response.data?.result?.policy
        if(response.data?.error||response.data?.success&&response.data.success!==0||!observed?.capabilities||!policy.value)throw new Error('invalid_policy_observation')
        // Refresh observations only: forms and pending network/restriction plans
        // retain their existing task owners, without reload/syncForms().
        policy.value.capabilities=observed.capabilities
        policy.value.rateLimit=observed.rateLimit
    } catch { feedbackKind.value='error';feedback.value=$gettext('组件观察未更新，输入内容仍保留，请稍后重试。') }
}
const toggleAccess = () => {
    if (!policy.value) return
    const next = !policy.value.access.networkAccess
    planRestriction('access', { networkAccess: next })
}

watch(() => props.device.deviceId, load, { immediate: true })
</script>

<style lang="scss" scoped>
.policy-panel .policy-components-entry{min-height:44px;margin-top:10px;padding:8px 11px;border:1px solid var(--device-line);border-radius:7px;color:var(--device-accent);background:transparent;cursor:pointer}
.policy-panel { display: flex; flex-direction: column; gap: 12px; }
.policy-feedback { padding: 9px 11px; border-radius: 7px; font-size: 13px; }
.policy-feedback.success { color: #176b45; background: rgba(38, 162, 105, .1); }
.policy-feedback.error { color: #9b3b16; background: #fff1e8; }
.policy-plan { padding: 12px; border: 1px solid rgba(85,58,254,.22); border-radius: 8px; background: rgba(85,58,254,.05); }
.policy-plan>div:first-child { display: grid; gap: 3px; }.policy-plan small,.policy-plan p{opacity:.68}.policy-plan ul{margin:8px 0;padding-left:20px}.policy-plan>div:last-child{display:flex;justify-content:flex-end;gap:7px}.policy-plan button{min-height:34px;padding:6px 12px;color:#fff;background:#553afe;border:1px solid #553afe;border-radius:6px;cursor:pointer}.policy-plan button.secondary{color:inherit;background:transparent;border-color:rgba(127,127,127,.3)}
.policy-card { padding: 13px; border: 1px solid rgba(127, 127, 127, .16); border-radius: 8px; }
.policy-card__heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.policy-card__heading > div { display: flex; flex-direction: column; gap: 3px; }
.policy-card__heading small { opacity: .62; }
.policy-subsection { margin-top: 12px; padding-top: 12px; border-top: 1px solid rgba(127,127,127,.12); }
.policy-subsection__heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.policy-subsection__heading > div { display: grid; gap: 3px; }
.policy-subsection__heading small { opacity: .62; }
.policy-guidance { margin: 10px 0 0; padding: 9px 10px; color: #6b5100; background: #fff8e8; border-radius: 6px; font-size: 12px; line-height: 1.6; }
.policy-toggle { display: flex !important; flex-direction: row !important; align-items: center; gap: 6px; white-space: nowrap; }
.policy-card label { display: flex; flex-direction: column; gap: 5px; margin-top: 11px; font-size: 12px; }
.policy-card input:not([type='checkbox']), .policy-card select { width: 100%; min-height: 34px; padding: 6px 9px; color: inherit; background: transparent; border: 1px solid rgba(127, 127, 127, .3); border-radius: 6px; }
.field-hint, .field-error { display: block; margin-top: 5px; font-size: 11px; }
.field-hint { opacity: .62; }
.route-guidance { margin-top: 8px; line-height: 1.55; }
.field-error { color: #b94343; }
.policy-card button { width: 100%; min-height: 36px; margin-top: 12px; color: #fff; background: #553afe; border: 1px solid #553afe; border-radius: 6px; cursor: pointer; }
.policy-card button:disabled { cursor: not-allowed; opacity: .55; }
.policy-card button.danger { background: #b94343; border-color: #b94343; }
.policy-reason { margin: 10px 0 0; padding: 8px 10px; opacity: .72; background: rgba(127, 127, 127, .07); border-radius: 6px; font-size: 12px; }
.policy-reason button { width: auto; margin: 8px 0 0; }.effect-flow { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: 6px; margin-top: 9px; }.effect-flow span { display: grid; gap: 3px; padding: 7px; background: rgba(85,58,254,.05); border-radius: 6px; overflow-wrap: anywhere; }.effect-flow small { opacity: .6; }.attention { display: block; margin-top: 7px; padding: 7px; color: #8a5a00; background: #fff8e8; border-radius: 6px; }
.enforcement-card { display: grid; gap: 7px; margin-top: 10px; padding: 9px 10px; background: rgba(127,127,127,.06); border-radius: 7px; font-size: 12px; }
.enforcement-card>div { display: flex; justify-content: space-between; gap: 8px; }.enforcement-card small{opacity:.65}.enforcement-card ul{margin:0;padding-left:18px;opacity:.78}.enforcement-card.verified{color:#176b45;background:rgba(38,162,105,.1)}.enforcement-card.configured_not_loaded,.enforcement-card.configured_unstable,.enforcement-card.configured_wrong_node,.enforcement-card.unavailable,.enforcement-card.needs_address_reservation{color:#8a5a00;background:#fff8e8}
details { margin-top: 11px; }
summary { color: #553afe; cursor: pointer; font-size: 12px; }
.checkbox-line { flex-direction: row !important; align-items: center; }
.field-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 9px; }
.access-state { flex: none; padding: 3px 7px; border-radius: 999px; font-size: 12px; }
.access-state.allowed { color: #176b45; background: rgba(38, 162, 105, .1); }
.access-state.blocked { color: #9b3b16; background: #fff1e8; }
@media (max-width: 420px) { .field-grid,.effect-flow { grid-template-columns: 1fr; } }
</style>
