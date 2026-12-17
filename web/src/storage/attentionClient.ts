import {onBeforeUnmount,onMounted,reactive} from 'vue'
import type {StorageResource} from './types'
export interface AttentionBinding{id:string;identity:string}
export interface AttentionEvent{id:string;binding:AttentionBinding;kind:string;message:string;active:boolean;read:boolean;occurrence:number;firstAt:string;changedAt:string;recoveredAt?:string;resolution?:string}
export interface AttentionDelivery{id:string;eventId:string;occurrence:number;transition:string;state:string;attempts:number;createdAt:string;nextAt:string;updatedAt:string;message:string}
export interface AttentionState{version:1;channel:{enabled:boolean;configured:boolean;hasSecret:boolean;destination:string};events:AttentionEvent[];aliases:{binding:AttentionBinding;name:string}[];deliveries:AttentionDelivery[];sampledAt:string;observationState:string}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const str=(v:unknown)=>typeof v==='string'
const date=(v:unknown)=>str(v)&&Number.isFinite(Date.parse(v as string))
const binding=(v:unknown)=>object(v)&&str(v.id)&&!!v.id&&str(v.identity)&&!!v.identity
const states=new Set(['pending','sending','unknown','failed','accepted','disabled'])
export function decodeAttention(v:unknown):AttentionState{
 if(!object(v)||v.version!==1||!object(v.channel)||!date(v.sampledAt)||!str(v.observationState))throw Error('提醒状态不完整，保留已有记录')
 const channel=v.channel
 if(!['enabled','configured','hasSecret'].every(k=>typeof channel[k]==='boolean')||!str(channel.destination))throw Error('通知配置状态不完整')
 if(!Array.isArray(v.events)||v.events.length>256||v.events.some(e=>!object(e)||!str(e.id)||!binding(e.binding)||!str(e.kind)||!str(e.message)||typeof e.active!=='boolean'||typeof e.read!=='boolean'||!Number.isSafeInteger(e.occurrence)||!date(e.firstAt)||!date(e.changedAt)||e.recoveredAt!==undefined&&!date(e.recoveredAt)||e.resolution!==undefined&&!str(e.resolution)))throw Error('提醒记录不完整')
 if(!Array.isArray(v.aliases)||v.aliases.length>256||v.aliases.some(a=>!object(a)||!binding(a.binding)||!str(a.name)))throw Error('别名记录不完整')
 if(!Array.isArray(v.deliveries)||v.deliveries.length>512||v.deliveries.some(d=>!object(d)||!str(d.id)||!str(d.eventId)||!Number.isSafeInteger(d.occurrence)||!str(d.transition)||!str(d.state)||!states.has(d.state as string)||!Number.isSafeInteger(d.attempts)||!date(d.createdAt)||!date(d.nextAt)||!date(d.updatedAt)||!str(d.message)))throw Error('通知记录不完整')
 return v as unknown as AttentionState
}
const shared=reactive<{state?:AttentionState;error:string;loading:boolean}>({error:'',loading:false})
let subscribers=0,timer:ReturnType<typeof setInterval>|undefined,controller:AbortController|undefined
async function request(path:string,body?:unknown,signal?:AbortSignal):Promise<unknown>{const r=await fetch('/cgi-bin/luci/istore/storage/v1/'+path,{credentials:'same-origin',method:body===undefined?'GET':'POST',headers:body===undefined?undefined:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal});const v=await r.json();if(!r.ok||v.success!==0)throw Error(v.detail||v.error||'提醒请求未确认');return v.result}
async function refresh(){if(shared.loading)return;shared.loading=true;const current=new AbortController();controller=current;try{shared.state=decodeAttention(await request('attention/',undefined,current.signal));shared.error=''}catch(e){if(!current.signal.aborted)shared.error=String(e)}finally{if(controller===current){shared.loading=false;if(current.signal.aborted&&subscribers>0)queueMicrotask(()=>void refresh())}}}
export const refreshAttention=refresh
export function useAttention(){onMounted(()=>{if(subscribers++===0){void refresh();timer=setInterval(()=>void refresh(),60000)}});onBeforeUnmount(()=>{if(--subscribers===0){clearInterval(timer);timer=undefined;controller?.abort()}});return {state:shared,refresh}}
export async function writeAttention(path:string,body:unknown){const v=await request('attention/'+path,body);if(path!=='test/')shared.state=decodeAttention(v);return v}
export async function exportDiagnostics(){const data=await request('diagnostics/');const blob=new Blob([JSON.stringify(data,null,2)+'\n'],{type:'application/json'});const url=URL.createObjectURL(blob);const a=document.createElement('a');a.href=url;a.download='quickstart-storage-diagnostics.json';a.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}
export function resourceAlias(resource:StorageResource,resources:StorageResource[],state=shared.state){if(!resource.identity.reliable||resource.readState!=='fresh'||resources.filter(r=>r.kind===resource.kind&&r.identity.key===resource.identity.key).length!==1)return '';return state?.aliases.find(a=>a.binding.id===resource.id&&a.binding.identity===resource.identity.key)?.name||''}
