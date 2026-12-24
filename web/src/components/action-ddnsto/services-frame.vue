<template>
    <div v-if="!background">
        <p v-if="message" class="frame-status" role="status">{{ message }}</p>
        <iframe ref="frame" :src="src" :title="mode === 'sync' ? 'DDNSTO 域名同步' : 'DDNSTO 服务添加'" sandbox="allow-scripts allow-same-origin allow-popups" referrerpolicy="no-referrer" :style="{ height: height + 'px' }" />
    </div>
    <iframe v-else ref="frame" :src="src" title="DDNSTO 后台同步" hidden aria-hidden="true" tabindex="-1" sandbox="allow-scripts allow-same-origin" referrerpolicy="no-referrer" />
</template>
<script setup lang="ts">
import { parseSignedSync, syncWireTarget } from './sync';
import { onMounted, onUnmounted, ref } from 'vue';
import { safeUrl, validPrefix, type Target, type Link } from './state';
const props = defineProps<{ targets: Target[]; mode?: 'device' | 'sync'; uid?: string; background?: boolean; queryOnly?: boolean; queryOnlyIds?: string[]; checkAccount?: (token: string) => Promise<void>; authorize?: (token: string) => Promise<string>; beforeCreate?: (prefix: string) => Promise<void>; resetPending?: (prefix: string) => Promise<void>; rejected?: () => Promise<void> }>();
const emit = defineEmits<{ (e: 'complete', links: Link[]): void; (e: 'synced', links: Link[]): void; (e: 'close'): void; (e: 'revise', targets: Target[]): void }>();
const origin = 'https://web.ddnsto.com', channel = 'ddnsto-services-v1';
const requestId = `${Date.now()}-${crypto.getRandomValues(new Uint32Array(1))[0].toString(36)}`;
const src = `${origin}/bind/services/?requestId=${requestId}#/services-add?${new URLSearchParams({ requestId, parentOrigin: window.location.origin })}`;
const frame = ref<HTMLIFrameElement>(), height = ref(440), message = ref('正在连接授权页面…');
let disposed = false, authorized = props.mode === 'sync' && !!props.background, reviewing = false;
const outcomes = new Set<string>(), confirmed = new Map<string, Link>(), conflicts = new Set<string>(), revised = new Map<string, string>();
const replacements = new Map<string, {prefix: string; url: string}>(), operations = new Set<string>();
let timer: ReturnType<typeof setTimeout>;
function send(data: Record<string, unknown>) { if (!disposed) frame.value?.contentWindow?.postMessage({ channel, requestId, ...data }, origin); }
async function receive(event: MessageEvent) {
    const data = event.data;
    if (disposed || event.origin !== origin || event.source !== frame.value?.contentWindow || !data || data.channel !== channel || data.requestId !== requestId) return;
    if (data.type === 'ready') {
        send({ type: 'init', mode: props.mode || 'device', routerUid: props.mode === 'sync' ? props.uid : undefined, background: !!props.background, accountCheck: props.mode === 'sync' && !props.background, queryOnly: !!props.queryOnly, queryOnlyIds: props.queryOnlyIds, partialResults: true, pendingRecovery: !!props.resetPending,
            targets: props.mode === 'sync' && !props.background ? props.targets.map(syncWireTarget) : props.targets.map(t => { const u = new URL(t.localAddress); return { ...t, protocol: u.protocol.slice(0, -1), localAddress: u.host + (u.pathname === '/' ? '' : u.pathname) }; }),
            colors: props.mode === 'sync' && !props.background && document.body.getAttribute('theme') === 'dark' ? { surface: '#2c2c2c', accent: '#91b9ff', border: '#414b59', text: '#e6ebf3', muted: '#b1bdce' } : { surface: '#ffffff', accent: '#315dff', border: '#e2e8f0', text: '#334155', muted: '#718096', warning: '#885500', danger: '#b42318', 'danger-bg': '#fff1f0', 'scroll-thumb': '#bbbbbb', 'scroll-track': '#ffffff', 'scroll-hover': '#999999' } });
    } else if (data.type === 'initialized') { if (!props.background) clearTimeout(timer); message.value = ''; }
    else if (data.type === 'resize' && Number.isFinite(data.height) && data.height >= 100 && data.height <= 20000) height.value = Math.min(650, Math.ceil(data.height));
    else if (props.mode === 'sync' && !props.background && data.type === 'account-check') {
        if (typeof data.operationId !== 'string' || operations.has(data.operationId)) return;
        operations.add(data.operationId); authorized = false;
        try {
            if (!props.checkAccount || typeof data.token !== 'string' || !data.token.trim()) throw new Error('扫码授权信息不完整。');
            await props.checkAccount(data.token);
            if (disposed) return;
            authorized = true;
            send({ type: 'device-reply', operationId: data.operationId, ok: true });
        } catch {
            send({ type: 'device-reply', operationId: data.operationId, ok: false, code: 'account-check-failed', message: '无法核实绑定账号，请使用本设备原绑定账号扫码，并检查设备连接。' });
        }
    }
    else if (props.background && ['auth-required', 'sync-failed'].includes(data.type)) emit('close');
    else if (props.mode !== 'sync' && ['device-auth', 'before-create', 'write-rejected', 'reset-pending'].includes(data.type)) {
        if (typeof data.operationId !== 'string' || operations.has(data.operationId)) return;
        operations.add(data.operationId);
        try {
            let routerUid: string | undefined;
            if (data.type === 'device-auth') {
                authorized = false; confirmed.clear();
                if (!props.authorize || typeof data.token !== 'string' || !data.token || typeof data.sign !== 'string' || !data.sign) throw new Error('扫码授权信息不完整。');
                routerUid = await props.authorize(data.token); if (disposed) return; authorized = true;
            } else {
                if (!authorized) throw new Error('请先完成本次扫码授权。');
                if (data.type === 'before-create') {
                    if (!props.beforeCreate || typeof data.prefix !== 'string') throw new Error('无法确认创建状态。');
                    await props.beforeCreate(data.prefix);
                } else if (data.type === 'reset-pending') {
                    if (!props.resetPending || typeof data.prefix !== 'string' || !props.targets.some(t => (revised.get(t.id) || t.domainPrefix) === data.prefix)) throw new Error('待确认服务不匹配。');
                    await props.resetPending(data.prefix);
                } else { if (!props.rejected) throw new Error('无法确认创建状态。'); await props.rejected(); }
            }
            send({ type: 'device-reply', operationId: data.operationId, ok: true, routerUid });
        } catch (error) { send({ type: 'device-reply', operationId: data.operationId, ok: false, message: String(error) }); }
    } else if (data.type === 'close') emit('close');
    else if (!authorized) { return; }
    else if (props.mode === 'sync' && data.type === 'synced') {
        if (!props.background) {
            try { emit('synced', parseSignedSync(props.targets, data)); }
            catch (error) { message.value = String(error); }
            return;
        }
        if (!Array.isArray(data.results) || data.results.length !== props.targets.length) return;
        const links: Link[] = [];
        for (const target of props.targets) {
            const matches = data.results.filter((r: any) => r?.id === target.id);
            if (matches.length !== 1) return;
            const result = matches[0], url = safeUrl(result.url);
            if (result.status === 'deleted') continue;
            if (result.status !== 'success' || !url || (target.id !== 'device' && result.prefix !== target.domainPrefix)) return;
            links.push({ ...target, domainPrefix: result.prefix, url, localAddress: safeUrl(result.target) || target.localAddress });
        }
        emit('synced', links);
    } else if (props.mode !== 'sync' && data.type === 'started') { reviewing = false; confirmed.clear(); replacements.clear(); conflicts.clear(); outcomes.clear(); }
    else if (props.mode !== 'sync' && data.type === 'retry-targets') {
        if (!Array.isArray(data.edits) || !data.edits.length || data.edits.length !== conflicts.size) return;
        const edits = new Map<string, string>();
        for (const edit of data.edits) { if (!edit || !conflicts.has(edit.id) || edits.has(edit.id) || !validPrefix(edit.prefix)) return; edits.set(edit.id, edit.prefix); }
        const prefixes = props.targets.map(t => edits.get(t.id) || revised.get(t.id) || t.domainPrefix);
        if (new Set(prefixes).size !== prefixes.length) return;
        for (const [id, prefix] of edits) revised.set(id, prefix);
        emit('revise', props.targets.map(t => ({...t, domainPrefix: revised.get(t.id) || t.domainPrefix})));
    } else if (props.mode !== 'sync' && ['result', 'review-result'].includes(data.type)) {
        const result = data.result, target = props.targets.find(t => t.id === result?.id);
        if (!target || !['ready','success','failed','uncertain','skipped','replacement-required'].includes(result.status)) return;
        if (data.type === 'review-result') reviewing = true;
        const url = safeUrl(result.url);
        if (result.status === 'replacement-required') {
            if (!url || typeof result.prefix !== 'string') return;
            replacements.set(target.id, { prefix: result.prefix, url }); outcomes.add(target.id); confirmed.delete(target.id); return;
        }
        if (replacements.has(target.id)) return;
        if (result.status !== 'success') {
            if (result.status === 'failed' && result.code === 'prefix-conflict') conflicts.add(target.id); else conflicts.delete(target.id);
            outcomes.add(target.id); confirmed.delete(target.id);
        } else if (url && result.prefix === (revised.get(target.id) || target.domainPrefix)) {
            outcomes.add(target.id); confirmed.set(target.id, { ...target, domainPrefix: result.prefix, url });
        }
    } else if (props.mode !== 'sync' && data.type === 'replacement-accepted') {
        const result = data.result, pending = replacements.get(result?.id), target = props.targets.find(t => t.id === result?.id);
        if (!target || !pending || result.status !== 'success' || result.prefix !== pending.prefix || safeUrl(result.url) !== pending.url) return;
        revised.set(target.id, pending.prefix); confirmed.set(target.id, { ...target, domainPrefix: pending.prefix, url: pending.url }); replacements.delete(target.id);
    } else if (props.mode !== 'sync' && data.type === 'complete' && confirmed.size > 0 && props.targets.length && props.targets.every(t => outcomes.has(t.id))) emit('complete', [...confirmed.values()]);
}
onMounted(() => { window.addEventListener('message', receive); timer = setTimeout(() => { if (props.background) emit('close'); else message.value = '授权页面连接超时，请关闭后重新打开。'; }, props.background ? 45000 : 20000); });
onUnmounted(() => { disposed = true; clearTimeout(timer); window.removeEventListener('message', receive); });
</script>
<style scoped>
.frame-status { margin: 0; padding: 12px 24px; }
iframe { display: block; width: 100%; border: 0; max-height: calc(90dvh - 140px); }
iframe[hidden] { display: none; }
</style>
