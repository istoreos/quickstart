import {defaultRaidLevel,memberEditReason,raidLevels,type RaidAction} from './raidRules'
import type {StorageResource,StorageSnapshot} from './types'
import {capacityLabel,decodeResources} from './types'

interface Envelope<T> {data:{success?:number;error?:string;detail?:string;result?:T}}
type Headers = Record<string,string>
export interface RaidAPI {
  List:{GET():Promise<Envelope<RaidList>>}; CreateList:{GET():Promise<Envelope<RaidCreateList>>}
  Detail:{POST(body:{path:string}):Promise<Envelope<RaidDetail>>}
  Create:{POST(body:{level:string;devicePaths:string[]},headers?:Headers):Promise<Envelope<unknown>>}
  Add:{POST(body:{path:string;memberPath:string},headers?:Headers):Promise<Envelope<unknown>>}
  Remove:{POST(body:{path:string;memberPath:string},headers?:Headers):Promise<Envelope<unknown>>}
  Recover:{POST(body:{path:string;memberPath:string;checkRaidPartition?:boolean},headers?:Headers):Promise<Envelope<unknown>>}
  Delete:{POST(body:{path:string;members:string[]},headers?:Headers):Promise<Envelope<unknown>>}
  Autofix:{POST(headers?:Headers):Promise<Envelope<unknown>>}
}
export interface RaidApproval {ticket:string;effect:string;expiresAt:string;check:{resources:StorageResource[]}}
export interface RaidDraft {action:RaidAction;array?:Disksinfo;level:string;selected:string[];member:string;checkRaidPartition:boolean}
export function newRaidDraft(action:RaidAction,array?:Disksinfo):RaidDraft {return {action,array,level:defaultRaidLevel,selected:[],member:'',checkRaidPartition:false}}
export function buildRaidBody(draft:RaidDraft):Record<string,unknown> {
  if(draft.action==='autofix')return {}
  if(draft.action==='create'){
    const level=raidLevels.find(l=>l.value===draft.level)
    if(!level)throw new Error('请选择 RAID 级别。')
    if(draft.selected.length<level.minimumMembers)throw new Error(`请选择至少 ${level.minimumMembers} 块硬盘。`)
    if(new Set(draft.selected).size!==draft.selected.length)throw new Error('成员不能重复。')
    return {level:level.value,devicePaths:[...draft.selected]}
  }
  const array=draft.array
  if(!array)throw new Error('请重新选择阵列。')
  if((draft.action==='add'||draft.action==='remove')&&memberEditReason(array))throw new Error(memberEditReason(array))
  if(draft.action==='delete'){
    if(array.childrens?.some(p=>p.mountPoint))throw new Error('删除 RAID 之前请先到系统挂载页卸载文件系统。')
    return {path:array.path,members:[...array.members]}
  }
  if(!draft.member)throw new Error('请选择成员。')
  if(draft.action==='remove'&&!array.members.includes(draft.member))throw new Error('请选择当前阵列的成员。')
  return {path:array.path,memberPath:draft.member,...(draft.action==='recover'&&draft.checkRaidPartition?{checkRaidPartition:true}:{})}
}
// Only facts that change the reviewed operation invalidate confirmation.
// Live progress text is deliberately excluded.
export function raidArrayReviewKey(array:Disksinfo):string {
 // mdadm alternates "clean, degraded" and "active, degraded" while the same
 // member is absent. Those labels do not change recovery eligibility; member
 // paths and the semantic state below do. Avoid cancelling a live review on
 // each poll while still invalidating a real rebuild or topology change.
 const status=array.status.toLowerCase()
 const reviewStatus=status.includes('recovering')||status.includes('recovery')?'recovering':status.includes('resyncing')?'resyncing':status.includes('degraded')?'degraded':status.includes('clean')||status.includes('active')?'healthy':status.trim()
 return JSON.stringify([array.name,array.path,array.level,reviewStatus,array.sizeInt,[...array.members].sort(),(array.childrens||[]).map(p=>[p.path,p.uuid,p.filesystem,p.mountPoint]).sort((a,b)=>String(a[0]).localeCompare(String(b[0])))])
}
function result<T>(response:Envelope<T>):T {
  const body=response?.data
  if(!body||(body.success!==undefined&&body.success!==0)||!!body.error||!body.result)throw new Error(body?.detail||body?.error||'未取得完整 RAID 结果；保留上次信息。')
  return body.result
}
export function decodeRaidApproval(raw:unknown):RaidApproval {
  const approval=raw as RaidApproval
  if(!approval||!['raid/create','raid/add','raid/remove','raid/recover','raid/recover-existing','raid/delete','raid/autofix'].includes(approval.effect)||typeof approval.ticket!=='string'||!/^[a-f0-9]{64}$/.test(approval.ticket)||typeof approval.expiresAt!=='string'||!Number.isFinite(Date.parse(approval.expiresAt))||!Array.isArray(approval.check?.resources)||!approval.check.resources.length||approval.check.resources.length>4096||approval.check.resources.some(r=>!r||typeof r.id!=='string'||typeof r.currentPath!=='string'||typeof r.name!=='string'||typeof r.identity?.key!=='string'||r.identity.reliable!==true))throw new Error('RAID 核对信息不完整，请重新检测。')
  decodeResources(approval.check.resources)
  return approval
}
export function createRaidState(){return {arrays:[] as Disksinfo[],candidates:[] as Membersinfo[],listError:'',candidateError:'',loading:false,candidatesLoading:false}}

// Kernel/inventory records stay visible if the legacy RAID reader fails or
// omits an already known MD device. These rows are explicitly read-only; they
// never become a second source for mutation policy or candidate selection.
export function retainedRaidRecords(arrays:Disksinfo[],resources:StorageResource[]):Disksinfo[]{
  const paths=new Set(arrays.map(a=>a.path))
  return [...arrays,...resources.filter(r=>r.kind==='md'&&!paths.has(r.currentPath)).map(r=>({
    name:r.name,path:r.currentPath,level:'未知',status:'',members:r.parents.map(id=>resources.find(p=>p.id===id)?.currentPath||id),size:capacityLabel(r.capacity.blockBytes),
    childrens:[],venderModel:r.model||'',active:'',total:'',used:'',usage:0,tranName:'',partLabelType:'',partyLabelType:'',sizeInt:r.capacity.blockBytes||'',
  }))]
}
// The legacy RAID response can omit mountPoint even for a mounted filesystem.
// Resolve files only through the shared inventory graph, never a path prefix.
export function raidFileStorage(array:Disksinfo,snapshot:StorageSnapshot|null){
  const unknown={known:false,mounts:[] as {path:string;mountPoint:string;filesystem?:string}[]}
  if(!snapshot||snapshot.readState!=='fresh')return unknown
  const arrays=snapshot.resources.filter(r=>r.kind==='md'&&r.currentPath===array.path)
  if(arrays.length!==1||arrays[0].readState!=='fresh'||!arrays[0].identity.reliable)return unknown
  const parents=new Set([arrays[0].id])
  for(const r of snapshot.resources.filter(r=>r.kind==='partition'&&r.parents.includes(arrays[0].id))){
    if(r.readState!=='fresh'||!r.identity.reliable)return unknown
    parents.add(r.id)
  }
  const files=snapshot.resources.filter(r=>r.kind==='filesystem'&&r.parents.some(p=>parents.has(p)))
  if(files.some(r=>r.readState!=='fresh'||!r.identity.reliable))return unknown
  return {known:true,mounts:files.flatMap(r=>r.mounts.map(mountPoint=>({path:r.currentPath,mountPoint,filesystem:r.filesystem})))}
}
export function createRaidController(api:RaidAPI,state:ReturnType<typeof createRaidState>){
  let disposed=false,listRequest=0,candidateRequest=0
  return {
    async refresh(){
      if(disposed||state.loading)return
      state.loading=true;const generation=++listRequest
      try{const data=result(await api.List.GET());if(!Array.isArray(data.disks)||data.disks.length>512||new Set(data.disks.map(d=>d?.path)).size!==data.disks.length||data.disks.some(d=>!d||typeof d.path!=='string'||typeof d.status!=='string'||typeof d.level!=='string'||!Array.isArray(d.members)||d.members.some(p=>typeof p!=='string')||(d.childrens!==undefined&&(!Array.isArray(d.childrens)||d.childrens.some(p=>!p||typeof p.path!=='string'||(p.mountPoint!==undefined&&typeof p.mountPoint!=='string'))))))throw new Error('阵列列表格式无效。');if(!disposed&&generation===listRequest){state.arrays=data.disks;state.listError=''}}
      catch(e){if(!disposed&&generation===listRequest)state.listError=e instanceof Error?e.message:String(e)}
      finally{if(!disposed&&generation===listRequest)state.loading=false}
    },
    async candidates(){
      state.candidatesLoading=true;const generation=++candidateRequest
      try{const data=result(await api.CreateList.GET());if(!Array.isArray(data.members)||data.members.some(m=>!m||typeof m.path!=='string'))throw new Error('候选成员格式无效。');if(!disposed&&generation===candidateRequest){state.candidates=data.members;state.candidateError=''}}
      catch(e){if(!disposed&&generation===candidateRequest)state.candidateError=e instanceof Error?e.message:String(e)}
      finally{if(!disposed&&generation===candidateRequest)state.candidatesLoading=false}
    },
    async detail(path:string){const data=result(await api.Detail.POST({path}));if(typeof data.detail!=='string'||!data.detail)throw new Error('RAID 详情尚未取得，保留当前记录。');return data.detail},
    submit(action:RaidAction,body:Record<string,unknown>,ticket:string,key:string){
      const headers={'X-Storage-Confirmation':ticket,'Idempotency-Key':key}
      // Original clients remain the sole authority for paths and wire fields.
      switch(action){
        case 'create':return api.Create.POST(body as {level:string;devicePaths:string[]},headers).then(response=>{if(response?.data?.success!==undefined)return response;result(response);return {...response,data:{...response.data,success:0}}})
        case 'delete':return api.Delete.POST(body as {path:string;members:string[]},headers)
        case 'add':return api.Add.POST(body as {path:string;memberPath:string},headers)
        case 'remove':return api.Remove.POST(body as {path:string;memberPath:string},headers)
        case 'recover':return api.Recover.POST(body as {path:string;memberPath:string;checkRaidPartition?:boolean},headers)
        case 'autofix':return api.Autofix.POST(headers)
      }
    },
    dispose(){disposed=true;listRequest++;candidateRequest++},
  }
}
export async function prepareRaid(action:RaidAction,body:Record<string,unknown>,signal?:AbortSignal):Promise<RaidApproval>{
  const response=await fetch('/cgi-bin/luci/istore/storage/v1/raid/prepare/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'raid/'+action,body}),signal})
  const data=await response.json()
  if(!response.ok||data.success!==0)throw new Error(data.detail||data.error||'RAID 核对失败。')
  return decodeRaidApproval(data.result)
}
const pendingStorage='quickstart.storage.raid.pending.v1'
export interface RaidPendingReceipt {key:string;action?:RaidAction;target?:string}
export function parseRaidPendingReceipt(raw:string):RaidPendingReceipt|undefined {
  if(/^[a-f0-9]{32}$/.test(raw))return {key:raw} // Older pages stored only the key.
  try{
    const value=JSON.parse(raw) as RaidPendingReceipt
    if(!value||!(/^[a-f0-9]{32}$/).test(value.key)||value.action&&!['create','add','remove','recover','delete','autofix'].includes(value.action)||value.target&&(typeof value.target!=='string'||value.target.length>128))return undefined
    return {key:value.key,...(value.action?{action:value.action}:{}),...(value.target?{target:value.target}:{})}
  }catch{return undefined}
}
export function readRaidPendingReceipt():RaidPendingReceipt|undefined {try{return parseRaidPendingReceipt(sessionStorage.getItem(pendingStorage)||'')}catch{return undefined}}
export function readRaidPending():string {return readRaidPendingReceipt()?.key||''}
export function saveRaidPending(key:string,context?:Pick<RaidPendingReceipt,'action'|'target'>){try{if(key)sessionStorage.setItem(pendingStorage,context?JSON.stringify({key,...context}):key);else sessionStorage.removeItem(pendingStorage)}catch{/* The active page retains the original key. */}}

// A completed legacy RAID response is authoritative: the backend only sends
// success=0 after its durable task and final verification step have finished.
// Missing or malformed replies remain unknown and must keep the original key.
export function raidSubmissionOutcome(response:Envelope<unknown>|undefined):'succeeded'|'rejected'|'unknown' {
  const body=response?.data
  if(!body||typeof body.success!=='number'||!Number.isInteger(body.success))return 'unknown'
  return body.success===0&&!body.error?'succeeded':'rejected'
}

// A known rejection still needs an atomic server decision before its browser
// receipt can be cleared. An accepted task wins the race and is returned.
export async function settleRejectedRaidSubmission(key:string,transport:typeof fetch=fetch):Promise<{cancelled:boolean;taskId:string}>{
  if(!/^[a-f0-9]{32}$/.test(key))throw new Error('提交标识无效，请查询原任务。')
  const response=await transport('/cgi-bin/luci/istore/storage/v1/submission/cancel/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({key})})
  const body=await response.json()
  const task=body?.result
  if(!response.ok||body?.success!==0||typeof task?.id!=='string'||!/^[a-f0-9]{64}$/.test(task.id))throw new Error(body?.detail||body?.error||'尚未确认原提交结果，请继续查询原任务。')
  return {cancelled:task.plan?.request?.action==='cancelled-submission',taskId:task.id}
}
