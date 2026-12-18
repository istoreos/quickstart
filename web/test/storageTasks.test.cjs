const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const moduleUnderTest={exports:{}};
vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/taskTypes.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:moduleUnderTest,exports:moduleUnderTest.exports,Error});
const {decodeTasks,taskStateName}=moduleUnderTest.exports;
const sample=()=>JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M02/initial/vm-task-fixture.json','utf8'));
test('real VM journal records preserve unknown and pending stages',()=>{const records=decodeTasks(sample());assert.equal(records[0].steps[0].state,'running');assert.equal(records[0].steps[1].state,'pending')});
test('task decoder rejects malformed records before replacing trusted task list',()=>{
 for(const change of [r=>r.push(r[0]),r=>r[0].steps.push(null),r=>r[0].plan.check.resources.push(null),r=>r[0].state='all-good',r=>r[0].createdAt=null,r=>r[0].steps[0].error={},r=>r[0].plan=null]){const records=sample();change(records);assert.throws(()=>decodeTasks(records))}
 assert.throws(()=>decodeTasks({}));
});

test('persisted reboot waiting is visible as active and never decoded as success',()=>{const records=sample();records[0].state='awaiting-reboot';records[0].steps[0].state='waiting';assert.equal(decodeTasks(records)[0].state,'awaiting-reboot');assert.equal(taskStateName('awaiting-reboot'),'等待重启核实');assert.equal(taskStateName('waiting'),'等待重启核实')});
