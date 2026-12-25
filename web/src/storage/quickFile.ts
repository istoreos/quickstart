import {plannedFree,resourceBounds,type EditorRange} from './diskEditorDraft'
import {mdLayoutIssue,wholeUnallocated} from './diskLayout'
import type {EditorPreview} from './diskEditorClient'
import type {StorageResource} from './types'

export function quickFileBudget(disk:StorageResource,target:StorageResource,resources:StorageResource[]):EditorRange|undefined {
 const whole=target.id===disk.id&&wholeUnallocated(disk,resources)
 if(!whole&&(target.kind!=='unallocated-range'||!target.parents.includes(disk.id)))return
 try{return plannedFree(disk,resources.filter(r=>r.parents.includes(disk.id)&&r.kind==='partition'),whole?undefined:target,[],4)[0]}catch{return}
}
export function quickFileIssue(disk:StorageResource,target:StorageResource,resources:StorageResource[],access:{fresh:boolean;canManage:boolean;blocked:boolean}):string {
 if(access.blocked)return '上次提交结果仍待核实，请先查询原任务。'
 if(!access.canManage)return '当前状态或操作权限尚未就绪。'
 if(!access.fresh||disk.readState!=='fresh'||target.readState!=='fresh')return '来源状态尚未核实，请重新读取。'
 if(disk.partitionTable==='gpt'&&disk.details?.gptHealth&&disk.details.gptHealth!=='healthy')return disk.details.gptHealth==='repairable-relocation'?'分区表需要整理，请先到磁盘管理检查修复方案。':'分区表状态尚未核实，请到磁盘管理查看诊断。'
 if(mdLayoutIssue(disk))return mdLayoutIssue(disk)
 if(!resources.some(r=>r.id===disk.id)||!resources.some(r=>r.id===target.id))return '原目标已离线或布局发生变化，请返回重新选择。'
 if(target.protected||target.readOnly||target.owner==='incus'||target.owner==='foreign')return '该范围受系统或所属模块保护，请前往磁盘管理核对。'
 const create=target.kind==='unallocated-range'||target.id===disk.id&&wholeUnallocated(disk,resources)
 if(create&&!quickFileBudget(disk,target,resources))return '对齐后空间不足16 MiB，或可用范围尚未核实。'
 if(!create&&target.kind!=='partition')return '此结构不能从快捷格式化入口处理。'
 if(!create&&target.mounts.length)return '请先在磁盘管理中正常卸载并检查占用，再格式化。'
 // The inventory's legacy prepare/format operations are EXT4-specific.
 // The editor preflight checks the selected filesystem and all write guards.
 return ''
}

// A succeeded task alone does not prove the requested filesystem, mount and
// UUID policy are visible. Keep the result pending until all facts agree.
export function quickFileResult(preview:EditorPreview,resources:StorageResource[],automatic:boolean,disk:StorageResource) {
 const op=preview.operations[0]
 if(preview.operations.length!==1||!op?.fsUUID||!op.mountPoint)return
 const block=resources.find(r=>r.kind==='partition'&&r.currentPath===op.expectedPath),bounds=block&&resourceBounds(block)
 const parent=resources.find(r=>r.id===disk.id&&['disk','md'].includes(r.kind))
 if(!parent||parent.readState!=='fresh'||!parent.identity.reliable||JSON.stringify(parent.identity)!==JSON.stringify(disk.identity)||!block||!block.parents.includes(parent.id)||block.protected||block.readState!=='fresh'||!block.identity.reliable||block.capacity.blockBytes!==op.bytes||!bounds||String(bounds.start)!==op.bounds.start||String(bounds.end)!==op.bounds.end)return
 const files=resources.filter(r=>r.kind==='filesystem'&&r.identity.uuid===op.fsUUID),fs=files[0]
 if(files.length!==1||!fs.parents.includes(block.id)||fs.filesystem!==op.filesystem||fs.readState!=='fresh'||!fs.identity.reliable||fs.mounts.length!==1||fs.mounts[0]!==op.mountPoint)return
 if(fs.details?.fstabState==='ambiguous'||fs.details?.configuredMount!==op.mountPoint||fs.details?.automaticMount!==String(automatic))return
 return {block,fs}
}

export function quickFileRemaining(disk:StorageResource,target:StorageResource,resources:StorageResource[]):string|undefined {
 const logical=disk.details?.logicalSectorBytes
 if(logical!=='512'&&logical!=='4096')return
 const sector=BigInt(logical),bounds=['disk','md'].includes(target.kind)&&/^\d+$/.test(target.capacity.blockBytes||'')?{start:0n,end:BigInt(target.capacity.blockBytes!)/sector-1n}:resourceBounds(target)
 if(!bounds)return
 let total=0n
 for(const r of resources.filter(r=>r.kind==='unallocated-range'&&r.parents.includes(disk.id))){const b=resourceBounds(r);if(r.readState!=='fresh'||!b)return;if(b.start>=bounds.start&&b.end<=bounds.end)total+=(b.end-b.start+1n)*sector}
 return String(total)
}
