import type{StorageResource}from'./types'
import type{EditorDraft}from'./diskEditorClient'
export interface EditorRange{start:bigint;end:bigint;released:boolean}
export const mib=1048576n
export const editorPartitionLimit=128
export const editorOperationLimit=2*editorPartitionLimit
export function remainingPartitionSlots(parts:StorageResource[],drafts:EditorDraft[]):number{
 const deleted=new Set(drafts.filter(d=>d.kind==='delete').map(d=>d.resourceId))
 return Math.max(0,editorPartitionLimit-parts.filter(p=>p.kind==='partition'&&!deleted.has(p.id)).length-drafts.filter(d=>d.kind==='create').length)
}
// Vue number inputs may emit either strings or numbers. Invalid/empty input
// becomes zero, never the previous capacity from a failed computed expression.
export function gibBytes(value:unknown):bigint{
 if(typeof value!=='string'&&typeof value!=='number')return 0n
 const text=String(value);if(!/^\d+(\.\d{1,10})?$/.test(text))return 0n
 const[a,b='']=text.split('.');let scale=1n;for(let i=0;i<b.length;i++)scale*=10n;return(BigInt(a)*scale+BigInt(b||0))*1073741824n/scale
}
export function resourceBounds(r:StorageResource){if(!r.extent)return null;const start=BigInt(r.extent.startSector),length=BigInt(r.extent.lengthSectors);return length>0n?{start,end:start+length-1n,released:false}:null}
export function plannedFree(disk:StorageResource,parts:StorageResource[],scope:StorageResource|undefined,drafts:EditorDraft[],alignmentMiB=1):EditorRange[]{
 const sector=BigInt(disk.details?.logicalSectorBytes||0);if(!disk.capacity.blockBytes||sector!==512n&&sector!==4096n)return[]
 const align=BigInt(alignmentMiB)*mib/sector,total=BigInt(disk.capacity.blockBytes)/sector,scopeBounds=scope?resourceBounds(scope):null
 const first=scopeBounds?.start??2n+16384n/sector,last=scopeBounds?.end??total-2n-16384n/sector
 const start=(first+align-1n)/align*align,end=(last+1n)/align*align-1n;if(end<start)return[]
 const deleted=new Set(drafts.filter(d=>d.kind==='delete').map(d=>d.resourceId)),released=parts.filter(p=>deleted.has(p.id)).map(resourceBounds).filter((b):b is EditorRange=>!!b)
 const occupied=parts.filter(p=>p.kind==='partition'&&!deleted.has(p.id)).map(resourceBounds).filter((b):b is EditorRange=>!!b)
 for(const d of drafts)if(d.kind==='create'&&d.startSector&&d.bytes){const a=BigInt(d.startSector);occupied.push({start:a,end:a+BigInt(d.bytes)/sector-1n,released:false})}
 occupied.sort((a,b)=>a.start<b.start?-1:a.start>b.start?1:0)
 const free:EditorRange[]=[];let cursor=start
 const add=(a:bigint,b:bigint)=>{a=(a+align-1n)/align*align;b=(b+1n)/align*align-1n;if(b>=a&&(b-a+1n)*sector>=16n*mib)free.push({start:a,end:b,released:released.some(r=>r.start<=b&&r.end>=a)})}
 for(const b of occupied){if(b.end<cursor||b.start>end)continue;if(b.start>cursor)add(cursor,b.start-1n);if(b.end>=cursor)cursor=b.end+1n}
 if(cursor<=end)add(cursor,end);return free
}
// Undoing a deletion also removes every later create that depends on its freed
// bytes. Dependencies are derived from ranges and cannot become dangling IDs.
export function undoDraft(drafts:EditorDraft[],id:string,parts:StorageResource[],sector:bigint):EditorDraft[]{
 const d=drafts.find(d=>d.id===id),source=d?.resourceId?parts.find(p=>p.id===d.resourceId):undefined,b=source&&resourceBounds(source)
 if(d?.kind==='gpt'||d?.kind==='delete'&&drafts.some(op=>op.kind==='gpt'))return drafts.filter(op=>op.id!==id&&op.kind!=='gpt'&&op.kind!=='create')
 return drafts.filter(op=>op.id!==id&&!(d?.kind==='delete'&&b&&op.kind==='create'&&op.startSector&&op.bytes&&BigInt(op.startSector)<=b.end&&BigInt(op.startSector)+BigInt(op.bytes)/sector-1n>=b.start))
}

export function rebuildPlanningRanges(disk:StorageResource,parts:StorageResource[],drafts:EditorDraft[]):EditorRange[]{
 if(!drafts.some(d=>d.kind==='gpt')||parts.some(p=>p.kind==='partition'&&!drafts.some(d=>d.kind==='delete'&&d.resourceId===p.id)))return[]
 const sector=BigInt(disk.details?.logicalSectorBytes||0),bytes=BigInt(disk.capacity.blockBytes||0)
 if(sector!==512n&&sector!==4096n||bytes<24n*mib)return[]
 const grain=4n*mib/sector,total=bytes/sector,start=grain,end=(total-grain)/grain*grain-1n
 return end>=start?[{start,end,released:true}]:[]
}
// A legacy whole-device filesystem has no partition extent to release.  Its
// replacement still uses the same 4 MiB-aligned GPT planning area as an empty
// disk, but only after the explicit release-whole intent is present.
export function legacyWholeDevicePlanningRanges(disk:StorageResource,drafts:EditorDraft[]):EditorRange[]{
 if(!drafts.some(d=>d.kind==='release-whole'))return[]
 const sector=BigInt(disk.details?.logicalSectorBytes||0),bytes=BigInt(disk.capacity.blockBytes||0)
 if(sector!==512n&&sector!==4096n||bytes<24n*mib)return[]
 const grain=4n*mib/sector,total=bytes/sector,start=grain,end=(total-grain)/grain*grain-1n
 return end>=start?[{start,end,released:true}]:[]
}
export function editorInventoryKey(disk:StorageResource,resources:StorageResource[],usageRevision?:string):string{
 const ids=new Set([disk.id]);for(let changed=true;changed;){changed=false;for(const r of resources)if(!ids.has(r.id)&&r.parents.some(p=>ids.has(p))){ids.add(r.id);changed=true}}
 return JSON.stringify([usageRevision,resources.filter(r=>ids.has(r.id)).map(r=>[r.id,r.identity,r.revision,r.readState,r.readOnly,r.protected,r.mounts,r.consumers,r.details?.holdersState]).sort((a,b)=>String(a[0]).localeCompare(String(b[0])))])
}
