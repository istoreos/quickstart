const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const cache=new Map();function load(name){if(cache.has(name))return cache.get(name);const m={exports:{}};cache.set(name,m.exports);vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/'+name+'.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.replace('./','')),Date,Intl,Number,Map,Set,Error,fetch:()=>{throw Error('unexpected request')}});return m.exports}
const {dailyTitle,inStorageScope,isTestResource}=load('daily'),{decodeLoopStatus,decodeLoopPreview}=load('loopClient');
const r=(id,kind,parents=[],extra={})=>({id,kind,parents,owner:'system',name:id,readState:'fresh',identity:{key:'key:'+id,reliable:true},consumers:[],details:{},...extra});
test('daily projection never hides unknown, missing or business-used test structures',()=>{
 const disk=r('loop','disk',[],{identity:{key:'test-image:one',reliable:true},details:{blockType:'loop'}}),vg=r('vg','vg',['loop']),rows=[disk,vg];
 assert.equal(isTestResource(vg,rows),true);assert.equal(inStorageScope(vg,rows,'daily'),false);assert.equal(inStorageScope(vg,rows,'test'),true);assert.equal(inStorageScope(vg,rows,'all'),true);
 assert.equal(inStorageScope({...disk,owner:'unknown'},rows,'daily'),false,'an enrolled unused disk has no business owner yet');
 for(const extra of [{owner:'unknown'},{owner:'foreign'},{readState:'stale'},{identity:{key:'known',reliable:false}}])assert.equal(inStorageScope({...vg,...extra},rows,'daily'),true);
 rows.push(r('lv','lv',['vg'],{consumers:[{id:'app:dockerd:one',purpose:'Docker'}]}));assert.equal(inStorageScope(vg,rows,'daily'),true);
 assert.equal(inStorageScope(r('orphan','vg',['missing']),rows,'daily'),true);assert.equal(rows.length,3);
});
test('source-aware names distinguish sibling file stores and application groups',()=>{
 const rows=[r('a','disk'),r('p1','partition',['a']),r('p2','partition',['a']),r('f1','filesystem',['p1']),r('f2','filesystem',['p2']),r('v1','vg',['p1']),r('v2','vg',['p2'])];
 assert.notEqual(dailyTitle(rows[3],rows),dailyTitle(rows[4],rows));assert.notEqual(dailyTitle(rows[5],rows),dailyTitle(rows[6],rows));assert.match(dailyTitle(rows[3],rows),/p1/);
 const loop=r('test','disk',[],{details:{blockType:'loop',imageName:'我的镜像',imagePurpose:'data'}});assert.equal(dailyTitle(loop,[loop]),'TEST');assert.equal(inStorageScope(loop,[loop],'daily'),true);
 const cycle=[r('x','vg',['y']),r('y','lv',['x'])];assert.equal(isTestResource(cycle[0],cycle),false);
});
test('Loop decoders reject incomplete permissions, identity and confirmation payloads',()=>{
 const image={id:'a'.repeat(32),name:'disk',purpose:'test',path:'/mnt/data/images/disk.img',bytes:'67108864',inode:'12',parentInode:'2',carrier:{resourceId:'fs',uuid:'uuid',mountPoint:'/mnt/data'},created:true,readOnly:false,autoAttach:false,phase:'detached'};
 const item={image,devices:[],state:'detached',consumers:[],allowed:{attach:'',detach:'not attached',forget:'',delete:''}};
 assert.equal(decodeLoopStatus({items:[item],capabilities:{}}).items.length,1);assert.throws(()=>decodeLoopStatus({items:[{...item,allowed:{}}],capabilities:{}}));assert.throws(()=>decodeLoopStatus({items:[item,item],capabilities:{}}));assert.throws(()=>decodeLoopStatus({items:[{...item,image:{...image,bytes:67108864}}],capabilities:{}}));
 const preview={plan:{signature:'signature',expiresAt:'2026-11-24T00:05:00Z'},image,impact:'retains file',confirmation:'',steps:['verify']};assert.equal(decodeLoopPreview(preview).image.id,image.id);assert.throws(()=>decodeLoopPreview({...preview,confirmation:undefined}));assert.throws(()=>decodeLoopPreview({...preview,plan:{signature:'signature',expiresAt:'unknown'}}));
});
