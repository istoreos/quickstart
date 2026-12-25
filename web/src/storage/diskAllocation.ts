import type {EditorDraft} from './diskEditorClient'
import type {EditorRange} from './diskEditorDraft'
import {mib,editorPartitionLimit} from './diskEditorDraft'

export function partitionNameIssue(value:string):string {
 if(/[\u0000-\u001f\u007f-\u009f]/u.test(value)||[...value].some(c=>c.length===1&&c.charCodeAt(0)>=0xd800&&c.charCodeAt(0)<=0xdfff))return '分区名称不能包含控制字符或无效字符。'
 return value.trim().length>36?'GPT 分区名称最多36个长度单位。':''
}
export function alignedRange(range:EditorRange,sector:bigint,alignment:4):EditorRange {
 if(alignment!==4)throw Error('起点及容量须按 4 MiB 对齐。')
 const grain=BigInt(alignment)*mib/sector
 return {...range,start:(range.start+grain-1n)/grain*grain,end:(range.end+1n)/grain*grain-1n}
}
export const inRange=(draft:EditorDraft,range:EditorRange,sector:bigint)=>draft.kind==='create'&&draft.startSector!==undefined&&draft.bytes!==undefined&&BigInt(draft.startSector)>=range.start&&BigInt(draft.startSector)+BigInt(draft.bytes)/sector-1n<=range.end
export function allocationSummary(range:EditorRange,drafts:EditorDraft[],sector:bigint){
 const assigned=drafts.reduce((sum,d)=>sum+BigInt(d.bytes!),0n),last=drafts.at(-1),tail=alignedRange({...range,start:last?BigInt(last.startSector!)+BigInt(last.bytes!)/sector:range.start},sector,4)
 const available=tail.end>=tail.start?(tail.end-tail.start+1n)*sector:0n,free=available>=16n*mib?available:0n
 return {assigned,free,reserved:(range.end-range.start+1n)*sector-assigned-free}
}
export function divideRange(range:EditorRange,count:number,sector:bigint,makeID:()=>string,purpose:EditorDraft['purpose']='files'):EditorDraft[]{
 if(!Number.isInteger(count)||count<0||count>editorPartitionLimit)throw Error('新分区数量无效。')
 if(!count)return[]
 const r=alignedRange(range,sector,4),grain=4n*mib,units=(r.end-r.start+1n)*sector/grain,each=units/BigInt(count)
 if(each*grain<16n*mib)throw Error('所选空间不足以创建这些分区。')
 let start=r.start
 return Array.from({length:count},(_,i)=>{const bytes=(i===count-1?units-each*BigInt(i):each)*grain,draft:EditorDraft={id:makeID(),kind:'create',startSector:String(start),bytes:String(bytes),alignmentMiB:4,purpose,noMount:true};start+=bytes/sector;return draft})
}
// Pack only new drafts in this explicit budget. Existing disk partitions and
// drafts in other budgets are never moved.
export function packCreates(drafts:EditorDraft[],range:EditorRange,sector:bigint):EditorDraft[]{
 let cursor=range.start
 return drafts.map(d=>{
  const r=alignedRange({...range,start:cursor},sector,d.alignmentMiB||4),bytes=BigInt(d.bytes||0)
  if(bytes<16n*mib||bytes%(BigInt(d.alignmentMiB||4)*mib)!==0n||r.start+bytes/sector-1n>r.end)throw Error('对齐或容量不足，原方案保留。')
  cursor=r.start+bytes/sector;return {...d,startSector:String(r.start)}
 })
}
export function resizeCreate(drafts:EditorDraft[],id:string,bytes:bigint,alignment:4,range:EditorRange,sector:bigint):EditorDraft[]{
 const index=drafts.findIndex(d=>d.id===id),old=drafts[index]
 if(alignment!==4)throw Error('起点及容量须按 4 MiB 对齐。')
 if(!old||bytes<16n*mib||bytes%(BigInt(alignment)*mib)!==0n)throw Error('容量至少16 MiB，并按所选粒度对齐。')
 const start=alignedRange({...range,start:BigInt(old.startSector!)},sector,alignment).start,next=drafts[index+1],end=start+bytes/sector
 const result=drafts.map(d=>({...d}));result[index]={...old,startSector:String(start),bytes:String(bytes),alignmentMiB:alignment}
 if(next&&BigInt(next.startSector!)===BigInt(old.startSector!)+BigInt(old.bytes!)/sector){
  const last=BigInt(next.startSector!)+BigInt(next.bytes!)/sector,remaining=(last-end)*sector
  if(remaining<16n*mib||remaining%(BigInt(next.alignmentMiB||4)*mib)!==0n||end%(BigInt(next.alignmentMiB||4)*mib/sector)!==0n)throw Error('相邻新分区需保留至少16 MiB并满足对齐。')
  result[index+1]={...next,startSector:String(end),bytes:String(remaining)}
 }else if(end-1n>range.end||next&&end>BigInt(next.startSector!))throw Error('容量不能超过所选范围。')
 return result
}
