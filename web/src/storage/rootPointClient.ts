import {decodeRecovery,decodeRecoveryReview,recoveryRequest,type RecoveryStatus,type RecoveryReview} from './recoveryClient'
import {decodeTasks,type StorageTask} from './taskTypes'

export interface RootPointOwner {sourceId:string;resourceId:string;rootTaskId:string;bootId:string}
export interface RootPointDraft {action:'create'|'delete'|'inspect'|'restore'|'cleanup';pointId?:string;name?:string;restoreTaskId?:string}
export interface RootPointBase {version:1;firmwareId:string;baseUuid:string;digest:string;objects:number;bytes:string}
export interface RootPointBinding extends RootPointOwner {action:RootPointDraft['action'];pointId:string;name:string;restoreTaskId?:string;rootExitTaskId?:string;rootSnapshotUuid?:string;rootBase?:RootPointBase}
export interface RootPointStatus extends RecoveryStatus {readState:'fresh'|'stale'|'unavailable';sampledAt:string}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const uuid=(v:unknown)=>typeof v==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(v)
export const validRootPointBase=(v:unknown):v is RootPointBase=>object(v)&&v.version===1&&id(v.firmwareId,64)&&uuid(v.baseUuid)&&id(v.digest,64)&&Number.isSafeInteger(v.objects)&&Number(v.objects)>0&&Number(v.objects)<=65536&&typeof v.bytes==='string'&&v.bytes.length<=10&&/^(0|[1-9]\d*)$/.test(v.bytes)&&BigInt(v.bytes)<=BigInt('4294967296')
const base=validRootPointBase
const snapshot=(v:unknown)=>typeof v==='string'&&/^[A-Za-z0-9-]{1,64}$/.test(v)
const sameBase=(a:RootPointBase,b:RootPointBase)=>a.version===b.version&&a.firmwareId===b.firmwareId&&a.baseUuid===b.baseUuid&&a.digest===b.digest&&a.objects===b.objects&&a.bytes===b.bytes
const id=(v:unknown,length:number)=>typeof v==='string'&&new RegExp('^[a-f0-9]{'+length+'}$').test(v)
export function validRootPointBinding(v:unknown):v is RootPointBinding {
 return object(v)&&typeof v.sourceId==='string'&&v.sourceId.length>0&&typeof v.resourceId==='string'&&v.resourceId.startsWith('lv:')&&v.resourceId.length>3&&id(v.rootTaskId,64)&&typeof v.bootId==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(v.bootId)&&['create','delete','inspect','restore','cleanup'].includes(String(v.action))&&typeof v.name==='string'&&Array.from(v.name).length<=48&&!/[\x00\r\n]/.test(v.name)&&(v.action==='create'?v.pointId==='':id(v.pointId,32))&&(v.action!=='cleanup'||id(v.restoreTaskId,64))&&(v.rootSnapshotUuid===undefined||snapshot(v.rootSnapshotUuid))&&(v.rootBase===undefined||base(v.rootBase))&&(v.rootExitTaskId===undefined||id(v.rootExitTaskId,64)&&['delete','inspect'].includes(String(v.action))&&snapshot(v.rootSnapshotUuid)&&v.rootSnapshotUuid!==v.resourceId.slice(3))
}
export function rootPointBinding(owner:RootPointOwner,draft:RootPointDraft):RootPointBinding {
 const result={...owner,action:draft.action,pointId:draft.pointId||'',name:draft.action==='create'?(draft.name?.trim()||'系统改动恢复点'):'',...(draft.action==='cleanup'?{restoreTaskId:draft.restoreTaskId}:{})}
 if(!validRootPointBinding(result))throw Error('恢复点的原卷、启动或名称尚未核实')
 return result
}
export function decodeRootPointStatus(raw:unknown):RootPointStatus {
 const status=decodeRecovery(raw)
 if(!object(raw)||!['fresh','stale','unavailable'].includes(String(raw.readState))||typeof raw.sampledAt!=='string'||raw.readState==='fresh'&&!Number.isFinite(Date.parse(raw.sampledAt))||status.sources.length>1||status.sources.some(s=>s.owner!=='system'||s.kind!=='root_overlay')||status.points.some(p=>!id(p.id,32)||p.owner!=='system'||p.scope!=='root_overlay')||new Set(status.points.map(p=>p.id)).size!==status.points.length)throw Error('根恢复点状态不完整，保留原记录')
 return raw as unknown as RootPointStatus
}
function checkRequest(plan:unknown,expected:RootPointBinding){
 if(!object(plan)||!object(plan.request))throw Error('原恢复点计划尚未核实')
 const r=plan.request,p=r.parameters,targets=r.targets
 if(r.action!=='recovery-'+expected.action||!object(p)||p.rootTaskId!==expected.rootTaskId||p.rootBootId!==expected.bootId||!object(p.source)||p.source.kind!=='root_overlay'||p.source.owner!=='system'||p.source.id!==expected.sourceId||p.source.resourceId!==expected.resourceId||!object(p.draft)||p.draft.owner!=='system'||p.draft.sourceId!==expected.sourceId||p.draft.action!==expected.action||(p.draft.pointId||'')!==expected.pointId||expected.action==='create'&&p.draft.name!==expected.name||!Array.isArray(targets)||targets.length!==1||!object(targets[0])||targets[0].id!==expected.resourceId||targets[0].mode!=='maintain')throw Error('查询结果不属于原恢复点提交，保留提交标识')
 if((expected.action==='restore'||expected.action==='cleanup')&&(!snapshot(p.rootSnapshotUuid)||p.rootSnapshotUuid===expected.resourceId.slice(3)||!base(p.rootBase)||expected.rootSnapshotUuid!==undefined&&p.rootSnapshotUuid!==expected.rootSnapshotUuid||expected.rootBase!==undefined&&!sameBase(p.rootBase,expected.rootBase)||expected.action==='restore'&&p.rootRestoreTaskId!==undefined||expected.action==='cleanup'&&p.rootRestoreTaskId!==expected.restoreTaskId||!object(p.point)||p.point.consistency!=='filesystem'||p.point.state!==(expected.action==='restore'?'available':'used')))throw Error('原恢复点的快照、基础或恢复任务绑定尚未核实')
 if(p.rootExitTaskId!==undefined&&(!id(p.rootExitTaskId,64)||!['delete','inspect'].includes(expected.action)||!snapshot(p.rootSnapshotUuid)||p.rootSnapshotUuid===expected.resourceId.slice(3))||expected.rootExitTaskId!==undefined&&(p.rootExitTaskId!==expected.rootExitTaskId||p.rootSnapshotUuid!==expected.rootSnapshotUuid))throw Error('停止态原退出任务或快照绑定尚未核实')
 if(expected.action!=='create'&&(!object(p.point)||p.point.id!==expected.pointId||p.point.sourceId!==expected.sourceId||p.point.owner!=='system'||p.point.scope!=='root_overlay'))throw Error('原恢复点目标已变化，请返回核对')
 return p
}
export function bindRootPointReview(review:RecoveryReview,binding:RootPointBinding):RootPointBinding {
 const p=checkRequest(review.plan,binding)
 return p.rootExitTaskId!==undefined?{...binding,rootExitTaskId:p.rootExitTaskId as string,rootSnapshotUuid:p.rootSnapshotUuid as string}:binding.action==='restore'||binding.action==='cleanup'?{...binding,rootSnapshotUuid:p.rootSnapshotUuid as string,rootBase:p.rootBase as unknown as RootPointBase}:binding
}
export function decodeRootPointReview(raw:unknown,expected:RootPointBinding):RecoveryReview {
 const review=decodeRecoveryReview(raw)
 checkRequest(review.plan,expected)
 const confirmation={create:'确认创建恢复点',delete:'确认删除恢复点',inspect:'确认核对原恢复点',restore:'确认使用恢复点',cleanup:'确认清理'}[expected.action]
 if(review.confirmation!==confirmation||!review.source||review.source.id!==expected.sourceId||review.source.resourceId!==expected.resourceId||review.source.kind!=='root_overlay'||review.source.owner!=='system'||expected.action!=='create'&&review.point?.id!==expected.pointId)throw Error('恢复点确认范围不完整')
 // Preserve the complete signed object and its JSON representation.
 return review
}
export function decodeRootPointTask(raw:unknown,expected:RootPointBinding):StorageTask {
 const task=decodeTasks([raw])[0]
 checkRequest(task.plan,expected)
 return task
}
export function rootPointObserved(task:StorageTask,binding:RootPointBinding,status:RootPointStatus|undefined):boolean {
 if(task.state!=='succeeded'||!status||status.readState!=='fresh'||!object(task)||!object(task.response))return false
 if(binding.action==='restore'||binding.action==='cleanup'){
  const r=task.response,current=status.points.find(p=>p.id===binding.pointId&&p.sourceId===binding.sourceId&&p.owner==='system'&&p.scope==='root_overlay'&&p.state==='used')
  if(!current||r.pointId!==binding.pointId||r.cleanupState!=='done')return false
  if(binding.action==='cleanup')return r.restoreTaskId===binding.restoreTaskId
  const observed=r.observation;return r.restoreState==='verified'&&object(observed)&&uuid(observed.bootId)&&observed.bootId!==binding.bootId&&observed.lvUuid===binding.resourceId.slice(3)&&uuid(observed.fsUuid)
 }
 let result
 try{result=decodeRecovery({sources:[],points:[task.response.point],partial:false,retention:''}).points[0]}catch{return false}
 if(result.owner!=='system'||result.scope!=='root_overlay'||result.sourceId!==binding.sourceId||binding.action!=='create'&&result.id!==binding.pointId)return false
 const current=status.points.find(p=>p.id===result.id&&p.sourceId===result.sourceId&&p.owner===result.owner&&p.scope===result.scope&&p.name===result.name&&p.consistency===result.consistency)
 if(!current)return false
 if(binding.action==='delete')return result.state==='deleted'&&current.state==='deleted'
 return binding.action==='create'&&result.state==='available'&&result.consistency==='filesystem'&&(current.state==='available'&&!current.reason||current.state==='unknown'&&(current.reason?.startsWith('ROOT_RECOVERY_BASE_CHANGED:')===true||current.reason?.startsWith('ROOT_RECOVERY_RUNTIME_UNVERIFIED:')===true))
}
export async function readRootPoints(signal?:AbortSignal){return decodeRootPointStatus(await recoveryRequest('sandbox/points/',undefined,signal))}
export async function preflightRootPoint(binding:RootPointBinding,signal?:AbortSignal){return decodeRootPointReview(await recoveryRequest('sandbox/points/plans/',{owner:'system',sourceId:binding.sourceId,action:binding.action,pointId:binding.pointId||undefined,name:binding.action==='create'?binding.name:undefined},signal),binding)}
export async function applyRootPoint(review:RecoveryReview,binding:RootPointBinding,key:string,signal?:AbortSignal){return decodeRootPointTask(await recoveryRequest('sandbox/points/apply/',{plan:review.plan,idempotencyKey:key,confirmation:review.confirmation,acknowledged:true},signal),binding)}
export async function readRootPointTask(id:string,binding:RootPointBinding,signal?:AbortSignal){
 if(!/^[a-f0-9]{64}$/.test(id))throw Error('原恢复点任务标识未核实')
 return decodeRootPointTask(await recoveryRequest('task/?id='+encodeURIComponent(id),undefined,signal),binding)
}
