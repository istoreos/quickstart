<template>
 <section data-storage-recovery :class="{'volume-recovery-management':volumeMode}">
  <header v-if="!volumeMode" class="storage-heading"><h3>恢复点与备份</h3><button :disabled="loading" @click="refresh">{{ loading?'读取中…':'重新读取恢复点与备份' }}</button></header>
  <div v-if="volumeMode&&resource" class="volume-recovery-intro"><small>应用存储 · {{resource.name}}</small><h3>{{volumeTitle||resource.name}}</h3><p>覆盖此卷内的 EXT4；其他卷和外部挂载不包含。</p><div class="volume-recovery-count"><div><strong>{{status?availablePoints:'—'}}</strong><small>个恢复点</small></div><p><strong>{{status?(availablePoints?'已有可管理的恢复点':'尚无恢复点'):'正在读取恢复点'}}</strong><span>{{availablePoints?'可继续查看、使用或备份其中的目录。':'可在条件就绪后创建恢复点。'}}</span></p></div><button class="volume-recovery-create" :disabled="!primarySource||!sourceReady(primarySource,'create')" @click="primarySource&&openPoint(primarySource,'create',undefined,$event)">创建恢复点</button><p class="volume-recovery-create-reason" :class="{blocked:!!createReason}">{{createReason||'冻结文件系统后创建；不承诺数据库静默。'}}</p></div>
  <p v-if="error" role="alert">{{ error }}</p><p v-if="status?.partial" role="status">{{ status.reason || '所属模块部分信息尚未读取，已有记录保留。' }}</p>
  <label v-if="resourceSources.length>1" class="storage-field">选择所属对象<select v-model="sourceFilter" aria-label="恢复点所属对象"><option v-for="source in resourceSources" :key="source.id" :value="source.id">{{source.name||source.id}} · {{ownerLabel(source.owner)}}</option><option value="all">汇总查看所有所属对象</option></select></label>
  <details v-if="!volumeMode"><summary>了解恢复点、文件备份与保留范围</summary><p>普通直连 EXT4 不提供 LVM 恢复点。恢复点依赖原存储；文件备份和独立恢复另行核对。</p><p>{{status?.retention}}</p></details>
  <p v-if="resource&&!recoveryScopeResource(resource,resources)" role="status">此对象不提供受管理的 LVM 恢复点。普通 EXT4 文件存储不能在此创建恢复点。</p>
  <p v-else-if="status && !scopedSources.length">尚未取得可管理的所属模块卷或主机。先完成存储交接，再核对恢复点能力。</p>
  <article v-for="source in (volumeMode?scopedSources.filter(s=>pointsFor(s).some(p=>p.state==='available')):scopedSources).slice(0,sourceLimit)" :data-recovery-source-id="source.id" :key="source.owner+source.id" class="storage-resource-card">
   <h4 v-if="!volumeMode">{{ source.name || '未命名资源' }} · {{ ownerLabel(source.owner) }}</h4><p v-if="!volumeMode">一致性方式：{{ consistencyLabel(source.consistency) }}；不承诺数据库静默和外部卷一致性。</p>
   <details v-if="!volumeMode"><summary>覆盖范围与排除内容</summary><p v-for="scope in source.coverage" :key="scope">包含：{{ scope }}</p><p v-for="excluded in source.exclusions" :key="excluded">排除：{{ excluded }}</p></details><p v-if="source.reason&&!volumeMode" role="status">{{ reasonText(source.reason) }}</p>
   <p v-for="(reason, blocked) in volumeMode?{}:source.blockedActions" :key="blocked" role="status">{{ actionLabel(String(blocked)) }}：{{ reasonText(reason) }}</p>
   <button v-if="!volumeMode" :disabled="!sourceReady(source,'create')" @click="openPoint(source,'create',undefined,$event)">创建恢复点</button>
   <article v-for="point in (volumeMode?pointsFor(source).filter(p=>p.state==='available'):pointsFor(source)).slice(0,pointLimits[source.id]||5)" :key="point.id" :data-recovery-point-id="point.id" class="point-record"><strong>{{ point.name }}</strong><p>{{ pointState(point.state) }} · {{ localTime(point.createdAt) }} · {{ scopeLabel(point.scope) }}</p><p v-if="point.reason">{{ reasonText(point.reason) }}</p><details v-if="point.space"><summary>空间采样</summary><p>{{ point.space.state==='fresh'?'操作前后池数据持块':'池空间采样尚未完整核实' }}：{{ point.space.before.dataUsedBlocks || '未知' }} → {{ point.space.after?.dataUsedBlocks || '未知' }}；{{ point.space.after?.sampledAt || point.space.before.sampledAt }}。池仍可能被其他应用写入，差值不能视为此恢复点的独占容量。</p></details>
    <button :disabled="!pointReady(source,point)" @click="openPoint(source,'restore',point,$event)">使用恢复点</button><details class="storage-point-more"><summary>更多操作</summary><button v-if="source.owner==='lighthost'" :disabled="!pointReady(source,point,'clone')" @click="openPoint(source,'clone',point,$event)">克隆为独立主机</button><button :disabled="!pointReady(source,point,'delete')" @click="openPoint(source,'delete',point,$event)">删除恢复点</button>
    <button v-if="source.owner==='system'&&['unknown','unverified','failed'].includes(point.state)" :disabled="!pointReady(source,point,'inspect')" @click="openPoint(source,'inspect',point,$event)">核对原恢复点</button>
    <button :disabled="!pointReady(source,point,'backup')||!backups?.available||!['system_container','system_ext4','virtual_machine'].includes(source.kind)||!!guestBackupReason(source,point,backups)" @click="openBackup(source,point,$event)">备份所选目录</button></details><p v-if="guestBackupReason(source,point,backups)" role="status">{{ guestBackupReason(source,point,backups) }}</p><p v-if="source.kind==='virtual_machine'">先识别单盘 Linux EXT4，再备份所选目录；NTFS、加密、来宾 LVM/RAID 和多数据文件系统暂不支持。</p>
   </article>
   <button v-if="pointsFor(source).length>(pointLimits[source.id]||5)" @click="pointLimits[source.id]=(pointLimits[source.id]||5)+5">显示更多恢复点</button>
  </article>
  <details v-if="volumeMode" class="volume-recovery-history"><summary>历史与覆盖范围</summary><p>{{status?.retention||'恢复点依赖原存储，不能替代独立备份。'}}</p><article v-for="source in scopedSources" :key="source.owner+source.id"><strong>{{source.name||source.id}}</strong><p>一致性方式：{{consistencyLabel(source.consistency)}}</p><p v-for="scope in source.coverage" :key="scope">包含：{{scope}}</p><p v-for="excluded in source.exclusions" :key="excluded">不包含：{{excluded}}</p><p v-for="point in pointsFor(source).filter(p=>p.state!=='available')" :key="point.id">{{point.name}} · {{pointState(point.state)}} · {{localTime(point.createdAt)}}</p></article><p v-if="backups&&!backups.available">{{backups.reason}}</p><p>{{backups?.coverage}}</p><button :disabled="loading" @click="refresh">{{loading?'读取中…':'重新读取恢复点与备份'}}</button></details>
  <details v-if="orphanPoints.length" class="storage-secondary-records"><summary>所属资源未发现的恢复点（{{ orphanPoints.length }}）</summary><article v-for="point in orphanPoints" :key="point.id" :data-recovery-point-id="point.id"><strong>{{ point.name }}</strong><p>{{ pointState(point.state) }} · {{ localTime(point.createdAt) }}</p><p>所属资源未核实，保留原记录，不执行修改。</p><details><summary>原始记录</summary><p>{{ point.id }} · {{ point.sourceId }} · {{ point.owner }} · {{ point.reason }}</p></details></article></details>
  <button v-if="scopedSources.length>sourceLimit" @click="sourceLimit+=5">显示更多所属资源</button>
  <p v-if="!volumeMode&&backups && !backups?.available" role="status">{{ backups.reason }}</p><p v-if="!volumeMode">{{ backups?.coverage }}</p>
  <details class="storage-secondary-records"><summary>目录备份记录（{{ scopedJobs.length }}）</summary>
  <article v-for="job in scopedJobs.slice(0,jobLimit)" :key="job.id" class="storage-resource-card"><h4>{{ job.parameters.source.name }} · 目录备份</h4><p>{{ phase(job.state) }} · {{ localTime(job.updatedAt) }}</p><p>包含目录：{{ job.parameters.roots.join('、') }}</p><p>仓库：{{ job.parameters.repository.path }} · {{ job.result.repositoryVerified?'仓库数据校验通过':'仓库校验尚未通过' }}</p><p v-if="job.error" role="status">{{ reasonText(job.error) }}</p><router-link :to="{path:'/storage',query:{tab:'jobs',task:job.id}}">查看原任务</router-link><button :disabled="!canManage||!backups?.available||busy||!!pending||job.state!=='succeeded'" @click="openRestore(job,$event)">恢复到独立位置并校验</button><button v-if="['preparing','running'].includes(job.state)" :disabled="!canManage||busy" @click="cancelJob(job.id)">请求取消备份</button></article>
  <button v-if="scopedJobs.length>jobLimit" @click="jobLimit+=10">显示更早备份记录</button></details>
  <details class="storage-secondary-records"><summary>独立恢复记录（{{ scopedRestores.length }}）</summary>
  <article v-for="job in scopedRestores.slice(0,restoreLimit)" :key="job.id" class="point-record"><h4>独立恢复 · {{ phase(job.state) }}</h4><p>{{ job.destination.path }} · {{ localTime(job.updatedAt) }}</p><p v-if="job.proof">文件读回校验通过：{{ job.proof.files }} 文件、{{ job.proof.directories }} 目录；应用运行尚需在所属模块验证。</p><p v-if="job.error" role="status">{{ reasonText(job.error) }}</p><router-link :to="{path:'/storage',query:{tab:'jobs',task:job.id}}">查看恢复任务</router-link></article>
  <button v-if="scopedRestores.length>restoreLimit" @click="restoreLimit+=10">显示更早恢复记录</button></details>
  <p v-if="!canManage">当前会话仅可查看，操作需存储管理权限。</p>
  <StoragePendingSubmission v-if="pending" :submission-key="pending" @found="found" @cancelled="clearPending" />
  <p v-if="task">请求已接收，<router-link :to="{path:'/storage',query:{tab:'jobs',task}}">查看分阶段任务结果</router-link>；接收不代表已完成。</p>
  <Teleport to="body"><div v-if="opened" class="storage-workbench storage-shade recovery-shade" @click.self="close" @keydown="onKey"><aside ref="dialog" class="storage-drawer" role="dialog" aria-modal="true" aria-labelledby="storage-recovery-title" tabindex="-1"><header><h2 id="storage-recovery-title">{{ title }}</h2><button aria-label="关闭恢复点与备份操作" @click="close">×</button></header><div class="storage-drawer-body">
   <p v-if="error" role="alert">{{ error }}</p><p v-if="selectedSource">{{ ownerLabel(selectedSource.owner) }} · {{ selectedSource.name }}</p><p v-if="selectedPoint">恢复点：{{ selectedPoint.name }} · {{ localTime(selectedPoint.createdAt) }}</p>
   <template v-if="!review">
    <label v-if="kind==='point'&&['create','clone'].includes(action)">名称 <input v-model="name" maxlength="80"></label>
    <template v-if="kind==='point'&&action==='create'"><p>保存当前状态，之后可用来恢复。</p><details><summary>覆盖范围</summary><p v-for="scope in selectedSource?.coverage||[]" :key="scope">包含：{{ scope }}</p><p v-for="scope in selectedSource?.exclusions||[]" :key="scope">不包含：{{ scope }}</p><p>恢复点依赖原存储，不能代替独立备份。</p></details></template>
    <template v-if="kind!=='point'">
     <p>请选择已挂载 EXT4 中由管理员管理的独立目录；不得与应用数据目录、其他已选目录互相包含。初始化仓库和恢复目标需为空。</p>
     <fieldset v-for="field in directoryFields" :key="field.key"><legend>{{ field.label }}</legend><label>所在文件系统 <select v-model="directories[field.key].resourceId"><option value="">请选择</option><option v-for="filesystem in filesystems" :key="filesystem.id" :value="filesystem.id">{{ filesystem.currentPath }} · {{ filesystem.mounts[0] }}</option></select></label><label>目录路径 <input v-model="directories[field.key].path" placeholder="/mnt/…" autocomplete="off"></label></fieldset>
    </template>
    <template v-if="kind==='backup'"><label>恢复点内的相对目录，每行一个 <textarea v-model="roots" rows="4" placeholder="data"></textarea></label><label><input v-model="initialize" type="checkbox">在所选空目录新建备份仓库</label><p>{{ backups?.coverage }}</p></template>
    <p v-if="kind==='point'&&action==='restore'">{{ selectedSource?.owner==='system'?'恢复要求先从所属模块停止应用并卸载此卷，替换卷内当前数据并消耗此恢复点。':'恢复将停止主机并替换覆盖范围内的数据与配置。' }}此后的修改会丢失。请先完成独立备份。</p>
    <p v-if="kind==='point'&&action==='delete'">删除不可撤销。实际回收空间受其他数据块引用影响，不能按恢复点逻辑容量承诺。</p>
    <button :class="{'storage-primary-link recovery-create-submit':kind==='point'&&action==='create'}" :disabled="busy||!canManage||!!pending||kind==='point'&&action==='create'&&!name.trim()" @click="kind==='point'&&action==='create'?createPoint():prepare()">{{kind==='point'&&action==='create'?busy?'正在创建…':'创建恢复点':'核对范围与执行计划'}}</button>
   </template>
   <template v-else><p>{{ review.impact }}</p><p>{{ review.coverage }}</p><p>{{ review.retention }}</p><p v-for="scope in selectedSource?.coverage||[]" :key="scope">包含：{{ scope }}</p><p v-for="scope in selectedSource?.exclusions||[]" :key="scope">排除：{{ scope }}</p><p v-if="kind==='backup'">所选目录：{{ roots.split('\n').filter(Boolean).join('、') }}</p><dl v-if="kind!=='point'"><template v-for="field in directoryFields" :key="field.key"><dt>{{ field.label }}</dt><dd>{{ directories[field.key].path }}</dd></template></dl><label>输入“{{ review.confirmation }}” <input v-model="confirmation" autocomplete="off"></label><label><input v-model="acknowledged" type="checkbox">已核对覆盖、停机、保留与失败影响</label><button :disabled="busy||!canManage||!acknowledged||confirmation!==review.confirmation||!!pending" @click="apply">确认执行</button><button :disabled="busy||!!pending" @click="review=undefined">返回修改</button></template>
  </div><footer><button @click="close">关闭并返回</button></footer></aside></div></Teleport>
 </section>
</template>
<script setup lang="ts">
import{storageRandomID}from'./randomID'
import {computed,nextTick,onBeforeUnmount,onMounted,reactive,ref,watch} from 'vue'
import {sourceInResource,recoveryScopeResource,localTime,reasonText} from './presentation'
import type {StorageResource} from './types'
import {decodeBackups,guestBackupReason,decodeRecovery,decodeRecoveryReview,mergeRecovery,recoveryRequest} from './recoveryClient'
import type {BackupJob,BackupStatus,RecoveryKind,RecoveryPoint,RecoveryReview,RecoverySource,RecoveryStatus} from './recoveryClient'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
const props=defineProps<{resources:StorageResource[];canManage:boolean;resource?:StorageResource;volumeMode?:boolean;volumeTitle?:string}>(),emit=defineEmits<{modal:[open:boolean];settled:[]}>()
const status=ref<RecoveryStatus>(),backups=ref<BackupStatus>(),review=ref<RecoveryReview>(),error=ref(''),loading=ref(false),busy=ref(false),opened=ref(false),dialog=ref<HTMLElement>()
const kind=ref<RecoveryKind>('point'),action=ref('create'),name=ref(''),selectedSource=ref<RecoverySource>(),selectedPoint=ref<RecoveryPoint>(),selectedBackup=ref<BackupJob>(),roots=ref('data'),initialize=ref(true),confirmation=ref(''),acknowledged=ref(false)
const pendingName='quickstart.recovery.pending',pending=ref(sessionStorage.getItem(pendingName)||''),task=ref(''),directories=reactive({workspace:{resourceId:'',path:''},repository:{resourceId:'',path:''},destination:{resourceId:'',path:''}})
const sourceLimit=ref(5),jobLimit=ref(10),restoreLimit=ref(10),pointLimits=reactive<Record<string,number>>({})
const sourceFilter=ref('')
const inResource=(source:RecoverySource)=>!props.resource||sourceInResource(source,props.resource,props.resources)
const resourceSources=computed(()=>status.value?.sources.filter(inResource)||[])
watch(resourceSources,sources=>{if(sourceFilter.value!=='all'&&!sources.some(s=>s.id===sourceFilter.value))sourceFilter.value=sources[0]?.id||''})
const matches=(source:RecoverySource)=>inResource(source)&&(sourceFilter.value==='all'||source.id===sourceFilter.value)
const scopedSources=computed(()=>resourceSources.value.filter(matches))
const primarySource=computed(()=>scopedSources.value[0])
const availablePoints=computed(()=>scopedSources.value.reduce((sum,source)=>sum+pointsFor(source).filter(point=>point.state==='available').length,0))
function createBlockReason(value:string){
 if(value.startsWith('RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE:'))return '当前系统缺少卷快照能力，暂不能创建恢复点。'
 if(value.startsWith('RECOVERY_SNAPSHOT_TARGET_UNKNOWN:'))return '卷快照能力尚未核实，暂不能创建恢复点。'
 return reasonText(value)
}
const createReason=computed(()=>!primarySource.value?'所属卷的恢复点来源尚未核实。':primarySource.value.reason?createBlockReason(primarySource.value.reason):primarySource.value.blockedActions?.create?createBlockReason(primarySource.value.blockedActions.create):!props.canManage?'当前会话仅可查看，操作需存储管理权限。':'')
const orphanPoints=computed(()=>props.resource?[]:status.value?.points.filter(p=>!status.value?.sources.some(s=>s.owner===p.owner&&s.id===p.sourceId))||[])
const scopedJobs=computed(()=>backups.value?.state.jobs.filter(j=>matches(j.parameters.source)).slice().reverse()||[])
const scopedRestores=computed(()=>backups.value?.state.restores.filter(r=>!props.resource||scopedJobs.value.some(j=>j.id===r.backupId)).slice().reverse()||[])
const filesystems=computed(()=>props.resources.filter(r=>r.kind==='filesystem'&&r.filesystem==='ext4'&&r.readState==='fresh'&&r.identity.reliable&&!r.protected&&!r.readOnly&&r.mounts.length))
type DirectoryKey=keyof typeof directories
const directoryFields=computed<{key:DirectoryKey;label:string}[]>(()=>kind.value==='restore'?[{key:'destination',label:'独立恢复目录'}]:[{key:'workspace',label:'临时工作目录'},{key:'repository',label:'备份仓库目录'}])
const title=computed(()=>kind.value==='backup'?'备份所选目录':kind.value==='restore'?'独立恢复与文件校验':({create:'创建恢复点',restore:'使用恢复点',clone:'克隆主机',delete:'删除恢复点',inspect:'核对原恢复点'} as Record<string,string>)[action.value])
const aborter=new AbortController();let disposed=false,generation=0,overflow='',returnFocus:HTMLElement|undefined
const request=(path:string,body?:unknown)=>recoveryRequest(path,body,aborter.signal)
const pointsFor=(source:RecoverySource)=>status.value?.points.filter(p=>p.owner===source.owner&&p.sourceId===source.id)||[]
function sourceReady(source:RecoverySource,action:string){return props.canManage&&!busy.value&&!pending.value&&!source.reason&&!source.blockedActions?.[action]}
function pointReady(source:RecoverySource,point:RecoveryPoint,action='restore'){
 if(!sourceReady(source,action))return false
 if(action==='backup'&&source.kind==='virtual_machine'&&point.scope==='complete_collection')return !point.reason&&point.state==='available'&&point.managedDiskCount===0
 if(source.owner==='system'&&action==='inspect')return ['unknown','unverified','failed'].includes(point.state)
 if(source.owner==='system'&&action==='delete'&&['unverified','failed'].includes(point.state))return true
 return !point.reason&&point.state==='available'&&['legacy_root_config','offline_ext4','filesystem_ext4'].includes(point.scope)
}
const actionLabel=(action:string)=>({create:'创建恢复点',restore:'使用恢复点',clone:'克隆主机',delete:'删除恢复点',backup:'目录备份',inspect:'核对原恢复点'} as Record<string,string>)[action]||action
const consistencyLabel=(value:string)=>({stopped:'停止主机后创建',offline:'离线文件系统',filesystem:'LVM 冻结文件系统后创建',unknown:'尚未核实'} as Record<string,string>)[value]||'尚未核实'

const ownerLabel=(owner:string)=>owner==='lighthost'?'LightHost / Incus':'系统应用存储'
const pointState=(state:string)=>({available:'可用',error:'创建失败',unknown:'状态待核实',creating:'创建中',preparing:'准备中',failed:'失败，保留原记录',unverified:'一致性未核实',used:'已用于恢复，此点已消耗',deleted:'已删除'} as Record<string,string>)[state]||'待核实'
const scopeLabel=(scope:string)=>({legacy_root_config:'主机根卷与配置',offline_ext4:'离线 EXT4 卷',filesystem_ext4:'文件系统一致性 EXT4 卷',complete_collection:'主机与所属受管卷集合'} as Record<string,string>)[scope]||'覆盖范围尚未接入，请到所属模块核对'
const phase=(state:string)=>({preparing:'准备中',queued:'等待执行',running:'执行中',succeeded:'已完成',failed:'失败，保留原记录',cancelled:'已取消，保留已完成结果',interrupted:'结果待核实',unknown:'结果待核实，请查询原任务'} as Record<string,string>)[state]||'待核实'
async function refresh(){if(loading.value)return;loading.value=true;error.value='';const values=await Promise.allSettled([request('recovery/'),request('backups/')]);if(disposed)return;for(const [i,result]of values.entries()){try{if(result.status==='rejected')throw result.reason;if(i===0)status.value=mergeRecovery(status.value,decodeRecovery(result.value));else backups.value=decodeBackups(result.value)}catch(e){error.value+=(error.value?'；':'')+String(e)}}loading.value=false}
async function open(event:Event){returnFocus=event.currentTarget as HTMLElement;overflow=document.body.style.overflow;document.body.style.overflow='hidden';generation++;opened.value=true;review.value=undefined;error.value='';confirmation.value='';acknowledged.value=false;emit('modal',true);await nextTick(()=>dialog.value?.focus())}
function openPoint(source:RecoverySource,nextAction:string,point:RecoveryPoint|undefined,event:Event){kind.value='point';action.value=nextAction;selectedSource.value=source;selectedPoint.value=point;name.value=nextAction==='clone'?'恢复点克隆':'手动恢复点';void open(event)}
function openBackup(source:RecoverySource,point:RecoveryPoint,event:Event){kind.value='backup';selectedSource.value=source;selectedPoint.value=point;void open(event)}
function openRestore(job:BackupJob,event:Event){kind.value='restore';selectedBackup.value=job;selectedSource.value=job.parameters.source;selectedPoint.value=job.parameters.point;void open(event)}
function close(){if(!opened.value)return;generation++;opened.value=false;review.value=undefined;document.body.style.overflow=overflow;emit('modal',false);void nextTick(()=>returnFocus?.focus())}
async function prepare(){if(!props.canManage||busy.value||pending.value)return;busy.value=true;error.value='';const version=generation;try{let path:string,body:unknown;if(kind.value==='point'){path='recovery/plans/';body={owner:selectedSource.value?.owner,sourceId:selectedSource.value?.id,pointId:selectedPoint.value?.id,action:action.value,name:['create','clone'].includes(action.value)?name.value:''}}else if(kind.value==='backup'){path='backups/plans/';body={owner:selectedSource.value?.owner,sourceId:selectedSource.value?.id,pointId:selectedPoint.value?.id,roots:roots.value.split('\n').map(v=>v.trim()).filter(Boolean),workspace:directories.workspace,repository:directories.repository,initialize:initialize.value}}else{path='backups/restore/plans/';body={backupId:selectedBackup.value?.id,destination:directories.destination}}const value=decodeRecoveryReview(await request(path,body));if(!disposed&&version===generation)review.value=value}catch(e){if(!disposed&&version===generation)error.value=String(e)}finally{if(!disposed)busy.value=false}}
async function createPoint(){
 const source=selectedSource.value
 if(kind.value!=='point'||action.value!=='create'||!source||!sourceReady(source,'create')||!name.value.trim())return
 busy.value=true;error.value=''
 const version=generation
 try{
  const value=decodeRecoveryReview(await request('recovery/plans/',{owner:source.owner,sourceId:source.id,action:'create',name:name.value.trim()}))
  if(disposed||version!==generation)return
  await submitSigned(value,value.confirmation,true)
 }catch(e){if(!disposed&&version===generation)error.value=String(e)}finally{if(!disposed)busy.value=false}
}
function clearPending(){pending.value='';sessionStorage.removeItem(pendingName)}
function found(id:string){task.value=id;clearPending();close();emit('settled');void refresh()}
async function submitSigned(value:RecoveryReview,confirmed:string,ack:boolean){const key=storageRandomID();sessionStorage.setItem(pendingName,key);pending.value=key;const path=kind.value==='point'?'recovery/apply/':kind.value==='backup'?'backups/apply/':'backups/restore/apply/';const result=await request(path,{plan:value.plan,idempotencyKey:key,confirmation:confirmed,acknowledged:ack});if(!result||typeof result!=='object'||!('id'in result)||typeof result.id!=='string'||!/^[a-f0-9]{64}$/.test(result.id))throw Error('未取得任务标识，请查询原提交');if(!disposed)found(result.id)}
async function apply(){if(!review.value||busy.value||!props.canManage||pending.value||!acknowledged.value||confirmation.value!==review.value.confirmation)return;busy.value=true;error.value='';try{await submitSigned(review.value,confirmation.value,acknowledged.value)}catch(e){if(!disposed)error.value=String(e)}finally{if(!disposed)busy.value=false}}
async function cancelJob(id:string){if(!props.canManage||busy.value)return;busy.value=true;error.value='';try{await request('backups/cancel/',{id});error.value='取消请求已提交，完成结果请查询原任务；已有备份版本保留。'}catch(e){if(!disposed)error.value=String(e)}finally{if(!disposed)busy.value=false}}
function onKey(event:KeyboardEvent){if(event.key==='Escape'){event.preventDefault();close()}else if(event.key==='Tab'){const items=Array.from(dialog.value?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled),a[href]')||[]),first=items[0],last=items[items.length-1];if(event.shiftKey&&(document.activeElement===first||document.activeElement===dialog.value)){event.preventDefault();last?.focus()}else if(!event.shiftKey&&document.activeElement===last){event.preventDefault();first?.focus()}}}
onMounted(()=>void refresh());onBeforeUnmount(()=>{disposed=true;aborter.abort();if(opened.value)document.body.style.overflow=overflow;emit('modal',false)})
</script>
<style scoped>
section{margin:1.2rem 0;overflow-wrap:anywhere}.point-record{border:1px solid var(--line-color,#9996);padding:.7rem;margin:.7rem 0}.recovery-shade{z-index:1100;padding:0;max-width:none;margin:0}label{display:flex;gap:.5rem;flex-wrap:wrap;margin:.8rem 0}input,select,textarea{max-width:100%;padding:.4rem}textarea{width:100%}fieldset{min-width:0;margin:1rem 0;padding:.8rem}button{margin:.3rem}h4{margin:.5rem 0}
.recovery-create-submit{display:block;width:100%;margin:1rem 0 0;text-align:center;white-space:normal}
.volume-recovery-management{margin:0;color:var(--storage-text);font-size:12px}
.volume-recovery-intro>small{display:block;color:var(--storage-muted);font-size:11px;line-height:1.6;overflow-wrap:anywhere}
.volume-recovery-intro>h3{margin:3px 0 20px;font-size:22px;line-height:1.35}
.volume-recovery-intro>p:first-of-type{margin:0 0 22px;color:var(--storage-muted);font-size:11px;line-height:1.65}
.volume-recovery-count{display:grid;grid-template-columns:auto minmax(0,1fr);align-items:center;gap:17px;padding:17px 18px;border:1px solid var(--storage-line);border-radius:8px;background:var(--storage-soft,#f5f7fa)}
.volume-recovery-count>div{display:grid;justify-items:center;min-width:54px}.volume-recovery-count>div strong{font-size:27px;font-weight:600;line-height:1.1}.volume-recovery-count>div small{margin-top:3px;font-size:10px}.volume-recovery-count>p{display:grid;gap:5px;margin:0;line-height:1.55}.volume-recovery-count>p strong{font-size:13px;font-weight:600}.volume-recovery-count>p span{color:var(--storage-muted);font-size:11px}
.volume-recovery-create{display:block;width:100%;min-height:44px;margin:18px 0 0;border:0;border-radius:7px;background:var(--storage-accent);color:#fff;font-weight:600}.volume-recovery-create:disabled{opacity:.48;cursor:not-allowed}
.volume-recovery-create-reason{margin:8px 0 18px;color:var(--storage-muted);font-size:11px;line-height:1.6}.volume-recovery-create-reason.blocked{color:#97621a}
.volume-recovery-management>.storage-resource-card{display:block;width:100%;margin:0;padding:0;border:0;background:none}
.volume-recovery-management .point-record{margin:0 0 18px;padding:15px;border:1px solid var(--storage-line);border-radius:8px;background:var(--storage-panel)}
.volume-recovery-management .point-record>strong{display:block;font-size:13px}.volume-recovery-management .point-record>p{margin:6px 0 14px;color:var(--storage-muted);font-size:11px}
.volume-recovery-management .point-record>button{min-height:40px;margin:0 8px 0 0}
.volume-recovery-management>.volume-recovery-history,.volume-recovery-management>.storage-secondary-records{margin:0;border:0;border-top:1px solid var(--storage-line);border-radius:0}
.volume-recovery-management>.volume-recovery-history>summary,.volume-recovery-management>.storage-secondary-records>summary{display:flex;align-items:center;justify-content:space-between;min-height:64px;padding:16px 2px;list-style:none;color:var(--storage-text);font-size:12px}
.volume-recovery-management>.volume-recovery-history>summary::-webkit-details-marker,.volume-recovery-management>.storage-secondary-records>summary::-webkit-details-marker{display:none}
.volume-recovery-management>.volume-recovery-history>summary:after,.volume-recovery-management>.storage-secondary-records>summary:after{content:'›';color:var(--storage-muted);font-size:18px}
.volume-recovery-management>.volume-recovery-history[open]>summary:after,.volume-recovery-management>.storage-secondary-records[open]>summary:after{transform:rotate(90deg)}
.volume-recovery-history>article{margin:12px 0;padding:12px;border:1px solid var(--storage-line);border-radius:7px}
.volume-recovery-history p{color:var(--storage-muted);font-size:11px;line-height:1.6}
</style>
