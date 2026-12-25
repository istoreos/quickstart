// DESIGN ONLY: integer MiB fixture geometry, not a sector-level production planner.
import type {Feature} from './storageCapabilitiesPrototype'
export type AllocationPurpose='files'|'apps'|'hosts'|'host-reserve'|'recovery'
export const allocationPurposes:{id:AllocationPurpose;name:string;description:string;features:Feature[]}[]=[
 {id:'files',name:'普通文件',description:'EXT4，直接保存文件，无需 LVM。',features:['partition','ext4']},
 {id:'recovery',name:'带恢复点的文件存储',description:'系统管理的 LVM 文件卷；新增用途，真实后端待接入。',features:['partition','lvm','thin','thin-check','thin-size','ext4']},
 {id:'apps',name:'系统管理 LVM',description:'系统管理的 LVM 池，可创建文件存储卷和应用数据卷。',features:['partition','lvm','thin','thin-check','thin-size']},
 {id:'hosts',name:'LightHost 主机存储 · 本次接入',description:'由 LightHost / Incus 独立管理 LVM，通用页不修改其卷。',features:['partition','lvm','thin','thin-check','thin-size','lighthost']},
 {id:'host-reserve',name:'LightHost 主机存储 · 仅预留',description:'仅创建未格式化分区；管理目录就绪后单独核对接入。',features:['partition']},
]
export const allocationName=(kind:AllocationPurpose)=>allocationPurposes.find(p=>p.id===kind)!.name
export function alignedExtent(start:number,size:number,grain=4){
 if(!Number.isFinite(start)||!Number.isFinite(size)||start<0||size<0||![1,4].includes(grain))return {start:0,size:0,leading:0,tail:0}
 const first=Math.max(0,Math.ceil((start*1024-1e-7)/grain)*grain),last=Math.floor(((start+size)*1024+1e-7)/grain)*grain
 return {start:first/1024,size:Math.max(0,last-first)/1024,leading:Math.max(0,first/1024-start),tail:Math.max(0,start+size-last/1024)}
}
export function alignedSize(size:number,max:number,grain=4){return Math.max(0,Math.min(Math.floor((size*1024+1e-7)/grain)*grain,Math.floor((max*1024+1e-7)/grain)*grain))/1024}
export const alignedValue=(gib:number,grain:number)=>Number.isFinite(gib)&&Math.abs(gib*1024/grain-Math.round(gib*1024/grain))<1e-6
