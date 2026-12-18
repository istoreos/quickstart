<template>
 <div ref="content" tabindex="-1" data-sandbox-maintenance>
  <StoragePendingSubmission v-if="pending&&!pending.taskId&&!busy" ref="lookup" query-only :submission-key="pending.key" @found="found" />
  <template v-if="editing&&review">
   <h3>{{maintenanceTitle}}</h3>
   <div class="ssb-target"><strong>{{review.name}}</strong><span>{{capacityLabel(review.bytes)}}</span></div>
   <p class="ssb-warning">{{maintenanceImpact}}</p>
   <p v-if="review.binding.action==='commit'" class="ssb-note">回写与恢复点不同；会修改原系统。沙箱卷恢复点无法撤销对基础系统的修改，不承诺自动回滚。</p>
   <section v-if="review.binding.action==='commit'&&commitBlock" class="ssb-recovery" data-commit-source-blocked aria-label="回写前的来源检查"><p class="ssb-warning" role="status">{{commitBlock.reason}}</p><p class="ssb-note">原目录、当前沙箱、恢复点和当前 Docker 配置与数据均保留。不会自动删除或移动原目录。</p><p class="ssb-note">尚未提交回写，未创建回写任务，也未请求重启。</p><details class="ssb-secondary"><summary>查看检查原因</summary><p>{{commitBlock.retainedDockerSource?'原 Docker 目录中含当前回写不支持的特殊文件。':'基础系统或沙箱中含当前回写不支持的特殊文件。'}}请保留现状，不直接删除这些文件或强行继续。</p></details></section>
   <section v-if="review.binding.action==='reset'&&resetConfigBlocked" class="ssb-recovery" data-reset-config-blocked aria-label="重置前的独立存储检查"><p class="ssb-warning" role="status">{{resetConfigBlocked}}</p><p class="ssb-note">独立数据、当前沙箱和已有恢复点均保留；此处不会自动改写挂载配置。</p><p class="ssb-note">当前未提交重置，也未请求重启。</p></section>
   <p v-if="review.binding.action!=='release'" class="ssb-note">重启期间连接会暂时中断，恢复后核对实际系统状态。独立挂载的数据不在本次操作范围。</p>
   <p v-if="issue&&!(review.binding.action==='reset'&&resetConfigBlocked)&&!(review.binding.action==='commit'&&commitBlock)" class="ssb-note" role="status">{{issue}}</p>
  </template>
  <template v-else-if="queryOnly">
   <section v-if="commitPending" class="ssb-recovery" data-commit-pending aria-label="回写任务状态"><p class="ssb-warning">{{commitBaseVerified?'基础系统写入已核实，沙箱清理或启动尚未完成。不再次回写基础系统，也不直接启用可能只清理了部分内容的卷。':pending&&!pending.taskId?'尚未确认回写请求是否受理。受理结果未知不代表失败，请勿重新提交。':'基础写入未完整核实，可能已部分变化。恢复点不能撤销对基础系统的修改，不直接启用尚未核实的卷。'}}</p><p class="ssb-note">保留原卷、恢复点与原任务，核对完成前暂停其他沙箱修改。不自动回写、清理或重启，也不提供忽略继续。</p></section>
   <p v-else class="ssb-warning">{{binding()?.action==='reset'&&['failed','interrupted'].includes(task?.state||status?.maintenance?.taskState||'')?'重置未完成，原卷与恢复点保留。仅核对原任务，不直接启用或重复清理。':binding()?.action==='release'?'正在核对原解除任务，保留原 EXT4 与文件。请勿重复提交。':'正在核对原维护任务，原卷与恢复点保留。请勿重复提交；重启期间连接会暂时中断。'}}</p>
   <details v-if="taskID" class="ssb-secondary"><summary>{{commitPending?'原回写任务与核对记录':'原维护任务与核对记录'}}</summary><p>{{commitPending?'原回写任务：':'原维护任务：'}}{{taskID}}</p><button class="ssb-link" @click="$emit('task',taskID)">{{commitPending?'查看原回写任务':'查看原维护任务'}}</button></details>
  </template>
  <p v-if="message" class="ssb-warning" role="status">{{message}}</p>
 </div>
</template>
<script setup lang="ts">
import {computed,nextTick,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {capacityLabel} from './types'
import {sandboxReason,type SandboxStatus} from './sandboxClient'
import {sandboxSubmissionKey} from './sandboxPending'
import {preflightMaintenance,applyMaintenance,readMaintenanceTask,maintenanceObserved,maintenanceConfirmation,commitPreflightBlock,type CommitPreflightBlock,type SandboxMaintenanceAction,type SandboxMaintenanceBinding,type SandboxMaintenanceTask} from './sandboxMaintenanceClient'
import {readMaintenancePending,saveMaintenancePending,type SandboxMaintenancePending} from './sandboxMaintenancePending'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
const props=defineProps<{status?:SandboxStatus;ownerName:string;canManage:boolean;confirmed:boolean;blocked?:boolean}>(),emit=defineEmits<{refresh:[];released:[];task:[id:string]}>()
const content=ref<HTMLElement>(),lookup=ref<InstanceType<typeof StoragePendingSubmission>>(),review=ref<{binding:SandboxMaintenanceBinding;name:string;bytes:string}>(),pending=ref<SandboxMaintenancePending|undefined>(readMaintenancePending()),task=ref<SandboxMaintenanceTask>(),busy=ref(false),message=ref('')
const commitBlock=ref<CommitPreflightBlock>(),checkingCommit=ref(false),commitCheckIssue=ref('')
let alive=true,querying=false,generation=0,timer:ReturnType<typeof setTimeout>|undefined,submission:AbortController|undefined,returnFocus:HTMLElement|undefined,returnScroll=0
const controllers=new Map<AbortController,ReturnType<typeof setTimeout>>()
function controller(){const c=new AbortController();controllers.set(c,setTimeout(()=>c.abort(),60000));return c}
function finish(c:AbortController){clearTimeout(controllers.get(c));controllers.delete(c)}
const editing=computed(()=>!!review.value),backendPending=computed(()=>!!props.status?.maintenance&&(props.status.maintenance.phase!=='done'||props.status.maintenance.taskState!=='succeeded'))
const queryOnly=computed(()=>!editing.value&&!!(pending.value||backendPending.value))
const commitPending=computed(()=>queryOnly.value&&binding()?.action==='commit')
const commitBaseVerified=computed(()=>commitPending.value&&props.status?.maintenance?.action==='commit'&&props.status.maintenance.taskId===taskID.value&&props.status.maintenance.baseVerified===true)
const maintenanceTitle=computed(()=>review.value?({exit:'退出沙箱',reenter:'重新开启沙箱',release:'解除沙箱关联',reset:'重置沙箱',commit:'回写基础系统'}[review.value.binding.action]):'')
const maintenanceImpact=computed(()=>review.value?({exit:'重启后退出沙箱。保留此卷、文件与恢复点，不再作为当前系统的可写层。',reenter:'重新启用原沙箱卷并重启。保留原 EXT4、文件、UUID 和恢复点，不重新格式化。',release:'移除沙箱关联，保留 EXT4 和文件。之后可以在存储卷详情中正常挂载。',reset:'清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。',commit:'将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。'}[review.value.binding.action]):'')
const taskID=computed(()=>pending.value?.taskId||(backendPending.value?props.status?.maintenance?.taskId:'')||'')
function binding():SandboxMaintenanceBinding|undefined{if(pending.value)return pending.value;const m=props.status?.maintenance;return m?{action:m.action,resourceId:m.resourceId,sourceId:m.sourceId,rootTaskId:m.rootTaskId,beforeBootId:m.beforeBootId,...(m.action==='release'?{exitTaskId:m.exitTaskId}:{})}:undefined}
const resetConfigBlocked=computed(()=>/^(ROOT_RESET_MOUNT_CONFIG_(CHANGED|UNKNOWN)|FSTAB_PENDING_(UNKNOWN|CHANGES)):/.test(props.status?.resetReason||'')?sandboxReason(props.status!.resetReason):'')
function admissionIssue(action:SandboxMaintenanceAction,opening=false){
 const s=props.status
 return !props.canManage?'当前仅可查看，请核对登录与操作权限。':props.blocked?'另一个存储提交尚待核实，请先查询原任务。':!props.confirmed||s?.readState!=='fresh'?'当前来源尚未核实，保留原卷与任务。':pending.value||backendPending.value?'请先核对原维护任务。':!s.association?'原沙箱关联尚未核实。':(action==='exit'||action==='reset'||action==='commit')&&s.state!=='running'||(action==='reenter'||action==='release')&&s.state!=='stopped'?'当前沙箱状态已变化，请返回核对。':action==='release'&&s.maintenance?.action!=='exit'?'原退出任务尚未核实。':action==='commit'?sandboxReason(s.commitReason??'ROOT_COMMIT_UNAVAILABLE: 当前后端未提供已核实的回写能力'):action==='reset'?(opening&&resetConfigBlocked.value?'':sandboxReason(s.resetReason??'SANDBOX_RESET_UNAVAILABLE: 当前后端未提供已核实的重置能力')):sandboxReason(action==='exit'?s.exitReason:action==='release'?(s.releaseReason??'SANDBOX_RELEASE_UNAVAILABLE: 当前后端未提供解除关联能力'):s.reenterReason)
}
function canOpen(action:SandboxMaintenanceAction){return !busy.value&&!review.value&&!admissionIssue(action,true)}
const issue=computed(()=>{const r=review.value;if(!r)return '';const s=props.status,a=s?.association;return admissionIssue(r.binding.action)||(r.binding.action==='commit'?(commitBlock.value?.reason||commitCheckIssue.value):'')||(!a||a.resourceId!==r.binding.resourceId||a.volumeId!==r.binding.sourceId||a.taskId!==r.binding.rootTaskId||s?.bootId!==r.binding.beforeBootId||r.binding.action==='release'&&s?.maintenance?.taskId!==r.binding.exitTaskId||a.bytes!==r.bytes?'原卷、容量或启动状态已变化，请返回核对。':'')})
const actionLabel=computed(()=>busy.value?'正在处理…':queryOnly.value?(commitPending.value?'查询原回写任务':'查询原维护任务'):review.value?.binding.action==='commit'&&commitBlock.value?'暂不能回写':review.value?.binding.action==='reset'&&resetConfigBlocked.value?'暂不能重置':review.value?maintenanceConfirmation(review.value.binding.action):'')
const actionDisabled=computed(()=>busy.value||checkingCommit.value||(!queryOnly.value&&(!review.value||!!issue.value)))
async function focusStage(){await nextTick();const body=content.value?.closest('.storage-drawer-body,.ssb-modal-body');if(body)body.scrollTop=0;content.value?.focus({preventScroll:true})}
async function open(action:SandboxMaintenanceAction){
 if(busy.value||review.value||admissionIssue(action,true))return
 const s=props.status,a=s?.association;if(!s||!a)return
 returnFocus=document.activeElement instanceof HTMLElement?document.activeElement:undefined;returnScroll=content.value?.closest('.storage-drawer-body,.ssb-modal-body')?.scrollTop||0
 review.value={binding:{action,resourceId:a.resourceId,sourceId:a.volumeId,rootTaskId:a.taskId,beforeBootId:s.bootId,...(action==='release'?{exitTaskId:s.maintenance?.taskId}:{})},name:props.ownerName,bytes:a.bytes};message.value='';checkingCommit.value=action==='commit';const selected=review.value,currentGeneration=generation;await focusStage()
 if(!alive||generation!==currentGeneration||review.value!==selected)return
 if(action==='commit'){
  const c=controller();submission=c;checkingCommit.value=true;commitBlock.value=undefined;commitCheckIssue.value=''
  try{const preview=await preflightMaintenance(selected.binding,c.signal);if(alive&&generation===currentGeneration&&review.value===selected&&preview.bytes!==selected.bytes)commitCheckIssue.value='原卷容量已变化，请返回核对。'}
  catch(e){if(alive&&generation===currentGeneration&&review.value===selected){commitBlock.value=commitPreflightBlock(e);if(!commitBlock.value)commitCheckIssue.value='回写资格暂未核实，尚未发送实际操作。请返回后重新核对。'}}
  finally{finish(c);if(submission===c)submission=undefined;if(alive&&generation===currentGeneration)checkingCommit.value=false}
 }
}
function schedule(){clearTimeout(timer);if(alive&&(pending.value||backendPending.value))timer=setTimeout(()=>{if(!document.hidden)void refresh();else schedule()},3000)}
async function refresh(){
 if(!alive||querying)return;const expected=binding(),id=taskID.value;if(!expected||!id){schedule();return}
 querying=true;const c=controller()
 try{const current=await readMaintenanceTask(id,expected,c.signal);if(!alive)return;task.value=current
  if(maintenanceObserved(current,expected,props.status)){const ownReceipt=!!pending.value;if(ownReceipt){saveMaintenancePending(undefined);pending.value=undefined}message.value=expected.action==='exit'?'已退出沙箱，原卷、文件与恢复点保留。':expected.action==='release'?'已解除沙箱关联，EXT4 和文件保留。':expected.action==='commit'?'已回写基础系统并核实原卷启动。旧恢复点保留查看，不能恢复新的基础系统。':expected.action==='reset'?'已重置并核实原卷启动，从当前基础系统重新开始。已有恢复点保留。':'原沙箱已重新开启，文件与 UUID 保持。';if(ownReceipt&&expected.action==='release')emit('released')}
  else if(['failed','interrupted'].includes(current.state))message.value=sandboxReason(current.steps.find(s=>s.state==='failed')?.error||current.error||'原维护未完成，请保留原卷与恢复点并查看原任务。')
  else if(current.state==='succeeded')message.value='原维护任务已完成，正在核对当前实际系统状态。'
  emit('refresh')
 }catch(e){if(alive)message.value=e instanceof Error?sandboxReason(e.message):'原维护任务暂不可读，保留提交标识'}finally{finish(c);querying=false;schedule()}
}
async function found(id:string){if(!pending.value)return;const c=controller();try{const current=await readMaintenanceTask(id,pending.value,c.signal);if(!alive)return;const next={...pending.value,taskId:id};saveMaintenancePending(next);pending.value=next;task.value=current;void refresh()}catch(e){if(alive)message.value=e instanceof Error?e.message:'原维护任务尚未核实'}finally{finish(c)}}
async function submit(){
 if(actionDisabled.value)return
 if(queryOnly.value){if(pending.value&&!pending.value.taskId)await lookup.value?.check();else await refresh();return}
 const selected=review.value;if(!selected)return
 busy.value=true;message.value='';const currentGeneration=generation,c=controller();submission=c
 try{const preview=await preflightMaintenance(selected.binding,c.signal);if(!alive||generation!==currentGeneration)return
  if(issue.value||preview.bytes!==selected.bytes)throw Error(issue.value||'原卷容量已变化，请返回核对')
  const record:SandboxMaintenancePending={...selected.binding,key:sandboxSubmissionKey()};saveMaintenancePending(record);pending.value=record;review.value=undefined
  const accepted=await applyMaintenance(preview,selected.binding,record.key,c.signal);if(!alive)return
  const next={...record,taskId:accepted.id};saveMaintenancePending(next);pending.value=next;task.value=accepted;message.value=selected.binding.action==='release'?'已受理，正在核对解除关联的实际结果。':'已受理，正在核对重启与实际系统状态。';emit('refresh')
 }catch(e){if(alive&&generation===currentGeneration){if(!pending.value&&selected.binding.action==='commit')commitBlock.value=commitPreflightBlock(e);message.value=commitBlock.value?'':(e instanceof Error?sandboxReason(e.message):'尚未确认维护结果')+(pending.value?'；保留原提交标识，只查询原任务。':'；尚未发送实际操作。')}}
 finally{finish(c);submission=undefined;if(alive){busy.value=false;schedule()}}
}
function back(){if(!review.value||pending.value)return false;const action=review.value.binding.action;generation++;submission?.abort();checkingCommit.value=false;commitBlock.value=undefined;commitCheckIssue.value='';review.value=undefined;message.value='';void nextTick(()=>{const body=content.value?.closest('.storage-drawer-body,.ssb-modal-body');if(body)body.scrollTop=returnScroll;const fallback=content.value?.closest('[data-storage-sandbox]')?.querySelector<HTMLElement>('[data-maintenance-entry="'+action+'"]'),target=returnFocus?.isConnected?returnFocus:fallback;(target instanceof HTMLButtonElement&&target.disabled?content.value:target)?.focus({preventScroll:true})});return true}
function visible(){if(!document.hidden)void refresh()}
watch(()=>[props.status?.maintenance?.taskId,props.status?.maintenance?.phase,props.status?.maintenance?.taskState,props.status?.maintenance?.commitPhase,props.status?.maintenance?.baseVerified,props.status?.bootId,props.status?.readState,props.status?.state].join(':'),()=>{if(pending.value||backendPending.value)void refresh()})
onMounted(()=>{document.addEventListener('visibilitychange',visible);void refresh()})
onBeforeUnmount(()=>{alive=false;generation++;clearTimeout(timer);controllers.forEach((deadline,c)=>{clearTimeout(deadline);c.abort()});controllers.clear();document.removeEventListener('visibilitychange',visible)})
defineExpose({open,canOpen,submit,back,editing,queryOnly,actionLabel,actionDisabled})
</script>
