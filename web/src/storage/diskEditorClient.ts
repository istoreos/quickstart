import {decodeResources,type StorageResource} from './types'
import {editorOperationLimit,editorPartitionLimit} from './diskEditorDraft'
import {decodePreview,type Ext4Preview,Ext4RejectedError} from './ext4Client'

export type SignedPlan=Record<string,unknown>&{signature:string;expiresAt:string}
export interface EditorScope{diskId:string;rangeId?:string;baseline?:string;rebuildGPT?:boolean;legacyWholeDevice?:boolean}
export interface EditorDraft{id:string;kind:'delete'|'release-whole'|'create'|'format'|'gpt';resourceId?:string;startSector?:string;bytes?:string;mountPoint?:string;purpose?:'files'|'apps'|'host'|'host-reserve';alignmentMiB?:4;partitionName?:string;noMount?:boolean;autoMount?:boolean;filesystem?:'ext4'|'btrfs'|'exfat'|'ntfs'|'none';ext4Journal?:boolean}
export interface EditorOperation{id:string;kind:EditorDraft['kind'];original?:StorageResource;bounds:{start:string;end:string};bytes:string;number:number;expectedPath:string;mountPoint?:string;fsUUID?:string;oldUUIDs:string[];dependsOn:string[];purpose?:string;owner?:{purpose:string;capabilities:string[];payload:unknown};alignmentMiB?:4;partitionName?:string;noMount?:boolean;autoMount?:boolean;filesystem?:string;ext4Journal:boolean;residual?:{bounds:{start:string;end:string};filesystem:string;uuid:string}}
export interface EditorPreparation{resourceId:string;state:'ready'|'needs-unmount';reasonCode?:string}
export interface EditorStatus{scope:EditorScope;resources:StorageResource[];preparation?:EditorPreparation[];ready?:SignedPlan;unmount?:Ext4Preview}
export interface EditorPreview{plan:SignedPlan;operations:EditorOperation[];preserved:StorageResource[];confirmation:string;initializeGPT:boolean;rebuildGPT?:boolean;steps:string[]}
export interface UnknownInitializePreview{plan:SignedPlan;device:StorageResource;confirmation:string;steps:string[]}
const base='/cgi-bin/luci/istore/storage/v1/'
const signed=(p:SignedPlan)=>p&&typeof p.signature==='string'&&typeof p.expiresAt==='string'&&Number.isFinite(Date.parse(p.expiresAt))
const decimal=(s:unknown):s is string=>typeof s==='string'&&/^(0|[1-9]\d*)$/.test(s)
async function request(path:string,body:unknown,signal?:AbortSignal):Promise<any>{
 const response=await fetch(base+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal})
 const value=await response.json()
 if(value.success!==undefined&&value.success!==0)throw new Ext4RejectedError(value.detail||value.error||'存储请求被拒绝')
 if(!response.ok||value.success!==0)throw new Error('请求结果尚未确认，请先查询原任务')
 return value.result
}
export async function inspectDisk(scope:EditorScope,signal?:AbortSignal):Promise<EditorStatus>{
 const v=await request('editor/inspect/',scope,signal) as EditorStatus
 if(!v?.scope||v.scope.diskId!==scope.diskId||v.scope.rangeId!==scope.rangeId||!!v.scope.rebuildGPT!==!!scope.rebuildGPT||!!v.scope.legacyWholeDevice!==!!scope.legacyWholeDevice||typeof v.scope.baseline!=='string'||!!v.ready===!!v.unmount||v.ready&&!signed(v.ready))throw new Error('调整准备响应不完整，不能开始编辑')
 decodeResources(v.resources);if(v.unmount)decodePreview(v.unmount,v.scope)
 if(v.preparation!==undefined){
  if(!Array.isArray(v.preparation))throw new Error('调整准备动作与预检结果不一致')
  const ids=new Set<string>(),resources=new Set(v.resources.map(r=>r.id))
  for(const item of v.preparation){
   if(!item||typeof item.resourceId!=='string'||!resources.has(item.resourceId)||ids.has(item.resourceId)||!['ready','needs-unmount'].includes(item.state)||item.reasonCode!==undefined&&typeof item.reasonCode!=='string')throw new Error('调整准备动作与预检结果不一致')
   ids.add(item.resourceId)
  }
  if(!!v.unmount!==v.preparation.some(item=>item.state==='needs-unmount'))throw new Error('调整准备动作与预检结果不一致')
 }
 return v
}
export async function previewDisk(ready:SignedPlan,operations:EditorDraft[],signal?:AbortSignal):Promise<EditorPreview>{
 if(!operations.length||operations.length>editorOperationLimit)throw new Error('调整方案最多256项操作、128个分区。')
 const v=await request('editor/plans/',{ready,operations},signal) as EditorPreview
 if(!v||!signed(v.plan)||typeof v.confirmation!=='string'||typeof v.initializeGPT!=='boolean'||!!v.rebuildGPT!==operations.some(op=>op.kind==='gpt')||!Array.isArray(v.steps)||v.steps.some(s=>typeof s!=='string')||!Array.isArray(v.operations)||v.operations.length!==operations.length||v.operations.length>editorOperationLimit)throw new Error('调整方案响应不完整')
 decodeResources(v.preserved)
 const ids=new Set(operations.map(o=>o.id))
 for(const op of v.operations){
  const draft=operations.find(d=>d.id===op?.id),residual=op?.residual,filesystem=draft?.filesystem||'ext4',journal=draft?.ext4Journal??true,release=op?.kind==='release-whole',data=op?.kind==='create'||op?.kind==='format'
  if(!op||!draft||!ids.delete(op.id)||op.kind!==draft.kind||!['delete','release-whole','create','format','gpt'].includes(op.kind)||!op.bounds||!decimal(op.bounds.start)||!decimal(op.bounds.end)||BigInt(op.bounds.end)<BigInt(op.bounds.start)||!decimal(op.bytes)||!Number.isInteger(op.number)||(release||op.kind==='gpt'?op.number!==0:op.number<1)||op.kind==='gpt'&&!v.rebuildGPT||op.kind==='create'&&op.number>editorPartitionLimit||typeof op.expectedPath!=='string'||!Array.isArray(op.oldUUIDs)||op.oldUUIDs.some(uuid=>typeof uuid!=='string')||!Array.isArray(op.dependsOn)||op.dependsOn.some(id=>typeof id!=='string')||release&&(!op.original||!['disk','md'].includes(op.original.kind)||!op.oldUUIDs.length||draft.resourceId!==undefined)||op.kind==='create'&&op.alignmentMiB!==4||data&&op.purpose==='files'&&(!['ext4','btrfs','exfat','ntfs','none'].includes(op.filesystem||'')||op.filesystem!==filesystem||op.ext4Journal!==journal||filesystem!=='ext4'&&draft.ext4Journal!==undefined||filesystem==='none'&&(op.kind!=='format'||draft.noMount!==true||!!op.fsUUID||!op.original||op.original.filesystem!=='btrfs'||op.oldUUIDs.length!==1))||data&&op.purpose==='files'&&!op.noMount&&typeof op.mountPoint!=='string'||data&&(!!op.noMount!==!!draft.noMount||op.autoMount!==draft.autoMount||draft.mountPoint!==undefined&&op.mountPoint!==draft.mountPoint||draft.alignmentMiB!==undefined&&op.alignmentMiB!==draft.alignmentMiB||draft.partitionName!==undefined&&op.partitionName!==(draft.partitionName.trim()||undefined))||op.kind==='create'&&(op.bounds.start!==draft.startSector&&draft.startSector!==undefined||draft.bytes!==undefined&&op.bytes!==draft.bytes)||residual&&(op.kind!=='create'||!['ext4','btrfs'].includes(residual.filesystem)||typeof residual.uuid!=='string'||!op.oldUUIDs.includes(residual.uuid)||residual.bounds?.start!==op.bounds.start||residual.bounds?.end!==op.bounds.end))throw new Error('调整范围或操作数据不完整')
  if(draft.purpose==='host-reserve'&&(op.kind!=='create'||op.purpose!=='host-reserve'||op.filesystem!==undefined&&op.filesystem!==''||!!op.fsUUID||!!op.owner||!!op.mountPoint||!!op.noMount||op.partitionName!=='LightHost reserved'||op.oldUUIDs.length!==0||op.dependsOn.length!==0||!!op.residual))throw new Error('预留分区响应不完整，不能确认执行')
  if(draft.purpose==='host'&&(op.kind!=='create'||op.purpose!=='host'||op.owner?.purpose!=='host'))throw new Error('LightHost 接入方案与所选用途不一致，不能确认执行')
 }
 return v
}
export async function recommendedMount(resourceId:string,signal?:AbortSignal):Promise<string>{const v=await request('editor/mount-point/',{resourceId},signal);if(!v||typeof v.mountPoint!=='string'||!v.mountPoint.startsWith('/mnt/'))throw new Error('推荐目录尚未确认');return v.mountPoint}
export async function previewUnknownInitialize(resourceId:string):Promise<UnknownInitializePreview>{
 const v=await request('editor/unknown-initialize/preview/',{resourceId}) as UnknownInitializePreview
 if(!v||!signed(v.plan)||v.device?.id!==resourceId||!['disk','md'].includes(v.device.kind)||v.device.partitionTable||v.device.filesystem||!v.device.identity?.reliable||typeof v.confirmation!=='string'||!v.confirmation||!Array.isArray(v.steps)||v.steps.some(step=>typeof step!=='string'))throw new Error('设备初始化核对结果不完整，不能执行')
 decodeResources([v.device]);return v
}
export async function submitUnknownInitialize(preview:UnknownInitializePreview,key:string,confirmation:string):Promise<string>{
 const v=await request('layout/apply/',{plan:preview.plan,idempotencyKey:key,confirmation,acknowledged:true})
 if(!v||typeof v.id!=='string'||!/^[a-f0-9]{64}$/.test(v.id))throw new Error('未取得任务标识，请先查询原任务，不要重复初始化')
 return v.id
}
export async function submitDisk(preview:EditorPreview,key:string,confirmation:string,acknowledged:boolean):Promise<string>{
 const v=await request('layout/apply/',{plan:preview.plan,idempotencyKey:key,confirmation,acknowledged})
 if(!v||typeof v.id!=='string'||!/^[a-f0-9]{64}$/.test(v.id))throw new Error('未取得任务标识，请先查询原任务，不要重新应用')
 return v.id
}
export async function storageTask(id:string):Promise<{id:string;state:string;error?:string;steps:{name:string;state:string;error?:string}[]}>{
 const response=await fetch(base+'task/?id='+encodeURIComponent(id),{credentials:'same-origin'});const value=await response.json()
 if(!response.ok||value.success!==0||value.result?.id!==id||typeof value.result.state!=='string'||!Array.isArray(value.result.steps))throw new Error('任务结果尚未确认，请查询任务记录')
 return value.result
}
