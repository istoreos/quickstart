import type { Target } from './state';

// Classify the discovered endpoint, not a plugin-name allowlist. Editing a URL
// must not turn an unsupported discovered service into a supposedly ready one.
export function serviceEligibility(item: Target): { kind: 'direct' | 'adaptation' | 'unsupported'; reason: string } {
    let url: URL;
    try { url = new URL(item.localAddress); } catch { return { kind: 'unsupported', reason: '未识别到有效的网页入口。' }; }
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return { kind: 'unsupported', reason: '此入口不适用于网页远程访问。' };
    const reasons: string[] = [];
    if (url.pathname !== '/' || url.search || url.hash) reasons.push('当前网页入口带路径或参数，添加流程暂不支持；不能直接删掉路径。');
    if (item.separateRpc) reasons.push('网页与 RPC 接口分离，需要先适配接口连接和认证，仅添加网页域名无法完整使用。');
    return reasons.length ? { kind: 'adaptation', reason: reasons.join(' ') } : { kind: 'direct', reason: '' };
}
