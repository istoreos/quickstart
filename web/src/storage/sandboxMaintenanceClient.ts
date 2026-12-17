import {decodeTasks,type StorageTask} from './taskTypes'
import {sandboxReason,type SandboxStatus} from './sandboxClient'
import {validRootPointBase} from './rootPointClient'

export type SandboxMaintenanceAction='exit'|'reenter'|'release'|'reset'|'commit'
export interface SandboxMaintenanceBinding {action:SandboxMaintenanceAction;resourceId:string;sourceId:string;rootTaskId:string;beforeBootId:string;exitTaskId?:string}
export interface SandboxMaintenancePreview {action:SandboxMaintenanceAction;resourceId:string;name:string;bytes:string;confirmation:string;impact:string;plan:Record<string,unknown>}
export type SandboxMaintenanceTask=StorageTask&{response?:unknown}
export class MaintenancePreflightError extends Error {
 readonly code:string
 constructor(reason:string){super(sandboxReason(reason));this.code=reason.match(/^([A-Z][A-Z0-9_]+):/)?.[1]||''}
}
export interface CommitPreflightBlock {retainedDockerSource:boolean;reason:string}
export function commitPreflightBlock(error:unknown):CommitPreflightBlock|undefined{
 if(!(error instanceof MaintenancePreflightError))return
 if(!['ROOT_COMMIT_SPECIAL_FILE_UNSUPPORTED','ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED'].includes(error.code))return
 return {retainedDockerSource:error.code==='ROOT_COMMIT_RETAINED_DOCKER_SOURCE_UNSUPPORTED',reason:error.message}
}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const digest=(v:unknown)=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v)
const uuid=(v:unknown)=>typeof v==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(v)
const decimal=(v:unknown)=>typeof v==='string'&&/^[1-9]\d*$/.test(v)
export const maintenanceConfirmation=(a:SandboxMaintenanceAction)=>a==='exit'?'退出沙箱并重启':a==='release'?'解除关联':a==='reset'?'重置沙箱并重启':a==='commit'?'回写基础系统并重启':'重新开启并重启'
export function validMaintenanceBinding(v:unknown):v is SandboxMaintenanceBinding{return object(v)&&['exit','reenter','release','reset','commit'].includes(String(v.action))&&typeof v.resourceId==='string'&&/^lv:[A-Za-z0-9-]{1,64}$/.test(v.resourceId)&&typeof v.sourceId==='string'&&v.sourceId.length>0&&v.sourceId.length<=64&&digest(v.rootTaskId)&&uuid(v.beforeBootId)&&(v.action!=='release'||digest(v.exitTaskId))}
function parameters(raw:unknown,binding:SandboxMaintenanceBinding){
 if(!validMaintenanceBinding(binding)||!object(raw)||raw.action!==binding.action||raw.beforeBootId!==binding.beforeBootId||!object(raw.root)||!object(raw.root.volume)||!object(raw.root.pool))throw Error('维护任务的原卷或启动绑定未核实')
 const root=raw.root,volume=root.volume as Record<string,unknown>
 if(root.taskId!==binding.rootTaskId||volume.id!==binding.sourceId||'lv:'+volume.uuid!==binding.resourceId||volume.purpose!=='generic'||volume.initialization!=='raw'||!uuid(volume.fsUUID)||!decimal(volume.reservationBytes)||!uuid(root.baseUuid)||!uuid(root.beforeBootId)||!uuid(root.observedBootId)||!digest(root.firmwareId)||root.phase!==(binding.action==='exit'||binding.action==='reset'||binding.action==='commit'?'active':'exited')||(binding.action==='exit'||binding.action==='reset'||binding.action==='commit')&&root.observedBootId!==binding.beforeBootId||!['controlDigest','registryDigest','maintenanceDigest','pointHistoryDigest'].every(k=>digest(raw[k])))throw Error('维护范围不是原受管沙箱；不会重新初始化或接管其他卷')
 if(binding.action==='reset'){
  const reset=raw.reset
  if(!object(reset)||!validRootPointBase(reset.base)||reset.base.firmwareId!==root.firmwareId||reset.base.baseUuid!==root.baseUuid||!object(reset.runtime)||reset.runtime.protocol!=='quickstart-root-runtime-v1'||!['backendSHA256','guardSHA256','serviceSHA256','webSHA256'].every(k=>digest((reset.runtime as Record<string,unknown>)[k]))||!object(reset.mountConfig)||reset.mountConfig.version!==1||!digest(reset.mountConfig.sha256)||raw.allowFormat!==undefined||raw.operations!==undefined)throw Error('重置的基础、管理组件或独立挂载配置证明未核实，暂停执行')
 }else if(raw.reset!==undefined)throw Error('维护计划混入了其他重置范围')
 let commitBaseDigest:string|undefined
 if(binding.action==='commit'){
  const commit=raw.commit
  if(!object(commit)||!validRootPointBase(commit.base)||commit.base.firmwareId!==root.firmwareId||commit.base.baseUuid!==root.baseUuid||!object(commit.runtime)||commit.runtime.protocol!=='quickstart-root-runtime-v1'||!['backendSHA256','guardSHA256','serviceSHA256','webSHA256'].every(k=>digest((commit.runtime as Record<string,unknown>)[k]))||!digest(commit.currentFstabSHA256)||raw.allowFormat!==undefined||raw.operations!==undefined)throw Error('回写的原基础、管理组件或当前挂载配置证明未核实，暂停执行')
  commitBaseDigest=commit.base.digest
 }else if(raw.commit!==undefined)throw Error('维护计划混入了其他回写范围')
 if(binding.action==='release'&&(raw.exitTaskId!==binding.exitTaskId||!digest(raw.startupDigest)))throw Error('原退出任务或启动配置尚未核实，保留原关联')
 return {root,volume,commitBaseDigest}
}
function planScope(plan:unknown,binding:SandboxMaintenanceBinding){
 if(!object(plan)||!object(plan.request)||plan.request.action!=='root-sandbox-'+binding.action||!Array.isArray(plan.request.targets)||plan.request.targets.length!==1)throw Error('维护计划不属于原操作')
 const target=plan.request.targets[0]
 if(!object(target)||target.id!==binding.resourceId||target.mode!=='maintain'||plan.request.rootSandboxClaim!==undefined||plan.request.mountBindings!==undefined)throw Error('维护目标范围已变化')
 return parameters(plan.request.parameters,binding)
}
export function decodeMaintenancePreview(raw:unknown,binding:SandboxMaintenanceBinding):SandboxMaintenancePreview{
 if(!object(raw)||raw.action!==binding.action||raw.resourceId!==binding.resourceId||typeof raw.name!=='string'||!decimal(raw.bytes)||raw.confirmation!==maintenanceConfirmation(binding.action)||typeof raw.impact!=='string'||!raw.impact||!object(raw.plan)||typeof raw.plan.signature!=='string'||!raw.plan.signature||typeof raw.plan.expiresAt!=='string'||!Number.isFinite(Date.parse(raw.plan.expiresAt)))throw Error('维护预检未核实，尚未发送实际操作')
 const p=planScope(raw.plan,binding)
 if(binding.action==='reset'&&raw.impact!=='清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。')throw Error('重置影响范围已变化，请返回核对')
 if(binding.action==='commit'&&raw.impact!=='将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。')throw Error('回写影响范围已变化，请返回核对')
 if(p.volume.reservationBytes!==raw.bytes||p.volume.name!==raw.name)throw Error('维护卷身份或容量已变化，请返回核对')
 return raw as unknown as SandboxMaintenancePreview
}
export function decodeMaintenanceTask(raw:unknown,binding:SandboxMaintenanceBinding):SandboxMaintenanceTask{
 const task:SandboxMaintenanceTask=decodeTasks([raw])[0],p=planScope(task.plan,binding)
 if(task.response!==undefined&&task.response!==null){const r=task.response;if(!object(r)||r.action!==binding.action||r.rootTaskId!==binding.rootTaskId||r.resourceId!==binding.resourceId||r.fsUuid!==p.volume.fsUUID||!uuid(r.bootId)||binding.action!=='release'&&r.bootId===binding.beforeBootId||!['running','stopped','off','failed'].includes(String(r.state))||task.state==='succeeded'&&r.state!==(binding.action==='exit'?'stopped':binding.action==='release'?'off':'running'))throw Error('原维护任务的实际结果尚未核实');if(binding.action==='commit'&&task.state==='succeeded'&&(!digest(r.baseDigest)||r.baseDigest===p.commitBaseDigest))throw Error('回写的新基础结果尚未核实')}
 return task
}
export function maintenanceObserved(task:SandboxMaintenanceTask,binding:SandboxMaintenanceBinding,status:SandboxStatus|undefined){
 if(task.state!=='succeeded'||!object(task.response)||!status||status.readState!=='fresh'||!status.current)return false
 const p=planScope(task.plan,binding),r=task.response,m=status.maintenance
 if(r.action!==binding.action||r.rootTaskId!==binding.rootTaskId||r.resourceId!==binding.resourceId||r.fsUuid!==p.volume.fsUUID||!uuid(r.bootId)||binding.action!=='release'&&r.bootId===binding.beforeBootId)return false
 if(m?.taskId!==task.id||m.action!==binding.action||m.rootTaskId!==binding.rootTaskId||m.sourceId!==binding.sourceId||m.resourceId!==binding.resourceId||m.beforeBootId!==binding.beforeBootId||m.phase!=='done'||m.taskState!=='succeeded')return false
 if(binding.action==='commit'&&(m.commitPhase!=='prepared'||m.baseVerified!==true||!digest(r.baseDigest)||r.baseDigest===p.commitBaseDigest))return false
 if(binding.action==='release')return m.action==='release'&&m.exitTaskId===binding.exitTaskId&&m.rootTaskId===binding.rootTaskId&&m.sourceId===binding.sourceId&&m.resourceId===binding.resourceId&&status.association===null&&status.state==='off'&&status.current.kind==='base'&&status.current.uuid===p.root.baseUuid
 if(status.bootId===binding.beforeBootId)return false
 return !!status.association&&status.association.taskId===binding.rootTaskId&&status.association.resourceId===binding.resourceId&&status.association.volumeId===binding.sourceId&&(r.bootId===status.bootId||binding.action==='reset'||binding.action==='commit')&&(binding.action==='exit'?status.state==='stopped'&&status.current.kind==='base'&&status.current.uuid===p.root.baseUuid:status.state==='running'&&status.current.kind==='managed-lv'&&status.current.resourceId===binding.resourceId&&status.current.uuid===p.volume.fsUUID)
}
async function post(path:string,body:unknown,signal?:AbortSignal){
 const response=await fetch('/cgi-bin/luci/istore/storage/v1/sandbox/maintenance/'+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal}),value=await response.json()
 if(!response.ok||value.success!==0){
  const reason=typeof value.detail==='string'&&value.detail?value.detail:typeof value.error==='string'&&value.error?value.error:'维护受理结果尚未确认，请查询原任务'
  if(path==='plans/'&&typeof value.success==='number'&&value.success!==0)throw new MaintenancePreflightError(reason)
  throw Error(sandboxReason(reason))
 }
 return value.result
}
export async function preflightMaintenance(binding:SandboxMaintenanceBinding,signal?:AbortSignal){return decodeMaintenancePreview(await post('plans/',{action:binding.action,resourceId:binding.resourceId},signal),binding)}
export async function applyMaintenance(preview:SandboxMaintenancePreview,binding:SandboxMaintenanceBinding,key:string,signal?:AbortSignal){decodeMaintenancePreview(preview,binding);return decodeMaintenanceTask(await post('apply/',{plan:preview.plan,idempotencyKey:key,confirmation:preview.confirmation,acknowledged:true},signal),binding)}
export async function readMaintenanceTask(id:string,binding:SandboxMaintenanceBinding,signal?:AbortSignal){
 if(!digest(id))throw Error('原维护任务标识未核实')
 const response=await fetch('/cgi-bin/luci/istore/storage/v1/task/?id='+encodeURIComponent(id),{credentials:'same-origin',cache:'no-store',signal}),value=await response.json()
 if(!response.ok||value.success!==0)throw Error('原维护任务暂不可读，保留提交标识')
 return decodeMaintenanceTask(value.result,binding)
}
