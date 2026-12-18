const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const {parse,compileScript}=require('@vue/compiler-sfc'),{createSSRApp}=require('vue'),{renderToString}=require('@vue/server-renderer');
const cache=new Map();
function load(name){
 if(name==='vue'||name==='vue/server-renderer')return require(name);
 if(name==='/@/plugins/i18n')return {useGettext:()=>({$gettext:text=>text})};
 if(cache.has(name))return cache.get(name).exports;
 const m={exports:{}};cache.set(name,m);
 const filename='web/src/storage/'+name;
 const source=name.endsWith('.vue')?compileScript(parse(fs.readFileSync(filename,'utf8')).descriptor,{id:'recovery-scope-test',inlineTemplate:true,templateOptions:{ssr:true}}).content:fs.readFileSync(filename+'.ts','utf8');
 vm.runInNewContext(ts.transpileModule(source,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.startsWith('./')?p.slice(2):p),Map,Set,Number,Intl,Date,console});return m.exports;
}
const Overview=load('StorageResourceOverview.vue').default;
const inventory=JSON.parse(fs.readFileSync('web/src/design/storageCurrentReadOnlyFixture.json','utf8')).inventory;
async function menu(resource,resources=inventory.resources){
 const app=createSSRApp(Overview,{resource,resources,canManage:true,blocked:false,fresh:true,filesReady:true,sharingReady:true});
 app.component('router-link',{template:'<a><slot /></a>'});
 return renderToString(app);
}
test('real EXT4 disk, partition and filesystem menus do not advertise recovery points',async()=>{
 const rows=inventory.resources.filter(r=>(r.kind==='partition'&&r.currentPath==='/dev/sdb1')||(r.currentPath==='/dev/sdc'&&['disk','filesystem'].includes(r.kind)));
 assert.ok(rows.some(r=>r.protected)&&rows.some(r=>!r.protected));
 for(const r of rows)assert.doesNotMatch(await menu(r),/恢复点与备份/,`${r.kind} ${r.currentPath}`);
});
test('ordinary file partition exposes the product-approved partition actions directly',async()=>{
 const source=inventory.resources.find(r=>r.kind==='partition'&&!r.protected&&inventory.resources.some(f=>f.kind==='filesystem'&&f.parents.includes(r.id)&&f.mounts.length));
 const disk=inventory.resources.find(r=>r.kind==='disk'&&r.details?.blockType!=='loop'&&!r.protected);
 const file=source&&inventory.resources.find(f=>f.kind==='filesystem'&&f.parents.includes(source.id)&&f.mounts.length);
 assert.ok(source&&disk&&file);
 const partition={...source,id:'partition:ordinary-product-actions',parents:[disk.id],currentPath:'/dev/product1'};
 const filesystem={...file,id:'filesystem:ordinary-product-actions',parents:[partition.id]};
 const html=await menu(partition,[...inventory.resources,partition,filesystem]);
 assert.match(html,/调整此分区/);
 assert.match(html,/其他存储用途/);
 assert.match(html,/硬盘健康与检测/);
 assert.match(html,/重新规划整块硬盘/);
 assert.doesNotMatch(html,/空间使用|资源更多操作|文件位置与共享/);
});
test('legacy whole-disk filesystem offers the familiar partition adjustment migration',async()=>{
 const disk=inventory.resources.find(r=>r.kind==='disk'&&r.details?.blockType!=='loop'&&!r.protected);
 const source=inventory.resources.find(r=>r.kind==='partition'&&!r.protected&&inventory.resources.some(f=>f.kind==='filesystem'&&f.parents.includes(r.id)));
 const file=source&&inventory.resources.find(f=>f.kind==='filesystem'&&f.parents.includes(source.id));
 assert.ok(disk&&file);
 const wholeDisk={...disk,id:'disk:whole-filesystem',currentPath:'/dev/product-whole',partitionTable:'',filesystem:'ext4'};
 const filesystem={...file,id:'filesystem:whole-filesystem',parents:[wholeDisk.id],currentPath:wholeDisk.currentPath,mounts:['/mnt/whole']};
 const html=await menu(filesystem,[...inventory.resources,wholeDisk,filesystem]);
 assert.match(html,/整盘文件系统/);
 assert.match(html,/调整此分区/);
 assert.match(html,/兼容旧布局/);
 assert.match(html,/重新规划整块硬盘/);
 assert.match(html,/硬盘健康与检测/);
 assert.doesNotMatch(html,/其他存储用途|重新规划存储用途|资源更多操作/);
 assert.doesNotMatch(html,/分区已挂载|该分区/);
 assert.doesNotMatch(html,/挂载目录/);
});
test('managed LVM menus retain recovery records independently of current write availability',async()=>{
 const lv=inventory.resources.find(r=>r.kind==='lv'&&r.owner==='system'&&r.details?.systemVolumeID);
 assert.ok(lv);
 assert.match(await menu(lv),/恢复点与备份/);
 assert.match(await menu({...lv,readState:'stale'}),/恢复点与备份/);
 const fsr=inventory.resources.find(r=>r.kind==='filesystem'&&r.parents.includes(lv.id));assert.ok(fsr);
 assert.match(await menu(fsr),/恢复点与备份/);
});
test('recovery scoping distinguishes EXT4 on a managed LV from standalone EXT4 and sibling volumes',()=>{
 const {sourceInResource,recoveryScopeResource}=load('presentation');
 const rows=inventory.resources,lv=rows.find(r=>r.kind==='lv'&&r.owner==='system'&&r.details?.systemVolumeID),fsr=rows.find(r=>r.kind==='filesystem'&&r.parents.includes(lv.id)),source={resourceId:lv.id,owner:'system'};
 assert.equal(sourceInResource(source,fsr,rows),true);
 const plain=rows.find(r=>r.currentPath==='/dev/sdc'&&r.kind==='filesystem');assert.ok(plain);
 assert.equal(recoveryScopeResource(plain,rows),undefined);
 assert.equal(sourceInResource({resourceId:plain.id,owner:'system'},plain,rows),false);
 assert.equal(sourceInResource(source,{...fsr,parents:['missing']},rows),false);
 assert.equal(sourceInResource(source,{...fsr,parents:[lv.id,'other']},rows),false);
 assert.equal(sourceInResource({...source,owner:'lighthost'},fsr,rows),false);
 const sibling=rows.find(r=>r.kind==='lv'&&r.id!==lv.id&&r.owner==='system');assert.ok(sibling);
 assert.equal(sourceInResource({...source,resourceId:sibling.id},fsr,rows),false);
 assert.equal(recoveryScopeResource({...lv,owner:'foreign'},rows),undefined);
});
