import {Ext4RejectedError} from './ext4Client'
import type {StorageResource} from './types'
export interface DockerBinding {resourceId:string;identity:string;uuid:string;ancestry:string[];mountPoint:string;mountRoot:string;path:string;filesystemBytes:string;inode:string}
export interface DockerRuntime {path:string;running:boolean;bytes:string;bytesKnown?:boolean;containers:number;containerIds:string[]|null;driver:string;liveRestore:boolean;configDigest:string;workloadKnown?:boolean;workloadEmpty?:boolean}
export type DockerMode='copy'|'switch'|'replace'
export function recommendedDockerMode(runtime:DockerRuntime|null|undefined):DockerMode {return runtime?.workloadKnown===true&&runtime.workloadEmpty===true?'switch':'copy'}
export interface DockerStatus {canPlan:boolean;runtime:DockerRuntime|null;handoff:{version:number;phase:string;parameters:{source:DockerBinding;target:DockerBinding;mode?:DockerMode;backupPath?:string};updatedAt:string}|null;ready:boolean;reason:string;recovery:string}
export interface DockerPreview {plan:Record<string,unknown>;source:DockerBinding;target:DockerBinding;requiredBytes:string;availableBytes:string|null;steps:string[];confirmation:string;mode:DockerMode;targetContents:''|'empty'|'docker'|'other';backupPath?:string}
export interface DockerDraft {kind:'migrate'|'resume';mode?:DockerMode;resourceId?:string;mountPoint?:string;path?:string}
const decimal=(v:unknown):v is string=>typeof v==='string'&&/^(0|[1-9]\d*)$/.test(v)
const strings=(v:unknown):v is string[]=>Array.isArray(v)&&v.length<=64&&v.every(x=>typeof x==='string')
function binding(v:unknown):v is DockerBinding {if(!v||typeof v!=='object')return false;const b=v as DockerBinding;return ['resourceId','identity','uuid','mountPoint','mountRoot','path'].every(k=>typeof b[k as keyof DockerBinding]==='string'&&!!b[k as keyof DockerBinding])&&strings(b.ancestry)&&decimal(b.filesystemBytes)&&decimal(b.inode)}
export function decodeDockerStatus(v:unknown):DockerStatus {
  const s=v as DockerStatus
  if(s?.runtime&&(s.runtime.bytesKnown!==undefined&&typeof s.runtime.bytesKnown!=='boolean'||s.runtime.workloadKnown!==undefined&&typeof s.runtime.workloadKnown!=='boolean'||s.runtime.workloadEmpty!==undefined&&typeof s.runtime.workloadEmpty!=='boolean'||s.runtime.workloadEmpty===true&&s.runtime.workloadKnown!==true))throw new Error('Docker 状态响应不完整，保留原任务并暂停修改')
  if(!s||typeof s!=='object'||typeof s.canPlan!=='boolean'||typeof s.ready!=='boolean'||typeof s.reason!=='string'||typeof s.recovery!=='string'||!(s.runtime===null||s.runtime&&typeof s.runtime.path==='string'&&typeof s.runtime.running==='boolean'&&decimal(s.runtime.bytes)&&Number.isSafeInteger(s.runtime.containers)&&s.runtime.containers>=0&&typeof s.runtime.driver==='string'&&typeof s.runtime.liveRestore==='boolean'&&typeof s.runtime.configDigest==='string'&&(s.runtime.containerIds===null||Array.isArray(s.runtime.containerIds)&&s.runtime.containerIds.length<=1024&&s.runtime.containerIds.every(v=>typeof v==='string')))||!(s.handoff===null||s.handoff&&s.handoff.version===1&&['blocked','staging','stopped','copying','copied','verified','switching','switched','starting','active'].includes(s.handoff.phase)&&binding(s.handoff.parameters?.source)&&binding(s.handoff.parameters?.target)&&typeof s.handoff.updatedAt==='string'&&Number.isFinite(Date.parse(s.handoff.updatedAt))))throw new Error('Docker 状态响应不完整，保留原任务并暂停修改')
  return s
}
export function decodeDockerPreview(v:unknown):DockerPreview {
  const p=v as DockerPreview
  if(p&&typeof p==='object'){if(p.mode===undefined)p.mode='copy';if(p.targetContents===undefined)p.targetContents=''}
  if(!p||typeof p!=='object'||!p.plan||typeof p.plan.signature!=='string'||typeof p.plan.expiresAt!=='string'||!Number.isFinite(Date.parse(p.plan.expiresAt))||!binding(p.source)||!binding(p.target)||!decimal(p.requiredBytes)||!(p.availableBytes===null||decimal(p.availableBytes))||!strings(p.steps)||!p.steps.length||typeof p.confirmation!=='string'||p.confirmation!==p.target.path||!['copy','switch','replace'].includes(p.mode)||!['','empty','docker','other'].includes(p.targetContents)||p.mode==='replace'&&!p.backupPath)throw new Error('Docker 迁移计划不完整，不能确认执行')
  return p
}
// Presentation must describe the same signed operation that the owner will apply.
// This adds no authorization: the owning backend still verifies all live facts.
export function verifyDockerPreview(p:DockerPreview,draft:DockerDraft,status:DockerStatus,target?:StorageResource,now=Date.now()):void {
  const fail=()=>{throw new Error('迁移计划与当前目标或原记录不一致，请重新核对')}
  const plannedMode=p.mode||'copy',plannedContents=p.targetContents||''
  const same=(a:unknown,b:DockerBinding)=>{
    if(!binding(a))return false
    return (['resourceId','identity','uuid','mountPoint','mountRoot','path','filesystemBytes','inode'] as const).every(k=>a[k]===b[k])&&a.ancestry.length===b.ancestry.length&&a.ancestry.every((v,i)=>v===b.ancestry[i])
  }
  const request=p.plan.request as {action?:unknown;targets?:{id?:unknown;mode?:unknown}[];parameters?:Record<string,unknown>}|undefined,params=request?.parameters
  if(!status.canPlan||!Number.isFinite(Date.parse(String(p.plan.expiresAt)))||Date.parse(String(p.plan.expiresAt))<=now||request?.action!=='docker-migrate'||!Array.isArray(request.targets)||request.targets.length!==1||request.targets[0].id!==p.target.resourceId||request.targets[0].mode!=='use'||params?.kind!==draft.kind||!same(params.source,p.source)||!same(params.target,p.target)||params.requiredBytes!==p.requiredBytes||p.confirmation!==p.target.path||(params.mode||'copy')!==plannedMode||(params.targetContents||'')!==plannedContents||params.backupPath!==p.backupPath)fail()
  if(draft.kind==='resume'){
    if(!status.handoff||status.handoff.phase==='active'||!same(status.handoff.parameters.source,p.source)||!same(status.handoff.parameters.target,p.target)||status.handoff.parameters.mode&&status.handoff.parameters.mode!==plannedMode)fail()
    return
  }
  if(plannedMode!==(draft.mode||'copy')||status.handoff&&status.handoff.phase!=='active'||!status.runtime?.running||status.runtime.path!==p.source.path||!target||target.id!==draft.resourceId||target.id!==p.target.resourceId||target.identity.key!==p.target.identity||target.identity.uuid!==p.target.uuid)fail()
  const plannedRuntime=params?.runtime as {workloadKnown?:unknown;workloadEmpty?:unknown}|undefined
  if(plannedMode==='switch'&&plannedContents==='empty'&&status.runtime?.workloadKnown===true&&status.runtime.workloadEmpty===true&&(plannedRuntime?.workloadKnown!==true||plannedRuntime.workloadEmpty!==true))fail()
  if(draft.mountPoint&&draft.mountPoint!==p.target.mountPoint||draft.path&&draft.path!==p.target.path||target&&target.mounts.length>0&&(target.mounts.length!==1||target.mounts[0]!==p.target.mountPoint))fail()
}
async function request(path:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
  const response=await fetch('/cgi-bin/luci/istore/storage/v1/docker/'+path,{method:body===undefined?'GET':'POST',credentials:'same-origin',headers:body===undefined?undefined:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal});const envelope=await response.json()
  if(envelope.success!==undefined&&envelope.success!==0)throw new Ext4RejectedError(envelope.detail||envelope.error||'Docker 存储操作被拒绝')
  if(!response.ok||envelope.success!==0)throw new Error('尚未确认任务结果，请先查询原任务')
  return envelope.result
}
export async function readDockerStatus(signal?:AbortSignal){return decodeDockerStatus(await request('',undefined,signal))}
export async function planDocker(draft:DockerDraft,signal?:AbortSignal){return decodeDockerPreview(await request('plans/',draft,signal))}
export async function applyDocker(preview:DockerPreview,key:string,confirmation:string,acknowledged:boolean,signal?:AbortSignal){const raw=await request('apply/',{plan:preview.plan,idempotencyKey:key,confirmation,acknowledged},signal) as {id?:unknown};if(!raw||typeof raw.id!=='string'||!/^[a-f0-9]{64}$/.test(raw.id))throw new Error('尚未取得任务标识，请查询原任务');return raw.id}
export interface DockerTaskProgress {state:string;steps:{name:string;state:string;error?:string}[];targetPath:string}
export async function readDockerTask(id:string,signal?:AbortSignal):Promise<DockerTaskProgress>{
  if(!/^[a-f0-9]{64}$/.test(id))throw new Error('Docker 任务标识无效')
  const response=await fetch('/cgi-bin/luci/istore/storage/v1/task/?id='+encodeURIComponent(id),{credentials:'same-origin',cache:'no-store',signal})
  const body=await response.json(),task=body.result as DockerTaskProgress&{id?:string;plan?:{request?:{action?:string;parameters?:{target?:{path?:string}}}}}
  const targetPath=task?.plan?.request?.parameters?.target?.path
  if(!response.ok||body.success!==0||task?.id!==id||task.plan?.request?.action!=='docker-migrate'||typeof targetPath!=='string'||!targetPath.startsWith('/')||!['queued','running','succeeded','failed','interrupted'].includes(task.state)||!Array.isArray(task.steps)||task.steps.length>32||task.steps.some(step=>typeof step.name!=='string'||typeof step.state!=='string'||step.error!==undefined&&typeof step.error!=='string'))throw new Error('任务状态暂不可读，请到任务记录核对')
  return {state:task.state,steps:task.steps,targetPath}
}
