import type {StorageResource} from './types'
import {operationIssue} from './poolView'

// Inventory qualifications are authoritative for both the home shortcut and
// the confirmation form. A UUID alone must not override a denied operation.
export function mountOperationIssue(resource:StorageResource,filesystem:StorageResource|undefined,operation:'mount'|'unmount',access:{fresh:boolean;canManage:boolean;blocked?:boolean}):string {
 const format=(filesystem?.filesystem||resource.filesystem||'').toLowerCase()
 if(format&&format!=='ext4')return `${format==='btrfs'?'Btrfs':format==='exfat'?'exFAT':format.toUpperCase()} 的${operation==='unmount'?'卸载':'已有文件挂载'}尚未接入当前普通文件操作接口；请勿通过 EXT4 流程提交。`
 const issue=operationIssue(resource,operation,access.fresh&&access.canManage,access.blocked)
 if(!issue)return ''
 const denied=resource.operations.find(op=>op.name===operation)
 if(access.fresh&&access.canManage&&!access.blocked&&filesystem?.identity.uuid&&resource.identity.reasonCode==='IDENTITY_UNRELIABLE'&&denied?.reasons.some(r=>r.message.includes('EXT4_IDENTITY_REQUIRED'))){
  return `已读到 EXT4 文件系统 UUID，但来源设备缺少可信身份；按当前安全规则暂不能${operation==='unmount'?'卸载':'挂载'}。`
 }
 return issue
}
