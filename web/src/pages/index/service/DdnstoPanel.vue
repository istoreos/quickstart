<template>
    <section class="ddnsto-panel" aria-label="DDNSTO 远程访问状态">
        <div v-if="ddnsto.loading" role="status">正在读取远程访问状态…</div>
        <template v-else>
            <div v-if="draftTargets.length" class="pending-introduction"><strong>{{ pendingDraftIds(ddnsto.draft).length ? '有服务需要核对云端状态' : '还差一步，扫码即可关联' }}</strong><p>{{ pendingDraftIds(ddnsto.draft).length ? '待确认表示上次提交结果尚未核实，不代表域名仍然存在。点击服务重新核对。' : '访问链接已保留，完成扫码后才能使用。' }}</p></div>
            <div v-else-if="links.length" class="ddnsto-heading access-heading"><strong>DDNSTO 远程访问</strong><span class="badge" :class="{good: online}">{{ status }}</span><a v-if="links.length" class="edit-link" href="/cgi-bin/luci/admin/services/ddnsto">编辑</a></div>
            <div v-else class="introduction"><strong>在外也能访问这台设备</strong><p>无需公网 IP，微信扫码即可开启远程访问。</p></div>
            <p v-if="ddnsto.error" role="alert">远程访问状态待确认。<button @click="refreshDdnsto">刷新</button></p>
            <template v-else>
                <div v-if="links.length && !online" class="ddnsto-service-notice"><span>{{ !ddnsto.runtime?.installed ? 'DDNSTO 插件未安装，已有域名仍保留。' : !ddnsto.runtime?.enabled ? '服务未启用，访问域名仍保留。' : '远程链接暂不可用，请检查服务。' }}</span><a href="/cgi-bin/luci/admin/services/ddnsto">{{ ddnsto.runtime?.enabled ? '检查服务' : '启用服务' }}</a></div>
                <div v-if="links.length || draftTargets.length || deviceMissing" class="shortcuts">
                    <div v-if="deviceMissing" class="shortcut saved-shortcut">
                        <button type="button" class="shortcut-trigger" :disabled="!!draftTargets.length" :title="draftTargets.length ? '请先完成当前待扫码服务，再添加本设备' : '添加本设备的远程访问域名'" @click="open('setup')">
                            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4"/></svg>
                            本设备<small>待添加</small>
                        </button>
                    </div>
                    <div v-for="link in links" :key="link.id" class="shortcut saved-shortcut" @mouseenter="positionLinkDetail" @focusin="positionLinkDetail">
                        <button type="button" class="shortcut-trigger" :aria-label="link.name + ' 远程链接'">
                            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4"/></svg>
                            {{ link.name }}<small v-if="!isInstalled(link.id) || !online">{{ !isInstalled(link.id) ? '插件已卸载' : ddnsto.runtime?.enabled ? '服务离线' : '待启用' }}</small>
                        </button>
                        <div class="link-detail" :aria-label="link.name + ' 链接操作'">
                            <span class="link-url" :title="link.url">{{ link.url }}</span>
                            <div class="link-actions"><a v-if="online && isInstalled(link.id)" :href="link.url" target="_blank" rel="noopener noreferrer">打开</a><button type="button" @click="copy(link.url)">复制</button></div>
                        </div>
                    </div>
                    <div v-for="item in draftTargets" :key="'draft-' + item.id" class="shortcut draft">
                        <button type="button" class="draft-open" @click="open('setup')">
                            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><template v-if="item.id === 'device'"><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8m-4-4v4"/></template><path v-else d="M3 7V5a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/></svg>
                            <span class="draft-name">{{ item.name }}</span><span class="draft-status">{{ pendingDraftIds(ddnsto.draft).includes(item.id) ? '待确认' : '待扫码' }}</span>
                        </button>
                        <button v-if="!pendingDraftIds(ddnsto.draft).includes(item.id)" type="button" class="draft-remove" :aria-label="'移除 ' + item.name + ' 待扫码链接'" @click="remove(item.id)">×</button>
                    </div>
                </div>
                <button v-else class="primary" @click="open(available.length ? 'discover' : 'setup')">{{ available.length ? '发现可远程服务' : '启用远程访问' }}</button>
                <div v-if="suggested.length" class="discovery"><span>{{ draftTargets.length ? '另发现' : '发现' }} {{ suggested.length }} 个可远程服务</span><button @click="open('discover')">添加</button><button @click="dismissSuggestions">暂不需要</button></div>
                <p v-if="ddnsto.runtime?.discoveryError" role="status">{{ ddnsto.runtime.discoveryError }}<button @click="refreshDdnsto">刷新</button></p>
                <div class="tools footer">
                    <button v-if="manualTargets.length" :disabled="!!syncTargets || syncBusy" @click="synchronize(false)">同步域名</button>
                    <a v-if="links.length" :href="DDNSTO_CONSOLE_URL" target="_blank" rel="noopener noreferrer">控制台</a>
                    <a href="https://doc.linkease.com/zh/guide/ddnsto/" target="_blank" rel="noopener noreferrer">使用文档</a>
                </div>
            </template>
            <p v-if="message" role="status">{{ message }}</p>
        </template>
        <div v-if="syncTargets" :class="{ 'sync-overlay': !background }">
            <div :class="{ 'sync-dialog': !background }"><div v-if="!background" class="ddnsto-heading"><strong>同步域名记录</strong><button :disabled="syncBusy" @click="syncTargets = null">关闭</button></div><ServicesFrame :targets="syncTargets" mode="sync" :uid="syncUid" :background="background" :check-account="checkSyncAccount" @synced="synced" @close="syncTargets = null" /></div>
        </div>
    </section>
</template>
<script setup lang="ts">
import request from '/@/request';
import { manualSyncTargets, mergeSyncedLinks } from '/@/components/action-ddnsto/sync';
import { serviceEligibility } from '/@/components/action-ddnsto/eligibility';
import { DDNSTO_CONSOLE_URL } from '/@/components/action-ddnsto/urls';
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue';
import { ddnsto, refreshDdnsto, saveDraft, saveLinks, readLinks, resultData, pendingDraftIds, safeUrl, type Link, type Target } from '/@/components/action-ddnsto/state';
import ActionDdnsto from '/@/components/action-ddnsto';
import Toast from '/@/components/toast';
import { useOwnedBusinessActions } from '/@/home/useOwnedBusinessActions';
const ServicesFrame = defineAsyncComponent(() => import('/@/components/action-ddnsto/services-frame.vue'));
const props = defineProps<{ domain?: string }>();
const emit = defineEmits<{ (e: 'state', label: string): void }>();
const openAction = useOwnedBusinessActions(), message = ref('');
const syncTargets = ref<Target[] | null>(null), background = ref(true), synchronized = ref(false);
const online = computed(() => !!ddnsto.runtime?.installed && !!ddnsto.runtime?.enabled && !!ddnsto.runtime?.running && !ddnsto.error);
const cacheRevision = ref(0);
const draftTargets = computed(() => ddnsto.draft?.targets || []);
// Persist the cloud verdict for this exact legacy router URL. An empty link
// list alone cannot distinguish a confirmed deletion from a first visit.
function discardedDeviceUrl(url?: string) {
    cacheRevision.value;
    if (!ddnsto.uid || !safeUrl(url)) return false;
    try { return localStorage.getItem(`quickstart:ddnsto-discarded-device:${ddnsto.uid}`) === safeUrl(url); }
    catch { return false; }
}
const links = computed<Link[]>(() => {
    // The router's shared address owns the device entry; browser storage only
    // owns the other service shortcuts. Keep matching device metadata if known.
    const cached = ddnsto.links.find(l => l.id === 'device' && safeUrl(l.url) === safeUrl(props.domain));
    const values = ddnsto.links.filter(l => l.id !== 'device' && !draftTargets.value.some(d => d.id === l.id));
    if (!discardedDeviceUrl(props.domain) && safeUrl(props.domain) && !draftTargets.value.some(t => t.id === 'device')) values.unshift({
        ...cached, id: 'device', name: '本设备', url: safeUrl(props.domain),
        localAddress: cached?.localAddress || ddnsto.runtime?.target || '',
        domainPrefix: new URL(props.domain!).hostname.split('.')[0],
    });
    return values;
});
const deviceMissing = computed(() => !links.value.some(l => l.id === 'device') && !draftTargets.value.some(t => t.id === 'device'));
const discovered = computed(() => (ddnsto.runtime?.targets || []).filter(t => !links.value.some(l => l.id === t.id) && !draftTargets.value.some(d => d.id === t.id)));
const available = computed(() => discovered.value.filter(t => serviceEligibility(t).kind === 'direct' && t.running !== false));
const ignoredSuggestions = ref<Record<string, string[]>>({});
function suggestionKey() { return `quickstart:ddnsto-ignored-services:${ddnsto.uid || window.location.host}`; }
function ignoredServiceIds(): string[] {
    const key = suggestionKey();
    if (ignoredSuggestions.value[key]) return ignoredSuggestions.value[key];
    try {
        const saved: unknown = JSON.parse(localStorage.getItem(key) || '[]');
        return Array.isArray(saved) ? saved.filter((id): id is string => typeof id === 'string') : [];
    } catch { return []; }
}
const suggested = computed(() => {
    const ignored = new Set(ignoredServiceIds());
    return available.value.filter(item => !ignored.has(item.id));
});
function dismissSuggestions() {
    const key = suggestionKey();
    const ids = [...new Set([...ignoredServiceIds(), ...suggested.value.map(item => item.id)])];
    ignoredSuggestions.value = { ...ignoredSuggestions.value, [key]: ids };
    try { localStorage.setItem(key, JSON.stringify(ids)); }
    catch { Toast.Message('已隐藏本次提醒，但浏览器未能保存，下次打开可能再次显示。'); }
}
const label = (zh: string, en: string) => window.vue_lang === 'en' ? en : zh;
const status = computed(() => ddnsto.error ? label('状态待确认', 'Status unknown')
    : draftTargets.value.length ? label('待扫码', 'Awaiting scan')
    : !ddnsto.runtime?.installed ? label('未安装', 'Not installed')
    : !ddnsto.runtime.enabled ? label('未启用', 'Disabled')
    : !ddnsto.runtime.running ? label('服务离线', 'Offline') : label('已启用', 'Enabled'));
watch([status, links, () => ddnsto.loading], () => {
    const count = links.value.length;
    const text = ddnsto.loading ? label('读取中', 'Loading') : ddnsto.error ? label('待确认', 'Status unknown')
        : draftTargets.value.length ? status.value : count ? status.value + label(`（${count}/5）`, ` (${count}/5)`) : label('未开启', 'Not enabled');
    emit('state', text);
}, { immediate: true });
function isInstalled(id: string) { return id === 'device' ? ddnsto.runtime?.installed : (ddnsto.runtime?.discoveryError ? true : ddnsto.runtime?.installedPluginIds?.includes(id) ?? ddnsto.runtime?.targets.some(t => t.id === id)); }
function open(view: string) { openAction(ActionDdnsto, { url: links.value.find(t => t.id === 'device')?.url || '', view }); }
async function remove(id: string) { try { const targets = draftTargets.value.filter(t => t.id !== id); const pendingIds = pendingDraftIds(ddnsto.draft).filter(value => value !== id); await saveDraft(targets.length ? { targets, pending: pendingIds.length > 0, pendingIds } : null); } catch (e) { message.value = String(e); } }
function positionLinkDetail(event: Event) {
    const item = event.currentTarget as HTMLElement;
    const container = item.parentElement;
    if (!container) return;
    const bounds = container.getBoundingClientRect(), anchor = item.getBoundingClientRect();
    const width = Math.min(460, bounds.width);
    const left = Math.max(0, Math.min(anchor.left - bounds.left + (anchor.width - width) / 2, bounds.width - width));
    item.style.setProperty('--link-left', `${left}px`);
    item.style.setProperty('--link-top', `${anchor.bottom - bounds.top}px`);
}
async function copy(url: string) {
    let copied = false;
    if (navigator.clipboard?.writeText) {
        try { await navigator.clipboard.writeText(url); copied = true; } catch { /* HTTP/denied clipboard: try the user-initiated selection API. */ }
    }
    if (!copied) {
        const previousFocus = document.activeElement as HTMLElement | null;
        const input = document.createElement('textarea');
        input.value = url; input.readOnly = true;
        input.setAttribute('aria-hidden', 'true');
        input.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none';
        document.body.appendChild(input);
        try { input.select(); input.setSelectionRange(0, url.length); copied = document.execCommand('copy'); }
        catch { copied = false; }
        finally { input.remove(); previousFocus?.focus({ preventScroll: true }); }
    }
    Toast.Message(copied ? '复制成功' : '复制失败，请选择链接手动复制');
}
const syncUid = ref(''), syncBusy = ref(false);
let syncSnapshot: Link[] = [], syncToken = '', syncAddress = '';
const manualTargets = computed(() => {
    try { return manualSyncTargets([...(ddnsto.runtime?.target ? [{ id: 'device', name: '本设备', localAddress: ddnsto.runtime.target }] : []), ...(ddnsto.runtime?.targets || [])], links.value, ddnsto.draft); }
    catch { return []; }
});
let lastSyncAttempt = 0;
async function synchronize(quiet: boolean) {
    if (syncTargets.value || syncBusy.value) return;
    if (!quiet) { await refreshDdnsto(); if (ddnsto.error) { message.value = ddnsto.error; return; } }
    const targets = quiet ? links.value.filter(l => safeUrl(l.localAddress)) : manualTargets.value;
    if (!targets.length || !ddnsto.uid || syncTargets.value) return;
    syncUid.value = ddnsto.uid; lastSyncAttempt = Date.now(); syncToken = '';
    syncSnapshot = readLinks(syncUid.value).map(t => ({ ...t })); syncAddress = safeUrl(props.domain);
    background.value = quiet; syncTargets.value = targets.map(t => ({...t})); message.value = '';
}
async function checkSyncAccount(token: string) {
    const session = syncTargets.value, uid = syncUid.value;
    if (!session || background.value) throw new Error('请重新打开同步页面。');
    resultData(await request.Guide.Ddnsto.POST({ token, preserveAccount: true, verifyOnly: true }));
    const config = resultData(await request.Guide.DdntoConfig.GET()) as GuideDdntoConfig;
    if (!alive || syncTargets.value !== session || config.deviceId !== uid || ddnsto.uid !== uid) throw new Error('设备身份已变化，请重新同步。');
    syncToken = token;
}
async function synced(values: Link[]) {
    if (!syncTargets.value || syncUid.value !== ddnsto.uid || syncBusy.value) return;
    const session = syncTargets.value, uid = syncUid.value, quiet = background.value;
    syncBusy.value = true;
    try {
        if (!quiet) {
            if (!syncToken) throw new Error('请重新扫码核对绑定账号。');
            await checkSyncAccount(syncToken);
        }
        await refreshDdnsto();
        if (ddnsto.error) throw new Error(ddnsto.error);
        if (!alive || syncTargets.value !== session || ddnsto.uid !== uid) return;
        const blocked = (ddnsto.draft?.targets || []).map(t => t.id);
        if (safeUrl(props.domain) !== syncAddress) blocked.push('device');
        // A legacy shared URL has no verified local endpoint in a fresh browser.
        // A negative lookup for today's LAN address cannot establish its deletion.
        if (syncAddress && !values.some(t => t.id === 'device') &&
            !syncSnapshot.some(t => t.id === 'device' && safeUrl(t.url) === syncAddress && safeUrl(t.localAddress))) {
            blocked.push('device');
        }
        if (!quiet && session.some(t => t.id === 'device')) {
            const shared = resultData(await request.Guide.GetDdns.GET()) as GuideDdns;
            if (safeUrl(shared.ddnstoDomain) !== syncAddress) blocked.push('device');
            if (!alive || syncTargets.value !== session || ddnsto.uid !== uid) return;
        }
        let merged = mergeSyncedLinks(readLinks(uid), syncSnapshot, session, values, blocked);
        const device = values.find(t => t.id === 'device');
        const deviceUnchanged = !blocked.includes('device') && JSON.stringify(readLinks(uid).find(t => t.id === 'device')) === JSON.stringify(syncSnapshot.find(t => t.id === 'device'));
        if (!quiet && session.some(t => t.id === 'device') && deviceUnchanged) {
            // Shared local address only; never create/delete a cloud domain or alter its account.
            resultData(await request.Guide.DdnstoAddress.POST({ address: device?.url || '' }));
        }
        if (!alive || syncTargets.value !== session || ddnsto.uid !== uid) return;
        if (!quiet && session.some(t => t.id === 'device') && deviceUnchanged) {
            await refreshDdnsto();
            if (!alive || syncTargets.value !== session || ddnsto.uid !== uid) return;
            if (ddnsto.error) throw new Error(ddnsto.error);
            blocked.push(...(ddnsto.draft?.targets || []).map(t => t.id));
        }
        // Re-read after the asynchronous address write; another page may have saved meanwhile.
        merged = mergeSyncedLinks(readLinks(uid), syncSnapshot, session, values, blocked);
        saveLinks(merged, uid, true);
        if (deviceUnchanged && !blocked.includes('device') && session.some(t => t.id === 'device')) {
            if (device && merged.some(t => t.id === 'device' && t.url === device.url)) localStorage.removeItem(`quickstart:ddnsto-discarded-device:${uid}`);
            else if (!device && syncAddress) localStorage.setItem(`quickstart:ddnsto-discarded-device:${uid}`, syncAddress);
            cacheRevision.value++;
        }
        synchronized.value = true; message.value = quiet ? '' : values.length ? `已同步 ${values.length} 个域名。` : '未找到匹配的域名。';
        syncTargets.value = null;
    } catch (error) { message.value = `同步未完成，原记录已保留：${String(error)}`; }
    finally { syncBusy.value = false; }
}
function updateSharedCache(event?: StorageEvent) {
    if (event && event.key !== null && ![`quickstart:ddnsto-links:${ddnsto.uid}`, `quickstart:ddnsto-discarded-device:${ddnsto.uid}`].includes(event.key!)) return;
    ddnsto.links = readLinks(ddnsto.uid); cacheRevision.value++;
}
function resume() { if (!document.hidden) { updateSharedCache(); void refreshDdnsto(); } }
let timer: ReturnType<typeof setTimeout> | undefined, alive = true;
watch(() => ddnsto.uid, () => { syncTargets.value = null; synchronized.value = false; lastSyncAttempt = 0; });
async function poll() {
    if (!document.hidden) await refreshDdnsto();
    if (!alive) return;
    if (!document.hidden && ddnsto.uid && !ddnsto.error && Date.now() - lastSyncAttempt >= 60000) synchronize(true);
    timer = setTimeout(poll, 15000);
}
onMounted(() => { void poll(); window.addEventListener('storage', updateSharedCache); window.addEventListener('focus', resume); document.addEventListener('visibilitychange', resume); });
onUnmounted(() => { alive = false; clearTimeout(timer); window.removeEventListener('storage', updateSharedCache); window.removeEventListener('focus', resume); document.removeEventListener('visibilitychange', resume); });
</script>
<style scoped>
.ddnsto-panel { margin-top: 18px; color: #334155; font-size: 14px; }
.ddnsto-heading,.tools,.discovery,.ddnsto-service-notice,.draft { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.ddnsto-heading { justify-content: space-between; }
.introduction strong { font-size: 17px; } p,.ddnsto-service-notice { margin: 12px 0; line-height: 1.6; }
.introduction p { color: #718096; }
button,a { cursor: pointer; font: inherit; color: #315dff; background: transparent; border: 0; padding: 4px 0; text-decoration: none; }
.primary { background: #315dff; color: white; padding: 9px 14px; border-radius: 6px; }
.badge { color: #885500; background: #fff5d9; border-radius: 5px; padding: 3px 6px; font-size: 12px; }
.badge.good { color: #168047; background: #eaf8ee; }
.pending-introduction strong { display: block; color: #334155; font-size: 17px; line-height: 24px; }
.pending-introduction p { margin: 8px 0 18px; color: #8793a5; font-size: 12px; line-height: 20px; }
.ddnsto-panel .shortcut.draft { display: inline-flex; flex-wrap: nowrap; gap: 0; padding: 0; border: 1px solid #efd9ae; border-radius: 5px; background: #fffaf0; }
.ddnsto-panel .draft > button { display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; min-width: 0; min-height: 32px; padding: 5px 8px; color: #806746; background: transparent; font-size: 12px; line-height: 20px; }
.ddnsto-panel .draft > .draft-open { gap: 6px; min-width: 0; }
.draft-open svg { flex: none; }
.draft-name { overflow-wrap: anywhere; }
.draft-status { flex: none; padding: 0 4px; border-radius: 3px; color: #b38024; background: #fff0c9; font-size: 11px; line-height: 18px; }
.ddnsto-panel .draft > .draft-remove { align-self: stretch; flex: none; width: 28px; border-left: 1px solid #efd9ae; }
.ddnsto-panel .draft > button:hover { background: #fff2d6; color: #946214; }
.ddnsto-panel .draft > button:focus-visible { outline: 2px solid #bf923e; outline-offset: 2px; }
.shortcuts { position: relative; display: flex; flex-wrap: wrap; gap: 8px; margin: 14px 0; }
.shortcut { border: 1px solid #dce3ed; border-radius: 6px; padding: 8px 10px; background: #fff; max-width: 100%; }
small { color: #718096; margin-left: 4px; }
.access-heading { justify-content: flex-start; gap: 8px; }
.access-heading .edit-link { margin-left: auto; }
.saved-shortcut { padding: 0; border: 0; background: transparent; }
.shortcut-trigger { display: inline-flex; align-items: center; gap: 6px; padding: 7px 10px; border: 1px solid #d7e2ff; border-radius: 5px; background: #f5f8ff; color: #3c5e97; font-size: 12px; }
.saved-shortcut:hover .shortcut-trigger, .saved-shortcut:focus-within .shortcut-trigger { border-color: #98b4ff; background: #edf3ff; }
.shortcut-trigger:disabled { cursor: not-allowed; opacity: .6; }
.shortcut-trigger:focus-visible { outline: 2px solid #315dff; outline-offset: 2px; }
.link-detail { display: none; position: absolute; top: var(--link-top, 100%); left: var(--link-left, 0px); z-index: 10; box-sizing: border-box; width: min(460px, 100%); margin-top: 4px; padding: 12px; align-items: center; gap: 12px; border: 1px solid #c9d8ff; border-radius: 7px; background: #fff; box-shadow: 0 8px 22px #1d36591f; }
.link-detail::before { content: ''; position: absolute; left: 0; right: 0; top: -6px; height: 6px; }
.saved-shortcut:hover .link-detail, .saved-shortcut:focus-within .link-detail { display: flex; }
.link-url { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #3c5e97; font-size: 12px; }
.link-actions { display: flex; flex: none; align-items: center; gap: 6px; }
.ddnsto-panel .link-actions > :is(a, button) { display: inline-flex; justify-content: center; align-items: center; flex: none; min-width: 0; min-height: 0; padding: 5px 8px; border: 1px solid #d7e2ff; border-radius: 4px; background: #f5f8ff; color: #3c5e97; font-size: 12px; line-height: 16px; white-space: nowrap; }

.tools { margin-top: 10px; }
.ddnsto-panel .footer { justify-content: flex-end; gap: 14px; margin-top: 60px; padding-top: 8px; border-top: 1px solid #e9eef5; }
.ddnsto-panel .footer > :is(a, button) { min-height: 0; min-width: 0; padding: 0; color: #718096 !important; font-size: 12px; line-height: 18px; }
.ddnsto-panel .footer > :is(a, button):hover { color: #315dff !important; }
.ddnsto-panel .ddnsto-service-notice { color: #64748b; background: #f8fafc; padding: 10px 12px; border: 1px solid #e2e8f0; border-radius: 6px; font-size: 12px; line-height: 20px; }
.ddnsto-service-notice > span { flex: 1; }
.ddnsto-panel .ddnsto-service-notice > a { min-width: 0; min-height: 0; padding: 0; color: #315dff; font-size: 12px; line-height: 20px; white-space: nowrap; }
.ddnsto-panel .ddnsto-service-notice > a:hover { color: #244be0; }
.ddnsto-panel .discovery { gap: 10px; padding: 8px 10px; border: 1px solid #dce6ff; border-radius: 8px; background: #f1f5ff; color: #4875df; font-size: 12px; line-height: 20px; }
.discovery span { display: flex; align-items: center; gap: 6px; flex: 1; }
.discovery span::before { content: ''; width: 6px; height: 6px; flex: none; border-radius: 50%; background: #4875ff; }
.ddnsto-panel .discovery > button { min-width: 0; min-height: 0; padding: 0; color: #4875ff; font-size: 12px; line-height: 20px; white-space: nowrap; }
.ddnsto-panel .discovery > button:hover { color: #244be0; }
.ddnsto-panel .discovery > button:focus-visible { outline: 2px solid #315dff; outline-offset: 3px; }
.ddnsto-panel .discovery + .footer { margin-top: 12px; padding-top: 0; border-top: 0; }
.sync-overlay { position: fixed; inset: 0; background: #0007; z-index: 100001; display: grid; place-items: center; }
.sync-dialog { width: min(680px, 94vw); max-height: 90dvh; overflow: auto; background: var(--c-panel, #fff); color: var(--c-text, #334155); border-radius: 12px; }
.sync-dialog > .ddnsto-heading { padding: 20px; }
</style>
