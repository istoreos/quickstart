// DESIGN ONLY. One-click sandbox and recovery flows, memory data only. No API calls.
import {reactive} from 'vue'
import {workbench,nextId,type Job} from './storageWorkbenchPrototype'
import {volumeSourceIssue,volumeResult} from './storageVolumeLifecyclePrototype'
import {managementIssue,requireFeatures} from './storageCapabilitiesPrototype'
import {volumeUsage} from './storageVolumeUsagePrototype'
import type {ReviewPool,ReviewVolume} from './storagePoolsReviewPrototype'

export type SandboxPoint={id:number;volume:string;name:string;at:string;baseline:number;state:'available'|'used'|'deleted'}
export type SandboxRestorePhase='none'|'unknown'|'interrupted'|'cleanup'|'done'
export const sandboxRestore=reactive({phase:'none' as SandboxRestorePhase,task:'',point:0,queries:0,cleanupWrites:0,notice:''})
// PROPOSED protection: reset stops if independent mount configuration differs.
export const sandboxResetReview=reactive({mountConfigChanged:false,submissions:0,reboots:0})
export const sandboxResetIssue=()=>sandboxResetReview.mountConfigChanged?'独立存储的挂载配置与基础系统不同，重置后可能无法自动挂载。请先核对，当前不执行重置。':''
// PROPOSED commit failure states only; no API, file copy or device writes.
export type SandboxCommitPhase='none'|'unknown'|'interrupted'|'cleanup'
export const sandboxCommitReview=reactive({phase:'none' as SandboxCommitPhase,task:'',queries:0,submissions:0,reboots:0,notice:'',retainedSource:false})
export const sandboxCommitSourceIssue=()=>sandboxCommitReview.retainedSource?'基础系统中仍保留迁移前的 Docker 数据目录，当前暂不支持对它执行回写。':''
export const sandboxCommitPending=()=>sandboxCommitReview.phase!=='none'
export const sandboxCommitIssue=()=>sandboxCommitPending()?'请先核对原回写任务，暂不能执行其他沙箱修改。':''
export const sandbox=reactive({state:'off' as 'off'|'starting'|'running'|'stopped'|'failed',volume:'',baseline:1,points:[] as SandboxPoint[],message:'',failNext:false})
export const sandboxVolume=()=>{for(const pool of workbench.pools as ReviewPool[]){const volume=pool.volumes.find(v=>v.id===sandbox.volume);if(volume)return {pool,volume}}}
export function sandboxCandidates(){return (workbench.pools as ReviewPool[]).filter(p=>p.owner==='系统').flatMap(pool=>pool.volumes.filter(volume=>volume.filesystem?.format==='none').map(volume=>({pool,volume})))}
export function sandboxIssue(pool:ReviewPool,volume:ReviewVolume,owned=false){
 if(sandboxCommitPending())return sandboxCommitIssue()
 const issue=volumeSourceIssue(pool,owned?undefined:volume)||requireFeatures(owned&&volume.filesystem?.format==='ext4'?['sandbox','lvm','thin','mount']:['sandbox','lvm','thin','ext4','mount'])
 if(issue)return issue
 if(volume.mountPreview?.readOnly)return '沙箱文件系统只读，暂不能修改。'
 if(pool.used/pool.size>=.9||pool.metadata>=90)return '存储池空间紧张，请先处理容量。'
 if(workbench.changes.some(c=>(c.locks||[]).some(id=>[pool.id,pool.source,volume.id].includes(id))))return '此存储已有待执行方案，请先应用或撤销。'
 if(owned){if(volume.filesystem?.binding?.owner!=='sandbox'||!volume.filesystem.trusted)return '沙箱卷状态尚未核实。'}
 else if(volume.filesystem?.format!=='none'||volume.mountPreview||volume.attached||volume.snapshots)return '请选择未格式化、未使用的存储卷。'
 if(sandbox.volume&&sandbox.volume!==volume.id)return '已有沙箱，请先进入当前沙箱管理。'
 return ''
}
const wait=()=>new Promise(r=>setTimeout(r,450))
function job(title:string,volume:ReviewVolume){const item:Job={id:nextId(),title,target:volume.id,status:'执行中',detail:'内存演示，不操作设备。',at:new Date().toLocaleString('zh-CN')};workbench.jobs.unshift(item);return workbench.jobs.find(j=>j.id===item.id)!}
function syncPointCount(volume:ReviewVolume){volume.snapshots=sandbox.points.filter(p=>p.volume===volume.id&&p.state==='available').length}
export async function enableSandbox(pool:ReviewPool,volume:ReviewVolume){
 if(workbench.busy||sandboxIssue(pool,volume,volume.filesystem?.binding?.owner==='sandbox'))return false
 const record=job('开启系统沙箱',volume)
 if(volumeResult.volume===volume.id)Object.assign(volumeResult,{pool:'',volume:'',message:''})
 sandbox.volume=volume.id;sandbox.state='starting';sandbox.message='正在准备沙箱并模拟重启…';workbench.busy=true
 volume.filesystem!.binding={owner:'sandbox',name:'系统沙箱',path:'/ext_overlay'};volume.attached=true;volume.filesystem!.sandbox='prepared'
 try{
  await wait()
  const issue=sandboxIssue(pool,volume,true);if(issue)throw Error(issue)
  if(volume.filesystem!.format==='none'){volume.filesystem!.format='ext4';volume.filesystem!.uuid='DEMO-SANDBOX-FS-'+nextId();volume.fileKnown=true;volume.used=0;volume.filesystem!.steps.push({name:'初始化 EXT4',state:'完成'})}
  if(sandbox.failNext){sandbox.failNext=false;throw Error('模拟启用未完成，卷已准备好；可继续开启，不重复格式化。')}
  await wait()
  const finalIssue=sandboxIssue(pool,volume,true);if(finalIssue)throw Error(finalIssue)
  volume.mountPreview={path:'/ext_overlay',verified:true};volume.filesystem!.sandbox='running';sandbox.state='running';sandbox.message='已开启沙箱（已模拟重启与核对）。';volumeUsage.sandbox='configured';record.status='完成';record.detail='初始化与系统管理挂载完成；已模拟重启并核对沙箱来源。'
  return true
 }catch(e){sandbox.state='failed';sandbox.message=String(e).replace(/^Error: /,'');record.status='失败';record.detail=sandbox.message;return false}
 finally{workbench.busy=false}
}
export function sandboxManageIssue(){const f=sandboxVolume();return (['unknown','interrupted','cleanup'].includes(sandboxRestore.phase)?'请先核对这次恢复任务，暂不能执行其他沙箱操作。':'')||managementIssue.value||(!f?'找不到原沙箱卷。':sandboxIssue(f.pool,f.volume,true))||(workbench.busy?'正在执行操作，请稍候。':'')}
export function createSandboxPoint(name:string){
 const f=sandboxVolume();if(!f||sandbox.state!=='running'||sandboxManageIssue()||requireFeatures(['freeze']))return false
 const record=job('创建沙箱恢复点',f.volume);sandbox.points.unshift({id:nextId(),volume:f.volume.id,name:name.trim()||'系统改动恢复点',at:new Date().toLocaleString('zh-CN'),baseline:sandbox.baseline,state:'available'});syncPointCount(f.volume);record.status='完成';record.detail='已创建沙箱卷恢复点（内存演示）；不包含独立挂载数据。';sandbox.message='恢复点已创建。';return true
}
export type SandboxMaintenance='exit'|'reset'|'commit'|'restore'
export async function maintainSandbox(action:SandboxMaintenance,point?:SandboxPoint){
 const f=sandboxVolume();if(!f||sandboxManageIssue()||sandbox.state!=='running'||action==='reset'&&sandboxResetIssue()||action==='commit'&&sandboxCommitSourceIssue())return false
 if(action==='reset')sandboxResetReview.submissions++
 if(action==='commit')sandboxCommitReview.submissions++
 if(action==='restore'&&(!point||point.volume!==f.volume.id||point.state!=='available'||point.baseline!==sandbox.baseline))return false
 const title={exit:'退出沙箱',reset:'重置沙箱',commit:'回写基础系统',restore:'恢复沙箱'}[action],record=job(title,f.volume)
 workbench.busy=true;sandbox.message='正在'+title+'并模拟重启…'
 try{await wait();const issue=sandboxIssue(f.pool,f.volume,true);if(issue)throw Error(issue)
  if(action==='exit'){sandbox.state='stopped';f.volume.mountPreview=undefined;f.volume.filesystem!.sandbox='stopped';f.volume.attached=false;sandbox.message='已退出沙箱（演示）；卷、文件和恢复点保留。'}
  else{if(action==='restore')point!.state='used';if(action==='commit')sandbox.baseline++;if(action==='reset'||action==='commit')f.volume.used=0;sandbox.message=action==='restore'?'已恢复并模拟重启；此恢复点已用于恢复，历史保留。':action==='commit'?'已模拟回写；基础系统已变化，旧恢复点保留查看。':'已重置并模拟重启；从当前基础系统重新开始。';syncPointCount(f.volume)}
  if(action==='reset')sandboxResetReview.reboots++
  if(action==='commit')sandboxCommitReview.reboots++
  record.status='完成';record.detail=sandbox.message;return true
 }catch(e){sandbox.message=String(e);record.status='失败';record.detail=sandbox.message;return false}finally{workbench.busy=false}
}
export function deleteSandboxPoint(point:SandboxPoint){const f=sandboxVolume();if(!f||sandboxManageIssue()||point.volume!==f.volume.id||point.state!=='available')return false;point.state='deleted';syncPointCount(f.volume);sandbox.message='恢复点已删除，历史记录保留。';return true}
export function releaseSandbox(){const f=sandboxVolume();if(!f||sandbox.state!=='stopped'||sandboxManageIssue()||f.volume.snapshots)return false;f.volume.filesystem!.binding=undefined;f.volume.filesystem!.sandbox=undefined;sandbox.volume='';sandbox.state='off';sandbox.message='已解除关联；原 EXT4 和文件保留，可在存储卷详情挂载。';volumeUsage.sandbox='not-configured';return true}
export function resetSandboxPrototype(){Object.assign(sandboxCommitReview,{phase:'none',task:'',queries:0,submissions:0,reboots:0,notice:'',retainedSource:false});Object.assign(sandboxResetReview,{mountConfigChanged:false,submissions:0,reboots:0});Object.assign(sandboxRestore,{phase:'none',task:'',point:0,queries:0,cleanupWrites:0,notice:''});Object.assign(sandbox,{state:'off',volume:'',baseline:1,points:[],message:'',failNext:false})}

// PROPOSED F3 FAILURE FLOW — memory fixtures only, no accepted production semantics yet.
export function seedSandboxRestore(phase:Exclude<SandboxRestorePhase,'none'|'done'>){
 const f=sandboxVolume();if(!f)return
 for(let i=1;i<7;i++)sandbox.points.push({id:88+i,volume:f.volume.id,name:['升级配置前','调整网络前','安装服务前','更新软件前','修改设置前','上一次检查'][i-1],at:'2026/11/30 07:0'+i,baseline:1,state:'available'})
 Object.assign(sandboxRestore,{phase,task:'DEMO-RESTORE-88',point:88,queries:0,cleanupWrites:0,notice:''})
 if(phase==='cleanup'){sandbox.points[0].state='used';sandbox.message='系统已恢复并核实，所选恢复点清理未完成。其他恢复点保留。'}
 else {sandbox.state='stopped';f.volume.mountPreview=undefined;f.volume.attached=false;f.volume.filesystem!.sandbox='stopped';sandbox.message=phase==='unknown'?'尚未确认请求是否受理。保留原任务标识，只查询这一次恢复，不重复提交。':'恢复写入中断，当前已从基础系统启动。原沙箱卷与恢复来源保留，暂不能启用此卷。';}
 syncPointCount(f.volume)
}
export function querySandboxRestore(){sandboxRestore.queries++;sandboxRestore.notice=sandboxRestore.phase==='unknown'?'已查询原任务，结果仍待核实；未重新提交恢复。':sandboxRestore.phase==='interrupted'?'已核对原任务：恢复中断。卷与恢复点继续保留，未重新执行。':'已核对原任务：系统恢复已完成，所选点仍待清理。'}
export async function cleanupSandboxRestore(){
 const f=sandboxVolume();if(!f||workbench.busy||sandboxRestore.phase!=='cleanup'||managementIssue.value||sandboxIssue(f.pool,f.volume,true))return false
 const point=sandbox.points.find(p=>p.id===sandboxRestore.point&&p.state==='used');if(!point)return false
 workbench.busy=true
 try{await wait();sandboxRestore.cleanupWrites++;sandboxRestore.phase='done';sandboxRestore.notice='';sandbox.message='所选恢复点已清理，历史保留。没有再次恢复或重启，其他恢复点保持原状。';return true}finally{workbench.busy=false}
}

// Three bounded failure fixtures; they never simulate successful recovery by polling.
export function seedSandboxCommit(phase:Exclude<SandboxCommitPhase,'none'>){
 const f=sandboxVolume();if(!f)return
 for(let i=1;i<7;i++)sandbox.points.push({id:188+i,volume:f.volume.id,name:['回写前网络设置','回写前软件设置','调整服务前','安装软件前','修改系统前','上一次核对'][i-1],at:'2026/12/02 07:0'+i,baseline:1,state:'available'})
 Object.assign(sandboxCommitReview,{phase,task:'DEMO-COMMIT-188',queries:0,submissions:0,reboots:0,notice:''})
 sandbox.state='stopped';f.volume.mountPreview=undefined;f.volume.attached=false;f.volume.filesystem!.sandbox='stopped'
 if(phase==='cleanup'){sandbox.baseline++;sandbox.message='基础系统内容已写入并核实，原沙箱清理未完成。旧恢复点保留查看，不能恢复新的基础系统。'}
 else sandbox.message=phase==='unknown'?'尚未确认回写请求是否受理。保留原提交标识，只查询原任务。':'基础系统写入中断，可能已部分变化。原沙箱卷、恢复点与原任务保留，请先核对现场。'
 syncPointCount(f.volume)
}
export function querySandboxCommit(){sandboxCommitReview.queries++;sandboxCommitReview.notice=sandboxCommitReview.phase==='cleanup'?'已查询原任务：基础写入已核实，沙箱清理仍未完成。没有再次回写、清理或重启。':'已查询原回写任务，结果仍待核实。没有重新提交、清理或重启。'}
