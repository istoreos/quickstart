// DESIGN ONLY. Explicit memory fixtures for the approved A pool/volume refinement.
// The small fixture matches the user's screenshot; its blocked growth is not relaxed.
import {reactive} from 'vue'
import {resetSandboxPrototype,sandbox,sandboxResetReview,sandboxCommitReview,seedSandboxRestore,seedSandboxCommit} from './storageSandboxPrototype'
import {lifecycleDemo,volumeResult,type VolumeFilesystem} from './storageVolumeLifecyclePrototype'
import {seedVolumeUsage,type VolumeMountPreview} from './storageVolumeUsagePrototype'
import {workbench,resetWorkbench,type Pool,type Volume,type Part} from './storageWorkbenchPrototype'

export type ReviewVolume=Volume & {fileKnown?:boolean;growReason?:string;partial?:boolean;initializing?:boolean;mountPreview?:VolumeMountPreview;filesystem?:VolumeFilesystem}
export type ReviewPool=Omit<Pool,'volumes'> & {budgetKnown?:boolean;verified?:boolean;dataPercent?:number;volumes:ReviewVolume[]}
export const releasedPoolSources=reactive(new Set<string>())
export const poolReviewScenes=[
 {id:'normal',label:'两类存储池'},
 {id:'sandbox-ready',label:'沙箱 · 选择未格式化卷'},{id:'sandbox-running',label:'沙箱 · 已开启与恢复点'},{id:'sandbox-failed',label:'沙箱 · 启用未完成'},
 {id:'sandbox-commit-unknown',label:'待确认 · 回写受理未知'},{id:'sandbox-commit-interrupted',label:'待确认 · 基础写入中断'},{id:'sandbox-commit-cleanup',label:'待确认 · 回写后沙箱清理未完成'},
 {id:'sandbox-commit-retained-source',label:'待确认 · 保留旧 Docker 目录时停止回写'},
 {id:'sandbox-reset-mount-config',label:'待确认 · 重置前挂载配置不同'},
 {id:'sandbox-restore-unknown',label:'待确认 · 恢复受理未知'},{id:'sandbox-restore-interrupted',label:'待确认 · 恢复中断'},{id:'sandbox-restore-cleanup',label:'待确认 · 恢复后清理未完成'},
 ...[{id:'usage-ready',label:'卷已挂载 · 未迁移/未创建'},{id:'usage-complete',label:'应用已配置 · 不重复推荐'},{id:'usage-docker-done',label:'仅 Docker 已迁移'},{id:'usage-sandbox-done',label:'仅沙箱已创建'},{id:'usage-unmounted',label:'新卷未挂载'},{id:'usage-unknown',label:'应用使用状态未知'},{id:'usage-missing',label:'应用未安装'},{id:'usage-error',label:'应用状态读取失败'},{id:'usage-checking',label:'应用状态检测中'},{id:'usage-unsupported',label:'用途不支持'},{id:'usage-readonly',label:'卷只读'},{id:'usage-untrusted',label:'卷身份未核实'}],
 ...[{id:'lifecycle-raw',label:'卷未格式化'},{id:'lifecycle-ext4',label:'EXT4 未挂载'},{id:'lifecycle-unknown',label:'文件系统未知'},{id:'lifecycle-format-failed',label:'创建时格式化失败'},{id:'lifecycle-mount-failed',label:'创建时挂载失败'},{id:'lifecycle-unmount-failed',label:'卸载失败'}],
 {id:'limited',label:'扩容受限 · 截图样本'},
 {id:'many',label:'10 个存储池'},
 {id:'partial',label:'卷初始化 / 扩容未完成'},
 {id:'tight',label:'池空间紧张'},
 {id:'readonly',label:'读取失败 · 保留旧数据'},
 {id:'empty',label:'尚无存储池'},
 {id:'pool-reset-ready',label:'空池 · 删除并重设来源分区'},
]
let seeded=''
export function seedPoolReview(scene:string,force=false){
 if(seeded===scene&&!force)return
 seeded=scene
 resetSandboxPrototype()
 Object.assign(volumeResult,{pool:'',volume:'',message:''})
 lifecycleDemo.failNext=scene==='lifecycle-format-failed'?'format':scene==='lifecycle-mount-failed'?'mount':scene==='lifecycle-unmount-failed'?'unmount':''
 seedVolumeUsage(scene)
 resetWorkbench(scene==='many'?'many':'normal')
 for(const pool of workbench.pools as ReviewPool[]){pool.budgetKnown=true;pool.verified=true;for(const volume of pool.volumes)volume.fileKnown=pool.owner==='系统'}
 seedSystemVolumeFilesystemFixtures()
 if(scene.startsWith('sandbox-')){const pool=workbench.pools[1] as ReviewPool;const v:ReviewVolume={id:'sandbox-space',name:'我的沙箱',kind:'文件卷（LVM）',size:4,used:0,fileKnown:false,attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:'none',trusted:true,steps:[]}};pool.volumes.push(v);sandbox.failNext=scene==='sandbox-failed';if(scene==='sandbox-running'||scene.startsWith('sandbox-restore-')||scene.startsWith('sandbox-commit-')||scene==='sandbox-reset-mount-config'){const volume=pool.volumes.at(-1)!;volume.filesystem={format:'ext4',uuid:'DEMO-SANDBOX-FS',trusted:true,binding:{name:'系统沙箱',path:'/ext_overlay',owner:'sandbox'},sandbox:'running',steps:[]};volume.attached=true;volume.fileKnown=true;volume.mountPreview={path:'/ext_overlay',verified:true};Object.assign(sandbox,{state:'running',volume:volume.id});sandbox.points.push({id:88,volume:volume.id,name:'安装软件前',at:'2026/11/30 08:00',baseline:1,state:'available'});volume.snapshots=1;if(scene==='sandbox-reset-mount-config'){sandboxResetReview.mountConfigChanged=true;sandbox.points.push({id:89,volume:volume.id,name:'调整网络前',at:'2026/11/30 09:00',baseline:1,state:'available'});volume.snapshots=2}if(scene==='sandbox-commit-retained-source'){sandboxCommitReview.retainedSource=true;sandbox.points.push({id:89,volume:volume.id,name:'调整网络前',at:'2026/11/30 09:00',baseline:1,state:'available'});volume.snapshots=2}else if(scene.startsWith('sandbox-commit-'))seedSandboxCommit(scene.slice('sandbox-commit-'.length) as 'unknown'|'interrupted'|'cleanup');if(scene.startsWith('sandbox-restore-'))seedSandboxRestore(scene.slice('sandbox-restore-'.length) as 'unknown'|'interrupted'|'cleanup')}}
 if(scene.startsWith('usage-')){const pool=workbench.pools[1] as ReviewPool;pool.volumes.push({id:'usage-files',name:'我的数据',kind:'文件卷（LVM）',size:4,used:0,fileKnown:false,attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:'ext4',uuid:'DEMO-FS-usage-files',trusted:scene!=='usage-untrusted',steps:[]},...(scene==='usage-unmounted'?{}:{mountPreview:{path:'/mnt/volume-example',verified:scene!=='usage-untrusted',readOnly:scene==='usage-readonly'}})})}
 if(['lifecycle-raw','lifecycle-ext4','lifecycle-unknown','lifecycle-unmount-failed'].includes(scene)){const pool=workbench.pools[1] as ReviewPool;pool.volumes.push({id:'lifecycle-files',name:'我的数据',kind:'文件卷（LVM）',size:4,used:scene==='lifecycle-raw'?0:1,fileKnown:!['lifecycle-raw','lifecycle-unknown'].includes(scene),attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:scene==='lifecycle-raw'?'none':scene==='lifecycle-unknown'?'unknown':'ext4',uuid:scene==='lifecycle-raw'?undefined:'DEMO-FS-lifecycle',trusted:scene!=='lifecycle-unknown',boot:scene==='lifecycle-unmount-failed'?{path:'/mnt/volume-example',enabled:true}:undefined,steps:[]},...(scene==='lifecycle-unmount-failed'?{mountPreview:{path:'/mnt/volume-example',verified:true}}:{})})}
 if(scene==='partial'){const pool=workbench.pools[1] as ReviewPool;pool.volumes[0].attached=false;pool.volumes[0].snapshots=0;pool.volumes[0].fileKnown=false;pool.volumes[0].partial=true;pool.volumes[1].attached=false;pool.volumes[1].initializing=true;pool.volumes[1].snapshots=0;pool.volumes[1].fileKnown=false;pool.volumes[1].mountPreview=undefined;pool.volumes[1].filesystem={format:'none',trusted:true,failure:'format',steps:[{name:'创建卷',state:'完成'},{name:'创建 EXT4',state:'失败'}]};pool.volumes[0].mountPreview=undefined}
 if(scene==='empty')workbench.pools=[]
 if(scene==='pool-reset-ready'){
  const pool=workbench.pools.find(p=>p.owner==='系统')
  if(pool)pool.volumes=[]
 }
 if(scene==='readonly')workbench.readState='stale'
 if(scene==='tight'){workbench.pools[1].used=57;workbench.pools[1].metadata=91}
 if(scene==='limited'){
  const pool:ReviewPool={id:'screenshot-apps',name:'应用存储',source:'loop29p2',owner:'系统',vg:'ScreenshotAppsVG',size:876/1024,reserve:0,used:876/1024*.021,dataPercent:2.1,metadata:10.3,budgetKnown:false,verified:true,volumes:[{id:'screenshot-docker',name:'Docker 数据目录',kind:'Docker 数据卷',size:64/1024,used:0,fileKnown:false,attached:false,snapshots:0,growReason:'未挂载的 EXT4 需要先完成检查，或满足在线扩容条件。'}]}
  workbench.pools=[pool]
  workbench.loopDrives=[{id:'loop29',model:'文件虚拟磁盘',serial:'DEMO-SCREENSHOT-29',size:1,temperature:null,connected:true,loop:true,parts:[{id:'loop29p2',name:'应用存储',start:0,size:1,kind:'apps',fs:'LVM2_member',used:0,mount:'',owner:'系统'}]}]
 }
 if(scene==='many')for(let i=0;i<8;i++){
  const disk=workbench.loopDrives[i+6],source=disk.id
  disk.parts=[{id:source,name:'应用存储',start:0,size:8,kind:'apps',fs:'LVM2_member',used:0,mount:'',owner:'系统'} as Part]
  const pool:ReviewPool={id:'extra-'+i,name:i===7?'未接管存储':'应用存储',source,owner:'系统',vg:'DemoAppsVG'+i,size:7,reserve:1,used:i/10,metadata:1+i/10,budgetKnown:i!==7,verified:i!==7,volumes:i===7?[]:[{id:'extra-volume-'+i,name:i%2?'下载服务数据':'Docker 备用数据',kind:'Docker 数据卷',size:2,used:.25,fileKnown:true,attached:false,snapshots:0}]}
  workbench.pools.push(pool)
 }
}
export function poolBudget(pool:ReviewPool){return pool.budgetKnown?Math.max(0,pool.size-pool.volumes.reduce((sum,v)=>sum+v.size,0)):null}
export function reviewCapacity(gib:number){return gib<1?(gib*1024).toLocaleString('en-US',{maximumFractionDigits:1})+' MiB':gib.toLocaleString('en-US',{maximumFractionDigits:1})+' GiB'}

// Identity/home scenes reset the same memory model. Seed only known legacy fixtures,
// never infer an unknown generic filesystem or application binding from its alias.
export function seedSystemVolumeFilesystemFixtures(){
 for(const pool of workbench.pools as ReviewPool[])if(pool.owner==='系统')for(const v of pool.volumes){
  if(v.filesystem||!['docker','management'].includes(v.id))continue
  const path=v.id==='docker'?'/mnt/docker-example':'/mnt/management-example'
  v.filesystem={format:'ext4',uuid:'DEMO-FS-'+v.id,trusted:true,boot:v.attached?{path,enabled:true}:undefined,binding:v.attached?{name:v.id==='docker'?'Docker':'LightHost 管理服务',path:path+(v.id==='docker'?'/docker':'/lighthost')}:undefined,steps:[]}
  if(v.attached)v.mountPreview={path,verified:true}
 }
}
