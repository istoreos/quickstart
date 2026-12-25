import type {StorageResource} from './types'
import {poolForResource} from './projection'
import {descendsFrom,reasonText} from './presentation'
import {sourceDisks} from './daily'
import {compareDevices,deviceName,filesystemFor} from './diskLayout'

export interface PoolEntry {resource:StorageResource;group?:StorageResource}

// A VG is a source/owner, not an additional pool. Ambiguous sources remain
// visible without borrowing an owner's name or another pool's volume list.
export function poolEntries(resources:StorageResource[]):PoolEntry[]{
 return resources.filter(r=>r.kind==='thin-pool').map(resource=>{
  const groups=resources.filter(r=>r.kind==='vg'&&descendsFrom(resource.id,r.id,resources))
  return {resource,group:groups.length===1?groups[0]:undefined}
 }).sort((a,b)=>poolSource(a,resources).localeCompare(poolSource(b,resources),'en',{numeric:true})||a.resource.name.localeCompare(b.resource.name)||a.resource.id.localeCompare(b.resource.id))
}
export function poolSource(entry:PoolEntry,resources:StorageResource[]):string{
 const source=entry.group?.parents.map(id=>resources.find(r=>r.id===id)).filter((r):r is StorageResource=>!!r&&['disk','partition'].includes(r.kind))||[]
 return (source.length?source:sourceDisks(entry.resource,resources)).slice().sort(compareDevices).map(r=>deviceName(r).toUpperCase()).join(' + ')||'来源待核实'
}
export function poolVolumes(pool:StorageResource,resources:StorageResource[]):StorageResource[]{
 // Root recovery owns these verified internal snapshots. Keep all ambiguous
 // or foreign snapshots visible; a name or LVM snapshot role is not ownership.
 const rootPoint=(r:StorageResource)=>r.owner==='system'&&r.details?.systemOwnershipState==='verified'&&/^[a-f0-9]{32}$/.test(r.details?.rootRecoveryPoint||'')
 return resources.filter(r=>r.kind==='lv'&&!rootPoint(r)&&!/(^|,)(data|metadata|spare)(,|$)/.test(r.details?.lv_role||'')&&poolForResource(r,resources)?.id===pool.id)
}
export const poolName=(entry:PoolEntry)=>!entry.group?'归属待核实':entry.group.owner==='incus'?'LightHost 主机存储':entry.group.owner==='system'&&entry.group.details?.systemOwnershipState==='verified'?'应用存储':'归属待核实'
export const volumePurpose=(r:StorageResource)=>r.owner==='system'&&r.details?.systemOwnershipState!=='verified'?'用途待核实':({generic:'通用卷',docker:'Docker 数据卷','lighthost-management':'LightHost 管理卷'} as Record<string,string>)[r.details?.systemVolumePurpose||'']||(r.owner==='incus'?'LightHost 主机磁盘':'用途待核实')
export function volumeState(r:StorageResource):string{
 if(r.readState!=='fresh')return '信息待核实'
 if(r.owner==='incus')return 'LightHost 管理'
 if(r.owner==='system'&&r.details?.systemOwnershipState!=='verified')return '归属待核实'
 return ({unformatted:'未格式化',formatted:'未挂载',mounted:'已挂载',unattached:'未接入应用',preparing:'初始化未完成',growing:'扩容尚未完成',reformatting:'格式化结果待核实','application-referenced':'应用已引用 · 就绪待核实','needs-attention':'需要处理',unknown:'使用状态待核实'} as Record<string,string>)[r.details?.systemVolumeState||'']||'使用状态待核实'
}

export function sandboxVolume(r:StorageResource,resources:StorageResource[]):boolean{
 const fs=filesystemFor(r,resources);return r.owner==='system'&&(!!r.details?.rootSandboxClaim||[...r.consumers,...(fs?.consumers||[])].some(c=>c.id.startsWith('app:sandbox:')))
}
export function volumeMountLocation(r:StorageResource,resources:StorageResource[]):string{
 const fs=filesystemFor(r,resources);if(!sandboxVolume(r,resources))return fs?.mounts.join('、')||'未挂载'
 return fs?.mounts.includes('/ext_overlay')?'系统管理 · /ext_overlay':r.details?.rootSandboxPhase==='initializing'?'系统管理 · 准备中':r.details?.rootSandboxPhase==='boot-requested'?'系统管理 · 等待重启核实':r.details?.rootSandboxPhase==='prepared'?'系统管理 · 待启用':'系统管理 · 状态待核实'
}
export function volumePrimaryAction(r:StorageResource,resources:StorageResource[]):string{
 if(sandboxVolume(r,resources))return 'manage-sandbox'
 if(r.owner!=='system'||r.details?.systemOwnershipState!=='verified'||r.readState!=='fresh'||r.protected)return 'view'
 if(r.details?.systemVolumeState==='preparing')return 'finish-system-volume'
 if(r.details?.systemVolumeState==='reformatting')return 'finish-reformat-system-volume'
 if(r.details?.systemVolumeState==='growing')return 'grow-system-filesystem'
 const fs=filesystemFor(r,resources)
 if(fs?.readState==='fresh'&&fs.identity.reliable&&r.identity.reliable&&fs.mounts.length===1)return 'open-files'
 if(r.details?.systemVolumePurpose!=='generic')return 'view'
 if(fs?.readState==='fresh'&&fs.filesystem==='ext4'&&!fs.mounts.length)return 'mount-system-volume'
 if(r.details?.systemVolumeState==='unformatted')return 'initialize-system-volume'
 return 'view'
}
export const volumePrimaryLabel=(action:string)=>({'manage-sandbox':'管理沙箱','open-files':'打开文件','mount-system-volume':'挂载并保留文件','initialize-system-volume':'格式化并挂载','finish-system-volume':'继续未完成步骤','finish-reformat-system-volume':'核实格式化结果','grow-system-filesystem':'完成扩容',view:'查看'} as Record<string,string>)[action]||'查看'
export function volumeFileURL(r:StorageResource,resources:StorageResource[]):string{
 const fs=filesystemFor(r,resources),path=fs?.mounts[0]
 return !sandboxVolume(r,resources)&&r.details?.systemOwnershipState==='verified'&&r.readState==='fresh'&&r.identity.reliable&&!r.protected&&fs?.readState==='fresh'&&fs.identity.reliable&&fs.mounts.length===1&&path?.startsWith('/mnt/')?'/cgi-bin/luci/admin/services/linkease/file/?path='+encodeURIComponent('/'+path.slice(5)):''
}
export function volumeConsumer(r:StorageResource,resources:StorageResource[]):string{
 const fs=filesystemFor(r,resources),apps=[...r.consumers,...(fs?.consumers||[])].filter(c=>c.id.startsWith('app:'))
 return [...new Set(apps.map(c=>c.id.startsWith('app:sandbox:')?'系统沙箱':c.id.startsWith('app:dockerd:')?'Docker':c.id.startsWith('app:lighthost:')||c.id.startsWith('app:incus:')?'LightHost':'已登记应用'))].join('、')
}
export function volumeUsed(r:StorageResource,resources:StorageResource[]):string|null{
 // Incus guest filesystem usage is not host block allocation.
 const fs=filesystemFor(r,resources)
 return r.owner==='incus'||fs?.readState!=='fresh'?null:fs.capacity.usedBytes??null
}
export function growAction(r:StorageResource):'grow-system-volume'|'grow-system-filesystem'{
 return r.details?.systemVolumeState==='growing'||r.operations.some(o=>o.name==='grow-system-filesystem'&&o.allowed)?'grow-system-filesystem':'grow-system-volume'
}
export function operationIssue(r:StorageResource,name:string,canManage:boolean,blocked=false):string{
 if(blocked)return '上次提交结果仍待核实，请先查询原任务。'
 if(!canManage)return '当前状态或操作权限尚未就绪。'
 if(r.readState!=='fresh'&&!(name==='finish-delete-system-pool'&&r.kind==='vg'&&r.readState==='stale'))return '信息已过期，请重新读取后核对。'
 if(r.owner==='incus')return '由 LightHost 管理，请进入所属模块。'
 const op=r.operations.find(o=>o.name===name)
 return !op?'此对象暂不支持该操作。':op.allowed?'':op.reasons.map(r=>reasonText(r.message)).join('；')||'当前不能执行此操作。'
}

// Display units never round the protocol's decimal integer byte parameters.
export {parseAlignedCapacity as volumeBytes} from './capacity'
