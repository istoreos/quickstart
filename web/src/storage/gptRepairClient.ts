import {decodeResources,type StorageResource} from './types'
import type {SignedPlan} from './diskEditorClient'
import {Ext4RejectedError} from './ext4Client'

export interface GPTRepairHealth {
 state:'healthy'|'not-gpt'|'repairable-relocation'|'ambiguous'|'invalid'|'unknown'
 reason?:string;oldBackup?:string;newBackup?:string;newLast?:string;tailConflict?:boolean
 digest?:string;entriesDigest?:string
 partitions?:{number:number;bounds:{start:string;end:string};uuid:string;typeGUID:string;name:string}[]
}
export interface GPTRepairBackup {mbr:string;primary:string;entries:string;oldEntries:string;oldHeader:string;tailEntries:string;tailHeader:string}
export interface GPTRepairPreview {plan:SignedPlan;health:GPTRepairHealth;disk:StorageResource;backup:GPTRepairBackup;confirmation:string;steps:string[]}
export interface GPTRepairDiagnostics {disk:StorageResource;health:GPTRepairHealth;backup:Record<keyof GPTRepairBackup,string|null>}
const base='/cgi-bin/luci/istore/storage/v1/'
const decimal=(value:unknown):value is string=>typeof value==='string'&&/^(0|[1-9]\d*)$/.test(value)
const object=(value:unknown):value is Record<string,any>=>!!value&&typeof value==='object'&&!Array.isArray(value)
const base64=(value:unknown):value is string=>typeof value==='string'&&value.length>0&&value.length<250000&&/^[A-Za-z0-9+/]+={0,2}$/.test(value)

function decodeHealth(value:unknown):GPTRepairHealth {
 const v=value as GPTRepairHealth
 if(!object(v)||!['healthy','not-gpt','repairable-relocation','ambiguous','invalid','unknown'].includes(v.state)||v.reason!==undefined&&typeof v.reason!=='string')throw Error('分区表诊断响应不完整')
 if(v.state==='repairable-relocation'&&(!decimal(v.oldBackup)||!decimal(v.newBackup)||!decimal(v.newLast)||typeof v.tailConflict!=='boolean'||typeof v.digest!=='string'||!/^[a-f0-9]{64}$/.test(v.digest)||typeof v.entriesDigest!=='string'||!/^[a-f0-9]{64}$/.test(v.entriesDigest)||!Array.isArray(v.partitions)||v.partitions.length>128||v.partitions.some(p=>!p||!Number.isInteger(p.number)||p.number<1||p.number>128||!p.bounds||!decimal(p.bounds.start)||!decimal(p.bounds.end)||BigInt(p.bounds.end)<BigInt(p.bounds.start)||typeof p.uuid!=='string'||typeof p.typeGUID!=='string'||typeof p.name!=='string')))throw Error('可修复分区表证据不完整')
 return v
}

async function request(path:string,body:unknown):Promise<any>{
 const response=await fetch(base+path,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
 const v=await response.json()
 if(v.success!==undefined&&v.success!==0)throw new Ext4RejectedError(v.detail||v.error||'分区表请求被拒绝')
 if(!response.ok||v.success!==0)throw Error('分区表请求尚未确认，请查询原任务')
 return v.result
}

export async function inspectGPTHealth(resourceId:string):Promise<GPTRepairHealth>{return decodeHealth(await request('editor/gpt-health/',{resourceId}))}

export async function inspectGPTDiagnostics(resourceId:string):Promise<GPTRepairDiagnostics>{
 const v=await request('editor/gpt-diagnostics/',{resourceId}) as GPTRepairDiagnostics
 if(!v?.disk||v.disk.id!==resourceId||v.disk.kind!=='disk'||!object(v.backup)||Object.keys(v.backup).length!==7||!Object.values(v.backup).every(raw=>raw===null||base64(raw))||!Object.values(v.backup).some(base64))throw Error('分区表诊断快照无法读取')
 decodeResources([v.disk]);decodeHealth(v.health)
 return v
}

export async function previewGPTRepair(resourceId:string):Promise<GPTRepairPreview>{
 const v=await request('editor/gpt-repair/preview/',{resourceId}) as GPTRepairPreview
 const health=decodeHealth(v?.health)
 if(health.state!=='repairable-relocation'||!v?.plan||typeof v.plan.signature!=='string'||typeof v.plan.expiresAt!=='string'||!Number.isFinite(Date.parse(v.plan.expiresAt))||(v.plan as any).request?.action!=='gpt-metadata-repair'||(v.plan as any).request?.gptRepair?.diskId!==resourceId||!v.disk||v.disk.id!==resourceId||v.disk.kind!=='disk'||typeof v.confirmation!=='string'||!v.confirmation||!Array.isArray(v.steps)||v.steps.length!==3||v.steps.some(s=>typeof s!=='string')||!object(v.backup)||Object.values(v.backup).length!==7||!Object.values(v.backup).every(base64))throw Error('分区表修复方案响应不完整')
 decodeResources([v.disk])
 return v
}

export async function submitGPTRepair(preview:GPTRepairPreview,idempotencyKey:string,confirmation:string):Promise<string>{
 const v=await request('layout/apply/',{plan:preview.plan,idempotencyKey,confirmation,acknowledged:true})
 if(!v||typeof v.id!=='string'||!/^[a-f0-9]{64}$/.test(v.id))throw Error('修复任务受理状态未确认，请查询原任务')
 return v.id
}
