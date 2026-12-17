export interface LoopImage {
 id:string;name:string;purpose:'test'|'data';path:string;bytes:string;inode:string;parentInode:string
 carrier:{resourceId:string;uuid:string;mountPoint:string};created:boolean;readOnly:boolean;autoAttach:boolean;phase:string;lastError?:string
}
export interface LoopItem {image:LoopImage;devices:string[];state:string;reason?:string;consumers:string[];allocatedBytes?:string;allowed:Record<string,string>}
export interface LoopStatus {items:LoopItem[];capabilities:Record<string,string>;error?:string}
export interface LoopDraft {action:string;id?:string;resourceId?:string;mountPoint?:string;name?:string;purpose?:string;path?:string;bytes?:string;allocation?:string;readOnly:boolean;autoAttach:boolean}
export interface LoopPreview {plan:Record<string,unknown>;confirmation:string;impact:string;image:LoopImage;steps:string[]}
export class LoopRejected extends Error {}
const base='/cgi-bin/luci/istore/storage/v1/loops/'
const object=(v:unknown):v is Record<string,any>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const strings=(v:unknown):v is string[]=>Array.isArray(v)&&v.length<=8192&&v.every(s=>typeof s==='string')
const decimal=(v:unknown)=>typeof v==='string'&&/^\d+$/.test(v)
function image(v:unknown):v is LoopImage{return object(v)&&typeof v.id==='string'&&/^[a-f0-9]{32}$/.test(v.id)&&typeof v.name==='string'&&(v.purpose==='test'||v.purpose==='data')&&typeof v.path==='string'&&decimal(v.bytes)&&decimal(v.inode)&&decimal(v.parentInode)&&object(v.carrier)&&typeof v.carrier.resourceId==='string'&&typeof v.carrier.uuid==='string'&&typeof v.carrier.mountPoint==='string'&&typeof v.created==='boolean'&&typeof v.readOnly==='boolean'&&typeof v.autoAttach==='boolean'&&typeof v.phase==='string'&&(v.lastError===undefined||typeof v.lastError==='string')}
async function request(path:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
 const response=await fetch(base+path,{method:body===undefined?'GET':'POST',credentials:'same-origin',headers:body===undefined?{}:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal})
 const value=await response.json()
 if(object(value)&&value.success!==undefined&&value.success!==0)throw new LoopRejected(typeof value.detail==='string'?value.detail:typeof value.error==='string'?value.error:'虚拟磁盘请求被拒绝')
 if(!response.ok||!object(value)||value.success!==0)throw new Error('请求结果尚未确认，请查询原任务')
 return value.result
}
export function decodeLoopStatus(v:unknown):LoopStatus{
 if(!object(v)||!Array.isArray(v.items)||v.items.length>128||!object(v.capabilities)||!Object.values(v.capabilities).every(x=>typeof x==='string')||(v.error!==undefined&&typeof v.error!=='string'))throw new Error('虚拟磁盘清单不完整')
 const ids=new Set<string>()
 for(const i of v.items){if(!object(i)||!image(i.image)||ids.has(i.image.id)||!strings(i.devices)||!strings(i.consumers)||typeof i.state!=='string'||(i.reason!==undefined&&typeof i.reason!=='string')||(i.allocatedBytes!==undefined&&!decimal(i.allocatedBytes))||!object(i.allowed)||!['attach','detach','forget','delete'].every(a=>typeof i.allowed[a]==='string'))throw new Error('虚拟磁盘记录不完整');ids.add(i.image.id)}
 return v as LoopStatus
}
export function decodeLoopPreview(v:unknown):LoopPreview{
 if(!object(v)||!object(v.plan)||typeof v.plan.signature!=='string'||typeof v.plan.expiresAt!=='string'||!Number.isFinite(Date.parse(v.plan.expiresAt))||!image(v.image)||typeof v.confirmation!=='string'||typeof v.impact!=='string'||!strings(v.steps)||v.steps.length>32)throw new Error('虚拟磁盘计划不完整，不能确认执行')
 return v as LoopPreview
}
export async function readLoops(signal?:AbortSignal){return decodeLoopStatus(await request('',undefined,signal))}
export async function planLoop(draft:LoopDraft,signal?:AbortSignal){return decodeLoopPreview(await request('plans/',draft,signal))}
export async function applyLoop(preview:LoopPreview,key:string,typed:string,ack:boolean,signal?:AbortSignal){
 const task=await request('apply/',{plan:preview.plan,idempotencyKey:key,confirmation:typed,acknowledged:ack},signal)
 if(!object(task)||typeof task.id!=='string'||!/^[a-f0-9]{64}$/.test(task.id))throw new Error('未取得任务标识，请查询原任务')
 return task.id
}
const pendingName='quickstart.storage.loop.pending.v1'
export function loopPending():string{try{const key=sessionStorage.getItem(pendingName)||'';return /^[a-f0-9]{32}$/.test(key)?key:''}catch{return ''}}
export function saveLoopPending(key:string){try{if(key)sessionStorage.setItem(pendingName,key);else sessionStorage.removeItem(pendingName)}catch{/* The in-memory key still prevents automatic replay. */}}
