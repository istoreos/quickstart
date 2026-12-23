export type Ext4Kind = 'mount-existing-ext4' | 'unmount' | 'mount-existing-filesystem' | 'unmount-filesystem' | 'format-ext4' | 'prepare-ext4-disk' | 'create-ext4-in-range' | 'delete-unused-partition'
export interface Ext4Draft { kind: Ext4Kind; resourceId: string; mountPoint?: string; autoMount?: boolean; formatOnly?: boolean }
export interface Ext4Impact { resourceId:string; identity:{key:string;reliable:boolean;wwn?:string;serial?:string};model:string; name:string; path:string; effect:string; range:{startSector:string;lengthSectors:string;logicalSectorBytes:string}; metadata:{startSector:string;lengthSectors:string;logicalSectorBytes:string}[]; preserved:string[] }
export interface Ext4Preview { plan:Record<string,unknown>; impacts:Ext4Impact[]; steps:string[]; confirmation:string }
export class Ext4RejectedError extends Error {}
const base='/cgi-bin/luci/istore/storage/v1/'
async function request(path:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
  const response=await fetch(base+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal})
  const data=await response.json()
  if(data.success!==undefined&&data.success!==0)throw new Ext4RejectedError(typeof data.detail==='string'&&data.detail?data.detail:typeof data.error==='string'&&data.error?data.error:'存储请求被拒绝')
  if(!response.ok||data.success!==0)throw new Error('尚未确认任务结果，请先查询任务记录')
  return data.result
}
const decimal=(v:unknown)=>typeof v==='string'&&/^\d+$/.test(v)
const range=(r:unknown):boolean=>!!r&&typeof r==='object'&&'startSector'in r&&decimal(r.startSector)&&'lengthSectors'in r&&decimal(r.lengthSectors)&&'logicalSectorBytes'in r&&decimal(r.logicalSectorBytes)
type PreparationScope={diskId:string;rangeId?:string;baseline?:string}
function isEditorPreparation(value:Ext4Preview,scope?:PreparationScope):boolean{
  if(!scope?.diskId||scope.rangeId||!scope.baseline||!/^([a-f0-9]{64})$/.test(scope.baseline))return false
  const request=value?.plan?.request as {action?:string;targets?:{id:string;mode:string}[];capabilities?:string[];mountBindings?:Record<string,unknown>;parameters?:{editorPreparation?:PreparationScope;operations?:{kind:string;parent:{id:string};resource:{id:string;kind:string}}[]}}|undefined
  const marker=request?.parameters?.editorPreparation,ops=request?.parameters?.operations
  if(request?.action!=='ordinary-ext4'||!marker||marker.diskId!==scope.diskId||marker.rangeId||marker.baseline!==scope.baseline
    ||!Array.isArray(request.targets)||request.targets.length!==1||request.targets[0]?.id!==scope.diskId||request.targets[0]?.mode!=='unmount'
    ||!Array.isArray(request.capabilities)||request.capabilities.length!==2||!request.capabilities.includes('mount')||!request.capabilities.includes('ext4-mount')
    ||request.mountBindings&&Object.keys(request.mountBindings).length||!Array.isArray(ops)||ops.length<=16||ops.length>128||!Array.isArray(value.impacts)||value.impacts.length!==ops.length)return false
  const seen=new Set<string>()
  return ops.every((op,i)=>{const id=op?.resource?.id;if(op?.kind!=='unmount'||op?.parent?.id!==scope.diskId||op?.resource?.kind!=='partition'||typeof id!=='string'||!id||seen.has(id)||value.impacts[i]?.resourceId!==id)return false;seen.add(id);return true})
}
export function decodePreview(raw:unknown,editorScope?:PreparationScope):Ext4Preview{
  const value=raw as Ext4Preview
  if(!value||typeof value!=='object'||!value.plan||typeof value.plan!=='object'||typeof value.plan.signature!=='string'||typeof value.plan.expiresAt!=='string'
    ||!Number.isFinite(Date.parse(value.plan.expiresAt))||typeof value.confirmation!=='string'||!Array.isArray(value.steps)||value.steps.length>64||value.steps.some(s=>typeof s!=='string')
    ||!Array.isArray(value.impacts)||!value.impacts.length||value.impacts.length>(isEditorPreparation(value,editorScope)?128:16)||value.impacts.some(i=>!i||typeof i.resourceId!=='string'||typeof i.name!=='string'||!i.identity||typeof i.identity.key!=='string'||typeof i.identity.reliable!=='boolean'||(i.identity.wwn!==undefined&&typeof i.identity.wwn!=='string')||(i.identity.serial!==undefined&&typeof i.identity.serial!=='string')||typeof i.model!=='string'||typeof i.path!=='string'||typeof i.effect!=='string'||!range(i.range)||!Array.isArray(i.metadata)||i.metadata.length>64||i.metadata.some(m=>!range(m))||!Array.isArray(i.preserved)||i.preserved.length>4096||i.preserved.some(s=>typeof s!=='string'))){throw new Error('计划响应不完整，不能用于确认执行')}
  return value
}
export async function preflightEXT4(operations:Ext4Draft[],signal?:AbortSignal):Promise<Ext4Preview>{return decodePreview(await request('plans/',{operations},signal))}
export async function applyEXT4(preview:Ext4Preview,key:string,confirmation:string,acknowledged:boolean,signal?:AbortSignal):Promise<string>{
  const raw=await request('plans/apply/',{plan:preview.plan,idempotencyKey:key,confirmation,acknowledged},signal)
  if(!raw||typeof raw!=='object'||!('id'in raw)||typeof raw.id!=='string'||!/^[a-f0-9]{64}$/.test(raw.id))throw new Error('未取得任务标识，请查看任务记录；不要重新清盘')
  return raw.id
}

// Bind the retained filesystem and selected policy before displaying confirmation.
export function verifyExistingMountPreview(preview:Ext4Preview,expected:{resourceId:string;fsUUID:string;mountPoint:string;autoMount:boolean}){
 const request=preview.plan.request as {action?:string;parameters?:{operations?:{kind?:string;resource?:{id?:string};fsUUID?:string;mountPoint?:string;autoMount?:boolean}[]}}|undefined,ops=request?.parameters?.operations,op=ops?.[0]
 if(request?.action!=='ordinary-ext4'||!Array.isArray(ops)||ops.length!==1||op?.kind!=='mount-existing-ext4'||op.resource?.id!==expected.resourceId||!expected.fsUUID||op.fsUUID!==expected.fsUUID||op.mountPoint!==expected.mountPoint||op.autoMount!==undefined&&typeof op.autoMount!=='boolean'||(op.autoMount!==false)!==expected.autoMount)throw new Error('挂载计划的原文件系统、目录或开机策略未核实，请返回核对。')
 return preview
}

export function verifyDataFilesystemPreview(preview:Ext4Preview,expected:{resourceId:string;filesystem:'btrfs'|'exfat'|'ntfs';fsUUID:string;operation:'mount'|'unmount';mountPoint:string;autoMount?:boolean}){
 const request=preview.plan.request as {action?:string;targets?:{id:string;mode:string}[];capabilities?:string[];mountBindings?:Record<string,{filesystem?:string;UUID?:string}>;parameters?:{operations?:{kind?:string;resource?:{id?:string};fsUUID?:string;mountPoint?:string;autoMount?:boolean;filesystemBinding?:{filesystem?:string;UUID?:string}}[]}}|undefined
 const ops=request?.parameters?.operations,op=ops?.[0],binding=request?.mountBindings?.[expected.resourceId]
 const kind=expected.operation==='mount'?'mount-existing-filesystem':'unmount-filesystem'
 if(request?.action!=='ordinary-filesystem'||!Array.isArray(ops)||ops.length!==1||op?.kind!==kind||op.resource?.id!==expected.resourceId||!expected.fsUUID||op.fsUUID?.toLowerCase()!==expected.fsUUID.toLowerCase()||op.mountPoint!==expected.mountPoint||op.filesystemBinding?.filesystem!==expected.filesystem||op.filesystemBinding?.UUID?.toLowerCase()!==expected.fsUUID.toLowerCase()||binding?.filesystem!==expected.filesystem||binding?.UUID?.toLowerCase()!==expected.fsUUID.toLowerCase()||!Array.isArray(request.targets)||request.targets.length!==1||request.targets[0]?.id!==expected.resourceId||request.targets[0]?.mode!==expected.operation||!request.capabilities?.includes('mount')||expected.operation==='mount'&&(!request.capabilities.includes('mount:'+expected.filesystem)||!request.capabilities.includes('persistent-mount')||(op.autoMount!==false)!==expected.autoMount)||expected.operation==='unmount'&&op.autoMount!==undefined)throw new Error('计划的文件系统、来源或挂载位置与本次选择不一致，请重新核对。')
 return preview
}
