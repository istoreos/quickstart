<template>
    <section class="ddnsto-onboarding" aria-label="DDNSTO 远程访问">
        <div class="onboarding-header"><div class="onboarding-title" role="heading" aria-level="2">{{ title }}</div><button type="button" aria-label="关闭域名流程" :disabled="saving" @click="close">×</button></div>
        <div v-if="step === 'loading'" class="onboarding-body" role="status">正在读取设备状态…</div>
        <div v-else-if="step === 'manage'" class="onboarding-body manage-body">
            <div class="manage-summary"><strong>远程访问链接</strong><span>打开链接访问服务，修改域名请前往控制台。</span></div>
            <div v-if="managedLinks.length" class="manage-links">
                <div v-for="link in managedLinks" :key="link.id" class="manage-link">
                    <div class="manage-link-info"><strong>{{ link.name }}</strong><a :href="link.url" target="_blank" rel="noopener noreferrer" :title="link.url">{{ link.url }}</a></div>
                    <button type="button" @click="copyLink(link.url)">复制</button>
                </div>
            </div>
            <p v-else class="muted">暂无已保存的远程链接，可添加本设备或已安装服务。</p>
            <div class="manage-settings"><a href="/cgi-bin/luci/admin/services/ddnsto">插件设置</a><span>启用、停用服务或修改令牌</span></div>
            <div class="actions manage-actions"><a :href="DDNSTO_CONSOLE_URL" target="_blank" rel="noopener noreferrer">管理域名 ↗</a><button v-if="addableTargets.length" type="button" class="manage-console" @click="addServices">添加服务</button></div>
        </div>
        <form v-else-if="step === 'edit'" class="onboarding-body" @submit.prevent="prepare">
            <p class="muted" role="status">{{ remainingSlots === 0 ? '链接额度已满（含待确认记录）。请先核对待确认项或删除不需要的域名并同步。' : `还可添加 ${remainingSlots} 个远程链接，已选择 ${selected.length} 个。扫码后将校验账号及可用额度。` }}</p>
            <p v-if="lockedTargets.length" class="muted">{{ lockedTargets.length }} 项待确认记录已单独保留，并预留额度；本次可继续添加其他服务。</p>
            <p v-if="ddnsto.runtime?.discoveryError" class="error" role="alert">{{ ddnsto.runtime.discoveryError }}</p>
            <div class="service-table-scroll">
                <table class="service-table">
                    <thead><tr><th scope="col">选择</th><th scope="col">服务名称</th><th scope="col">域名前缀</th><th scope="col">协议</th><th scope="col">内网地址</th><th scope="col">备注</th><th scope="col" aria-label="提示"></th></tr></thead>
                    <tbody><tr v-for="item in candidates" :key="item.id">
                        <td><input type="checkbox" v-model="selected" :value="item.id" :disabled="saving || item.running === false || (!selected.includes(item.id) && (!!eligibilityIssue(item) || !!addressIssue(item) || selected.length >= remainingSlots))" :aria-label="'选择' + item.name" /></td>
                        <th scope="row">{{ item.name }}<small class="eligibility-label">{{ item.running === false ? '服务未响应' : '可直接添加' }}</small></th>
                        <td><input v-model="fields[item.id].domainPrefix" :disabled="saving || item.running === false || !!eligibilityIssue(item) || remainingSlots === 0" :aria-label="item.name + '域名前缀'" maxlength="30" autocomplete="off" spellcheck="false" /></td>
                        <td><select v-model="fields[item.id].protocol" :disabled="saving || item.running === false || !!eligibilityIssue(item) || remainingSlots === 0" :aria-label="item.name + '协议'"><option value="http">http</option><option value="https">https</option></select></td>
                        <td><div class="service-address"><input v-model="fields[item.id].address" :disabled="saving || item.running === false || !!eligibilityIssue(item) || remainingSlots === 0" :aria-label="item.name + '内网地址'" placeholder="192.168.100.1:端口" />

                            </div>
                            <div v-if="eligibilityIssue(item) || item.running === false || addressIssue(item)" class="service-state"><small>{{ eligibilityIssue(item) || (addressIssue(item) ? '地址格式不支持' : '服务未响应') }}</small><a v-if="!eligibilityIssue(item) && item.running === false && item.configUrl" class="service-config" :href="item.configUrl" target="_blank" rel="noopener noreferrer">去配置</a></div>
                        </td>
                        <td><input v-model="fields[item.id].note" :disabled="saving || item.running === false || !!eligibilityIssue(item) || remainingSlots === 0" :aria-label="item.name + '备注'" maxlength="100" /></td>
                        <td class="service-warning-cell"><button v-if="item.running !== false && (eligibilityIssue(item) || addressIssue(item) || item.warning)" type="button" class="service-warning" :title="eligibilityIssue(item) || addressIssue(item) || item.warning" :aria-label="eligibilityIssue(item) || addressIssue(item) || item.warning"><svg viewBox="0 0 20 20" width="18" height="18" fill="none" aria-hidden="true"><path d="M8.6 3.5a1.6 1.6 0 0 1 2.8 0l6.2 10.8a1.6 1.6 0 0 1-1.4 2.4H3.8a1.6 1.6 0 0 1-1.4-2.4Z" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M10 7v4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="10" cy="13.7" r=".9" fill="currentColor"/></svg></button></td>
                    </tr></tbody>
                </table>
            </div>
            <p v-if="!candidates.length">暂无待添加的可远程服务。</p>
            <p v-if="message" role="alert" class="error">{{ message }}</p>
            <div class="actions"><button type="button" :disabled="saving" @click="close">取消</button><button type="submit" :disabled="saving || !selected.length || selected.length > remainingSlots" class="primary">确定，生成链接</button></div>
        </form>
        <SetupDdnstoInstall v-else-if="step === 'install'" :onSetup="installed" />
        <template v-else-if="step === 'scan'">
            <ServicesFrame :targets="activeTargets" :query-only-ids="pendingDraftIds(ddnsto.draft)" :authorize="authorize" :before-create="beforeCreate" :rejected="rejected" :reset-pending="resetPending" @complete="complete" @revise="reviseActive" @close="close" />
            <p v-if="message || saving" class="frame-status" role="status">{{ message || '正在保存已确认的链接…' }}</p>
            <div v-if="saveFailed" class="actions frame-status"><button :disabled="saving" @click="complete(confirmed)">重试保存</button></div>
        </template>
        <div v-else class="onboarding-body"><p role="alert">{{ message }}</p><button @click="load">重试</button></div>
    </section>
</template>
<script setup lang="ts">
import { serviceEligibility } from './eligibility';
import { DDNSTO_CONSOLE_URL } from './urls';
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import request from '/@/request';
import Toast from '/@/components/toast';
import SetupDdnstoInstall from './setup-ddnsto-install.vue';
import ServicesFrame from './services-frame.vue';
import { ddnsto, refreshDdnsto, saveDraft, saveLinks, safeUrl, validPrefix, resultData, pendingDraftIds, readDraft, type Draft, type Target, type Link } from './state';
const props = defineProps<{ onSetup: (step?: string) => void; domain?: string; view?: string }>();
const emit = defineEmits<{ (e: 'update:domain', value: string): void; (e: 'wide', value: boolean): void }>();
const step = ref('loading'), message = ref(''), saving = ref(false), saveFailed = ref(false), pending = ref(false);
const targets = ref<Target[]>([]), candidates = ref<Target[]>([]), selected = ref<string[]>([]);
const submissionIds = ref<string[]>([]);
const activeTargets = computed(() => targets.value.filter(t => submissionIds.value.includes(t.id)));
let writingId = '', draftSnapshot = 'null';
function captureDraft() { draftSnapshot = JSON.stringify(ddnsto.draft); }
async function persistDraft(next: Draft | null) {
    const config = resultData(await request.Guide.DdntoConfig.GET()) as GuideDdntoConfig;
    if (disposed || (routerUid && config.deviceId !== routerUid)) throw new Error('设备状态已变化，请重新打开。');
    if (!config.runtime || JSON.stringify(readDraft(config.runtime.draft)) !== draftSnapshot) throw new Error('待扫码记录已在其他页面变化，请关闭后重新打开，原记录已保留。');
    await saveDraft(next, config.runtime.draft);
    draftSnapshot = JSON.stringify(next);
}
const fields = ref<Record<string, { domainPrefix: string; protocol: string; address: string; note: string }>>({});
watch(step, value => emit('wide', value === 'edit'), { immediate: true });
let disposed = false, routerUid = '', authorizedToken = '', confirmed: Link[] = [];
const title = computed(() => step.value === 'manage' ? 'DDNSTO 域名管理' : step.value === 'scan' ? '扫码校验远程链接' : '为服务生成远程链接');
const managedLinks = computed<Link[]>(() => {
    const links = ddnsto.links.filter(link => link.id !== 'device' && safeUrl(link.url));
    const url = safeUrl(props.domain);
    if (url) {
        const cached = ddnsto.links.find(link => link.id === 'device' && safeUrl(link.url) === url);
        links.unshift({ ...cached, id: 'device', name: '本设备', url, domainPrefix: new URL(url).hostname.split('.')[0], localAddress: cached?.localAddress || ddnsto.runtime?.target || '' });
    }
    return links;
});
const lockedTargets = computed(() => (ddnsto.draft?.targets || []).filter(t => pendingDraftIds(ddnsto.draft).includes(t.id)));
const remainingSlots = computed(() => Math.max(0, 5 - managedLinks.value.length - lockedTargets.value.filter(t => !managedLinks.value.some(link => link.id === t.id)).length));
watch(remainingSlots, limit => { selected.value = selected.value.slice(0, limit); });
const addableTargets = computed<Target[]>(() => [
    ...(!managedLinks.value.some(link => link.id === 'device') && ddnsto.runtime?.target ? [{ id: 'device', name: '本设备', localAddress: ddnsto.runtime.target, running: true }] : []),
    ...(ddnsto.runtime?.targets || []).filter(target => serviceEligibility(target).kind === 'direct' && !managedLinks.value.some(link => link.id === target.id)),
]);
function addServices() {
    const existing = ddnsto.draft?.targets || [];
    targets.value = [...existing.map(target => ({ ...target })), ...addableTargets.value.filter(target => !existing.some(saved => saved.id === target.id))]; edit();
}
async function copyLink(url: string) {
    let copied = false;
    try { await navigator.clipboard.writeText(url); copied = true; } catch { /* HTTP requires a selection fallback. */ }
    if (!copied) {
        const previous = document.activeElement as HTMLElement | null;
        const input = document.createElement('textarea');
        input.value = url; input.readOnly = true;
        input.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none';
        document.body.appendChild(input);
        try { input.select(); input.setSelectionRange(0, url.length); copied = document.execCommand('copy'); }
        catch { copied = false; }
        finally { input.remove(); previous?.focus({ preventScroll: true }); }
    }
    Toast.Message(copied ? '复制成功' : '复制失败，请选择链接手动复制');
}
function compatibleAddress(value: string) {
    try { const url = new URL(value); return !!safeUrl(value) && url.pathname === '/' && !url.search && !url.hash; } catch { return false; }
}
function eligibilityIssue(item: Target) { return serviceEligibility(item).reason; }
function addressIssue(item: Target) {
    const field = fields.value[item.id];
    const address = field ? `${field.protocol}://${field.address.trim()}` : item.localAddress;
    return compatibleAddress(address) ? '' : '当前添加流程仅支持主机和端口，不支持路径或参数；不能直接删除路径，否则可能访问到路由器首页。';
}
function restoreDraft() {
    if (!ddnsto.draft) return;
    targets.value = ddnsto.draft.targets.map(target => ({ ...target })); pending.value = ddnsto.draft.pending;
    if (targets.value.some(target => !compatibleAddress(target.localAddress) || (!pendingDraftIds(ddnsto.draft).includes(target.id) && eligibilityIssue(target)))) {
        if (pending.value) { message.value = '旧记录包含不支持的路径，且提交结果待确认。请先在控制台核对域名，暂不重复提交。'; step.value = 'error'; return; }
        edit(); message.value = '原候选地址含路径，无法进入扫码流程。该入口需要适配，请选择其他可直接添加的服务。';
    } else {
        const fresh = targets.value.filter(t => !pendingDraftIds(ddnsto.draft).includes(t.id));
        startSubmission(fresh.length ? fresh : targets.value);
    }
}
function defaultPrefix(id: string) { return `${id === 'device' ? 'router' : id.toLowerCase().replace(/[^a-z0-9-]/g, '-').slice(0, 20)}-${crypto.getRandomValues(new Uint32Array(1))[0].toString(36)}`; }
async function load() {
    step.value = 'loading'; await refreshDdnsto(); if (disposed) return;
    if (ddnsto.error || !ddnsto.runtime) { message.value = ddnsto.error; step.value = 'error'; return; }
    if (props.view === 'service') { step.value = 'manage'; return; }
    if (ddnsto.draft) {
        if (props.view === 'discover') {
            const existing = ddnsto.draft.targets;
            targets.value = [...existing.map(target => ({ ...target })), ...addableTargets.value.filter(target => !existing.some(saved => saved.id === target.id))];
            edit();
            message.value = '';
        } else restoreDraft();
        return;
    }
    const device = { id: 'device', name: '本设备', localAddress: ddnsto.runtime.target, running: true };
    if (props.view === 'discover') {
        candidates.value = [...(!props.domain ? [device] : []), ...ddnsto.runtime.targets.filter(t => !ddnsto.links.some(l => l.id === t.id))];
        targets.value = candidates.value.map(t => ({...t})); edit();
    } else if (safeUrl(props.domain)) step.value = 'manage';
    else { targets.value = [device]; edit(); }
}
function edit() {
    captureDraft();
    candidates.value = targets.value.filter(t => serviceEligibility(t).kind === 'direct' && !lockedTargets.value.some(locked => locked.id === t.id)).map(t => ({...t}));
    selected.value = candidates.value.filter(t => t.running !== false && !eligibilityIssue(t) && compatibleAddress(t.localAddress) && (!t.warning || !!t.domainPrefix)).map(t => t.id).slice(0, remainingSlots.value);
    for (const t of candidates.value) {
        const url = safeUrl(t.localAddress) ? new URL(t.localAddress) : null;
        fields.value[t.id] = { domainPrefix: t.domainPrefix || defaultPrefix(t.id), protocol: url?.protocol.slice(0, -1) || 'http', address: url ? url.host + (url.pathname === '/' ? '' : url.pathname) + url.search : '', note: t.note ?? t.name };
    }
    message.value = ''; step.value = 'edit';
}
async function prepare() {
    if (saving.value) return;
    const chosen = candidates.value.filter(t => selected.value.includes(t.id) && t.running !== false);
    if (chosen.some(t => eligibilityIssue(t))) { message.value = '所选服务需要适配或不适用于网页访问，请重新选择。'; return; }
    if (!chosen.length) { message.value = '请至少选择一个服务。'; return; }
    if (chosen.length > remainingSlots.value) { message.value = '本设备最多添加 5 个链接；账号剩余额度会在扫码时校验。'; return; }
    if (chosen.some(t => !fields.value[t.id].address.trim() || fields.value[t.id].address.includes('://') || fields.value[t.id].address.startsWith('//'))) { message.value = '内网地址只能填写主机和端口，协议请在左侧选择。'; return; }
    const next = chosen.map(t => {
        const field = fields.value[t.id];
        return {...t, domainPrefix: field.domainPrefix.trim().toLowerCase(), protocol: field.protocol, localAddress: `${field.protocol}://${field.address.trim()}`, note: field.note.trim()};
    });
    if (next.some(t => !validPrefix(t.domainPrefix))) { message.value = '域名前缀须为 6–30 位字母、数字或连字符，首尾不能为连字符。'; return; }
    if (new Set(next.map(t => t.domainPrefix)).size !== next.length) { message.value = '所选服务的域名前缀不能重复。'; return; }
    if (next.some(t => !compatibleAddress(t.localAddress))) { message.value = '仅支持主机和端口，不支持路径、查询参数或片段。请返回选择可直接添加的服务。'; return; }
    const combined = [...next, ...lockedTargets.value.map(t => ({ ...t }))];
    if (new Set(combined.map(t => t.domainPrefix)).size !== combined.length) { message.value = '域名前缀与待确认服务重复，请使用其他前缀。'; return; }
    const pendingIds = pendingDraftIds(ddnsto.draft);
    saving.value = true;
    try { await persistDraft({ targets: combined, pending: pendingIds.length > 0, pendingIds }); if (!disposed) { targets.value = combined; pending.value = pendingIds.length > 0; message.value = ''; startSubmission(next); } }
    catch (e) { message.value = String(e); } finally { saving.value = false; }
}
function startSubmission(values: Target[]) {
    captureDraft();
    submissionIds.value = values.map(t => t.id);
    writingId = ''; step.value = 'install';
}
function reviseActive(values: Target[]) {
    targets.value = targets.value.map(t => values.find(v => v.id === t.id) || t);
}
async function persistPending(ids: string[]) {
    const unique = [...new Set(ids)];
    await persistDraft({ targets: targets.value.map(t => ({ ...t })), pending: unique.length > 0, pendingIds: unique });
    pending.value = unique.length > 0;
}
function close() { if (!saving.value) props.onSetup(); }
function installed(next?: string) { if (!next) close(); else if (next === 'ddnsto-login') { step.value = 'scan'; message.value = ''; } }
async function authorize(token: string) {
    resultData(await request.Guide.Ddnsto.POST({ token, preserveAccount: true }));
    for (let attempt = 0; attempt < 30 && !disposed; attempt++) {
        const config = resultData(await request.Guide.DdntoConfig.GET());
        if (config?.runtime?.running && config.deviceId) { routerUid = config.deviceId; authorizedToken = token; return routerUid; }
        await new Promise(resolve => setTimeout(resolve, 1000));
    }
    throw new Error('DDNSTO 启动超时，请检查插件后重试。');
}
async function verifyDevice() {
    resultData(await request.Guide.Ddnsto.POST({ token: authorizedToken, preserveAccount: true, verifyOnly: true }));
    const config = resultData(await request.Guide.DdntoConfig.GET());
    if (!routerUid || config?.deviceId !== routerUid || disposed) throw new Error('设备状态已变化，请重新扫码。');
}
async function beforeCreate(prefix: string) {
    await verifyDevice();
    if (!validPrefix(prefix) || !activeTargets.value.some(t => t.domainPrefix === prefix)) throw new Error('上次结果待确认，请先查询。');
    writingId = activeTargets.value.find(t => t.domainPrefix === prefix)!.id;
    if (pendingDraftIds(ddnsto.draft).includes(writingId) && ddnsto.draft?.targets.some(t => t.id === writingId && t.domainPrefix === prefix)) throw new Error('该服务的上次提交结果仍待确认，请先查询。');
    await persistPending([...pendingDraftIds(ddnsto.draft), writingId]);
}
async function resetPending(prefix: string) {
    await verifyDevice();
    const target = activeTargets.value.find(t => t.domainPrefix === prefix);
    if (!target) throw new Error('待确认服务已变化，请重新打开。');
    await persistPending(pendingDraftIds(ddnsto.draft).filter(id => id !== target.id));
}
async function rejected() { await verifyDevice(); await persistPending(pendingDraftIds(ddnsto.draft).filter(id => id !== writingId)); }
async function complete(links: Link[]) {
    if (saving.value || disposed) return;
    confirmed = links; saving.value = true; saveFailed.value = false;
    try {
        await verifyDevice();
        const device = links.find(t => t.id === 'device');
        if (device) resultData(await request.Guide.DdnstoAddress.POST({ address: device.url }));
        if (disposed) return;
        saveLinks(links, routerUid);
        if (device) localStorage.removeItem(`quickstart:ddnsto-discarded-device:${routerUid}`);
        const remaining = targets.value.filter(t => !links.some(l => l.id === t.id));
        const pendingIds = pendingDraftIds(ddnsto.draft).filter(id => remaining.some(t => t.id === id));
        await persistDraft(remaining.length ? { targets: remaining, pending: pendingIds.length > 0, pendingIds } : null);
        if (disposed) return;
        if (device) emit('update:domain', device.url);
        props.onSetup();
    } catch (e) { message.value = String(e); saveFailed.value = true; }
    finally { saving.value = false; }
}
async function refreshServiceStates() {
    if (step.value !== 'edit') return;
    await refreshDdnsto();
    if (disposed || step.value !== 'edit' || ddnsto.error || ddnsto.runtime?.discoveryError) return;
    candidates.value = candidates.value.map(item => ddnsto.runtime?.targets.find(target => target.id === item.id) || item).filter(item => serviceEligibility(item).kind === 'direct');
    selected.value = selected.value.filter(id => candidates.value.some(item => item.id === id && item.running !== false && !eligibilityIssue(item) && !addressIssue(item)));
}
onMounted(() => { load(); window.addEventListener('focus', refreshServiceStates); });
onUnmounted(() => { disposed = true; window.removeEventListener('focus', refreshServiceStates); });
</script>
<style scoped>
.eligibility-label { display: block; margin-top: 6px; color: #718096; font-size: 11px; }
.ddnsto-onboarding { background: #fff; color: #334155; border-radius: 12px; overflow: hidden; max-height: 90dvh; overflow-y: auto; font-size: 16px; }
.onboarding-header { display: flex; align-items: center; justify-content: space-between; padding: 22px 24px; border-bottom: 1px solid #e2e8f0; }
.onboarding-title { font-size: 20px; font-weight: 600; margin: 0; color: #334155; }
.ddnsto-onboarding button { border: 1px solid #dce3ed; border-radius: 5px; padding: 9px 12px; background: #fff; color: #3c4f76; font-size: 14px; cursor: pointer; }
.onboarding-header button { border: 0 !important; padding: 0 !important; font-size: 24px !important; background: transparent !important; }
.onboarding-body { padding: 24px; display: grid; gap: 20px; }
.service-table-scroll { min-width: 0; overflow-x: auto; }
.service-table { width: 100%; min-width: 800px; border-collapse: collapse; table-layout: fixed; font-size: 12px; }
.service-table th, .service-table td { padding: 10px 6px; border-bottom: 1px solid #e2e8f0; text-align: left; vertical-align: top; }
.service-table thead th { font-weight: 600; padding-bottom: 12px; }
.service-table tbody th { font-weight: 400; padding-top: 22px; overflow-wrap: anywhere; }
.service-table th:nth-child(1) { width: 36px; }
.service-table th:nth-child(2) { width: 112px; }
.service-table th:nth-child(4) { width: 96px; }
.service-table th:last-child { width: 34px; }
.service-table .service-warning-cell { vertical-align: top; padding: 17px 4px 10px; }
.ddnsto-onboarding .service-table tr, .ddnsto-onboarding .service-table :is(th, td) { background: transparent; }
.service-table input:not([type=checkbox]), .service-table select { box-sizing: border-box; width: 100%; min-width: 0; height: 40px; padding: 8px 10px; border: 1px solid #d4def0; border-radius: 6px; background: #fff; color: #334155; font: inherit; }
.service-table select { min-width: 84px; padding: 8px 24px 8px 8px; }
.service-table input[type=checkbox] { width: 16px; height: 16px; margin: 12px 0 0 6px; accent-color: #6858ff; }
.service-table :is(input, select):focus-visible { outline: 2px solid #315dff; outline-offset: 1px; }
.service-table :is(input, select):disabled { background: #f8fafc; color: #94a3b8; cursor: not-allowed; }
.service-state { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: 4px 8px; margin-top: 5px; line-height: 18px; }
.service-state small { color: #8793a5; font-size: 11px; line-height: inherit; }
.service-address { display: flex; align-items: center; gap: 6px; }
.service-address > input { flex: 1; }
.ddnsto-onboarding .service-warning { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 22px; height: 26px; padding: 0; border: 0; background: transparent !important; box-shadow: none; color: #b7791f; cursor: help; }
.ddnsto-onboarding .service-warning:hover { color: #8a5610; }
.ddnsto-onboarding .service-warning:focus-visible { outline: 2px solid #b7791f; outline-offset: 2px; }
p { margin: 0; line-height: 1.6; }
.muted { color: #7887a4; }
.ddnsto-onboarding .service-config { display: inline-flex; align-items: center; padding: 0; border: 0; border-radius: 0; background: transparent; color: #5276cf; font-size: 11px; line-height: 18px; text-decoration: none; white-space: nowrap; }
.ddnsto-onboarding .service-config:hover { background: transparent; color: #244be0; text-decoration: underline; text-underline-offset: 3px; }
.ddnsto-onboarding .service-config:focus-visible { outline: 2px solid #315dff; outline-offset: 2px; }
.candidate { padding: 17px 16px; background: #f5f7ff; border-radius: 7px; overflow-wrap: anywhere; }
.manage-summary { display: grid; gap: 6px; }
.manage-summary strong { font-size: 15px; }
.manage-summary span,.manage-settings span { color: #718096; font-size: 12px; line-height: 20px; }
.manage-links { border: 1px solid #e2e8f0; border-radius: 8px; padding: 0 16px; }
.manage-link { display: flex; align-items: center; gap: 16px; padding: 14px 0; }
.manage-link + .manage-link { border-top: 1px solid #eef1f6; }
.manage-link-info { display: grid; gap: 6px; min-width: 0; flex: 1; }
.manage-link-info strong { font-size: 14px; font-weight: 500; }
.manage-link-info a { font-size: 12px; overflow-wrap: anywhere; }
.manage-body a { color: #3c5e97; text-decoration: none; }
.manage-body a:hover { color: #315dff; text-decoration: underline; }
.ddnsto-onboarding .manage-link button { flex: none; padding: 5px 10px; font-size: 12px; }
.manage-settings { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; font-size: 13px; }
.actions { display: flex; flex-wrap: wrap; gap: 10px; }
.ddnsto-onboarding .manage-actions { align-items: center; gap: 10px; padding-top: 16px; border-top: 1px solid #eef1f6; }
.ddnsto-onboarding .manage-actions > :is(a, button) { display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; min-height: 38px; padding: 8px 16px; border: 1px solid #dce3ed; border-radius: 6px; background: #fff; color: #475569; font: inherit; font-size: 14px; line-height: 20px; text-decoration: none; white-space: nowrap; cursor: pointer; transition: color .15s, background-color .15s, border-color .15s; }
.ddnsto-onboarding .manage-actions > a:not(.manage-console) { background: #f5f8ff; border-color: #d7e2ff; color: #3c5e97; }
.ddnsto-onboarding .manage-actions > :is(a, button):hover { background: #edf3ff; border-color: #98b4ff; color: #315dff; }
.ddnsto-onboarding .manage-actions > .manage-console { background: #315dff; border-color: #315dff; color: #fff; }
.ddnsto-onboarding .manage-actions > .manage-console:hover { background: #244be0; border-color: #244be0; color: #fff; }
.ddnsto-onboarding .manage-actions { justify-content: flex-end; }
.ddnsto-onboarding .manage-actions > :is(a, button):focus-visible { outline: 2px solid #315dff; outline-offset: 3px; }
.ddnsto-onboarding .primary { background: #315dff; border-color: #315dff; color: #fff; }
button:disabled { opacity: .5; cursor: not-allowed; }
.error { color: #b42318; }
.frame-status { padding: 12px 24px; }
iframe { display: block; width: 100%; border: 0; max-height: calc(90dvh - 85px); }
@media (max-width: 480px) { .onboarding-header, .onboarding-body { padding: 20px; } .onboarding-title { font-size: 18px; } }
</style>
