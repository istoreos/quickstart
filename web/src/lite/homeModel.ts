import type {Operation} from '../backend/capabilities'
export type HomeDomain = 'layout' | 'launcher'
export type HomeSnapshot = {version:string,state:string,value?:any,recoveryVersion?:string,recoveryDomain?:HomeDomain,backupAvailable?:boolean}
export const cardOperations:Record<string,Operation> = {downloads:'downloads.status.read',system:'system.status.read',traffic:'network.traffic.read',connection:'network.overview.read',networkInterface:'network.overview.read',storage:'storage.mounts.read',devices:'devices.observed.read',applications:'apps.catalog.read'}
export function visibleCards(layout:unknown,allowed:ReadonlySet<Operation>):string[] {
  const rows=(layout as any)?.rows
  const ids=Array.isArray(rows)?rows.slice(0,32).flatMap(row=>Array.isArray(row?.columns)?row.columns.slice(0,3).flatMap((col:any)=>Array.isArray(col?.cards)?col.cards.slice(0,2):[]):[]):Object.keys(cardOperations)
  return [...new Set(ids.filter((id:unknown)=>typeof id==='string' && Object.prototype.hasOwnProperty.call(cardOperations,id) && allowed.has(cardOperations[id])))] as string[]
}
export function safeHomeURL(value:unknown):string|undefined {
  if(typeof value!=='string' || value.length>2048 || /[\u0000-\u0020\u007f\\]/.test(value))return undefined
  try{const url=new URL(value);return ['http:','https:'].includes(url.protocol)&&!!url.hostname&&!url.username&&!url.password?value:undefined}catch{return undefined}
}
export function moveRow(value:any,index:number,delta:number):any {
  const copy=JSON.parse(JSON.stringify(value))
  if(!Array.isArray(copy?.rows) || index<0 || index>=copy.rows.length || index+delta<0 || index+delta>=copy.rows.length)return copy
  const [row]=copy.rows.splice(index,1);copy.rows.splice(index+delta,0,row)
  return copy
}
export function homeSnapshot(value:unknown):HomeSnapshot|undefined {
  const v=value as any
  if(!v||typeof v.version!=='string'||v.version.length>128||!['missing','saved','future','damaged','backup','recovery_required'].includes(v.state))return undefined
  if(v.value!==undefined){
    const doc=v.value
    if(!doc||typeof doc!=='object')return undefined
    const layout=doc.schemaVersion===4&&Array.isArray(doc.rows)&&doc.rows.length<=32&&doc.rows.every((r:any)=>r&&typeof r.id==='string'&&Array.isArray(r.columns)&&r.columns.length<=3&&r.columns.every((c:any)=>c&&Array.isArray(c.cards)&&c.cards.length<=2))
    const launcher=doc.schemaVersion===1&&Array.isArray(doc.favorites)&&doc.favorites.length<=24&&doc.favorites.every((id:any)=>typeof id==='string')&&Array.isArray(doc.links)&&doc.links.length<=64&&doc.links.every((l:any)=>l&&typeof l.id==='string'&&typeof l.name==='string'&&typeof l.url==='string')
    if(!layout&&!launcher)return undefined
  }else if(['saved','missing','backup'].includes(v.state))return undefined
  return v
}
export type VisibleRow={id:string,height:number,columns:{weight:number,cards:string[]}[]}
export function visibleRows(layout:unknown,allowed:ReadonlySet<Operation>):VisibleRow[] {
  const input=(layout as any)?.rows
  const rows=Array.isArray(input)?input.slice(0,32):Object.keys(cardOperations).map(id=>({id,height:1,columns:[{weight:100,cards:[id]}]}))
  const permitted=new Set(visibleCards(layout,allowed)),used=new Set<string>()
  return rows.filter((row:any)=>row&&typeof row==='object').map((row:any,index:number)=>{
    const columns=(Array.isArray(row.columns)?row.columns.slice(0,3):[]).map((col:any)=>({
      weight:typeof col.weight==='number'&&Number.isFinite(col.weight)&&col.weight>0&&col.weight<=100?col.weight:1,
      cards:(Array.isArray(col.cards)?col.cards.slice(0,2):[]).filter((id:any)=>{if(!permitted.has(id)||used.has(id))return false;used.add(id);return true}) as string[],
    })).filter((col:any)=>col.cards.length)
    return {id:typeof row.id==='string'?row.id:String(index),height:typeof row.height==='number'&&Number.isFinite(row.height)?Math.min(1600,Math.max(1,row.height)):1,columns}
  }).filter(row=>row.columns.length)
}
