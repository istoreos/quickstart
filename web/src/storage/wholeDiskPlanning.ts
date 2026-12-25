import type {EditorDraft} from './diskEditorClient'
import {resourceBounds,undoDraft} from './diskEditorDraft'
import type {StorageResource} from './types'

export type WholeDiskReadinessState='ready'|'mounted'|'managed'|'protected'
export type WholeDiskReadiness={state:WholeDiskReadinessState;mounts:string[];message:string;action:'none'|'unmount'|'owner'}
export type WholeDiskLayoutItem={id:string;resourceId?:string;draftId?:string;start:bigint;end:bigint;bytes:bigint;state:'preserved'|'released'|'created'|'free';purpose?:EditorDraft['purpose']}

function descendants(root:StorageResource,resources:StorageResource[]):StorageResource[]{
 const ids=new Set([root.id]),result:StorageResource[]=[]
 for(let changed=true;changed;){changed=false;for(const resource of resources)if(!ids.has(resource.id)&&resource.parents.some(id=>ids.has(id))){ids.add(resource.id);result.push(resource);changed=true}}
 return result
}

export function wholeDiskReadiness(part:StorageResource,resources:StorageResource[]):WholeDiskReadiness{
 if(part.kind==='unallocated-range')return{state:'ready',mounts:[],message:'未分配空间已就绪',action:'none'}
 const related=[part,...descendants(part,resources)],mounts=[...new Set(related.flatMap(resource=>resource.mounts))]
 if(part.protected)return{state:'protected',mounts,message:'系统或受保护分区保持不变',action:'none'}
 // Inventory projects an active mount as a `mount:/path` consumer as well as
 // a mount point.  That is a fact the ordinary unmount flow can resolve, not
 // an external owner.  Application, holder and unknown consumers still need
 // an explicit hand-off and must never be hidden behind the unmount action.
 // Discovered plain EXT4 partitions have owner=unknown, while their verified
 // filesystem child has owner=system. Treat that shape as ordinary only when
 // both observations are fresh; the native inspect still decides eligibility.
 const filesystemChildren=related.filter(resource=>resource.kind==='filesystem')
 const ordinaryDiscovered=part.owner==='unknown'&&part.readState==='fresh'&&['ext4','btrfs'].includes(part.filesystem||'')
  &&related.length===2&&filesystemChildren.length===1
  &&['system','unknown'].includes(filesystemChildren[0].owner)&&filesystemChildren[0].readState==='fresh'&&filesystemChildren[0].filesystem===part.filesystem
 const managed=!(part.owner==='system'||ordinaryDiscovered)
  ||['LVM2_member','linux_raid_member','crypto_LUKS','swap','vfat'].includes(part.filesystem||'')
  ||related.some(resource=>resource.consumers.some(consumer=>!consumer.id.startsWith('mount:')))
 if(managed)return{state:'managed',mounts,message:'由所属模块管理，请先从所属模块释放',action:'owner'}
 if(mounts.length)return{state:'mounted',mounts,message:'需要先手动卸载文件系统',action:'unmount'}
 return{state:'ready',mounts:[],message:'已就绪，当前分区默认保留',action:'none'}
}

export function wholeDiskLayout(parts:StorageResource[],drafts:EditorDraft[],sector:bigint):WholeDiskLayoutItem[]{
 const deleted=new Set(drafts.filter(d=>d.kind==='delete').map(d=>d.resourceId))
 let layout=parts.flatMap(part=>{const bounds=resourceBounds(part);if(!bounds)return[];return[{id:'resource:'+part.id,resourceId:part.id,start:bounds.start,end:bounds.end,bytes:(bounds.end-bounds.start+1n)*sector,state:part.kind==='unallocated-range'?'free':deleted.has(part.id)?'released':'preserved'} as WholeDiskLayoutItem]})
 for(const draft of drafts){
  if(draft.kind!=='create'||draft.startSector===undefined||draft.bytes===undefined)continue
  const start=BigInt(draft.startSector),bytes=BigInt(draft.bytes),end=start+bytes/sector-1n,next:WholeDiskLayoutItem[]=[]
  for(const item of layout){
   if(item.end<start||item.start>end){next.push(item);continue}
   if(item.state==='preserved')throw new Error('新分区不能覆盖保留分区。')
   if(item.start<start)next.push({...item,id:item.id+':before',end:start-1n,bytes:(start-item.start)*sector})
   if(item.end>end)next.push({...item,id:item.id+':after',start:end+1n,bytes:(item.end-end)*sector})
  }
  next.push({id:'draft:'+draft.id,draftId:draft.id,start,end,bytes,state:'created',purpose:draft.purpose});layout=next
 }
 return layout.sort((a,b)=>a.start<b.start?-1:a.start>b.start?1:0)
}

export function releaseWholeDiskPartition(drafts:EditorDraft[],part:StorageResource,id:string):EditorDraft[]{
 if(part.kind!=='partition'||drafts.some(d=>d.kind==='delete'&&d.resourceId===part.id))return drafts
 return[...drafts,{id,kind:'delete',resourceId:part.id}]
}

export function restoreWholeDiskPartition(drafts:EditorDraft[],part:StorageResource,parts:StorageResource[],sector:bigint):EditorDraft[]{
 const deletion=drafts.find(d=>d.kind==='delete'&&d.resourceId===part.id)
 return deletion?undoDraft(drafts,deletion.id,parts,sector):drafts
}
