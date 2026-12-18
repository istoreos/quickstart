import {freePartitionIssue,freePartitionFingerprint} from './storageFreePartitionPrototype'
import {alignedExtent} from './storageAllocationPrototype'
import {existingMountIssue,applyExistingMount} from './storageExistingMountPrototype'
// DESIGN ONLY: old homepage presentation over the shared memory inventory.
import {workbench,queue,queueSetup,applyChanges,reason,mountPathIssue,rememberMount,type Drive,type Part} from './storageWorkbenchPrototype'
import {diskHardware,diskCapacity,diskFileSpaces,fileUsage,identityCapacity} from './storageDiskIdentityPrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'
export type LegacyHomeDisk=NasDiskModel&{__legacyHomeId:string}
export const legacyUsed=(used:number)=>used.toFixed(1)+' GiB'
export const legacyRoot=(d:Drive)=>d.parts.some(p=>p.protected||p.mount==='/'||p.mount==='/overlay')
export function legacyMount(p:Part):MountPoint{return {name:p.id,path:'/dev/'+p.id,uuid:'DEMO-FS-'+p.id,filesystem:p.kind==='free'?'Free Space':p.fs==='—'?'No FileSystem':p.fs.toLowerCase(),total:identityCapacity(p.filesystemSize??p.size),used:legacyUsed(p.used),mountPoint:p.mount,isSystemRoot:p.protected,isReadOnly:p.readOnly,sizeInt:String(p.size*1024**3)}}
export function legacyRow(d:Drive){
 const files=diskFileSpaces(d),mounted=files.filter(p=>p.mount),samples=mounted.map(p=>fileUsage(d,p)),h=diskHardware(d),isRoot=legacyRoot(d)
 const totals=samples.length&&samples.every(Boolean)?samples.reduce((sum,value)=>({used:sum.used+value!.used,total:sum.total+value!.total}),{used:0,total:0}):undefined
 const usage=totals?{...totals,percent:Math.round(totals.used/totals.total*100)}:undefined
 const disk:LegacyHomeDisk={__legacyHomeId:d.id,name:d.id,path:'/dev/'+d.id,size:diskCapacity(d),venderModel:isRoot?undefined:h.model,usage:usage?.percent,used:usage?legacyUsed(usage.used):undefined,isSystemRoot:isRoot,isDockerRoot:h.dockerRoot,smartWarning:h.smartWarning,errorInfo:h.error,childrens:d.parts.every(p=>p.kind==='free')?[]:d.parts.map(legacyMount)}
 const native=Boolean(h.error||d.connected&&(usage||d.parts.every(p=>p.kind==='free')||!isRoot&&!files.some(p=>p.mount)&&files.length))
 const state=!d.connected?'未连接 · 保留上次记录':mounted.length?'用量待读取':isRoot?'系统存储 · 用量待读取':d.parts.some(p=>p.kind==='hosts')?'LightHost 主机存储':d.parts.some(p=>p.kind==='apps')?'应用存储':'已有存储布局'
 return {drive:d,disk,native,state,isRoot,name:d.id+'【'+diskCapacity(d)+'】'+(disk.venderModel?' ('+disk.venderModel+')':'')}
}
export type QuickOperation='mount'|'format'
export function quickIssue(d:Drive,p:Part|undefined,operation:QuickOperation){
 if(!workbench.drives.includes(d))return '此资源由 RAID 管理，请在磁盘管理中操作。'
 if(workbench.busy||workbench.changes.length)return '已有待执行操作，请先在磁盘管理中处理。'
 if(workbench.readState!=='fresh'||!d.connected)return '当前设备状态不可用，请重新读取。'
 if(operation==='mount'&&p?.kind==='files'&&p.fs.toLowerCase()==='ext4')return existingMountIssue(d,p)||(p.mount?'此分区已挂载。':'')
 if(d.identityReliable===false)return '硬盘身份待核实，暂不能执行写入。'
 if(diskHardware(d).error)return diskHardware(d).error!
 if(!p)return '获取不到分区'
 if(p.protected||p.kind==='system')return '系统分区受保护，不能格式化或更改挂载。'
 if(p.kind!=='files'&&p.kind!=='free'||p.owner)return '此范围由所属模块管理，请在磁盘管理中查看。'
 if(p.consumers?.length)return p.consumers.join('、')+' 正在使用，请先释放。'
 if(operation==='format'&&p.kind==='free')return freePartitionIssue(d,p)
 if(operation==='format')return requireFeatures(p.kind==='free'?['partition','ext4','mount']:['ext4','mount'])||reason(p)
 if(p.kind!=='files'||!['ext4','vfat','ntfs','exfat'].includes(p.fs.toLowerCase()))return p.fs.toLowerCase()==='swap'?'不支持挂载':'此文件系统请在磁盘管理中处理。'
 if(p.mount)return '此分区已挂载。'
 return requireFeatures(['mount'])
}
export async function quickApply(d:Drive,p:Part,operation:QuickOperation,mount:string){
 const issue=quickIssue(d,p,operation);if(issue)return issue
 if(operation==='mount'&&p.fs.toLowerCase()==='ext4')return applyExistingMount(d,p,'mount',mount)
 const pathIssue=mountPathIssue(mount,p);if(pathIssue)return pathIssue
 if([...workbench.drives,...workbench.loopDrives].some(x=>x.parts.some(other=>other!==p&&other.mount===mount)))return '挂载点已被其他文件系统使用。'
 const fingerprint=freePartitionFingerprint(d)
 let ok=false
 if(p.kind==='free'){const extent=alignedExtent(p.start,p.size,4);ok=queueSetup(p.id,{purpose:'files',hosts:0,apps:0,files:extent.size,fileStart:extent.start,management:'existing',managementSize:0,fileMount:mount})}
 else ok=queue({title:operation==='format'?'格式化分区':'手动挂载',target:p.id,features:operation==='format'?['ext4','mount']:['mount'],impact:operation==='format'?'清空 '+p.id+'，格式化为 EXT4 并挂载到 '+mount:'保留已有文件，将 '+p.id+' 挂载到 '+mount+'；EXT4 按 UUID 保存开机挂载配置。',verify:()=>{
  if(!d.connected||d.identityReliable===false||p.protected||p.owner||p.consumers?.length||p.mount)return '目标状态已变化，请重新核对。'
  if(mountPathIssue(mount,p))return mountPathIssue(mount,p)
  return ''
 },apply:()=>{if(operation==='format'){p.fs='EXT4';p.used=0;p.available=undefined;p.readOnly=false;p.mountConfig=undefined}rememberMount(p,mount)}})
 if(!ok)return workbench.feedback||'操作未提交'
 const change=workbench.changes.at(-1)!;const verify=change.verify;change.verify=()=>freePartitionFingerprint(d)!==fingerprint?'布局、身份或文件系统信息已变化，请返回重新选择。':verify()
 const id=change.id
 await applyChanges()
 const job=workbench.jobs.find(j=>j.id===id)
 return job?.status==='完成'?'':job?.detail||'执行失败，请查看任务记录；已完成的操作不自动回滚。'
}
