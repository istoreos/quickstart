import type {StorageResource} from './types'
import {operationIssue} from './poolView'

// Inventory qualifications are authoritative for both the home shortcut and
// the confirmation form. A UUID alone must not override a denied operation.
export function mountOperationIssue(resource:StorageResource,filesystem:StorageResource|undefined,operation:'mount'|'unmount',access:{fresh:boolean;canManage:boolean;blocked?:boolean}):string {
 const format=(filesystem?.filesystem||resource.filesystem||'').toLowerCase()
 if(format&&format!=='ext4'&&!['btrfs','exfat','ntfs'].includes(format))return '此文件系统尚未开放普通文件挂载操作。'
 const name=format==='ext4'?operation:operation==='mount'?'mount-filesystem':'unmount-filesystem'
 const issue=operationIssue(resource,name,access.fresh&&access.canManage,access.blocked)
 if(!issue)return ''
 const denied=resource.operations.find(op=>op.name===name)
 if(access.fresh&&access.canManage&&!access.blocked&&filesystem?.identity.uuid&&resource.identity.reasonCode==='IDENTITY_UNRELIABLE'&&denied?.reasons.some(r=>r.message.includes('EXT4_IDENTITY_REQUIRED'))){
  return `已读到 EXT4 文件系统 UUID，但来源设备缺少可信身份；按当前安全规则暂不能${operation==='unmount'?'卸载':'挂载'}。`
 }
 return issue
}
