// DESIGN ONLY: existing data filesystem qualification and memory operations, no system calls.
import {workbench,findPart,nextId,mountPathIssue,rememberMount,type Drive,type Part,type Job} from './storageWorkbenchPrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'

export function mountConfigurationIssue(p:Part){return p.mountConfigState==='conflict'?'开机挂载配置存在冲突，请先在系统挂载设置处理。':p.mountConfigState==='unknown'?'开机挂载配置尚未核实，暂不写入配置。':''}
export function existingMountIssue(d:Drive,p:Part){
 if(workbench.readState!=='fresh'||!d.connected)return '设备或挂载状态尚未核实，暂停操作。'
 if(workbench.busy||workbench.changes.length)return '请先处理正在执行的任务或待应用方案。'
 if(p.kind!=='files'||!['ext4','btrfs','exfat','ntfs'].includes(p.fs.toLowerCase())||p.protected||p.owner)return '此范围受保护、格式未支持或由所属模块管理。'
 if(p.filesystemProof==='duplicate')return '发现重复 UUID，不能确定文件来源；暂停挂载和卸载。'
 if(p.filesystemProof==='unknown'||d.identityReliable===false&&p.filesystemProof!=='verified')return '文件系统 UUID、当前节点或设备实例尚未核实，暂停操作。'
 if(p.readOnly)return '文件系统为只读；当前入口不改变只读策略，请先核对原因。'
 if(!p.mount&&mountConfigurationIssue(p))return mountConfigurationIssue(p)
 if(p.consumers?.length)return p.consumers.join('、')+' 正在使用，请先从所属应用释放。'
 return requireFeatures(['mount'])
}
export async function applyExistingMount(d:Drive,p:Part,operation:'mount'|'unmount',path='',autoMount=true){
 const check=()=>existingMountIssue(d,p)||(!findPart(p.id)||findPart(p.id)?.part!==p?'来源已变化，请重新读取。':'')||(operation==='unmount'?!p.mount?'此文件系统当前未挂载。':'':p.mount?'已挂载；更改目录需先卸载。':mountPathIssue(path,p))
 const issue=check();if(issue)return issue
 const fingerprint=JSON.stringify([d.serial,d.size,d.connected,d.identityReliable,p])
 const job:Job={id:nextId(),title:operation==='unmount'?'仅本次卸载':'挂载并保留文件',target:p.id,status:'执行中',detail:'正在核对原文件系统（内存演示）'}
 workbench.jobs.unshift(job);workbench.busy=true
 try{
  await new Promise(resolve=>setTimeout(resolve,220))
  // The shared busy flag belongs to this memory operation; all other facts
  // must still match, including UUID-proof state and application references.
  const changed=fingerprint!==JSON.stringify([d.serial,d.size,d.connected,d.identityReliable,p])||workbench.readState!=='fresh'||findPart(p.id)?.part!==p
  const lateIssue=operation==='mount'?mountPathIssue(path,p)||requireFeatures(['mount']):requireFeatures(['mount']);
  if(changed||lateIssue||workbench.failNext){workbench.failNext=false;job.status='失败';job.detail=changed?'来源或挂载状态已变化，未执行。':lateIssue||'卸载或挂载失败，未执行后续操作。';return job.detail}
  if(operation==='unmount')p.mount='';else rememberMount(p,path,autoMount)
  job.status='完成';job.detail=operation==='unmount'?'仅本次卸载；原文件、UUID 与开机挂载配置保留。':'已保留原文件，按 UUID 记录目录；'+(autoMount?'启用开机挂载':'仅本次挂载，开机挂载未启用')+'（内存演示）。'
  return ''
 }finally{workbench.busy=false}
}
