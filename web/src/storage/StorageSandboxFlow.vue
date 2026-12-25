<template>
 <section ref="content" class="ssb storage-sandbox-flow" tabindex="-1" data-storage-sandbox>
  <StorageSandboxMaintenance ref="rootMaintenance" :status="status" :owner-name="associationName" :can-manage="canManage" :confirmed="confirmed&&!!attention.state.state" :blocked="blocked||!!rootReceipt||rootPoints?.hasPending" @refresh="refresh" @task="$emit('task',$event)" @released="$emit('released')" />
  <p v-if="!status" role="status">{{error||'正在核对系统沙箱…'}}</p>
  <StorageSandboxPoints v-if="!status&&pointOwner" ref="rootPoints" :owner="pointOwner" :can-manage="canManage" :confirmed="false" :blocked="blocked" @refresh="refresh" @task="$emit('task',$event)" />
  <div v-if="status" v-show="!rootMaintenance?.editing" data-sandbox-main>
   <p v-if="error" class="ssb-warning" role="status">{{error}}</p>
   <StoragePendingSubmission v-if="pending&&!pending.taskId&&!busy" :submission-key="pending.key" @found="found" @cancelled="cancelled" />
   <template v-if="view==='confirm'&&preview&&reviewTarget">
    <h3>确认开启沙箱</h3><div class="ssb-target"><strong>{{reviewTarget.name}}</strong><span>{{capacityLabel(preview.bytes)}} · {{reviewTarget.pool}}</span></div>
    <ol class="ssb-steps"><li v-for="step in preview.steps" :key="step">{{step}}</li></ol>
    <p class="ssb-warning">设备将重启。仅初始化所选卷，其他卷与硬盘上的文件保留。</p><p v-if="issue" class="ssb-warning" role="alert">{{issue}}</p>
   </template>
   <template v-else-if="status.association||activeTask||fallbackPointOwner">
    <template v-if="!rootPoints?.editing"><span class="ssb-state" :class="{'ssb-state-failed':status.state==='failed'||maintenanceActive&&status.maintenance?.action==='commit'||!!status.restoration||!!rootPoints?.restoring}">{{stateLabel}}</span>
    <dl class="ssb-facts"><dt>存储卷</dt><dd>{{associationName}}<template v-if="status.association"> · {{capacityLabel(status.association.bytes)}}</template></dd><dt>所属</dt><dd>{{poolName(associationResource)}}</dd><dt>文件系统</dt><dd>{{status.current?.kind==='managed-lv'?'EXT4':'由系统核实原卷'}}</dd><dt>挂载</dt><dd>{{(status.restoration||status.maintenance)&&status.current?.kind==='base'?'基础系统运行 · 沙箱卷未启用':status.current?.kind==='managed-lv'?'系统管理 · /ext_overlay':status.state==='starting'||activeTask?'系统正在准备':'未启用 · 系统保留关联'}}</dd></dl>
    <p v-if="status.association?.reason" class="ssb-result" role="status">{{status.association.reason}}</p>
    <p v-if="status.state==='starting'||activeTask" class="ssb-note">关闭此窗口后任务继续。重启期间连接会暂时中断，恢复后核对实际沙箱状态。</p>
    <p v-if="status.state==='failed'&&!status.restoration" class="ssb-note">继续开启会重启设备。保留原卷与已完成阶段，不重复格式化已核实的 EXT4。</p>
    <p v-if="status.state==='failed'&&status.resumeReason" class="ssb-warning">{{sandboxReason(status.resumeReason)}}</p>
    <button v-if="taskId&&status.state!=='running'&&!status.restoration&&!maintenanceActive&&!rootPoints?.restoring" class="ssb-link" @click="$emit('task',taskId)">查看原任务</button></template>
    <template v-if="status.state==='running'||status.state==='stopped'||status.restoration||status.maintenance||fallbackPointOwner"><StorageSandboxPoints v-if="pointOwner" ref="rootPoints" :owner="pointOwner" :can-manage="canManage" :confirmed="confirmed&&!!attention.state.state" :blocked="blocked||maintenanceActive" :stopped="status.state==='stopped'" :suspended="maintenanceActive" :restoration="status.restoration" :volume-name="associationName" @refresh="refresh" @task="$emit('task',$event)" /><p v-else class="ssb-note">{{sandboxReason(status.pointReason)}}</p><details v-if="!rootPoints?.editing" class="ssb-secondary"><summary>更多维护</summary><template v-if="status.state==='stopped'"><button data-maintenance-entry="release" :disabled="!rootMaintenance?.canOpen('release')||rootPoints?.restoring" @click="rootMaintenance?.open('release')">解除沙箱关联</button><p>退出后保留卷、文件和恢复点。解除关联前需先删除仍保留的恢复点。</p><p v-if="status.releaseReason">{{sandboxReason(status.releaseReason)}}</p></template><template v-else><button data-maintenance-entry="exit" :disabled="!rootMaintenance?.canOpen('exit')||rootPoints?.restoring" @click="rootMaintenance?.open('exit')">退出沙箱</button><button data-maintenance-entry="reset" :disabled="!rootMaintenance?.canOpen('reset')||rootPoints?.restoring" @click="rootMaintenance?.open('reset')">重置沙箱</button><button data-maintenance-entry="commit" :disabled="!rootMaintenance?.canOpen('commit')||rootPoints?.restoring" @click="rootMaintenance?.open('commit')">回写基础系统</button><p v-if="status.commitReason">{{sandboxReason(status.commitReason)}}</p><p v-if="status.exitReason">{{sandboxReason(status.exitReason)}}</p><p v-if="status.resetReason">{{sandboxReason(status.resetReason)}}</p></template><p>{{sandboxReason(status.maintenanceReason)}}</p></details></template>
   </template>
   <template v-else-if="status.current?.kind==='ordinary-ext4'">
    <span class="ssb-state">普通 EXT4 沙箱</span><dl class="ssb-facts"><dt>承载来源</dt><dd>{{name(status.current.resourceId,status.current.name)}}</dd><dt>容量</dt><dd>{{capacityLabel(status.current.capacity.filesystemBytes)}}</dd><dt>挂载</dt><dd>系统管理 · {{status.current.root.mountPoint}}</dd></dl>
    <p class="ssb-note">保留现有沙箱与文件，不能从此入口覆盖或重新初始化。</p><p class="ssb-note">{{sandboxReason(status.pointReason)}}</p>
   </template>
   <template v-else-if="status.current?.kind==='base'">
    <p class="ssb-intro">将系统配置和软件改动保存在独立存储卷中，方便创建恢复点。</p>
    <div v-if="preferred" class="ssb-target"><small>已选存储卷</small><strong>{{selected?name(selected.resourceId,selected.name):'原卷不可用'}}</strong><span v-if="selected">{{capacityLabel(selected.bytes)}} · {{poolName(selected.resourceId,selected.poolId)}} · 未格式化</span></div>
    <label v-else-if="status.candidates.length">存储卷<select v-model="selectedId" aria-label="沙箱存储卷" :disabled="busy||!!pending" @change="selectionTouched=true"><option value="">选择未格式化的卷</option><option v-for="v in status.candidates" :key="v.volumeId" :value="v.resourceId" :disabled="!!v.reason">{{name(v.resourceId,v.name)}} · {{capacityLabel(v.bytes)}} · {{poolName(v.resourceId,v.poolId)}} · 未格式化</option></select></label>
    <div v-else class="ssb-empty"><h3>还没有未格式化的存储卷</h3><p>创建一个卷，选择“仅创建卷，稍后设置”，再回来开启沙箱。</p><button @click="$emit('pools')">前往存储池与卷</button></div>
    <p v-if="selected" class="ssb-note">开启时自动初始化为 EXT4，挂载由系统管理，无需填写目录。</p><p v-if="issue" class="ssb-warning" role="status">{{issue}}</p>
   </template>
   <p v-else class="ssb-warning" role="status">{{sandboxReason(status.reason)||'当前系统来源尚未核实，保留原记录并等待后台核对。'}}</p>
   <details v-if="view!=='confirm'&&!rootPoints?.editing" class="ssb-secondary"><summary>保护范围与技术信息</summary><p>保护系统配置和软件改动。独立挂载的 Docker、文件盘和主机数据不包含在内；原基础区保留必要的启动控制写入。</p><dl v-if="status.current" class="ssb-facts"><dt>文件系统 UUID</dt><dd>{{status.current.uuid}}</dd><dt>根 upper</dt><dd>{{status.current.root.upper}}</dd><dt>启动身份</dt><dd>{{status.bootId}}</dd></dl></details>
  </div>
  <p v-if="message" class="ssb-warning" role="status">{{message}}</p>
 </section>
</template>
<script setup lang="ts">
import {computed,nextTick,onMounted,onBeforeUnmount,ref} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {resourceAlias,useAttention} from './attentionClient'
import {readSandboxStatus,preflightSandbox,applySandbox,readSandboxTask,sandboxReason,type SandboxStatus,type SandboxPreview,type SandboxTaskInfo,type SandboxDraft} from './sandboxClient'
import {readSandboxPending,saveSandboxPending,sandboxSubmissionKey,type SandboxPending} from './sandboxPending'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import StorageSandboxPoints from './StorageSandboxPoints.vue'
import StorageSandboxMaintenance from './StorageSandboxMaintenance.vue'
import {readRootPointPending} from './rootPointPending'
import type {RootPointOwner} from './rootPointClient'
const props=defineProps<{resources:StorageResource[];preferred?:string;canManage:boolean;blocked?:boolean}>()
const emit=defineEmits<{pools:[];released:[];task:[id:string];status:[value:SandboxStatus]}>()
const attention=useAttention()
const content=ref<HTMLElement>(),status=ref<SandboxStatus>(),error=ref(''),message=ref(''),selectedId=ref(props.preferred||''),selectionTouched=ref(false),view=ref<'choose'|'confirm'>('choose'),preview=ref<SandboxPreview>(),reviewTarget=ref<{name:string;pool:string}>(),busy=ref(false),pending=ref<SandboxPending|undefined>(readSandboxPending()),localTask=ref<SandboxTaskInfo>()
const rootPoints=ref<InstanceType<typeof StorageSandboxPoints>>(),rootReceipt=ref(readRootPointPending())
const rootMaintenance=ref<InstanceType<typeof StorageSandboxMaintenance>>()
const maintenanceActive=computed(()=>!!rootMaintenance.value?.queryOnly||!!status.value?.maintenance&&(status.value.maintenance.phase!=='done'||status.value.maintenance.taskState!=='succeeded'))
const fallbackPointOwner=computed<RootPointOwner|undefined>(()=>rootReceipt.value&&['restore','cleanup'].includes(rootReceipt.value.action)?{sourceId:rootReceipt.value.sourceId,resourceId:rootReceipt.value.resourceId,rootTaskId:rootReceipt.value.rootTaskId,bootId:rootReceipt.value.bootId}:undefined)
const pointOwner=computed<RootPointOwner|undefined>(()=>(status.value?.state==='running'&&status.value.current?.kind==='managed-lv'||status.value?.state==='stopped'||!!status.value?.restoration||!!status.value?.maintenance)&&status.value?.association?{sourceId:status.value.association.volumeId,resourceId:status.value.association.resourceId,rootTaskId:status.value.association.taskId,bootId:status.value.bootId}:fallbackPointOwner.value)
const confirmed=ref(false)
let alive=true,initializedSelection=false,timer:ReturnType<typeof setTimeout>|undefined,refreshing=false
const controllers=new Map<AbortController,ReturnType<typeof setTimeout>>()
function requestController(){const c=new AbortController();controllers.set(c,setTimeout(()=>c.abort(),15000));return c}
function finishRequest(c:AbortController){clearTimeout(controllers.get(c));controllers.delete(c)}
const selected=computed(()=>status.value?.candidates.find(v=>v.resourceId===selectedId.value))
function name(id:string,fallback:string){const r=props.resources.find(v=>v.id===id),value=r?resourceAlias(r,props.resources)||r.name:fallback;return /^vol_[a-f0-9]{24}$/.test(value)?'沙箱存储卷':value}
function poolName(id:string,poolId=''){const r=props.resources.find(v=>v.id===id),pid=poolId||r?.details?.systemPoolID,pool=props.resources.find(v=>v.kind==='thin-pool'&&v.details?.systemPoolID===pid);return pool?resourceAlias(pool,props.resources)||'应用存储池':'应用存储池'}
const activeTask=computed(()=>!!localTask.value&&['queued','running','awaiting-reboot'].includes(localTask.value.task.state))
const taskId=computed(()=>status.value?.restoration?.taskId||status.value?.maintenance?.taskId||localTask.value?.task.id||status.value?.association?.taskId||'')
const associationResource=computed(()=>status.value?.association?.resourceId||localTask.value?.resourceId||selectedId.value)
const associationName=computed(()=>name(associationResource.value,status.value?.association?.name||'沙箱存储卷'))
const stateLabel=computed(()=>maintenanceActive.value&&status.value?.maintenance?.action==='commit'?(status.value.maintenance.baseVerified?(status.value.maintenance.commitPhase==='prepared'?'回写启动待核实':'回写后清理未完成'):['failed','interrupted'].includes(status.value.maintenance.taskState)?'回写中断':'正在核对原回写任务'):maintenanceActive.value?['failed','interrupted'].includes(status.value?.maintenance?.taskState||'')?'维护未完成':status.value?.maintenance?.action==='exit'?'正在退出':'正在核对原维护任务':status.value?.state==='stopped'?'已退出':status.value?.restoration?.phase==='cleanup-pending'?'使用中 · 待清理恢复点':['interrupted','rejected'].includes(status.value?.restoration?.phase||'')?'恢复中断':status.value?.restoration||rootPoints.value?.restoring?'正在核对原恢复任务':status.value?.state==='running'?'使用中':status.value?.state==='failed'?'开启未完成':status.value?.state==='starting'||activeTask.value?'正在开启':'待核实')
const issue=computed(()=>!props.canManage?'当前仅可查看，请核对登录与操作权限。':props.blocked?'另一个存储提交尚待核实，请先查询原任务。':!confirmed.value?'当前来源尚未核实，保留选择。':!attention.state.state?'存储卷名称尚未核实，保留选择并等待核对。':status.value?.association?'已有沙箱关联，请管理原卷。':props.preferred&&!selected.value?'原卷不可用，请返回核对。':selected.value?.reason?sandboxReason(selected.value.reason):view.value==='confirm'&&preview.value&&selected.value?.bytes!==preview.value.bytes?'卷容量已变化，请返回核对。':!selected.value&&status.value?.candidates.length?'请选择未格式化的卷。':sandboxReason(status.value?.enableReason||''))
const actionLabel=computed(()=>rootMaintenance.value?.editing||rootMaintenance.value?.queryOnly?rootMaintenance.value.actionLabel:rootPoints.value?.editing?rootPoints.value.actionLabel:status.value?.state==='stopped'?'重新开启':pointOwner.value?rootPoints.value?.actionLabel||(fallbackPointOwner.value?'查询原恢复任务':'创建恢复点'):busy.value?'正在处理…':pending.value&&!pending.value.taskId?'正在核对…':view.value==='confirm'?'开启并重启':status.value?.state==='failed'?'继续开启':status.value?.state==='starting'||activeTask.value?'正在开启…':status.value?.state==='running'&&status.value.current?.kind==='managed-lv'?'创建恢复点':status.value?.state==='off'?'开启沙箱':'')
const actionDisabled=computed(()=>rootMaintenance.value?.editing||rootMaintenance.value?.queryOnly?rootMaintenance.value.actionDisabled:rootPoints.value?.editing?rootPoints.value.actionDisabled:status.value?.state==='stopped'?!rootMaintenance.value?.canOpen('reenter'):pointOwner.value?rootPoints.value?.actionDisabled!==false:busy.value||!!pending.value||!props.canManage||!!props.blocked||!confirmed.value||!attention.state.state||status.value?.state==='running'||status.value?.state==='starting'||activeTask.value||(status.value?.state==='failed'?!!status.value.resumeReason:!!issue.value||!selected.value))
async function focusStage(){await nextTick();const body=content.value?.closest('.storage-drawer-body,.ssb-modal-body');if(body)body.scrollTop=0;content.value?.focus({preventScroll:true})}
function clearPending(){try{saveSandboxPending(undefined)}catch{}pending.value=undefined}
async function found(id:string){if(!pending.value)return;const c=requestController();try{const result=await readSandboxTask(id,pending.value,c.signal);if(!alive)return;localTask.value=result;pending.value={...pending.value,taskId:id};saveSandboxPending(pending.value);await refresh()}catch(e){if(alive)message.value=e instanceof Error?e.message:'原任务尚未核实'}finally{finishRequest(c)}}
function cancelled(){clearPending();message.value='尚未受理的提交已撤销，未取消已受理操作。';void refresh()}
function schedule(){clearTimeout(timer);if(alive)timer=setTimeout(()=>void refresh(),pending.value||activeTask.value||status.value?.restoration||maintenanceActive.value||status.value?.state==='starting'?3000:30000)}
async function refresh(){if(refreshing||!alive)return;rootReceipt.value=readRootPointPending();refreshing=true;const c=requestController(),deadline=setTimeout(()=>c.abort(),15000)
 try{const next=await readSandboxStatus(c.signal);if(!alive)return
  if(next.readState==='fresh'&&next.current){status.value=next;confirmed.value=true;error.value='';emit('status',next)
   if(!initializedSelection){initializedSelection=true;if(!props.preferred&&!selectionTouched.value&&!selectedId.value)selectedId.value=next.candidates.find(v=>!v.reason)?.resourceId||''}
   if(pending.value?.taskId&&next.association?.taskId===pending.value.taskId){clearPending();localTask.value=undefined}
  }else{confirmed.value=false;if(!status.value)status.value=next;error.value=sandboxReason(next.reason)||'状态尚未核实，保留上次信息。'}
  if(pending.value?.taskId){const t=await readSandboxTask(pending.value.taskId,pending.value,c.signal);if(alive){localTask.value=t;if(['failed','interrupted','succeeded'].includes(t.task.state)&&status.value?.association?.taskId!==t.task.id){message.value=t.task.error||(t.task.state==='succeeded'?'原任务已完成，请核对当前沙箱状态。':'开启未完成，请重新核对原卷。');clearPending()}}}
 }catch(e){confirmed.value=false;if(alive)error.value=e instanceof Error&&e.name!=='AbortError'?e.message:'连接暂不可用，保留原任务与选择，恢复后继续核对。'}
 finally{clearTimeout(deadline);finishRequest(c);refreshing=false;schedule()}
}
async function send(ready:SandboxPreview){const key=sandboxSubmissionKey(),record:SandboxPending={key,kind:ready.kind,resourceId:ready.resourceId,beforeBootId:ready.beforeBootId}
 saveSandboxPending(record);pending.value=record;view.value='choose';const c=requestController()
 try{const result=await applySandbox(ready,key,c.signal);if(!alive)return;localTask.value=result;pending.value={...record,taskId:result.task.id};saveSandboxPending(pending.value);message.value='已受理，正在准备并核对重启结果。'}
 catch(e){if(alive)message.value=(e instanceof Error?e.message:'请求结果尚未确认')+'；保留提交标识，只查询原任务，不自动重复开启。'}
 finally{finishRequest(c);if(alive){await refresh();await focusStage()}}
}
async function submit(){if(actionDisabled.value)return;if(rootMaintenance.value?.editing||rootMaintenance.value?.queryOnly){await rootMaintenance.value.submit();return}if(rootPoints.value?.editing){await rootPoints.value.submit();return}if(status.value?.state==='stopped'){await rootMaintenance.value?.open('reenter');return}if(pointOwner.value){await rootPoints.value?.submit();return}busy.value=true;message.value='';const c=requestController()
 try{if(view.value==='confirm'&&preview.value){await send(preview.value);return}
  const association=status.value?.association,draft:SandboxDraft=status.value?.state==='failed'&&association?{kind:'resume',resourceId:association.resourceId}:{kind:'enable',resourceId:selectedId.value}
  const ready=await preflightSandbox(draft,c.signal);if(!alive)return
  if(draft.kind==='resume'){await send(ready);return}
  preview.value=ready;reviewTarget.value={name:name(ready.resourceId,ready.name),pool:poolName(ready.resourceId,selected.value?.poolId)};view.value='confirm';await focusStage()
 }catch(e){if(alive)message.value=e instanceof Error?e.message:'未能完成核对，尚未发送开启请求'}finally{finishRequest(c);if(alive)busy.value=false;schedule()}
}
function back(){if(rootMaintenance.value?.back())return true;if(rootPoints.value?.back())return true;if(view.value==='confirm'&&!pending.value){view.value='choose';preview.value=undefined;reviewTarget.value=undefined;message.value='';void focusStage();return true}return false}
onMounted(()=>void refresh())
onBeforeUnmount(()=>{alive=false;clearTimeout(timer);controllers.forEach((deadline,c)=>{clearTimeout(deadline);c.abort()});controllers.clear()})
defineExpose({submit,back,actionLabel,actionDisabled})
</script>
<style src="./sandboxFlow.css"></style>
