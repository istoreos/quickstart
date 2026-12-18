const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
const moduleUnderTest={exports:{}};
vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/storage/recoveryClient.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:moduleUnderTest,exports:moduleUnderTest.exports,Error});
const {decodeBackups,decodeRecovery,guestBackupReason}=moduleUnderTest.exports;
const nativeBackup=()=>JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M10/faults/full-v3/backups-status.json','utf8'));
test('native backup history retains unknown jobs and restores after a worker crash',()=>{
 const value=nativeBackup();
 assert.ok(value.state.jobs.length&&value.state.restores.length);
 value.state.jobs[0].state='unknown';value.state.restores[0].state='unknown';
 const decoded=decodeBackups(value);
 assert.equal(decoded.state.jobs[0].state,'unknown');assert.equal(decoded.state.restores[0].state,'unknown');
});
test('malformed backup rows are rejected before replacing readable history',()=>{
 decodeBackups(nativeBackup());
 for(const change of [v=>v.state.jobs.push(null),v=>v.state.jobs[0].state='probably-fine',v=>v.state.jobs[0].parameters.repository=null,v=>v.state.restores[0].proof={method:'trust-me'}]){
  const value=nativeBackup();change(value);assert.throws(()=>decodeBackups(value));
 }
});
test('native recovery history validates actual pool-space samples and rejects malformed samples',()=>{
 const value=JSON.parse(fs.readFileSync('docs/archive/evidence/storage-production/M10/faults/view/recovery-after.json','utf8'));
 const decoded=decodeRecovery(value);
 assert.ok(decoded.points.length);
 const sampled=structuredClone(value);
 const pool={sampledAt:new Date().toISOString(),state:'fresh',dataUsedBlocks:'1803',dataTotalBlocks:'12780',metadataUsedBlocks:'430',metadataTotalBlocks:'2048'};
 sampled.points[0].space={before:pool,after:{...pool,dataUsedBlocks:'1287'},state:'fresh'};
 assert.equal(decodeRecovery(sampled).points[0].space.after.dataUsedBlocks,'1287');
 sampled.points[0].space.after.dataUsedBlocks='unknown';assert.throws(()=>decodeRecovery(sampled));
});

test('VM unsupported outcomes remain visible and block only the matching point and policy',()=>{
 const status=nativeBackup(),job=status.state.jobs[0];
 job.parameters.source.kind='virtual_machine';job.parameters.guestPolicy='single-disk-ext4-v1';job.state='failed';job.error='GUEST_LAYOUT_UNSUPPORTED: NTFS';
 const source=job.parameters.source,point=job.parameters.point;
 assert.equal(guestBackupReason(source,point,decodeBackups(status)),job.error);
 assert.equal(guestBackupReason(source,{...point,id:'other'},status),'');
 job.parameters.guestPolicy='future-policy';assert.equal(guestBackupReason(source,point,status),'');
 assert.match(guestBackupReason(source,{...point,managedDiskCount:1},status),/额外受管磁盘/);
 const malformed=nativeBackup();malformed.state.jobs[0].parameters.guestPolicy={};assert.throws(()=>decodeBackups(malformed));
});
