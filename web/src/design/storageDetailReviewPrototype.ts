// DESIGN ONLY: selectable states for reviewing the same A layout and flow.
import {gptReviewCases,seedGPTReview} from './storageGPTReviewPrototype'
import {seedDiskIdentity} from './storageDiskIdentityPrototype'
import {workbench,findPart} from './storageWorkbenchPrototype'
export const detailReviewCases=[
 ...gptReviewCases,
 {id:'file-mounted',label:'分区 EXT4 · 已挂载',scene:'physical',part:'nvme0n1p1'},
 {id:'usage-unknown',label:'文件用量尚未读取',scene:'physical',part:'nvme0n1p1'},
 {id:'filesystem-size-different',label:'分区与文件系统容量不同',scene:'physical',part:'nvme0n1p1'},
 {id:'fstab-path-different',label:'当前目录与开机配置不同',scene:'physical',part:'nvme0n1p1'},
 {id:'long-mount-path',label:'长挂载目录',scene:'physical',part:'nvme0n1p1'},
 {id:'file-unmounted',label:'分区 EXT4 · 未挂载',scene:'legacy',part:'sdc1'},
 {id:'free-space',label:'未分配 · 同盘保留文件',scene:'physical',part:'sda-free'},
 {id:'new-disk',label:'新硬盘 · 全部未分配',scene:'legacy',part:'sdb-free'},
 {id:'system-range',label:'系统盘 · 普通范围',scene:'system-spare',part:'sda-free'},
 {id:'whole-mounted',label:'整盘 EXT4 · 已挂载',scene:'whole-ext4',part:'sdc'},
 {id:'whole-unmounted',label:'整盘 EXT4 · 未挂载',scene:'whole-ext4',part:'sdc'},
 {id:'app-busy',label:'EXT4 · Samba 占用',scene:'whole-ext4',part:'sdc'},
 {id:'uuid-duplicate',label:'EXT4 · 重复 UUID',scene:'whole-ext4',part:'sdc'},
 {id:'proof-unknown',label:'EXT4 · 来源未核实',scene:'whole-ext4',part:'sdc'},
 {id:'tools-missing',label:'文件管理/共享组件未安装',scene:'physical',part:'nvme0n1p1'},
 {id:'fstab-unknown',label:'开机挂载 · 尚未核实',scene:'physical',part:'nvme0n1p1'},
 {id:'fstab-conflict',label:'开机挂载 · 配置冲突',scene:'physical',part:'nvme0n1p1'},
 {id:'read-only',label:'只读文件系统',scene:'physical',part:'nvme0n1p1'},
 {id:'foreign',label:'外来 LVM · 只读查看',scene:'physical',part:'sda1'},
 {id:'unsupported-fs',label:'NTFS · 保留识别',scene:'physical',part:'nvme0n1p1'},
 {id:'offline',label:'设备离线 · 保留详情',scene:'legacy',part:'sdc1'},
 {id:'read-error',label:'布局读取失败',scene:'legacy',part:'sdc1'},
]
export const detailReviewCase=(id:string)=>detailReviewCases.find(c=>c.id===id)
export function seedDetailReview(id:string){
 const entry=detailReviewCase(id);if(!entry)return
 seedDiskIdentity(entry.scene,true)
 if(id.startsWith('gpt-')){seedGPTReview(id);return}
 const found=findPart(entry.part);if(!found)return
 const {disk,part}=found
 if(id==='usage-unknown'){part.used=NaN;part.available=undefined}
 if(id==='filesystem-size-different'){part.filesystemSize=96;part.used=69.2;part.available=22.3}
 if(id==='fstab-path-different'&&part.mountConfig)part.mountConfig.path='/mnt/next-boot'
 if(id==='long-mount-path'){part.mount='/mnt/very-long-family-archive-directory-for-copy-and-mobile-review';if(part.mountConfig)part.mountConfig.path=part.mount}
 if(id==='whole-unmounted')part.mount=''
 if(id==='app-busy')part.consumers=['Samba 文件共享']
 if(id==='uuid-duplicate')part.filesystemProof='duplicate'
 if(id==='proof-unknown')part.filesystemProof='unknown'
 if(id==='tools-missing'){part.filesUI=false;part.sharingUI=false}
 if(id==='fstab-unknown')part.mountConfigState='unknown'
 if(id==='fstab-conflict')part.mountConfigState='conflict'
 if(id==='read-only')part.readOnly=true
 if(id==='foreign'){part.kind='raw';part.fs='LVM2_member';part.owner='外来存储';part.mount=''}
 if(id==='unsupported-fs'){part.fs='NTFS';part.mount=''}
 if(id==='offline')disk.connected=false
 if(id==='read-error')workbench.readState='stale'
}
