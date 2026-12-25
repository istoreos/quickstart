const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const {parse,compileScript}=require('@vue/compiler-sfc'),{createSSRApp}=require('vue'),{renderToString}=require('@vue/server-renderer');
const cache=new Map();
function load(name){
 if(name==='vue'||name==='vue/server-renderer')return require(name);if(name==='/@/plugins/i18n')return {useGettext:()=>({$gettext:s=>s})};
 if(cache.has(name))return cache.get(name).exports;const m={exports:{}};cache.set(name,m);
 const source=fs.readFileSync('web/src/storage/'+name+(name.endsWith('.vue')?'':'.ts'),'utf8');
 const code=name.endsWith('.vue')?compileScript(parse(source).descriptor,{id:'mount-qualification',inlineTemplate:true,templateOptions:{ssr:true}}).content:source;
 vm.runInNewContext(ts.transpileModule(code,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:m,exports:m.exports,require:p=>load(p.startsWith('./')?p.slice(2):p),Map,Set,Number,Date,Intl,console});return m.exports;
}
const captured=JSON.parse(fs.readFileSync('docs/product/ui-design/storage-unmount-identity-20261126/source.json','utf8'));
const disk=captured.resources.find(r=>r.kind==='disk'),filesystem=captured.resources.find(r=>r.kind==='filesystem');
const {mountOperationIssue}=load('mountQualification'),access={fresh:true,canManage:true};
test('captured VM UUID is present but the backend denial disables mount and unmount with an accurate reason',()=>{
 assert.ok(filesystem.identity.uuid);assert.equal(disk.identity.reliable,false);
 for(const op of ['mount','unmount'])assert.match(mountOperationIssue(disk,filesystem,op,access),/已读到 EXT4 文件系统 UUID.*来源设备缺少可信身份/);
});
test('mount qualification follows backend operation facts without overriding duplicate UUID, privilege or expiry restrictions',()=>{
 const valid=structuredClone(disk);valid.operations=valid.operations.map(o=>({...o,allowed:true,reasons:[]}));
 assert.equal(mountOperationIssue(valid,filesystem,'unmount',access),'');
 assert.ok(mountOperationIssue(valid,filesystem,'unmount',{fresh:false,canManage:true}));
 assert.ok(mountOperationIssue(valid,filesystem,'unmount',{fresh:true,canManage:false}));
 assert.ok(mountOperationIssue(valid,filesystem,'unmount',{...access,blocked:true}));
 const duplicate=structuredClone(disk);duplicate.operations=[{name:'unmount',allowed:false,reasons:[{code:'OPERATION_UNAVAILABLE',message:'FILESYSTEM_IDENTITY_AMBIGUOUS: 存在重复文件系统UUID，暂停修改'}]}];
 assert.match(mountOperationIssue(duplicate,filesystem,'unmount',access),/重复/);
});
test('actual unmount form shows the qualification before preflight and disables its action',async()=>{
 const app=createSSRApp(load('StorageMountFlow.vue').default,{resource:disk,filesystem,operation:'unmount',...access});
 const html=await renderToString(app);assert.match(html,/已读到 EXT4 文件系统 UUID/);assert.match(html,/<button[^>]*disabled[^>]*>核对卸载<\/button>/);
});
test('existing NTFS mount and unmount use independent operation qualifications',()=>{
 const part={...structuredClone(disk),filesystem:'ntfs',readState:'fresh',identity:{...disk.identity,reliable:true},operations:[{name:'mount-filesystem',allowed:true,reasons:[]},{name:'unmount-filesystem',allowed:true,reasons:[]}]};
 const fs={...structuredClone(filesystem),filesystem:'ntfs',identity:{...filesystem.identity,uuid:'1234567890ABCDEF'}};
 assert.equal(mountOperationIssue(part,fs,'mount',access),'');
 assert.equal(mountOperationIssue(part,fs,'unmount',access),'');
 part.operations[0]={name:'mount-filesystem',allowed:false,reasons:[{code:'CAPABILITY_UNAVAILABLE',message:'内核尚未报告 ntfs3 挂载能力'}]};
 assert.match(mountOperationIssue(part,fs,'mount',access),/ntfs3/);
 assert.equal(mountOperationIssue(part,fs,'unmount',access),'');
});
