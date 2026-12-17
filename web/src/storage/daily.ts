import type {StorageResource} from './types'
import {deviceName} from './diskLayout'
import {descendsFrom,resourceTitle} from './presentation'
export type StorageScope='daily'|'all'|'test'
export function sourceDisks(resource:StorageResource,resources:StorageResource[]):StorageResource[]{const byID=new Map(resources.map(r=>[r.id,r])),seen=new Set<string>(),pending=[resource],disks:StorageResource[]=[];while(pending.length){const r=pending.pop()!;if(seen.has(r.id))continue;seen.add(r.id);if(r.kind==='disk')disks.push(r);else for(const id of r.parents){const p=byID.get(id);if(p)pending.push(p)}}return disks}
export function isTestResource(resource:StorageResource,resources:StorageResource[]):boolean{const roots=sourceDisks(resource,resources);return roots.length>0&&roots.every(r=>r.details?.imagePurpose==='test'||r.identity.key.startsWith('test-image:'))}
export function hasBusinessUse(resource:StorageResource,resources:StorageResource[]):boolean{return resources.some(r=>descendsFrom(r.id,resource.id,resources)&&(r.kind==='md'||r.owner==='incus'||r.consumers.some(c=>c.id.startsWith('app:'))))}
export function inStorageScope(resource:StorageResource,resources:StorageResource[],scope:StorageScope):boolean{
 if(scope==='all')return true
 const test=isTestResource(resource,resources)
 if(scope==='test')return test
 // An enrolled blank disk has no business owner yet. Unknown ownership of an
 // existing managed structure is a different fact and must stay visible.
 const ownershipUnknown=resource.owner==='unknown'&&(['vg','lv','thin-pool'].includes(resource.kind)||!!resource.details?.pvUUID)
 return !test||resource.readState!=='fresh'||!resource.identity.reliable||resource.owner==='foreign'||ownershipUnknown||hasBusinessUse(resource,resources)
}
export function dailyTitle(resource:StorageResource,resources:StorageResource[]):string{
 const path=deviceName(resource)
 if(resource.kind==='disk')return path.toUpperCase()
 const parent=resources.find(r=>resource.parents.includes(r.id))
 const location=resource.currentPath?path:parent?deviceName(parent):resource.name
 if(resource.kind==='vg')return (resource.owner==='incus'?'LightHost 主机存储':resource.owner==='system'?'系统应用存储':'未接管存储')+' · '+(parent?deviceName(parent).toUpperCase():resource.name)
 if(resource.kind==='filesystem'&&!resource.details?.systemVolumePurpose)return '文件存储 · '+location
 if(resource.kind==='thin-pool')return '存储池 · '+resource.name
 if(resource.kind==='unallocated-range')return '未分配空间'
 if(resource.kind==='partition')return (resource.protected?'系统分区':resource.filesystem==='ext4'?'EXT4 文件存储':resource.filesystem==='linux_raid_member'?'RAID 成员':resource.details?.pvUUID?'应用存储':'分区')+' · '+path.toUpperCase()
 return resourceTitle(resource)
}
