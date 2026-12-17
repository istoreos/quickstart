const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript')
const moduleState={exports:{}}
vm.runInNewContext(ts.transpileModule(fs.readFileSync('web/src/design/storageRecoveryReviewState.ts','utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText,{module:moduleState,exports:moduleState.exports})
const {recoveryMountState}=moduleState.exports
const volume={attached:true,filesystem:{format:'ext4',trusted:true,binding:{name:'Docker'}},mountPreview:{path:'/mnt/docker-example',verified:true}}

test('verified Docker mount enables the recovery review without a manual demo override',()=>{
 assert.equal(recoveryMountState(volume),'mounted')
 assert.equal(recoveryMountState(volume,'unknown'),'unknown')
})
test('unverified mounts and referenced offline volumes stay blocked',()=>{
 assert.equal(recoveryMountState({...volume,mountPreview:{...volume.mountPreview,verified:false}}),'unknown')
 assert.equal(recoveryMountState({...volume,filesystem:{...volume.filesystem,trusted:false}}),'unknown')
 assert.equal(recoveryMountState({...volume,mountPreview:undefined}),'unknown')
 assert.equal(recoveryMountState({attached:false,filesystem:{format:'ext4',trusted:true}}),'offline')
})
