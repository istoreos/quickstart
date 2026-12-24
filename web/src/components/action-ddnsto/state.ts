import { reactive } from 'vue';
import request from '/@/request';
export type Target = { id: string; name: string; localAddress: string; domainPrefix?: string; protocol?: string; note?: string; running?: boolean; warning?: string; separateRpc?: boolean; configUrl?: string };
export type Link = Target & { url: string };
export type Draft = { targets: Target[]; pending: boolean; pendingIds?: string[] };
export function pendingDraftIds(draft: Draft | null): string[] {
    if (!draft) return [];
    return draft.pendingIds === undefined ? (draft.pending ? draft.targets.map(t => t.id) : []) : draft.pendingIds.filter(id => draft.targets.some(t => t.id === id));
}
export const ddnsto = reactive({ loading: true, error: '', uid: '', runtime: undefined as GuideDdntoConfig['runtime'], draft: null as Draft | null, links: [] as Link[] });
export const validPrefix = (value: unknown): value is string => typeof value === 'string' && /^[a-z0-9][a-z0-9-]{4,28}[a-z0-9]$/.test(value);
export function safeUrl(value: unknown) {
    try { const u = new URL(typeof value === 'string' ? value : ''); return ['http:', 'https:'].includes(u.protocol) && !u.username && !u.password ? u.href : ''; } catch { return ''; }
}
export function resultData(response: any) {
    const data = response?.data;
    if (!data || data.error || (data.success != null && data.success !== 0)) throw new Error(data?.error || '设备请求失败，请重试。');
    return data.result;
}
export function readDraft(raw: string): Draft | null {
    if (!raw) return null;
    const value = JSON.parse(raw);
    if (!value) return null;
    if (!Array.isArray(value.targets) || !value.targets.length || value.targets.length > 5 || new Set(value.targets.map((t: Target) => t.id)).size !== value.targets.length || value.targets.some((t: Target) => !t.id || !t.name || !validPrefix(t.domainPrefix) || !safeUrl(t.localAddress))) throw new Error('待扫码记录格式无效，请检查配置。');
    if (value.pendingIds !== undefined && (!Array.isArray(value.pendingIds) || value.pendingIds.some((id: unknown) => typeof id !== 'string' || !value.targets.some((t: Target) => t.id === id)))) throw new Error('待确认服务记录格式无效。');
    const draft = { targets: value.targets, pending: value.pending === true, pendingIds: value.pendingIds };
    const pendingIds = pendingDraftIds(draft);
    return { ...draft, pending: pendingIds.length > 0, pendingIds };
}
let refreshing: Promise<void> | undefined;
export function refreshDdnsto() {
    if (refreshing) return refreshing;
    refreshing = (async () => {
        try {
            const config = resultData(await request.Guide.DdntoConfig.GET()) as GuideDdntoConfig;
            if (!config.runtime) throw new Error('请更新测试页面的后端后重试。');
            ddnsto.runtime = config.runtime; ddnsto.uid = config.deviceId || ''; ddnsto.draft = readDraft(config.runtime.draft);
            ddnsto.links = readLinks(ddnsto.uid);
            ddnsto.error = '';
        } catch (error) { ddnsto.error = String(error); }
        finally { ddnsto.loading = false; refreshing = undefined; }
    })();
    return refreshing;
}
export async function saveDraft(draft: Draft | null, expected = ddnsto.runtime?.draft) {
    if (expected === undefined) throw new Error('请刷新后重试。');
    const raw = JSON.stringify(draft);
    resultData(await request.DdnstoDraft.save(raw, expected));
    if (ddnsto.runtime) ddnsto.runtime.draft = raw;
    ddnsto.draft = draft;
}
export function saveLinks(links: Link[], uid: string, replace = false) {
    const merged = replace ? links : [...readLinks(uid).filter(l => !links.some(n => n.id === l.id)), ...links];
    localStorage.setItem(`quickstart:ddnsto-links:${uid}`, JSON.stringify(merged));
    ddnsto.links = merged;
}

export function readLinks(uid: string): Link[] {
    try {
        const values = JSON.parse(localStorage.getItem(`quickstart:ddnsto-links:${uid}`) || '[]');
        return Array.isArray(values) ? values.filter(l => l?.id && safeUrl(l.url)).slice(0, 5) : [];
    } catch { return []; }
}
