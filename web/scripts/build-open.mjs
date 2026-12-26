import {build} from 'esbuild'
import {fileURLToPath} from 'node:url'

const webRoot=fileURLToPath(new URL('../',import.meta.url))
await build({
 entryPoints:[fileURLToPath(new URL('../src/open/main.ts',import.meta.url))],
 outfile:fileURLToPath(new URL('../dist/luci-static/quickstart/open.js',import.meta.url)),
 bundle:true,format:'iife',platform:'browser',target:'es2015',minify:true,
 absWorkingDir:webRoot,
})
