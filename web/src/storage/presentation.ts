import type {StorageResource} from './types'
import type {RecoverySource} from './recoveryClient'

export function localTime(value:string|undefined):string {
 if(!value||!Number.isFinite(Date.parse(value)))return '时间待核实'
 return new Intl.DateTimeFormat(undefined,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false}).format(new Date(value))
}
export const percentage=(value:number|null|undefined)=>value==null||!Number.isFinite(value)?'未知':`${Number(value.toFixed(1))}%`
export const reasonText=(value:string)=>value.replace(/\b[A-Z][A-Z0-9_]{3,}:\s*/g,'').replace(/^Error:\s*/,'')
export function resourceTitle(r:StorageResource):string {
 const purpose=r.details?.systemVolumePurpose
 if(purpose==='docker')return 'Docker 数据卷'
 if(purpose==='lighthost-management')return 'LightHost 管理卷'
 if(r.kind==='vg')return r.owner==='incus'?'LightHost 存储':r.owner==='system'?'系统应用存储':r.name
 if(r.kind==='filesystem'&&r.mounts.length)return r.mounts[0].split('/').filter(Boolean).at(-1)||r.name
 return r.model||r.name
}
export function descendsFrom(id:string,ancestor:string,resources:StorageResource[]):boolean {
 const byID=new Map(resources.map(r=>[r.id,r])),seen=new Set<string>(),pending=[id]
 while(pending.length){const current=pending.pop()!;if(current===ancestor)return true;if(seen.has(current))continue;seen.add(current);pending.push(...(byID.get(current)?.parents||[]))}
 return false
}
// EXT4 describes the filesystem, not snapshot support. Only managed LVM
// objects (or their exact filesystem child) provide a local recovery scope.
// Keep this independent of freshness/permissions so existing records stay readable.
export function recoveryScopeResource(resource:StorageResource,resources:StorageResource[]):StorageResource|undefined {
 if(['vg','thin-pool','lv'].includes(resource.kind)&&['system','incus'].includes(resource.owner))return resource
 if(resource.kind!=='filesystem'||resource.parents.length!==1)return undefined
 return resources.find(r=>r.id===resource.parents[0]&&r.kind==='lv'&&['system','incus'].includes(r.owner))
}
export function sourceInResource(source:RecoverySource,resource:StorageResource,resources:StorageResource[]):boolean {
 const scope=recoveryScopeResource(resource,resources)
 if(!scope||(scope.owner==='incus'?source.owner!=='lighthost':source.owner!=='system'))return false
 return descendsFrom(source.resourceId,scope.id,resources)||scope.kind==='vg'&&scope.owner==='incus'&&source.owner==='lighthost'&&descendsFrom(scope.id,source.resourceId,resources)
}
export function storageGroups(resources:StorageResource[]) {
 const roots=resources.filter(r=>r.kind==='vg'),items=resources.filter(r=>['vg','thin-pool','lv'].includes(r.kind))
 const groups=roots.map(root=>({root,items:[] as StorageResource[]})),unassigned:StorageResource[]=[]
 for(const item of items){const parents=groups.filter(g=>descendsFrom(item.id,g.root.id,resources));if(parents.length===1){if(!/(^|,)(data|metadata|spare)(,|$)/.test(item.details?.lv_role||''))parents[0].items.push(item)}else unassigned.push(item)}
 return {groups,unassigned}
}
export const operationName=(action:string)=>({
 'loop-image':'管理文件虚拟磁盘',
 'backup-create':'备份所选目录','backup-restore':'恢复文件并校验','recovery-create':'创建恢复点','recovery-restore':'使用恢复点','recovery-clone':'克隆主机','recovery-delete':'删除恢复点','recovery-inspect':'核对恢复点',
 'docker-migrate':'Docker 存储接入与迁移','ordinary-ext4':'普通 EXT4 存储操作','ordinary-filesystem':'普通文件系统挂卸载','ordinary-editor-layout':'硬盘分区调整','system-lvm':'系统应用池与卷操作','purpose-layout':'存储用途规划',
 'raid-create':'创建 RAID','raid-add':'扩充 RAID 成员','raid-remove':'移除 RAID 成员','raid-recover':'恢复 RAID 成员','raid-delete':'删除 RAID','raid-autofix':'扫描恢复 RAID',
 'maintenance-run':'存储维护','maintenance-configure':'配置维护计划','raid-restore':'恢复选定阵列','host-handoff':'LightHost 存储交接','lighthost-handoff':'LightHost 存储交接','selected-raid-restore':'恢复选定阵列','storage-maintenance':'存储维护'
 } as Record<string,string>)[action]||'存储操作'
