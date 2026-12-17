export interface RecoverySource {owner:string;id:string;resourceId:string;name:string;kind:string;generation:number;consistency:string;coverage:string[];exclusions:string[];reason?:string;blockedActions?:Record<string,string>}
export interface RecoveryPoint {id:string;sourceId:string;owner:string;name:string;state:string;consistency:string;scope:string;createdAt:string;reason?:string;managedDiskCount?:number;space?:{before:Record<string,string>;after?:Record<string,string>;state:string}}
export interface RecoveryStatus {sources:RecoverySource[];points:RecoveryPoint[];partial:boolean;reason?:string;retention:string}
export interface DirectoryBinding {resourceId:string;path:string;uuid:string}
export interface BackupJob {id:string;state:string;parameters:{source:RecoverySource;point:RecoveryPoint;guestPolicy?:string;roots:string[];workspace:DirectoryBinding;repository:DirectoryBinding};result:{repositoryId:string;revisionId:string;repositoryVerified:boolean};createdAt:string;updatedAt:string;error?:string}
export interface RestoreJob {id:string;backupId:string;state:string;destination:DirectoryBinding;proof?:{files:number;directories:number;symlinks:number;bytes:string;method:string};updatedAt:string;error?:string}
export interface BackupStatus {state:{version:1;jobs:BackupJob[];restores:RestoreJob[]};available:boolean;reason?:string;coverage:string}
export type RecoveryKind='point'|'backup'|'restore'
export interface RecoveryReview {plan:Record<string,unknown>&{signature:string};confirmation:string;impact:string;coverage?:string;retention?:string;source?:RecoverySource;point?:RecoveryPoint;parameters?:Record<string,unknown>}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const strings=(v:unknown):v is string[]=>Array.isArray(v)&&v.length<=256&&v.every(s=>typeof s==='string')
const text=(v:unknown)=>typeof v==='string'
const date=(v:unknown)=>text(v)&&Number.isFinite(Date.parse(v as string))
const reasons=(v:unknown)=>v===undefined||object(v)&&Object.keys(v).length<=16&&Object.values(v).every(text)
const source=(v:unknown)=>object(v)&&['lighthost','system'].includes(String(v.owner))&&['id','resourceId','name','kind','consistency'].every(k=>text(v[k]))&&Number.isSafeInteger(v.generation)&&strings(v.coverage)&&strings(v.exclusions)&&reasons(v.blockedActions)&&(v.reason===undefined||text(v.reason))
const blockFields=['dataUsedBlocks','dataTotalBlocks','metadataUsedBlocks','metadataTotalBlocks']
const poolSample=(v:unknown)=>object(v)&&text(v.state)&&text(v.sampledAt)&&(v.sampledAt===''?v.state!=='fresh':date(v.sampledAt))&&blockFields.every(k=>text(v[k])&&(v[k]===''?v.state!=='fresh':/^[0-9]+$/.test(v[k] as string)))
const space=(v:unknown)=>v===undefined||object(v)&&poolSample(v.before)&&(v.after===undefined||poolSample(v.after))&&['fresh','unknown'].includes(String(v.state))
const point=(v:unknown)=>object(v)&&['id','sourceId','owner','name','state','consistency','scope','createdAt'].every(k=>text(v[k]))&&space(v.space)&&(v.managedDiskCount===undefined||Number.isSafeInteger(v.managedDiskCount)&&Number(v.managedDiskCount)>=0)&&(v.reason===undefined||text(v.reason))
const binding=(v:unknown)=>object(v)&&['resourceId','path','uuid'].every(k=>text(v[k])&&v[k]!=='')
const taskID=(v:unknown)=>text(v)&&/^[a-f0-9]{64}$/.test(v as string)
const phases=new Set(['preparing','queued','running','succeeded','failed','cancelled','interrupted','unknown'])
const proof=(v:unknown)=>object(v)&&['files','directories','symlinks'].every(k=>Number.isSafeInteger(v[k]))&&text(v.bytes)&&v.method==='independent-readback-blake3-256'
export function decodeRecovery(v:unknown):RecoveryStatus {
 if(!object(v)||!Array.isArray(v.sources)||v.sources.length>256||v.sources.some(s=>!source(s))||!Array.isArray(v.points)||v.points.length>8192||v.points.some(p=>!point(p))||typeof v.partial!=='boolean'||!text(v.retention)||(v.reason!==undefined&&!text(v.reason)))throw Error('恢复点响应不完整，保留已有记录')
 return v as unknown as RecoveryStatus
}
export function decodeBackups(v:unknown):BackupStatus {
 if(!object(v)||typeof v.available!=='boolean'||!text(v.coverage)||!object(v.state)||v.state.version!==1||!Array.isArray(v.state.jobs)||v.state.jobs.length>128||!Array.isArray(v.state.restores)||v.state.restores.length>128)throw Error('备份状态不完整，保留已有记录')
 if(v.state.jobs.some(j=>!object(j)||!taskID(j.id)||!phases.has(String(j.state))||!object(j.parameters)||!source(j.parameters.source)||!point(j.parameters.point)||(j.parameters.guestPolicy!==undefined&&!text(j.parameters.guestPolicy))||!strings(j.parameters.roots)||!binding(j.parameters.workspace)||!binding(j.parameters.repository)||!object(j.result)||!text(j.result.repositoryId)||!text(j.result.revisionId)||typeof j.result.repositoryVerified!=='boolean'||!date(j.createdAt)||!date(j.updatedAt)||(j.error!==undefined&&!text(j.error))))throw Error('备份记录不完整')
 if(v.state.restores.some(r=>!object(r)||!taskID(r.id)||!taskID(r.backupId)||!phases.has(String(r.state))||!binding(r.destination)||!date(r.updatedAt)||(r.error!==undefined&&!text(r.error))||r.proof!==undefined&&!proof(r.proof)))throw Error('独立恢复记录不完整')
 return v as unknown as BackupStatus
}
export function decodeRecoveryReview(v:unknown):RecoveryReview {
 if(!object(v)||!object(v.plan)||!text(v.plan.signature)||!v.plan.signature||!object(v.plan.request)||!text(v.confirmation)||!v.confirmation||!text(v.impact)||(v.coverage!==undefined&&!text(v.coverage)))throw Error('计划内容不完整，请重新核对')
 return v as unknown as RecoveryReview
}
export async function recoveryRequest(path:string,body?:unknown,signal?:AbortSignal):Promise<unknown>{
 const r=await fetch('/cgi-bin/luci/istore/storage/v1/'+path,{credentials:'same-origin',cache:'no-store',method:body===undefined?'GET':'POST',headers:body===undefined?undefined:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal})
 const v:unknown=await r.json();if(!object(v)||!r.ok||v.success!==0)throw Error(object(v)?String(v.detail||v.error||'结果未确认，请查询原任务'):'响应不完整，请查询原任务');return v.result
}
export function mergeRecovery(previous:RecoveryStatus|undefined,current:RecoveryStatus):RecoveryStatus {
 if(!previous||!current.partial)return current
 const sources=[...current.sources],points=[...current.points]
 for(const old of previous.sources){const fresh=sources.find(s=>s.id===old.id&&s.owner===old.owner);if(fresh&&!fresh.reason)continue;if(!fresh)sources.push({...old,reason:current.reason||'所属模块尚未读取，保留上次记录'});for(const p of previous.points.filter(p=>p.sourceId===old.id&&p.owner===old.owner)){if(!points.some(n=>n.id===p.id&&n.owner===p.owner))points.push({...p,state:'unknown',reason:'上次记录；需重新读取所属模块后才能操作'})}}
 return {...current,sources,points}
}

export function guestBackupReason(source:RecoverySource,point:RecoveryPoint,status:BackupStatus|undefined):string {
 if(source.kind!=='virtual_machine')return ''
 if(point.managedDiskCount!==undefined&&point.managedDiskCount>0)return 'GUEST_LAYOUT_UNSUPPORTED: 恢复点包含额外受管磁盘；首轮仅支持单盘 Linux EXT4'
 if(point.scope==='complete_collection'&&point.managedDiskCount!==0)return 'GUEST_DISK_COUNT_UNKNOWN: 恢复点磁盘数量尚未核实'
 return status?.state.jobs.find(j=>j.parameters.guestPolicy==='single-disk-ext4-v1'&&j.parameters.source.owner===source.owner&&j.parameters.source.id===source.id&&j.parameters.point.id===point.id&&/^(GUEST_LAYOUT_UNSUPPORTED|GUEST_EXT4_NOT_CLEAN):/.test(j.error||''))?.error||''
}
