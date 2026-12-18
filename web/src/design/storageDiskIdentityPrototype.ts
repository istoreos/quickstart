// DESIGN ONLY. Disk recognition examples, not hardware discovery or live VM data.
import {workbench,compareDeviceNames,resetWorkbench,type Drive,type Part} from './storageWorkbenchPrototype'
export const identityScenes=[{id:'ext4-unmounted',name:'已有 EXT4，仅需挂载（保留文件）'},{id:'whole-ext4',name:'整盘 EXT4（虚拟机、无硬件序列号）'},{id:'system-spare',name:'系统盘普通旁分区与空闲范围'},{id:'physical',name:'USB / NVMe / 系统盘示例'},{id:'a',name:'A 版多盘与存储池'},{id:'same',name:'同型号、同容量硬盘'},{id:'vm',name:'虚拟机磁盘'},{id:'unknown',name:'容量 / 身份 / 使用量未知'},{id:'legacy',name:'旧版完整状态与 RAID 示例'}]
export type Hardware={model:string;connection:string;serial?:string;virtual?:boolean;capacityKnown?:boolean;usageKnown?:boolean;smartWarning?:boolean;error?:string;dockerRoot?:boolean}
const examples:Record<string,Hardware>={}
let seeded=''
export const diskIdentityScene=()=>seeded
const part=(id:string,size:number,kind:Part['kind'],extra:Partial<Part>={}):Part=>({id,name:id,start:0,size,kind,fs:kind==='files'?'EXT4':'—',used:0,mount:'',...extra})
export function seedDiskIdentity(scene:string,force=false){
 if(!identityScenes.some(s=>s.id===scene))scene='a'
 if(seeded===scene&&!force)return;const previous=seeded;seeded=scene;for(const key of Object.keys(examples))delete examples[key]
 if(scene==='a'){if(previous&&previous!=='a')resetWorkbench('normal');const f=workbench.drives.flatMap(d=>d.parts).find(p=>p.id==='sdb1');if(f)f.available=18.4;return}
 resetWorkbench('normal');workbench.pools=[];workbench.raids=[]
 if(scene==='system-spare'){
  workbench.drives=[{id:'sda',model:'系统 SSD（独立旁分区示例）',serial:'DEMO-SYS-SPARE',size:128,temperature:34,connected:true,parts:[
   part('sda1',1,'system',{start:0,protected:true,fs:'EXT4',mount:'/boot',used:.1}),
   part('sda2',7,'system',{start:1,protected:true,fs:'EXT4',mount:'/',used:3}),
   part('sda3',32,'files',{start:8,name:'闲置普通分区',used:9}),
   part('sda4',24,'files',{start:40,name:'保留文件',used:6,mount:'/mnt/keep'}),
   part('sda-free',64,'free',{start:64,name:'未分配'}),
  ]}]
 }
 if(scene==='physical'){
  workbench.drives=[
   {id:'mmcblk1',model:'板载 eMMC',serial:'DEMO-EMMC-01',size:14.7,temperature:null,connected:true,parts:[part('mmcblk1',14.7,'system',{name:'系统根目录',fs:'EXT4',used:8.1,available:5.7,mount:'/',protected:true})]},
   {id:'sda',model:'Kingston DataTraveler 3.0',serial:'DEMO-USB-7K2P',size:57.8,temperature:null,connected:true,parts:[part('sda1',2.38,'files',{name:'USB 文件',used:1,available:1.28,mount:'/mnt/usb'}),part('sda-free',55.42,'free',{name:'未分配',start:2.38})]},
   {id:'nvme0n1',model:'CWdisk-128G',serial:'DEMO-NVME-0433',size:119.2,temperature:38,connected:true,parts:[part('nvme0n1p1',119.2,'files',{name:'工作文件',used:69.2,available:44.1,mount:'/mnt/nvme'})]},
  ]
  examples.mmcblk1={model:'板载 eMMC',connection:'内置 eMMC'};examples.sda={model:'Kingston DataTraveler 3.0',connection:'USB',serial:'DEMO-USB-7K2P'};examples.nvme0n1={model:'CWdisk-128G',connection:'NVMe',serial:'DEMO-NVME-0433'}
 }
 if(scene==='same'){
  workbench.drives=['sda','sdb'].map((id,i)=>({id,model:'NAS HDD 2TB',serial:'DEMO-HDD-'+(i?'9M4Q':'7K2P'),size:1863,temperature:33,connected:true,parts:[part(id+'1',1863,'files',{name:i?'备份文件':'家庭文件',used:i?220:760,available:i?1600:1070,mount:i?'/mnt/backup':'/mnt/family'})]}))
  for(const d of workbench.drives)examples[d.id]={model:d.model,connection:'SATA',serial:d.serial}
 }
 if(scene==='ext4-unmounted'){
  workbench.drives=[{id:'sdc',model:'已有 EXT4 文件',serial:'DEMO-EXT4-01',size:96,temperature:null,connected:true,parts:[part('sdc1',96,'files',{name:'工作文件',used:24,filesystemProof:'verified'})]}]
  examples.sdc={model:'已有 EXT4 文件',connection:'SATA',serial:'DEMO-EXT4-01'}
 }
 if(scene==='whole-ext4'){
  workbench.drives=[{id:'sdc',model:'QEMU HARDDISK',serial:'',size:16,temperature:null,connected:true,identityReliable:false,parts:[part('sdc',16,'files',{name:'EXT4 文件存储',used:13.01,mount:'/mnt/vio4-0',filesystemProof:'verified'})]}]
  examples.sdc={model:'QEMU HARDDISK',connection:'虚拟磁盘',virtual:true}
 }
 if(scene==='vm'){
  workbench.drives=['sda','sdb','sdc','sdd'].map((id,i)=>({id,model:'QEMU HARDDISK',serial:'',size:i?16:2.38,temperature:null,connected:true,identityReliable:false,parts:[part(id+'1',i?16:2.38,i<2?'system':'files',{name:i<2?'系统分区':'文件存储',filesystemProof:'verified',fs:'EXT4',used:i===2?3:0,mount:i<2?'/system-'+id:'/mnt/'+id,protected:i<2})]}))
  for(const d of workbench.drives)examples[d.id]={model:d.model,connection:'虚拟磁盘',virtual:true,usageKnown:d.id!=='sdb'}
 }
 if(scene==='unknown'){
  workbench.drives=[{id:'sda',model:'外接硬盘',serial:'',size:64,temperature:null,connected:true,identityReliable:false,parts:[part('sda1',64,'files',{name:'已有文件',used:0,mount:'/mnt/external'})]},{id:'sdb',model:'上次读取的硬盘',serial:'DEMO-LAST-1A2B',size:128,temperature:null,connected:false,parts:[part('sdb1',128,'files',{name:'离线文件',used:30,mount:'/mnt/offline'})]}]
  examples.sda={model:'型号未读取',connection:'连接类型未知',capacityKnown:false,usageKnown:false};examples.sdb={model:'上次读取的硬盘',connection:'USB',serial:'DEMO-LAST-1A2B'}
 }
 if(scene==='legacy'){
  workbench.drives=[
   {id:'mmcblk1',model:'板载 eMMC',serial:'DEMO-EMMC-01',size:14.7,temperature:null,connected:true,parts:[part('mmcblk1',14.7,'system',{name:'系统根目录',fs:'EXT4',used:14,available:.2,mount:'/',protected:true})]},
   {id:'sda',model:'健康待检查硬盘',serial:'DEMO-SMART-01',size:128,temperature:40,connected:true,parts:[part('sda1',128,'files',{name:'文件',used:20,mount:'/mnt/sda1'})]},
   {id:'sdb',model:'新硬盘',serial:'DEMO-NEW-01',size:64,temperature:null,connected:true,parts:[part('sdb-free',64,'free',{name:'未分配'})]},
   {id:'sdc',model:'已有 EXT4 文件',serial:'DEMO-EXT4-01',size:96,temperature:null,connected:true,parts:[part('sdc1',96,'files',{name:'工作文件',used:24})]},
   {id:'sdd',model:'只读文件系统',serial:'DEMO-RO-01',size:32,temperature:null,connected:true,parts:[part('sdd1',32,'files',{name:'只读文件',used:12,mount:'/mnt/sdd1',readOnly:true})]},
   {id:'sde',model:'外接兼容文件系统',serial:'DEMO-FAT-01',size:16,temperature:null,connected:true,parts:[part('sde1',16,'files',{name:'USB 文件',fs:'vfat',used:4})]},
   {id:'sdf',model:'交换区',serial:'DEMO-SWAP-01',size:8,temperature:null,connected:true,parts:[part('sdf1',8,'files',{name:'交换区',fs:'swap'})]},
   {id:'sdg',model:'读取失败的硬盘',serial:'DEMO-ERR-01',size:64,temperature:null,connected:true,parts:[part('sdg1',64,'files',{name:'已有文件'})]},
   ...['sdh','sdi'].map(id=>({id,model:'RAID 成员硬盘',serial:'DEMO-RAID-'+id,size:128,temperature:null,connected:true,parts:[part(id+'1',128,'raid',{name:'RAID 成员',owner:'md0',fs:'linux_raid_member'})]})),
  ]
  examples.mmcblk1={model:'板载 eMMC',connection:'内置 eMMC',dockerRoot:true};examples.sda={model:'健康待检查硬盘',connection:'SATA',smartWarning:true};examples.sdg={model:'读取失败的硬盘',connection:'SATA',error:'磁盘读取失败（示例）'}
  workbench.raids=[{id:'md0',name:'文件镜像',level:'1',members:['sdh','sdi'],size:128,used:36,status:'正常',progress:100,mount:'/mnt/md0'}]
 }
 for(const d of workbench.drives)d.partitionTable=scene==='unknown'&&d.connected?'unknown':d.parts.some(p=>p.id===d.id&&p.kind==='files')?'none':'gpt'
 for(const d of workbench.drives)for(const p of d.parts)if(p.kind==='files'&&p.mount&&p.fs.toLowerCase()==='ext4')p.mountConfig={uuid:'DEMO-FS-'+p.id,path:p.mount,enabled:true}
 workbench.drives.sort(compareDeviceNames)
}
export function diskHardware(d:Drive):Hardware {return examples[d.id]||{model:d.model,connection:d.id.startsWith('nvme')?'NVMe':d.id.startsWith('mmc')?'内置存储':'连接类型未提供',serial:d.serial||undefined}}
export function diskCapacity(d:Drive){return diskHardware(d).capacityKnown===false?'容量待读取':identityCapacity(d.size)}
export function identityCapacity(gib:number){return gib<1?(gib*1024).toLocaleString('en-US',{maximumFractionDigits:1})+' MiB':gib.toLocaleString('en-US',{maximumFractionDigits:2})+' GiB'}
export function diskSerial(d:Drive){if(/^md\d+$/.test(d.id))return '阵列设备 /dev/'+d.id;const h=diskHardware(d);return h.serial?'序列号尾号 '+h.serial.slice(-4):h.virtual?'序列号未提供':'序列号未读取'}
export function diskFileSpaces(d:Drive){return d.parts.filter(p=>p.kind==='files'||p.kind==='system'&&p.fs.toUpperCase()==='EXT4')}
export function fileUsage(d:Drive,p:Part){const total=p.filesystemSize??p.size;return diskHardware(d).usageKnown===false||!p.mount||!Number.isFinite(total)||!Number.isFinite(p.used)||total<=0||p.used<0||p.used>total?undefined:{used:p.used,total,available:p.available,percent:Math.round(p.used/total*100)}}
