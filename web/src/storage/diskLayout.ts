import type {StorageResource} from './types'

export type RegionUse='system'|'files'|'hosts'|'apps'|'raid'|'free'|'raw'
export const regionUses: {kind:RegionUse;label:string}[]=[{kind:'files',label:'普通文件'},{kind:'hosts',label:'主机存储'},{kind:'apps',label:'应用存储'},{kind:'raid',label:'RAID 成员'},{kind:'free',label:'未分配'}]
export function deviceName(r:StorageResource){return (r.currentPath||r.details?.kernelName||r.name||r.id).replace(/^\/dev\//,'')}
export function compareDevices(a:StorageResource,b:StorageResource){return Number(a.details?.blockType==='loop')-Number(b.details?.blockType==='loop')||deviceName(a).localeCompare(deviceName(b),'en',{numeric:true})||a.id.localeCompare(b.id)}
// Keep the familiar device-name order within each group. Only an identified
// physical system disk moves ahead of RAID and other data devices.
export function compareDevicesSystemFirst(a:StorageResource,b:StorageResource){
 const system=(r:StorageResource)=>r.kind==='disk'&&r.details?.blockType!=='loop'&&r.protected
 return Number(system(b))-Number(system(a))||compareDevices(a,b)
}
export function filesystemFor(r:StorageResource,resources:StorageResource[]){return r.kind==='filesystem'?r:resources.find(f=>f.kind==='filesystem'&&f.parents.includes(r.id))}
export function filesystemBlock(r:StorageResource,resources:StorageResource[]){return r.kind==='filesystem'?resources.find(p=>r.parents.includes(p.id))||r:r}
function descendants(r:StorageResource,resources:StorageResource[]){const seen=new Set([r.id]);let changed=true;while(changed){changed=false;for(const x of resources)if(!seen.has(x.id)&&x.parents.some(id=>seen.has(id))){seen.add(x.id);changed=true}}return resources.filter(x=>x.id!==r.id&&seen.has(x.id))}
export function regionUse(r:StorageResource,resources:StorageResource[]):RegionUse{
 if(r.kind==='unallocated-range')return 'free'
 if(r.protected)return 'system'
 const children=descendants(r,resources)
 if(r.filesystem==='linux_raid_member'||children.some(x=>x.kind==='md'))return 'raid'
 const groups=children.filter(x=>x.kind==='vg')
 if(groups.length&&groups.every(x=>x.owner==='incus'))return 'hosts'
 if(groups.length&&groups.every(x=>x.owner==='system'))return 'apps'
 if(['ext4','btrfs','exfat','ntfs'].includes((filesystemFor(r,resources)?.filesystem||r.filesystem||'').toLowerCase()))return 'files'
 return 'raw'
}
export function regionLabel(r:StorageResource,resources:StorageResource[]){
 const use=regionUse(r,resources),mounts=r.mounts.length?r.mounts:filesystemFor(r,resources)?.mounts||[]
 if(use!=='system'&&r.kind==='partition'&&r.details?.partitionName)return r.details.partitionName
 const system=mounts.includes('/boot')?'引导':mounts.includes('/rom')?'系统镜像':mounts.includes('/overlay')?'系统可写区':mounts.includes('/ext_overlay')?'扩展系统区':mounts.includes('/')?'系统根目录':'系统保护'
 return ({system,files:(filesystemFor(r,resources)?.filesystem||r.filesystem||'文件').toUpperCase()+' 文件存储',hosts:'LightHost 主机存储',apps:'应用存储',raid:'RAID 成员',free:'未分配',raw:r.filesystem?r.filesystem.toUpperCase()+' · 未接管':'用途待核实'} as Record<RegionUse,string>)[use]
}
export function diskRegions(disk:StorageResource,resources:StorageResource[]){
 const regions=resources.filter(r=>r.parents.includes(disk.id)&&['partition','unallocated-range'].includes(r.kind))
 return regions.length?regions.slice().sort((a,b)=>{if(a.extent&&b.extent){const x=BigInt(a.extent.startSector),y=BigInt(b.extent.startSector);return x<y?-1:x>y?1:0}return deviceName(a).localeCompare(deviceName(b),'en',{numeric:true})}):[disk]
}
// The home dialog is an everyday summary, not a sector map. Gaps smaller than
// the minimum file-partition size cannot be acted on there, and unsigned tiny
// placeholders only expose alignment details that belong in disk manager.
// Keep every real filesystem, mount, protected area and managed resource.
export const homeMinimumActionableBytes=16*1024*1024
export function homeRegionVisible(r:StorageResource,resources:StorageResource[]){
 if(r.capacity.blockBytes==null)return true
 const bytes=Number(r.capacity.blockBytes)
 if(!Number.isFinite(bytes)||bytes>=homeMinimumActionableBytes)return true
 if(r.kind==='unallocated-range')return false
 const fs=filesystemFor(r,resources),filesystem=(fs?.filesystem||r.filesystem||'').toLowerCase(),use=regionUse(r,resources)
 return r.protected||['system','hosts','apps','raid'].includes(use)||!!(fs?.mounts.length||r.mounts.length)||!!filesystem
}
// An empty map is not proof of empty storage: retain any discovered signature
// or owned child structure. Both the heading and map use the same selection.
export function wholeUnallocated(disk:StorageResource,resources:StorageResource[]){
 return (disk.kind==='disk'||disk.kind==='md')&&!disk.protected&&!disk.filesystem&&['','gpt'].includes(disk.partitionTable||'')&&!descendants(disk,resources).some(r=>r.kind!=='unallocated-range')
}
export function mdLayoutIssue(device:StorageResource){
 if(device.kind!=='md')return ''
 const state=device.details?.mdArrayState
 if(device.readState!=='fresh'||!device.identity.reliable||!device.identity.uuid||device.details?.mdActivityState!=='fresh'||device.details?.mdDegraded==null||!state)return '阵列身份或健康状态尚未核实，请先刷新并检查阵列。'
 if(device.details.mdDegraded!=='0')return '阵列成员缺失，请先在 RAID 阵列中恢复成员。'
 if(device.details.mdSyncAction!=='idle'||!['active','clean','active-idle','read-auto'].includes(state))return '阵列正在同步或状态异常，请等待阵列就绪。'
 if(device.readOnly||device.protected)return '阵列受到系统保护或只读限制，不能调整分区。'
 return ''
}
export function usagePercent(r:StorageResource,resources:StorageResource[]){const fs=filesystemFor(r,resources);if(fs?.capacity.usedBytes==null||!fs.capacity.filesystemBytes||Number(fs.capacity.filesystemBytes)<=0)return null;return Math.min(100,Math.max(0,Number(fs.capacity.usedBytes)/Number(fs.capacity.filesystemBytes)*100))}
