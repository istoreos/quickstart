import {decodeTasks,type StorageTask} from './taskTypes'
import type {Capacity as StorageCapacity} from './types'

export interface SandboxCurrent {
 identityReliable:boolean;kind:'base'|'ordinary-ext4'|'managed-lv'
 root:{upper:string;work:string;lower:string;mountPoint:string;device:string;filesystem:string}
 name:string;path:string;filesystemId:string;resourceId:string;uuid:string;lvUuid:string;vgUuid:string;capacity:StorageCapacity
}
export interface SandboxCandidate {resourceId:string;volumeId:string;name:string;bytes:string;poolId:string;reason:string}
export interface SandboxAssociation {resourceId:string;volumeId:string;name:string;bytes:string;taskId:string;taskState:string;phase:string;reason:string}
export interface SandboxRestoration {taskId:string;pointId:string;rootTaskId:string;sourceId:string;resourceId:string;beforeBootId:string;phase:'requested'|'rejected'|'writing'|'interrupted'|'copied'|'boot-verified'|'cleanup-pending'|'done';taskState:string}
export interface SandboxMaintenance {taskId:string;action:'exit'|'reenter'|'release'|'reset'|'commit';commitPhase?:'requested'|'rejected'|'staging'|'writing'|'base-verified'|'clearing'|'prepared'|'interrupted';baseVerified?:boolean;exitTaskId?:string;rootTaskId:string;sourceId:string;resourceId:string;beforeBootId:string;phase:'requested'|'armed'|'done'|'failed';taskState:string}
export interface SandboxStatus {
 restoration?:SandboxRestoration
 maintenance?:SandboxMaintenance
 exitReason:string;reenterReason:string;releaseReason:string;resetReason:string;commitReason:string
 state:'off'|'starting'|'running'|'stopped'|'failed'|'unknown';association:SandboxAssociation|null
 readState:'fresh'|'stale'|'unavailable';bootId:string;sampledAt:string;current:SandboxCurrent|null
 candidates:SandboxCandidate[];reason:string;enableReason:string;resumeReason:string;pointReason:string;maintenanceReason:string
}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const decimal=(v:unknown)=>typeof v==='string'&&/^(0|[1-9]\d*)$/.test(v)
const text=(v:Record<string,unknown>,keys:string[])=>keys.every(k=>typeof v[k]==='string')
export function decodeSandboxStatus(value:unknown):SandboxStatus {
 if(!object(value)||!['fresh','stale','unavailable'].includes(String(value.readState))||!text(value,['bootId','sampledAt','reason','enableReason','pointReason','maintenanceReason'])||!Array.isArray(value.candidates)||value.candidates.length>256)throw new Error('沙箱状态响应不完整，暂停修改')
 const seen=new Set<string>()
 for(const candidate of value.candidates){if(!object(candidate)||!text(candidate,['resourceId','volumeId','name','bytes','poolId','reason'])||!decimal(candidate.bytes)||seen.has(String(candidate.volumeId)))throw new Error('沙箱候选卷身份未核实');seen.add(String(candidate.volumeId))}
 const current=value.current
 if(current!==null){if(!object(current)||typeof current.identityReliable!=='boolean'||!['base','ordinary-ext4','managed-lv'].includes(String(current.kind))||!text(current,['name','path','filesystemId','resourceId','uuid','lvUuid','vgUuid'])||!current.uuid||!object(current.root)||!text(current.root,['upper','work','lower','mountPoint','device','filesystem'])||!object(current.capacity))throw new Error('当前沙箱来源未核实')
  for(const k of ['blockBytes','filesystemBytes','usedBytes','availableBytes'])if(current.capacity[k]!==null&&!decimal(current.capacity[k]))throw new Error('当前沙箱容量未核实')
 }
 if(value.readState==='fresh'&&(current===null||!Number.isFinite(Date.parse(String(value.sampledAt)))||!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(String(value.bootId))))throw new Error('当前沙箱启动身份未核实')
 const state=value.state??(object(current)&&current.kind==='ordinary-ext4'?'running':'unknown'),association=value.association??null
 if(!['off','starting','running','stopped','failed','unknown'].includes(String(state)))throw new Error('沙箱任务状态未核实')
 if(association!==null&&(!object(association)||!text(association,['resourceId','volumeId','name','bytes','taskId','taskState','phase','reason'])||!decimal(association.bytes)||!/^[0-9a-f]{64}$/.test(String(association.taskId))||!String(association.resourceId).startsWith('lv:')||!['initializing','prepared','boot-requested','active','boot-failed','exited'].includes(String(association.phase))))throw new Error('沙箱关联与原任务未核实')
 if(value.resumeReason!==undefined&&typeof value.resumeReason!=='string')throw new Error('沙箱续作能力未核实')
 if(value.restoration!==undefined){const r=value.restoration;if(!object(r)||!text(r,['taskId','pointId','rootTaskId','sourceId','resourceId','beforeBootId','phase','taskState'])||!/^[a-f0-9]{64}$/.test(String(r.taskId))||!/^[a-f0-9]{32}$/.test(String(r.pointId))||!/^[a-f0-9]{64}$/.test(String(r.rootTaskId))||!uuid(r.beforeBootId)||!['requested','rejected','writing','interrupted','copied','boot-verified','cleanup-pending','done'].includes(String(r.phase))||!['unknown','queued','running','awaiting-reboot','interrupted','failed','succeeded','cancelled'].includes(String(r.taskState))||!object(association)||r.rootTaskId!==association.taskId||r.sourceId!==association.volumeId||r.resourceId!==association.resourceId)throw Error('原恢复任务与卷绑定未核实')}
 if(value.maintenance!==undefined){const m=value.maintenance;if(!object(m)||!text(m,['taskId','action','rootTaskId','sourceId','resourceId','beforeBootId','phase','taskState'])||!/^[a-f0-9]{64}$/.test(String(m.taskId))||!/^[a-f0-9]{64}$/.test(String(m.rootTaskId))||!uuid(m.beforeBootId)||!['exit','reenter','release','reset','commit'].includes(String(m.action))||!['requested','armed','done','failed'].includes(String(m.phase))||!['unknown','queued','running','awaiting-reboot','interrupted','failed','succeeded','cancelled'].includes(String(m.taskState))||m.action==='release'&&!/^[a-f0-9]{64}$/.test(String(m.exitTaskId))||!(object(association)&&m.rootTaskId===association.taskId&&m.sourceId===association.volumeId&&m.resourceId===association.resourceId||association===null&&m.action==='release'&&m.phase==='done'&&m.taskState==='succeeded')||value.restoration!==undefined)throw Error('原维护任务与卷绑定未核实')}
 if(object(value.maintenance)){const m=value.maintenance;if(m.action==='commit'){if(!['requested','rejected','staging','writing','base-verified','clearing','prepared','interrupted'].includes(String(m.commitPhase))||m.baseVerified!==undefined&&typeof m.baseVerified!=='boolean'||['base-verified','clearing','prepared'].includes(String(m.commitPhase))&&m.baseVerified!==true||['requested','rejected','staging','writing'].includes(String(m.commitPhase))&&m.baseVerified===true||m.phase==='done'&&(m.commitPhase!=='prepared'||m.baseVerified!==true))throw Error('原回写阶段与基础核实结果尚未核实')}else if(m.commitPhase!==undefined||m.baseVerified!==undefined)throw Error('原维护混入了其他回写范围')}
 for(const key of ['exitReason','reenterReason','releaseReason','resetReason','commitReason'])if(value[key]!==undefined&&typeof value[key]!=='string')throw Error('沙箱维护能力未核实')
 if(state==='stopped'&&(!object(value.maintenance)||value.maintenance.action!=='exit'||value.maintenance.phase!=='done'||value.maintenance.taskState!=='succeeded'||!object(association)||association.phase!=='exited'||!object(current)||current.kind!=='base'))throw Error('沙箱实际退出结果未核实')

 return {...value,state,association,resumeReason:value.resumeReason??'SANDBOX_RESUME_UNAVAILABLE: 当前后端未提供续作能力',exitReason:value.exitReason??'SANDBOX_MAINTENANCE_UNAVAILABLE: 当前后端未提供退出能力',reenterReason:value.reenterReason??'SANDBOX_MAINTENANCE_UNAVAILABLE: 当前后端未提供重新开启能力',releaseReason:value.releaseReason??'SANDBOX_RELEASE_UNAVAILABLE: 当前后端未提供解除关联能力',resetReason:value.resetReason??'SANDBOX_RESET_UNAVAILABLE: 当前后端未提供已核实的重置能力',commitReason:value.commitReason??'ROOT_COMMIT_UNAVAILABLE: 当前后端未提供已核实的回写能力'} as unknown as SandboxStatus
}
export async function readSandboxStatus(signal?:AbortSignal):Promise<SandboxStatus>{
 const response=await fetch('/cgi-bin/luci/istore/storage/v1/sandbox/',{credentials:'same-origin',cache:'no-store',signal})
 const envelope=await response.json()
 if(!response.ok||envelope.success!==0)throw new Error('沙箱实际状态读取失败，保留上次信息')
 return decodeSandboxStatus(envelope.result)
}
export function sandboxReason(reason:string){if(reason==='RECOVERY_SNAPSHOT_BUSY')return '所选恢复点仍被占用，请解除占用后再核对清理资格。';const message=reason.replace(/^[A-Z][A-Z0-9_]+:\s*/,'');return /^(Failed to fetch|NetworkError|Load failed|The operation was aborted)/.test(message)?'连接暂不可用，请保留原提交并查询原任务。':message}

export interface SandboxDraft {kind:'enable'|'resume';resourceId:string}
export interface SandboxPreview {beforeBootId:string;plan:Record<string,unknown>;resourceId:string;kind:SandboxDraft['kind'];willFormat:boolean;name:string;sourceName:string;bytes:string;steps:string[];confirmation:string}
export interface SandboxTaskInfo {task:StorageTask;resourceId:string;kind:SandboxDraft['kind'];beforeBootId:string;willFormat:boolean;previousTaskId:string}
const uuid=(v:unknown):v is string=>typeof v==='string'&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(v)
function rootParameters(value:unknown){
 if(!object(value)||!['enable','resume'].includes(String(value.kind))||typeof value.allowFormat!=='boolean'||!uuid(value.beforeBootId)||!object(value.volume)||!text(value.volume,['id','uuid','reservationBytes','purpose','initialization'])||!value.volume.uuid||value.volume.purpose!=='generic'||value.volume.initialization!=='raw'||!decimal(value.volume.reservationBytes)||value.kind==='resume'&&(typeof value.previousTaskId!=='string'||!/^[a-f0-9]{64}$/.test(value.previousTaskId)))throw new Error('沙箱任务的原卷与初始化范围未核实')
 return {kind:value.kind as SandboxDraft['kind'],resourceId:'lv:'+value.volume.uuid,beforeBootId:value.beforeBootId,willFormat:value.allowFormat,bytes:value.volume.reservationBytes,previousTaskId:typeof value.previousTaskId==='string'?value.previousTaskId:''}
}
export function decodeSandboxPreview(raw:unknown,draft:SandboxDraft):SandboxPreview{
 if(!object(raw)||!text(raw,['resourceId','kind','name','sourceName','bytes','confirmation'])||typeof raw.willFormat!=='boolean'||!decimal(raw.bytes)||!Array.isArray(raw.steps)||!raw.steps.length||raw.steps.length>16||raw.steps.some(v=>typeof v!=='string')||raw.confirmation!=='开启并重启'||!object(raw.plan)||typeof raw.plan.signature!=='string'||!raw.plan.signature||typeof raw.plan.expiresAt!=='string'||!Number.isFinite(Date.parse(raw.plan.expiresAt))||!object(raw.plan.request)||raw.plan.request.action!=='root-sandbox-enable'||!Array.isArray(raw.plan.request.targets)||raw.plan.request.targets.length!==1)throw new Error('沙箱预检响应不完整，不能确认执行')
 const parameters=rootParameters(raw.plan.request.parameters),target=raw.plan.request.targets[0]
 if(raw.resourceId!==draft.resourceId||raw.kind!==draft.kind||parameters.resourceId!==raw.resourceId||parameters.kind!==raw.kind||parameters.bytes!==raw.bytes||parameters.willFormat!==raw.willFormat||raw.kind==='enable'&&!raw.willFormat||!object(target)||target.id!==raw.resourceId||target.mode!=='use')throw new Error('沙箱预检目标已变化，请返回核对原卷')
 return {...raw,beforeBootId:parameters.beforeBootId} as unknown as SandboxPreview
}
export function decodeSandboxTask(raw:unknown,expected:Pick<SandboxTaskInfo,'resourceId'|'kind'|'beforeBootId'>):SandboxTaskInfo{
 const task=decodeTasks([raw])[0]
 if(task.plan.request.action!=='root-sandbox-enable')throw new Error('查询结果不属于系统沙箱任务，保留提交标识')
 const parameters=rootParameters(task.plan.request.parameters)
 if(parameters.resourceId!==expected.resourceId||parameters.kind!==expected.kind||parameters.beforeBootId!==expected.beforeBootId)throw new Error('查询任务不是原沙箱卷，保留提交标识')
 return {task,resourceId:parameters.resourceId,kind:parameters.kind,beforeBootId:parameters.beforeBootId,willFormat:parameters.willFormat,previousTaskId:parameters.previousTaskId}
}
async function sandboxRequest(path:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
 const response=await fetch('/cgi-bin/luci/istore/storage/v1/'+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal})
 const value=await response.json()
 if(!response.ok||value.success!==0)throw new Error(sandboxReason(typeof value.detail==='string'&&value.detail?value.detail:typeof value.error==='string'&&value.error?value.error:'尚未确认请求结果，请查询原任务'))
 return value.result
}
export async function preflightSandbox(draft:SandboxDraft,signal?:AbortSignal){return decodeSandboxPreview(await sandboxRequest('sandbox/plans/',draft,signal),draft)}
export async function applySandbox(preview:SandboxPreview,key:string,signal?:AbortSignal){return decodeSandboxTask(await sandboxRequest('sandbox/apply/',{plan:preview.plan,idempotencyKey:key,confirmation:preview.confirmation,acknowledged:true},signal),preview)}
export async function readSandboxTask(id:string,expected:Pick<SandboxTaskInfo,'resourceId'|'kind'|'beforeBootId'>,signal?:AbortSignal){
 if(!/^[a-f0-9]{64}$/.test(id))throw new Error('原任务标识未核实')
 const response=await fetch('/cgi-bin/luci/istore/storage/v1/task/?id='+encodeURIComponent(id),{credentials:'same-origin',cache:'no-store',signal}),value=await response.json()
 if(!response.ok||value.success!==0)throw new Error('原沙箱任务暂不可读，保留上次信息')
 return decodeSandboxTask(value.result,expected)
}
