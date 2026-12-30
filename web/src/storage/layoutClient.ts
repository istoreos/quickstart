import {preflightEXT4,applyEXT4,Ext4RejectedError,type Ext4Draft,type Ext4Preview} from './ext4Client'
import {decodeResources,type StorageResource} from './types'

export type LVMKind='create-system-pool'|'recover-system-pool'|'delete-system-pool'|'finish-delete-system-pool'|'create-system-volume'|'grow-system-volume'|'grow-system-filesystem'|'delete-system-volume'|'finish-system-volume'|'initialize-system-volume'|'mount-system-volume'|'unmount-system-volume'|'release-system-volume-mount'|'reformat-system-volume'|'finish-reformat-system-volume'
export type VolumeInitialization='mount'|'format'|'raw'
export interface LVMDraft {kind:LVMKind;resourceId:string;purpose?:'docker'|'lighthost-management'|'generic';bytes?:string;name?:string;initialization?:VolumeInitialization;mountPoint?:string;autoMount?:boolean}
export interface VolumePlanSummary{id:string;name:string;initialization:VolumeInitialization;mountPoint?:string;autoMount:boolean;bytes:string;filesystemReady:boolean;fsUUID:string}
export interface PurposeUse {purpose:'files'|'host'|'apps';bytes?:string;remaining?:boolean}
export interface PurposeDraft {kind:'prepare-purpose-layout';resourceId:string;keepExisting:boolean;uses:PurposeUse[];mountPoint?:string}
export type LayoutDraft=Ext4Draft|LVMDraft|PurposeDraft
type Range={startSector:string;lengthSectors:string;logicalSectorBytes:string}
export interface LayoutPart {purpose:string;number:number;bytes:string;bounds:{start:string;end:string};poolCapacity?:{dataBytes:string;metadataBytes:string;spareBytes:string;vgReserveBytes:string}}
export interface LayoutPreview {plan:Record<string,unknown>|null;steps:string[];confirmation:string;impacts?:Ext4Preview['impacts'];descriptions?:string[];clear?:Range;metadata?:Range[];preserved?:StorageResource[];parts?:LayoutPart[];unusedBytes?:string;alignmentBytes?:string;blockedReasons?:{code:string;message:string}[];family:'ext4'|'lvm'|'purpose';volume?:VolumePlanSummary}
export const layoutLabels:Record<string,string>={'mount-existing-ext4':'保留文件挂载',unmount:'卸载','mount-existing-filesystem':'保留文件挂载','unmount-filesystem':'卸载','format-ext4':'EXT4格式化','prepare-ext4-disk':'整盘准备普通文件存储','create-ext4-in-range':'使用未分配区','delete-unused-partition':'删除分区记录','prepare-purpose-layout':'规划存储用途','create-system-pool':'创建系统应用存储池','recover-system-pool':'恢复空池归属登记','delete-system-pool':'删除存储池','finish-delete-system-pool':'继续删除存储池','create-system-volume':'创建卷','grow-system-volume':'扩容应用卷与文件系统','grow-system-filesystem':'完成文件系统扩容','delete-system-volume':'删除卷','finish-system-volume':'继续未完成步骤','initialize-system-volume':'初始化卷','mount-system-volume':'挂载并保留文件','unmount-system-volume':'卸载文件系统','release-system-volume-mount':'解除开机挂载配置','reformat-system-volume':'重新格式化','finish-reformat-system-volume':'核实重新格式化结果'}
export const layoutFamily=(kind:string)=>kind==='prepare-purpose-layout'?'purpose':kind.includes('-system-')?'lvm':'ext4'
const decimal=(v:unknown):v is string=>typeof v==='string'&&/^(0|[1-9]\d*)$/.test(v)
const range=(v:Range)=>v&&decimal(v.startSector)&&decimal(v.lengthSectors)&&decimal(v.logicalSectorBytes)
const signed=(v:Record<string,unknown>|null)=>v&&typeof v.signature==='string'&&typeof v.expiresAt==='string'&&Number.isFinite(Date.parse(v.expiresAt))
const strings=(v:unknown):v is string[]=>Array.isArray(v)&&v.length<=64&&v.every(x=>typeof x==='string')
async function request(path:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
  const response=await fetch('/cgi-bin/luci/istore/storage/v1/'+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal});const data=await response.json()
  if(data.success!==undefined&&data.success!==0)throw new Ext4RejectedError(typeof data.detail==='string'&&data.detail?data.detail:typeof data.error==='string'&&data.error?data.error:'存储请求被拒绝')
  if(!response.ok||data.success!==0)throw new Error('尚未确认任务结果，请先查询任务记录')
  return data.result
}
export function decodeLayoutPreview(raw:unknown,family:'lvm'|'purpose'):LayoutPreview{
  const v=raw as LayoutPreview
  if(!v||typeof v!=='object'||!strings(v.steps)||typeof v.confirmation!=='string')throw new Error('布局预检响应不完整')
  if(family==='lvm'){
    if(!signed(v.plan)||!strings((raw as {impacts:unknown}).impacts))throw new Error('应用存储计划响应不完整')
    if(v.volume){const x=v.volume;if(typeof x.id!=='string'||!x.id||typeof x.name!=='string'||!['raw','format','mount'].includes(x.initialization)||typeof x.autoMount!=='boolean'||typeof x.filesystemReady!=='boolean'||typeof x.fsUUID!=='string'||!x.fsUUID||!decimal(x.bytes)||x.initialization==='mount'&&(typeof x.mountPoint!=='string'||!x.mountPoint.startsWith('/mnt/')))throw new Error('卷初始化结果响应不完整')}
    return {family,plan:v.plan,steps:v.steps,confirmation:v.confirmation,descriptions:(raw as {impacts:string[]}).impacts,volume:v.volume}
  }
  if(!Array.isArray(v.blockedReasons)||v.blockedReasons.some(r=>!r||typeof r.code!=='string'||typeof r.message!=='string')||!(v.plan===null&&v.blockedReasons.length>0||signed(v.plan))||!v.clear||!range(v.clear)||!Array.isArray(v.metadata)||v.metadata.some(r=>!range(r))||!Array.isArray(v.preserved)||!Array.isArray(v.parts)||v.parts.length<1||v.parts.length>3||v.parts.some(p=>!p||!['files','host','apps'].includes(p.purpose)||!Number.isInteger(p.number)||!decimal(p.bytes)||!p.bounds||!decimal(p.bounds.start)||!decimal(p.bounds.end))||!decimal(v.unusedBytes)||!decimal(v.alignmentBytes))throw new Error('用途范围响应不完整，不能确认执行')
  decodeResources(v.preserved)
  for(const part of v.parts){if(part.poolCapacity&&!['dataBytes','metadataBytes','spareBytes','vgReserveBytes'].every(key=>decimal(part.poolCapacity![key as keyof NonNullable<LayoutPart['poolCapacity']>])))throw new Error('池容量规划响应不完整')}
  return {...v,family}
}
export async function preflightLayout(operations:LayoutDraft[],signal?:AbortSignal):Promise<LayoutPreview>{
  if(!operations.length)throw new Error('请先规划用途或加入操作')
  const family=layoutFamily(operations[0].kind)
  if(operations.some(o=>layoutFamily(o.kind)!==family)||family!=='ext4'&&operations.length!==1)throw new Error('一份计划只处理一种固定用途布局或一个应用卷；请先应用或撤销当前计划')
  if(family==='ext4')return {...await preflightEXT4(operations as Ext4Draft[],signal),family}
  if(family==='purpose'&&(operations[0] as PurposeDraft).keepExisting){const draft=operations[0] as PurposeDraft;return {...await preflightEXT4([{kind:'mount-existing-ext4',resourceId:draft.resourceId,mountPoint:draft.mountPoint}],signal),family:'ext4'}}
  return decodeLayoutPreview(await request(family+'/plans/',family==='purpose'?operations[0]:{operations},signal),family)
}
export async function applyLayout(preview:LayoutPreview,key:string,confirmation:string,acknowledged:boolean,signal?:AbortSignal):Promise<string>{
  if(!preview.plan)throw new Ext4RejectedError('此布局仍有未就绪能力，不能应用')
  if(preview.family==='ext4')return applyEXT4(preview as Ext4Preview,key,confirmation,acknowledged,signal)
  const raw=await request('layout/apply/',{plan:preview.plan,idempotencyKey:key,confirmation,acknowledged},signal)
  if(!raw||typeof raw!=='object'||!('id'in raw)||typeof raw.id!=='string'||!/^[a-f0-9]{64}$/.test(raw.id))throw new Error('未取得任务标识，请查看任务记录；不要重新清盘')
  return raw.id
}
