import type {SandboxDraft} from './sandboxClient'
export interface SandboxPending {key:string;resourceId:string;kind:SandboxDraft['kind'];beforeBootId:string;taskId?:string}
const slot='quickstart.storage.sandbox.pending.v1'
export function readSandboxPending():SandboxPending|undefined{
 try{const v=JSON.parse(sessionStorage.getItem(slot)||'null');if(v&&/^[a-f0-9]{32}$/.test(v.key)&&typeof v.resourceId==='string'&&v.resourceId.startsWith('lv:')&&v.resourceId.length>3&&['enable','resume'].includes(v.kind)&&/^[a-f0-9-]{36}$/.test(v.beforeBootId)&&(v.taskId===undefined||/^[a-f0-9]{64}$/.test(v.taskId)))return v}catch{}
}
export function saveSandboxPending(value:SandboxPending|undefined){
 if(!value){sessionStorage.removeItem(slot);return}
 sessionStorage.setItem(slot,JSON.stringify(value))
 if(readSandboxPending()?.key!==value.key)throw new Error('无法保存提交标识，尚未发送开启请求')
}
export function sandboxSubmissionKey(){return Array.from(crypto.getRandomValues(new Uint8Array(16)),v=>v.toString(16).padStart(2,'0')).join('')}
