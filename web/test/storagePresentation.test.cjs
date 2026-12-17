const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const moduleUnderTest={exports:{}};
vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/presentation.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:moduleUnderTest,exports:moduleUnderTest.exports,Date,Intl,Number,Map,Set});
const {storageGroups,sourceInResource,descendsFrom,localTime,percentage,reasonText,operationName}=moduleUnderTest.exports;
const r=(id,kind,parents=[],owner='system',details={})=>({id,kind,parents,owner,details,name:id});
test('pool display assigns each object to one VG and preserves missing or ambiguous ancestry',()=>{
 const rows=[r('pv','partition'),r('a','vg',['pv']),r('b','vg',['pv']),r('pool','thin-pool',['a']),r('vol','lv',['pool']),r('orphan','lv',['gone']),r('ambiguous','lv',['a','b']),r('meta','lv',['a'],'system',{lv_role:'metadata'})];
 const {groups,unassigned}=storageGroups(rows);
 assert.equal(groups.length,2);assert.deepEqual(Array.from(groups[0].items,x=>x.id),['a','pool','vol']);
 assert.deepEqual(Array.from(unassigned,x=>x.id),['orphan','ambiguous']);
 const displayed=[...groups.flatMap(g=>g.items),...unassigned].map(x=>x.id);assert.equal(new Set(displayed).size,displayed.length);assert.equal(rows.length,8);
});
test('recovery scoping does not borrow a sibling VG on the same physical source',()=>{
 const rows=[r('pv','partition'),r('a','vg',['pv']),r('b','vg',['pv']),r('va','lv',['a']),r('vb','lv',['b']),r('host','vg',['pv'],'incus')];
 assert.equal(sourceInResource({resourceId:'va',owner:'system'},rows[1],rows),true);
 assert.equal(sourceInResource({resourceId:'vb',owner:'system'},rows[1],rows),false);
 assert.equal(sourceInResource({resourceId:'pv',owner:'lighthost'},rows[5],rows),true);
 assert.equal(sourceInResource({resourceId:'pv',owner:'system'},rows[5],rows),false);
 assert.equal(sourceInResource({resourceId:'missing',owner:'system'},rows[1],rows),false);
 assert.equal(descendsFrom('x','missing',[r('x','lv',['y']),r('y','lv',['x'])]),false);
});
test('presentation keeps unknown distinct, rounds only known percentages, and formats local dates',()=>{
 assert.equal(percentage(null),'未知');assert.equal(percentage(NaN),'未知');assert.equal(percentage(0), '0%');assert.equal(percentage(10.2294921875),'10.2%');
 const value='2026-11-23T13:50:30.312292667Z';assert.equal(localTime(value),new Intl.DateTimeFormat(undefined,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false}).format(new Date(value)));
 assert.equal(localTime('bad'),'时间待核实');assert.equal(reasonText('EXT4_IDENTITY_REQUIRED: 需要唯一身份'),'需要唯一身份');assert.equal(reasonText('https://example/x'),'https://example/x');
 assert.equal(operationName('backup-create'),'备份所选目录');assert.equal(operationName('new-protocol'),'存储操作');
});
