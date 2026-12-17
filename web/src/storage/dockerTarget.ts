import type {StorageResource} from './types'

// Presentation of intake constraints. The owning Docker preflight remains the
// authority and revalidates UUID, ancestry, mount directory and actual runtime.
export function dockerTargetIssue(r:StorageResource,resources:StorageResource[]):string{
 if(r.kind!=='filesystem'||r.filesystem!=='ext4'||!r.identity.uuid||!r.identity.reliable||r.readState!=='fresh')return 'EXT4 身份或读取结果尚未核实'
 if(resources.filter(f=>f.kind==='filesystem'&&f.identity.uuid?.toLowerCase()===r.identity.uuid?.toLowerCase()).length!==1)return '文件系统 UUID 不唯一'
 const parent=r.parents.length===1?resources.find(p=>p.id===r.parents[0]):undefined
 if(!parent)return '来源关系尚未核实'
 const seen=new Set<string>(),pending=[r]
 while(pending.length){const a=pending.pop()!;if(seen.has(a.id))continue;seen.add(a.id);if(a.owner==='incus')return '由 LightHost / Incus 管理';if(a.readOnly)return '目标或其来源为只读';if(a.readState!=='fresh'||!a.identity.reliable)return '来源身份尚未核实';if(a.details?.recoveryFreezeState)return '冻结状态尚未核实';for(const id of a.parents){const p=resources.find(p=>p.id===id);if(!p)return '来源关系尚未核实';pending.push(p)}}
 if(r.protected||parent.protected)return '系统使用中'
 if(parent.kind==='lv'){
  if(parent.owner!=='system'||parent.details?.systemOwnershipState!=='verified')return '系统卷归属尚未核实'
  const purpose=parent.details?.systemVolumePurpose,state=parent.details?.systemVolumeState
  if(purpose==='generic'){
   if(!['mounted','application-referenced'].includes(state||''))return '请先核实通用卷已挂载'
   if(r.mounts.length!==1)return '请先核实通用卷的唯一挂载位置'
  }else if(purpose!=='docker'||!['unattached','application-referenced'].includes(state||''))return '此卷不满足 Docker 接入条件'
 }else if(!['disk','partition'].includes(parent.kind))return '此来源类型暂不支持'
 // Application references to this filesystem do not reserve every child
 // directory. The signed Docker plan checks the chosen directory itself.
 return ''
}
