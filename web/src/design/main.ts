// Install the isolated transport before importing components that request data.

import { installFixtures } from './fixtures'
import contract from '../../../docs/contracts/fastnet-card.json'
installFixtures()
window.vue_base = '/'
window.vue_lang = new URLSearchParams(location.search).get('lang') || 'zh-cn'
window.quickstart_features = ['dockerd', 'sandbox', 'ota', 'ttyd']
window.quickstart_configs = { update: { disable: true }, deviceInventoryV2: true, ttyd: {port:7681,ssl:false} }
void fetch('/luci-static/fastnet/quickstart/preview-manifest.json').then(async r=>r.headers.get('content-type')?.includes('application/json')?r.json():contract.manifest).catch(()=>contract.manifest).then(manifest=>{(window as any).__quickstartPreviewCardManifest=manifest;return import('./mount')}).then(({mount})=>mount())
