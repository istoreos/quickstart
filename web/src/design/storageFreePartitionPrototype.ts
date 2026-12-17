// DESIGN ONLY. Creating within a verified free extent is distinct from editing
// existing partitions. This does not promise a live kernel can reread its table.
import {alignedExtent} from './storageAllocationPrototype'
import {workbench,type Drive,type Part} from './storageWorkbenchPrototype'
import {diskHardware} from './storageDiskIdentityPrototype'
import {requireFeatures,type Feature} from './storageCapabilitiesPrototype'
export const freePartitionFingerprint=(d:Drive)=>JSON.stringify([d.id,d.serial,d.size,d.connected,d.identityReliable,d.partitionTable,d.parts])
export function freePartitionIssue(d:Drive,p:Part,features:Feature[]=['partition','ext4','mount']){
 if(!workbench.drives.includes(d)||!d.connected)return '设备未连接或已变化，请重新选择。'
 if(workbench.readState!=='fresh')return '当前布局尚未核实，请重新读取。'
 if(d.identityReliable===false||!d.serial||diskHardware(d).capacityKnown===false)return '硬盘身份或容量尚未核实，暂停创建分区。'
 if(d.partitionTable!=='gpt')return '当前仅支持已核实的 GPT；MBR 或未知分区表保留查看。'
 if(d.loop)return 'Loop 设备请从文件虚拟磁盘入口管理。'
 if(diskHardware(d).error)return diskHardware(d).error!
 if(!d.parts.includes(p)||p.kind!=='free'||p.protected||p.owner||p.mount||p.readOnly||p.consumers?.length||p.fs!=='—')return '所选范围不是已核实的未分配空间，不能创建分区。'
 if(!Number.isFinite(p.start)||!Number.isFinite(p.size)||p.start<0||p.size<=0||p.start+p.size>d.size+1e-8)return '未分配范围与整盘容量不一致，请重新读取。'
 if(d.parts.some(other=>other!==p&&other.start<p.start+p.size-1e-8&&other.start+other.size>p.start+1e-8))return '未分配范围与现有分区重叠，暂停创建。'
 if(alignedExtent(p.start,p.size,1).size<16/1024)return '可用空间不足 16 MiB，不能新建分区。'
 return requireFeatures(features)
}
