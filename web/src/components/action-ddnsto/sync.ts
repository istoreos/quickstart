import { serviceEligibility } from './eligibility';
import { safeUrl, type Target, type Link, type Draft } from './state';

export function manualSyncTargets(runtime: Target[], cached: Link[], draft: Draft | null): Target[] {
    const blocked = new Set(draft?.targets.map(t => t.id));
    const unsupported = new Set(runtime.filter(t => serviceEligibility(t).kind !== 'direct').map(t => t.id));
    const targets = new Map<string, Target>();
    for (const target of [...runtime, ...cached]) {
        if (!blocked.has(target.id) && !unsupported.has(target.id) && serviceEligibility(target).kind === 'direct') targets.set(target.id, { ...target });
    }
    if (targets.size > 50) throw new Error('待同步服务超过 50 项，请先核对服务列表。');
    return [...targets.values()];
}
// Do not serialize URL.host: it removes explicit :80 / :443 used by the cloud query.
export function syncWireTarget(target: Target) {
    if (serviceEligibility(target).kind !== 'direct') throw new Error('此服务入口不支持同步。');
    return { ...target, protocol: new URL(target.localAddress).protocol.slice(0, -1), localAddress: target.localAddress.replace(/\/$/, '') };
}
export function parseSignedSync(targets: Target[], data: { signed?: boolean; results?: any }): Link[] {
    if (data.signed !== true || !Array.isArray(data.results) || data.results.length !== targets.length) throw new Error('同步结果不完整，已保留原记录，请重试。');
    const links: Link[] = [];
    for (const target of targets) {
        const matches = data.results.filter((r: any) => r?.id === target.id);
        if (matches.length !== 1) throw new Error('同步服务不匹配，已保留原记录。');
        const result = matches[0];
        if (result.target !== undefined && (!safeUrl(result.target) || safeUrl(result.target) !== safeUrl(target.localAddress))) throw new Error('同步结果的内网地址不匹配。');
        if (result.status === 'deleted') continue;
        const url = safeUrl(result.url);
        if (result.status !== 'success' || !url || typeof result.prefix !== 'string' || !/^[a-z\d](?:[a-z\d-]*[a-z\d])?$/i.test(result.prefix)) throw new Error('域名同步结果无效，已保留原记录。');
        links.push({ ...target, url, domainPrefix: result.prefix });
    }
    return links;
}
export function mergeSyncedLinks(current: Link[], snapshot: Link[], targets: Target[], values: Link[], blocked: string[]): Link[] {
    const protectedIds = new Set(blocked);
    for (const id of new Set([...current, ...snapshot].map(t => t.id))) {
        if (JSON.stringify(current.find(t => t.id === id)) !== JSON.stringify(snapshot.find(t => t.id === id))) protectedIds.add(id);
    }
    return [...current.filter(t => protectedIds.has(t.id) || !targets.some(s => s.id === t.id)), ...values.filter(t => !protectedIds.has(t.id))];
}
