import {validMaintenanceBinding,type SandboxMaintenanceBinding} from './sandboxMaintenanceClient'
export interface SandboxMaintenancePending extends SandboxMaintenanceBinding {key:string;taskId?:string}
const slot='quickstart.storage.sandbox.maintenance.pending.v1'
function valid(v:unknown):v is SandboxMaintenancePending{return validMaintenanceBinding(v)&&'key' in v&&typeof v.key==='string'&&/^[a-f0-9]{32}$/.test(v.key)&&(!('taskId' in v)||v.taskId===undefined||typeof v.taskId==='string'&&/^[a-f0-9]{64}$/.test(v.taskId))}
export function readMaintenancePending():SandboxMaintenancePending|undefined{try{const v=JSON.parse(sessionStorage.getItem(slot)||'null');if(valid(v))return v}catch{}}
export function saveMaintenancePending(value:SandboxMaintenancePending|undefined){
 if(!value){sessionStorage.removeItem(slot);return}
 if(!valid(value))throw Error('原维护提交标识无效，尚未发送实际操作')
 sessionStorage.setItem(slot,JSON.stringify(value))
 if(JSON.stringify(readMaintenancePending())!==JSON.stringify(value))throw Error('无法保存原维护提交标识，尚未发送实际操作')
}
