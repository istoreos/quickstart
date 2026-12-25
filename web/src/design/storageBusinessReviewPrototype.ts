// DESIGN ONLY: current business boundaries, synthetic identities, memory state.
import {reactive} from 'vue'
import {workbench,nextId} from './storageWorkbenchPrototype'
import {care} from './storageCarePrototype'
export type ReviewPoint={id:string;source:string;name:string;state:'available'|'unknown'|'used'|'deleted'}
export type ReviewBackup={id:string;source:string;point:string;roots:string;repository:string;restored:boolean;state?:'running'|'cancel-requested'|'cancelled'|'completed'|'failed';task?:string}
export type ReviewImage={id:string;name:string;carrier:string;path?:string;mib:number;own:boolean;attached:boolean;busy:boolean;missing:boolean;device:string;purpose:string;readOnly:boolean;auto:boolean;sparse:boolean;allocatedMiB?:number;bootReference?:boolean}
export type ReviewHandoff={state:'active'|'new'|'interrupted'|'invalid';task:string;original:string;target:string;completed:string[]}
const handoff=():ReviewHandoff=>({state:'active',task:'',original:'/mnt/old-data',target:'',completed:[]})
export const business=reactive({pending:{} as Record<string,string>,pendingPrevious:{} as Record<string,string>,handoffs:{docker:handoff(),host:handoff()},restores:[] as {id:string;source:string;path:string;state:string;task?:string}[],points:[] as ReviewPoint[],backups:[] as ReviewBackup[],images:[] as ReviewImage[],dockerPath:'/mnt/photos/docker',hostPhase:'management' as 'management'|'pool'|'active',hostManagement:'/mnt/photos/lighthost'})
let seeded=''
export function seedBusinessReview(key:string,force=false){
 if(key===seeded&&!force)return;seeded=key
 const system=workbench.drives.flatMap(d=>d.parts).find(p=>p.id==='sda3');if(system)system.fs='EXT4'
 business.points=workbench.pools.filter(p=>p.owner==='系统').flatMap(p=>p.volumes.flatMap(v=>Array.from({length:v.snapshots},(_,i)=>({id:'demo-point-'+v.id+'-'+i,source:v.id,name:'手动恢复点 '+(i+1),state:'available' as const}))))
 if(workbench.pools.some(p=>p.owner==='LightHost'))business.points.push({id:'demo-host-point',source:'demo-host-ext4',name:'Ubuntu 主机恢复点',state:'available'},{id:'demo-host-multi-point',source:'demo-host-multi',name:'双盘主机恢复点',state:'available'})
 business.pending={};business.pendingPrevious={};business.backups=[];business.restores=[];business.handoffs={docker:handoff(),host:handoff()};business.dockerPath='/mnt/photos/docker';business.hostPhase=workbench.pools.some(p=>p.owner==='LightHost')?'active':'management';business.hostManagement='/mnt/photos/lighthost'
 business.images=[{id:'demo-image-1',name:'文件测试盘',carrier:'sdb1',mib:512,own:true,attached:true,busy:true,missing:false,device:'loop100',purpose:'test',readOnly:false,auto:true,sparse:true},{id:'demo-image-2',name:'空白测试盘',carrier:'sdb1',mib:128,own:true,attached:false,busy:false,missing:false,device:'',purpose:'test',readOnly:false,auto:false,sparse:true},{id:'demo-image-3',name:'导入的 raw 镜像',carrier:'sdb1',mib:256,own:false,attached:false,busy:false,missing:false,device:'',purpose:'data',readOnly:true,auto:false,sparse:false}]
 const carrier=workbench.drives.filter(d=>d.connected&&d.identityReliable!==false).flatMap(d=>d.parts).find(p=>p.kind==='files'&&p.mount&&!p.protected)
 if(carrier)for(const [i,image] of business.images.entries()){image.carrier=carrier.id;image.allocatedMiB=[128,16,256][i]}else business.images=[]
 if(carrier&&!workbench.loopDrives.length)workbench.loopDrives.push({id:'loop100',model:'文件虚拟磁盘',serial:'DEMO-BUSINESS-100',size:.5,temperature:null,connected:true,loop:true,parts:[{id:'loop100',name:'已挂载测试文件',start:0,size:.5,kind:'files',fs:'EXT4',used:.1,mount:'/mnt/demo-loop-file',consumers:['文件挂载']} ]})
}
export function seedBusinessCase(sample:string){
 if(['host-setup','host-no-directory'].includes(sample)){business.hostPhase='management';business.handoffs.host.state='new';if(sample==='host-no-directory')for(const d of workbench.drives)for(const p of d.parts)if(p.kind==='files'&&p.mount)p.readOnly=true}
 const kind=sample.startsWith('host-')?'host':'docker'
 if(sample.endsWith('-interrupted')||sample.endsWith('-invalid')){const h=business.handoffs[kind];h.state=sample.endsWith('-invalid')?'invalid':'interrupted';h.target=kind==='docker'?'/mnt/photos/docker-new':'/mnt/photos/lighthost';h.completed=['核对身份','停止应用','复制并校验'];h.task=recordBusinessTask(kind==='docker'?'Docker 存储迁移':'LightHost 存储交接',h.target,['核对身份','复制并校验','切换与启动'],'failed',()=>{});const t=care.tasks.find(t=>String(t.id)===h.task)!;t.stages[1].state='完成';t.stages[2].state='未执行';t.state='部分完成';t.next=h.state==='invalid'?'外部配置已变化，旧登记失效；保留数据，不自动覆盖或补签。':'保留原任务与已完成阶段，重新核对后继续。'}
 if(sample==='loop-reference'&&business.images[1])business.images[1].bootReference=true
 if(sample==='backup-running'){const source=business.points[0]?.source||'docker',id=recordBusinessTask('备份所选目录',source,['取得只读视图','复制所选目录','校验仓库'],'unknown',()=>{}),t=care.tasks[0];t.state='执行中';t.stages[1].state='执行中';t.stages[2].state='等待';business.backups.push({id:'demo-backup-running',source,point:business.points[0]?.id||'',roots:'data',repository:'/mnt/photos/backup-repository',restored:false,state:'running',task:id})}
 if(sample==='offline-records')business.points.push({id:'demo-offline-point',source:'offline-volume',name:'离线卷手动恢复点',state:'unknown'})
 if(sample==='maintenance-unknown'){const id=recordBusinessTask('SMART 短测试','sdb',['提交自检','读取设备结果'],'unknown',()=>{});care.tasks.find(t=>String(t.id)===id)!.next='设备结果未知，核对后可结束跟踪，不能改判测试通过。'}
}
// Query only: no write command is repeated and no success is invented.
export function queryBusinessSubmission(kind:string,receipt:string){
 const id=business.pending[kind];if(!id)return '没有待核实的原提交。'
 if(receipt!=='not-accepted')return '原提交仍待核实，已完成事实和记录保留；暂不能再次执行。'
 const task=care.tasks.find(t=>String(t.id)===id);if(task){task.state=business.pendingPrevious[kind]||'未受理';task.next=business.pendingPrevious[kind]?'本次继续请求已确认未受理；原任务及已完成阶段保留，重新核对后再继续。':'已核实原提交未受理；可以重新规划，不复用旧方案。'}
 delete business.pendingPrevious[kind]
 delete business.pending[kind];return '已确认原提交未受理，可返回重新规划。'
}
export function syncReviewPointCount(source:string){for(const pool of workbench.pools)for(const v of pool.volumes)if(v.id===source)v.snapshots=business.points.filter(p=>p.source===source&&!['used','deleted'].includes(p.state)).length}
export function reconcileReviewPointCount(source:string){
 const volume=workbench.pools.flatMap(pool=>pool.volumes).find(v=>v.id===source)
 if(!volume?.snapshots||business.points.some(point=>point.source===source))return
 for(let i=0;i<volume.snapshots;i++)business.points.push({id:'demo-point-'+source+'-'+i,source,name:'手动恢复点 '+(i+1),state:'available'})
}
export function recordBusinessTask(title:string,target:string,steps:string[],outcome:string,apply:()=>void){
 const success=outcome==='success';if(success)apply()
 const task={id:nextId(),title,target,state:success?'完成':outcome==='unknown'?'结果待核实':'失败',started:new Date().toLocaleString('zh-CN'),next:success?'内存演示已完成；真实结果必须由所属模块读取核实。':outcome==='unknown'?'保留本次提交标识，查询原任务；不重新提交、不自动重放。':'保留已知结果和原始记录；重新核对后处理，不承诺自动回滚。',stages:steps.map((name,i)=>({name,state:success?'完成':i===0?'完成':i===1?outcome==='unknown'?'待核实':'失败':'未执行',detail:'交互演示阶段，不执行真实命令'}))}
 care.tasks.unshift(task);return String(task.id)
}
