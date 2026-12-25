const assert = require('node:assert/strict')
const esbuild = require('../web/node_modules/esbuild')

async function main() {
  const bundled = await esbuild.build({entryPoints: [require('node:path').resolve(__dirname, '../web/src/storage/diskLayout.ts')], bundle: true, platform: 'node', format: 'cjs', write: false, logLevel: 'silent'})
  const module = {exports: {}}
  new Function('module', 'exports', bundled.outputFiles[0].text)(module, module.exports)
  const {regionUse, regionLabel} = module.exports
  for (const filesystem of ['ext4', 'btrfs', 'exfat', 'ntfs']) {
    const part = {id: 'sdd1', kind: 'partition', name: 'quickstart', currentPath: '/dev/sdd1', parents: ['sdd'], owner: 'unknown', protected: false, mounts: [], filesystem}
    assert.equal(regionUse(part, [part]), 'files', `${filesystem} should be ordinary file storage`)
    assert.match(regionLabel(part, [part]), new RegExp(filesystem, 'i'))
  }
  console.log('ordinary file classification: EXT4, Btrfs, exFAT, NTFS passed')
}

main().catch(error => {console.error(error); process.exitCode = 1})
