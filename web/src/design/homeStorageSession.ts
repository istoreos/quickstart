// DESIGN ONLY: session continuity for the accepted homepage/storage hand-off.
import {reactive} from 'vue'

export type PendingDiskPlan={
  version:1
  kind:'create-filesystem'|'adjust-layout'
  mode?:'use-free'|'extend'|'rebuild'
  summary:string
  targetPart:string
  createdPart:string
  sizeGiB:number
  remainingGiB:number
  filesystem:'EXT4'
  mountPath:string
  preserve:string
  operations?:string[]
  destructive?:boolean
  createdAt:string
}
export type PreviewJob={id:number;disk:string;operation:string;status:'success'|'failed'|'unknown'|'pending';detail:string;createdAt:string}
type DiskOverride={childrens:any[];total?:string;used?:string;usage?:number}
type Snapshot={overrides:Record<string,DiskOverride>;pending:Record<string,string|PendingDiskPlan>;jobs:PreviewJob[];sequence:number}
const key='quickstart.design.home-storage.v1'
const empty=():Snapshot=>({overrides:{},pending:{},jobs:[],sequence:0})
function read():Snapshot{try{return {...empty(),...JSON.parse(sessionStorage.getItem(key)||'{}')}}catch{return empty()}}
export const homeStorageSession=reactive<Snapshot>(read())
function persist(){sessionStorage.setItem(key,JSON.stringify(homeStorageSession))}
const id=(name:string)=>name.toLowerCase()

export function mergePreviewDisk<T extends {name:string;childrens?:any[]}>(disk:T):T{
  const override=homeStorageSession.overrides[id(disk.name)]
  return override?({...disk,...override,childrens:override.childrens.map(part=>({...part}))} as T):disk
}
export function hasPending(name:string){return Boolean(homeStorageSession.pending[id(name)])}
export function pendingPlan(name:string){const value=homeStorageSession.pending[id(name)];return value&&typeof value==='object'?value:null}
export function pendingSummary(name:string){const value=homeStorageSession.pending[id(name)];return typeof value==='string'?value:value?.summary||''}
export function addPending(name:string,plan:string|PendingDiskPlan='布局调整待应用'){
  const disk=id(name).toUpperCase()
  homeStorageSession.pending[id(name)]=plan
  homeStorageSession.jobs=homeStorageSession.jobs.filter(job=>!(job.disk===disk&&job.status==='pending'))
  recordStorageJob(name,'磁盘布局调整','pending',typeof plan==='string'?plan:plan.summary)
  persist()
}
export function clearPending(name:string){
  const disk=id(name).toUpperCase();delete homeStorageSession.pending[id(name)]
  homeStorageSession.jobs=homeStorageSession.jobs.filter(job=>!(job.disk===disk&&job.status==='pending'))
  recordStorageJob(name,'撤销待执行计划','success','待执行操作已撤销，首页快捷操作可以重新核对。')
}
export function completePending(name:string,detail:string){
  const disk=id(name).toUpperCase();delete homeStorageSession.pending[id(name)]
  homeStorageSession.jobs=homeStorageSession.jobs.filter(job=>!(job.disk===disk&&job.status==='pending'))
  recordStorageJob(name,'应用磁盘布局','success',detail)
}
export function markMounted(disk:any,part:any,path:string,autoMount=true){
  const current=mergePreviewDisk(disk),childrens=(current.childrens||[]).map((item:any)=>item.name===part.name?{...item,mountPoint:path,isReadOnly:false,autoMount}:item)
  homeStorageSession.overrides[id(disk.name)]={childrens,total:current.total,used:current.used,usage:current.usage};persist()
}
export function markFormatted(disk:any,source:any,partName:string,path:string,total:string,remaining:string,autoMount=true){
  const current=mergePreviewDisk(disk),created={name:partName,path:(disk.path||'/dev/'+disk.name)+partName.replace(disk.name,''),filesystem:'ext4',mountPoint:path,total,used:'0 GiB',usage:0,autoMount}
  const parts=current.childrens||[],free={name:`${partName}-free`,path:'',total:remaining,size:remaining,filesystem:'',mountPoint:''},replacement=[created,...(remaining==='0 MiB'?[]:[free])]
  const childrens=parts.some((part:any)=>part.name===source?.name)?parts.flatMap((part:any)=>part.name!==source?.name?[part]:replacement):[...parts,...replacement]
  homeStorageSession.overrides[id(disk.name)]={childrens,total:current.total,used:current.used,usage:current.usage};persist()
}
export function applyLayoutPreview(disk:any,plan:PendingDiskPlan){
  const current=mergePreviewDisk(disk),path=(disk.path||'/dev/'+disk.name)+plan.createdPart.replace(disk.name,''),created={name:plan.createdPart,path,filesystem:'ext4',mountPoint:plan.mountPath,total:plan.sizeGiB+' GiB',used:'0 GiB',usage:0}
  let childrens=current.childrens||[]
  if(plan.mode==='rebuild')childrens=[created]
  else if(plan.mode==='extend')childrens=childrens.map((part:any)=>part.name===plan.targetPart?{...part,total:plan.sizeGiB+' GiB'}:part)
  else childrens=[...childrens,created]
  homeStorageSession.overrides[id(disk.name)]={childrens,total:current.total,used:current.used,usage:current.usage};persist()
}
export function recordStorageJob(disk:string,operation:string,status:PreviewJob['status'],detail:string){
  homeStorageSession.jobs.unshift({id:++homeStorageSession.sequence,disk:id(disk).toUpperCase(),operation,status,detail,createdAt:new Date().toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit'})})
  homeStorageSession.jobs=homeStorageSession.jobs.slice(0,12);persist()
}
