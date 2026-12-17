import {validRootPointBinding,type RootPointBinding} from './rootPointClient'
export interface RootPointPending extends RootPointBinding {key:string;taskId?:string}
const slot='quickstart.storage.root-point.pending.v1'
function validPending(v:unknown):v is RootPointPending {
 return validRootPointBinding(v)&&(!['restore','cleanup'].includes(v.action)||!!v.rootSnapshotUuid&&!!v.rootBase)&&'key' in v&&typeof v.key==='string'&&/^[a-f0-9]{32}$/.test(v.key)&&(!('taskId'in v)||typeof v.taskId==='string'&&/^[a-f0-9]{64}$/.test(v.taskId))
}
export function readRootPointPending():RootPointPending|undefined {
 try{const value:unknown=JSON.parse(sessionStorage.getItem(slot)||'null');if(validPending(value))return value}catch{}
}
export function saveRootPointPending(value:RootPointPending|undefined){
 if(!value){sessionStorage.removeItem(slot);return}
 if(!validPending(value))throw Error('原提交的目标证明不完整，尚未发送恢复点请求')
 sessionStorage.setItem(slot,JSON.stringify(value))
 if(readRootPointPending()?.key!==value.key)throw Error('无法保存提交标识，尚未发送恢复点请求')
}
