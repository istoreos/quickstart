const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),esbuild=require('esbuild');
test('production es2015 transformation preserves exact BigInt volume capacity and alignment errors',()=>{
 const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);const code=esbuild.transformSync(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{loader:'ts',format:'cjs',target:'es2015',logLevel:'silent'}).code;vm.runInNewContext(code,{module:m,exports:m.exports,require:p=>load(p.replace('./',''))});return m.exports}
 const m={exports:load('poolView')};
 assert.equal(m.exports.volumeBytes('20','MiB'),'20971520');
 assert.throws(()=>m.exports.volumeBytes('17','MiB'),/4 MiB 对齐/);
 assert.equal(m.exports.volumeBytes('0.0625','GiB'),'67108864');
 assert.equal(m.exports.volumeBytes('9007199254740992','GiB'),'9671406556917033397649408');
});
