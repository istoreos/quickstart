// DESIGN ONLY: one entry decision for the map and whole-disk overview.
import {workbench,type Drive} from './storageWorkbenchPrototype'
import {diskHardware} from './storageDiskIdentityPrototype'
import {createDiskEditor,gptRebuildIssue,hasDiskStorageRegistration} from './storageDiskEditorPrototype'
// Not "nothing mounted". Require a fresh, complete unallocated layout and a
// known table/signature result. Small GPT/MBR metadata margins are not partitions.
export function isWholeUnallocated(d:Drive){
 if(!workbench.drives.includes(d)||!d.connected||workbench.readState!=='fresh'||d.loop||diskHardware(d).error||!Number.isFinite(d.size)||d.size<=0||!d.parts.length||hasDiskStorageRegistration(d))return false
 if(d.partitionTable==='gpt'){if(d.layoutProof&&d.layoutProof!=='empty')return false}
 else if(!(d.partitionTable==='none'&&d.layoutProof==='empty'||d.partitionTable==='mbr'&&d.layoutProof==='mbr-primary'))return false
 const parts=[...d.parts].sort((a,b)=>a.start-b.start),margin=4/1024
 if(new Set(parts.map(p=>p.id)).size!==parts.length)return false
 for(let i=0;i<parts.length;i++){
  const p=parts[i]
  if(p.kind!=='free'||p.fs!=='—'||p.mount||p.owner||p.protected||p.readOnly||p.consumers?.length||!Number.isFinite(p.start)||!Number.isFinite(p.size)||p.start<0||p.size<=0||p.start+p.size>d.size+1e-8)return false
  if(i&&Math.abs(parts[i-1].start+parts[i-1].size-p.start)>1e-8)return false
 }
 return parts[0].start<=margin+1e-8&&parts.at(-1)!.start+parts.at(-1)!.size>=d.size-margin-1e-8
}
export function emptyDiskPrimary(d:Drive){
 if(!isWholeUnallocated(d))return undefined
 return d.partitionTable==='gpt'
  ?{kind:'create' as const,label:'创建分区',issue:createDiskEditor(d).occupancyIssue.value}
  :{kind:'gpt' as const,label:'初始化并创建分区',issue:gptRebuildIssue(d)}
}
