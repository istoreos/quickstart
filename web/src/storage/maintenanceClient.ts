export interface MaintenanceBinding {id:string;identity:string;physical:string[]}
export interface MaintenanceReport {state:string;message:string;sampledAt:string;health?:string;exitStatus?:number;action?:string;completed?:string;total?:string;mismatchSectors?:string;degraded?:string;details?:string}
export interface MaintenanceSchedule {id:string;binding:MaintenanceBinding;action:string;intervalHours:number;nextAt:string;enabled:boolean;lastTask?:string;deferred?:string;calendar?:unknown}
export interface MaintenanceState {version:1;pendingLegacy?:boolean;devicePreferences?:{binding:MaintenanceBinding;tmpDiff:number;tmpMax:number}[];schedules:MaintenanceSchedule[];active:{binding:MaintenanceBinding;action:string;report:MaintenanceReport}[];samples:{binding:MaintenanceBinding;report:MaintenanceReport}[];events:{at:string;resourceId:string;state:string;message:string;taskId?:string}[]}
export interface MaintenancePreview {binding:MaintenanceBinding;action:string;impact:string;plan:{signature:string;expiresAt:string}}

const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const nonempty=(v:unknown):v is string=>typeof v==='string'&&v.length>0
const date=(v:unknown)=>typeof v==='string'&&Number.isFinite(Date.parse(v))
const decimal=(v:unknown)=>typeof v==='string'&&/^(0|[1-9]\d*)$/.test(v)
const binding=(b:unknown):b is MaintenanceBinding=>object(b)&&nonempty(b.id)&&nonempty(b.identity)&&Array.isArray(b.physical)&&b.physical.length>0&&b.physical.length<=32&&b.physical.every(nonempty)
const states=new Set(['submitted','running','completed','failed','aborted','sleeping','unsupported','unknown'])
function report(r:unknown):r is MaintenanceReport {
 if(!object(r)||typeof r.state!=='string'||!states.has(r.state)||typeof r.message!=='string'||!date(r.sampledAt))return false
 for(const key of ['health','action','details'])if(r[key]!==undefined&&typeof r[key]!=='string')return false
 for(const key of ['completed','total','mismatchSectors','degraded'])if(r[key]!==undefined&&!decimal(r[key]))return false
 return r.exitStatus===undefined||typeof r.exitStatus==='number'&&Number.isInteger(r.exitStatus)&&r.exitStatus>=0&&r.exitStatus<=255
}
export function decodeMaintenance(value:unknown):MaintenanceState {
 if(!object(value)||value.version!==1||!Array.isArray(value.schedules)||value.schedules.length>64||!Array.isArray(value.active)||value.active.length>32||!Array.isArray(value.samples)||value.samples.length>128||!Array.isArray(value.events)||value.events.length>256)throw new Error('维护记录不完整，保留历史并暂停修改')
 if(value.pendingLegacy!==undefined&&typeof value.pendingLegacy!=='boolean')throw new Error('维护配置状态不完整')
 if(value.schedules.some(v=>!object(v)||!binding(v.binding)||!nonempty(v.id)||!nonempty(v.action)||typeof v.enabled!=='boolean'||!date(v.nextAt)||typeof v.intervalHours!=='number'||!Number.isInteger(v.intervalHours)||v.intervalHours<1||v.intervalHours>8784||v.deferred!==undefined&&typeof v.deferred!=='string'||v.lastTask!==undefined&&typeof v.lastTask!=='string'||v.calendar!==undefined&&!object(v.calendar)))throw new Error('维护计划记录不完整')
 if([...value.active,...value.samples].some(v=>!object(v)||!binding(v.binding)||!report(v.report)))throw new Error('维护结果记录不完整')
 if(value.active.some(v=>!nonempty(v.action)))throw new Error('活动维护记录不完整')
 if(value.events.some(v=>!object(v)||!date(v.at)||!nonempty(v.resourceId)||!nonempty(v.state)||typeof v.message!=='string'||v.taskId!==undefined&&typeof v.taskId!=='string'))throw new Error('维护事件记录不完整')
 if(value.devicePreferences!==undefined&&(!Array.isArray(value.devicePreferences)||value.devicePreferences.length>128||value.devicePreferences.some(v=>!object(v)||!binding(v.binding)||typeof v.tmpDiff!=='number'||!Number.isFinite(v.tmpDiff)||typeof v.tmpMax!=='number'||!Number.isFinite(v.tmpMax))))throw new Error('设备设置记录不完整')
 return value as unknown as MaintenanceState
}

async function request(path:string,body?:unknown,signal?:AbortSignal):Promise<unknown>{const response=await fetch('/cgi-bin/luci/istore/storage/v1/maintenance/'+path,{method:body===undefined?'GET':'POST',credentials:'same-origin',headers:body===undefined?undefined:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal});const data=await response.json();if(!response.ok||data.success!==0)throw new Error(data.detail||data.error||'维护请求结果尚未确认，请查询原任务');return data.result}
export async function readMaintenance(signal?:AbortSignal){return decodeMaintenance(await request('',undefined,signal))}
export async function refreshMaintenance(id:string,signal?:AbortSignal){return await request('refresh/',{id},signal) as MaintenanceReport}
export async function planMaintenance(id:string,action:string,signal?:AbortSignal){const p=await request('plans/',{id,action},signal) as MaintenancePreview;if(!p||!binding(p.binding)||typeof p.impact!=='string'||!p.plan?.signature||!Number.isFinite(Date.parse(p.plan.expiresAt)))throw new Error('维护计划不完整');return p}
export async function applyMaintenance(preview:MaintenancePreview,key:string,confirm:string,signal?:AbortSignal){const result=await request('apply/',{preview,key,confirm},signal) as {id:string};if(!result||!/^[a-f0-9]{64}$/.test(result.id))throw new Error('未取得任务标识，请按原提交键查询');return result.id}
export async function saveMaintenanceSchedule(schedule:MaintenanceSchedule,signal?:AbortSignal){return decodeMaintenance(await request('schedules/',schedule,signal))}
export const maintenanceLabel=(state:string)=>({submitted:'请求已提交',running:'运行中',completed:'设备报告完成',failed:'失败',aborted:'已中止',sleeping:'休眠，未读取',unsupported:'不支持',unknown:'待核实',deferred:'冲突延后',configured:'已配置'} as Record<string,string>)[state]||'待核实'

export async function acknowledgeMaintenance(id:string,identity:string,signal?:AbortSignal){return request('acknowledge/',{id,identity},signal)}
