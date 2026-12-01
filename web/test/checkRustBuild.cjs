const {readFileSync,readdirSync}=require('node:fs')
const assert=require('node:assert/strict')
const root='dist/rust-lite/luci-static/quickstart/'
const manifest=JSON.parse(readFileSync('dist/rust-lite/.vite/manifest.json','utf8'))
const all=readdirSync(root).filter(n=>n.endsWith('.js')).map(n=>readFileSync(root+n,'utf8')).join('\n')
assert.match(all,/system\/capabilities/)
for(const forbidden of ['/raid/list/','/guide/docker/status/','/nas/sandbox/','/lanctrl/v2/devices/','FastnetInstallDialog'])assert.ok(!all.includes(forbidden),forbidden)
assert.ok(!JSON.stringify(manifest).includes('FastnetInstallDialog'))
console.log('PASS: Rust entry and manifest exclude unimplemented business readers.')
