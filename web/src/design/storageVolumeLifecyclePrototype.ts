// DESIGN ONLY. Explicit filesystem observations and memory-only lifecycle actions.
// These fixture directories are NOT the production default-path algorithm.
import {reactive} from 'vue'
import {workbench,queue,nextId,findPart} from './storageWorkbenchPrototype'
import {requireFeatures,managementIssue,type Feature} from './storageCapabilitiesPrototype'
import type {ReviewPool,ReviewVolume} from './storagePoolsReviewPrototype'

export type VolumePreparation='mount'|'format'|'raw'
export type VolumeFilesystem={format:'none'|'ext4'|'unknown';uuid?:string;trusted:boolean;boot?:{path:string;enabled:boolean};binding?:{name:string;path:string;owner?:'sandbox'};sandbox?:'prepared'|'running'|'stopped';failure?:'format'|'mount';steps:{name:string;state:'完成'|'失败'|'未执行'}[]}
export type VolumeMountOptions={path:string;boot:boolean}
export const volumeResult=reactive({serial:0,pool:'',volume:'',message:''})
export const lifecycleDemo=reactive({failNext:'' as ''|'format'|'mount'|'unmount'})
export const preparationLabels:Record<VolumePreparation,string>={mount:'格式化为 EXT4 并挂载',format:'仅格式化为 EXT4',raw:'仅创建卷，稍后设置'}
export function preparationFeatures(mode:VolumePreparation):Feature[]{return ['lvm','thin',...(mode!=='raw'?['ext4'] as Feature[]:[]),...(mode==='mount'?['mount'] as Feature[]:[])]}
export function volumeSourceIssue(pool:ReviewPool,v?:ReviewVolume){
 if(managementIssue.value)return managementIssue.value
 if(workbench.readState!=='fresh')return '读取失败，保留上次信息，暂停修改。'
 if(pool.owner!=='系统')return '由 LightHost / Incus 管理，请到所属模块操作。'
 if(pool.verified===false)return '存储池归属尚未核实。'
 if(!workbench.pools.includes(pool))return '原存储池已变化。'
 const source=findPart(pool.source),disk=source?.disk
 if(!disk||!disk.connected||disk.identityReliable===false)return '来源设备未连接或身份不可靠。'
 if(source?.part.kind!=='apps'||source.part.owner!=='系统')return '来源不属于系统管理的应用存储。'
 if(!v)return ''
 if(!pool.volumes.includes(v))return '原卷已变化。'
 if(v.filesystem?.binding?.owner==='sandbox')return '此卷由系统沙箱管理，请在沙箱中操作。'
 if(!v.filesystem?.trusted)return '卷与文件系统身份尚未核实；不能把未知状态当作空白。'
 const uuid=v.filesystem.uuid
 const duplicate=uuid&&(workbench.pools as ReviewPool[]).some(p=>p.volumes.some(other=>other!==v&&other.filesystem?.uuid===uuid))
 if(v.filesystem.format==='ext4'&&(!uuid||duplicate))return 'EXT4 UUID 缺失或重复，不能确认文件系统身份。'
 if(v.filesystem.format==='none'&&(v.attached||v.filesystem.binding||v.snapshots))return '原卷仍有使用方或恢复点依赖，不能初始化。'
 if(v.mountPreview?.readOnly)return '文件系统为只读，请先核对原因。'
 return ''
}
const overlaps=(a:string,b:string)=>a===b||a.startsWith(b+'/')||b.startsWith(a+'/')
export function volumePathIssue(path:string,exclude?:ReviewVolume){
 if(!/^\/mnt\/[A-Za-z0-9_-][A-Za-z0-9_./-]*$/.test(path)||path.endsWith('/')||path.includes('//')||path.split('/').some(x=>x==='.'||x==='..'))return '请选择 /mnt 下的独立目录，不使用根目录或相对路径。'
 return mountedDirectories(exclude).some(p=>p&&overlaps(path,p))?'该目录与已有挂载或保留配置重叠，请选择其他目录。':''
}
function mountedDirectories(exclude?:ReviewVolume){
 const paths=[...workbench.drives,...workbench.loopDrives].flatMap(d=>d.parts.flatMap(p=>[p.mount,p.mountConfig?.path||'']))
 paths.push(...workbench.raids.flatMap(r=>[r.mount||'',r.file?.mount||'',r.file?.mountConfig?.path||'']))
 for(const pool of workbench.pools as ReviewPool[])for(const v of pool.volumes)if(v!==exclude)paths.push(v.mountPreview?.path||'',v.filesystem?.boot?.path||'')
 return paths
}
export function previewVolumeDirectory(){if(mountedDirectories().includes('/mnt'))return '';let n=1;while(volumePathIssue('/mnt/volume-demo-'+String(n).padStart(2,'0')))n++;return '/mnt/volume-demo-'+String(n).padStart(2,'0')}
export function volumeFilesystemLabel(v:ReviewVolume){return v.filesystem?.format==='ext4'?'EXT4':v.filesystem?.format==='none'?'未格式化':v.filesystem?.format==='unknown'?'文件系统待核实':'由所属模块管理'}
export function volumeLifecycleState(v:ReviewVolume){if(v.filesystem?.binding?.owner==='sandbox')return v.filesystem.sandbox==='running'?'系统沙箱使用中':v.filesystem.sandbox==='stopped'?'沙箱已退出 · 保留关联':'沙箱准备中';return v.filesystem?.failure==='format'?'格式化未完成':v.filesystem?.failure==='mount'?'挂载未完成':v.filesystem&&!v.filesystem.trusted?'身份待核实':v.mountPreview?v.mountPreview.readOnly?'只读挂载':'已挂载':v.filesystem?.format==='ext4'?'未挂载':v.filesystem?.format==='none'?'未格式化':'状态待核实'}
export function volumePrimaryLabel(v:ReviewVolume){if(v.filesystem?.binding?.owner==='sandbox')return '管理沙箱';return !v.filesystem||!v.filesystem.trusted||v.filesystem.format==='unknown'?'核实状态':v.mountPreview?v.mountPreview.readOnly?'查看文件':'打开文件':v.filesystem.failure==='format'?'继续初始化':v.filesystem.format==='none'?'格式化并挂载':v.filesystem.failure==='mount'?'重新挂载':'挂载并保留文件'}
function result(pool:ReviewPool,v:ReviewVolume,message:string){Object.assign(volumeResult,{serial:volumeResult.serial+1,pool:pool.id,volume:v.id,message})}
function prepareFilesystem(pool:ReviewPool,v:ReviewVolume,mode:VolumePreparation,options:VolumeMountOptions){
 const f=v.filesystem!
 if(mode!=='raw'&&f.format==='none'){
  // Explicit fixture: the post-failure probe confirms this LV is still blank.
  // An unknown/partial signature must instead use format:'unknown', trusted:false.
  if(lifecycleDemo.failNext==='format'){lifecycleDemo.failNext='';f.failure='format';f.steps.push({name:'创建 EXT4',state:'失败'},{name:'挂载与保存配置',state:'未执行'});result(pool,v,'卷已创建，格式化未完成。继续原卷初始化，不重新创建 LV。');throw Error('模拟格式化失败：LV 已保留，未确认文件系统创建成功；须核实后继续。')}
  f.format='ext4';f.uuid='DEMO-FS-'+nextId();v.fileKnown=true;f.steps.push({name:'创建 EXT4',state:'完成'})
 }
 if(mode==='mount'){
  if(lifecycleDemo.failNext==='mount'){lifecycleDemo.failNext='';f.failure='mount';f.steps.push({name:'挂载',state:'失败'},{name:'保存开机配置',state:'未执行'});result(pool,v,'EXT4 已创建，挂载未完成。重新挂载会保留文件，不重复格式化。');throw Error('模拟挂载失败：EXT4 已保留，只能重试挂载，不重复 mkfs。')}
  v.mountPreview={path:options.path,verified:true};f.boot={path:options.path,enabled:options.boot};f.steps.push({name:'挂载',state:'完成'},{name:'保存开机配置',state:'完成'})
 }
 f.failure=undefined
 result(pool,v,mode==='mount'?'存储空间已就绪，可以打开文件。':mode==='format'?'EXT4 已准备好，稍后挂载会保留文件。':'卷已创建，尚未格式化，可稍后设置。')
}
export function queueLifecycleCreate(pool:ReviewPool,name:string,size:number,mode:VolumePreparation,options:VolumeMountOptions){
 const vg=pool.vg,source=pool.source
 const verify=()=>volumeSourceIssue(pool)||(pool.vg!==vg||pool.source!==source?'存储池身份或来源已变化。':'')||requireFeatures(preparationFeatures(mode))||(!pool.budgetKnown||pool.used/pool.size>=.9||pool.metadata>=90||!Number.isFinite(size)||size<16/1024||size>pool.size-pool.volumes.reduce((s,v)=>s+v.size,0)?'可分配容量或池状态已变化。':'')||(mode==='mount'?volumePathIssue(options.path):'')
 const issue=verify();if(issue){workbench.feedback=issue;return false}
 return queue({title:'创建卷',target:pool.id,features:preparationFeatures(mode),impact:`从「${pool.name}」分配 ${size} GiB 创建「${name}」。${preparationLabels[mode]}。${mode==='mount'?`目录 ${options.path}；开机挂载${options.boot?'启用':'不启用'}。`:'不挂载，不启用开机挂载。'}不绑定应用、不迁移 Docker、不创建沙箱。仅内存演示。`,verify,apply:()=>{
  const v:ReviewVolume={id:'review-volume-'+nextId(),name,kind:'文件卷（LVM）',size,used:0,fileKnown:false,attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:'none',trusted:true,steps:[{name:'创建卷',state:'完成'}]}}
  pool.volumes.push(v);prepareFilesystem(pool,pool.volumes.at(-1)!,mode,options)
 }})
}
export function queueLifecycleMount(pool:ReviewPool,v:ReviewVolume,options:VolumeMountOptions){
 const initialFormat=v.filesystem?.format,uuid=v.filesystem?.uuid,initialize=initialFormat==='none'
 const verify=()=>volumeSourceIssue(pool,v)||requireFeatures(initialize?preparationFeatures('mount'):['mount'])||(v.mountPreview?'卷已挂载，请重新查看。':v.filesystem?.format!==initialFormat||v.filesystem?.uuid!==uuid?'文件系统身份或状态已变化。':initialFormat==='unknown'?'文件系统未知，不能格式化。':'')||volumePathIssue(options.path,v)
 const issue=verify();if(issue){workbench.feedback=issue;return false}
 return queue({title:initialize?'初始化卷并挂载':'挂载并保留文件',target:v.id,features:initialize?preparationFeatures('mount'):['mount'],impact:`「${v.name}」${initialize?'核实原卷为空白后创建 EXT4':'保留已有 EXT4、文件与 UUID，不格式化'}。目录 ${options.path}；开机挂载${options.boot?'启用':'不启用'}。不接入应用。`,verify,apply:()=>prepareFilesystem(pool,v,'mount',options)})
}
export function volumeUnmountIssue(pool:ReviewPool,v:ReviewVolume){return volumeSourceIssue(pool,v)||requireFeatures(['mount'])||(!v.mountPreview?'当前没有已核实的挂载。':v.attached||v.filesystem?.binding?'应用正在使用，请先在对应模块释放占用。':'')}
export function queueLifecycleUnmount(pool:ReviewPool,v:ReviewVolume){
 const path=v.mountPreview?.path,uuid=v.filesystem?.uuid
 const verify=()=>volumeUnmountIssue(pool,v)||(v.mountPreview?.path!==path||v.filesystem?.uuid!==uuid?'挂载身份已变化。':'')
 if(verify()){workbench.feedback=verify();return false}
 return queue({title:'卸载文件系统',target:v.id,features:['mount'],impact:`仅本次卸载「${v.name}」${path}。保留卷、EXT4、文件、UUID 和原开机挂载配置；退出不会自动重新挂载。`,verify,apply:()=>{
  if(lifecycleDemo.failNext==='unmount'){lifecycleDemo.failNext='';v.filesystem!.steps.push({name:'卸载',state:'失败'});result(pool,v,'卸载失败，仍保持挂载；不能继续删除或格式化。');throw Error('模拟卸载失败：挂载和文件保留。')}
  v.mountPreview=undefined;v.filesystem!.steps.push({name:'卸载',state:'完成'});result(pool,v,'已卸载，文件与原开机配置保留。可以重新挂载。')
 }})
}
export function volumeMountReleaseIssue(pool:ReviewPool,v:ReviewVolume){return volumeSourceIssue(pool,v)||requireFeatures(['mount'])||(!v.filesystem?.boot?'没有需要解除的开机挂载配置。':v.mountPreview?'请先卸载文件系统。':v.attached||v.filesystem.binding?'应用正在使用，请先释放占用。':'')}
export function queueLifecycleRelease(pool:ReviewPool,v:ReviewVolume){
 const path=v.filesystem?.boot?.path,uuid=v.filesystem?.uuid
 const verify=()=>volumeMountReleaseIssue(pool,v)||(v.filesystem?.boot?.path!==path||v.filesystem?.uuid!==uuid?'卷或开机挂载身份已变化。':'')
 if(verify()){workbench.feedback=verify();return false}
 return queue({title:'解除开机挂载配置',target:v.id,features:['mount'],impact:`只移除「${v.name}」的 UUID 开机挂载配置 ${path}；保留卷、EXT4、文件和恢复点。删除需重新核对。`,verify,apply:()=>{
  v.filesystem!.boot=undefined;v.filesystem!.steps.push({name:'解除开机挂载配置',state:'完成'});result(pool,v,'开机挂载配置已解除，卷和文件保留。可以重新核对删除资格。')
 }})
}
