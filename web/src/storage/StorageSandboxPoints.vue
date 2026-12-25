<template>
 <div ref="content" tabindex="-1" data-sandbox-points>
  <StoragePendingSubmission ref="pendingLookup" v-if="pending&&!pending.taskId&&!busy" :query-only="pending.action==='restore'||pending.action==='cleanup'" :submission-key="pending.key" @found="found" @cancelled="cancelled" />
  <template v-if="view==='create'">
   <h3>创建恢复点</h3><label>名称 <small>选填</small><input v-model="name" maxlength="48" aria-label="沙箱恢复点名称" placeholder="例如：安装软件前" :disabled="busy||!!pending"></label>
   <p>保存当前沙箱卷的状态，方便之后恢复。</p><p class="ssb-note">不包含独立挂载的 Docker、文件盘和主机数据；同池恢复点不替代独立备份。</p>
  </template>
  <template v-else-if="view==='delete'&&selected">
   <h3>删除恢复点</h3><div class="ssb-target"><strong>{{selected.name}}</strong><span>{{localTime(selected.createdAt)}}</span></div><p class="ssb-warning">永久删除这个恢复点，不删除当前卷或文件。</p>
  </template>
  <template v-else-if="view==='restore'&&selected">
   <h3>恢复沙箱</h3><div class="ssb-target"><strong>{{volumeName||'沙箱存储卷'}}</strong><span>{{selected.name}} · {{localTime(selected.createdAt)}}</span></div><p class="ssb-warning">将沙箱恢复到此时间点并重启。本次恢复后，此恢复点标记为已用于恢复，历史保留。</p><p class="ssb-note">恢复需要重启，网络与系统配置也可能回到当时状态。独立挂载的数据保持现状。</p>
  </template>
  <template v-else-if="view==='cleanup'">
   <h3>清理已用于恢复的点</h3><div class="ssb-target"><strong>{{volumeName||'沙箱存储卷'}}</strong><span>{{restorePoint?.name||'原恢复点'}}</span></div><p class="ssb-warning">系统恢复已经完成。本次仅删除这个已用于恢复的点并保留历史，不会再次恢复或重启。</p><p class="ssb-note">其他恢复点、当前系统与独立挂载数据保持现状。</p>
  </template>
  <template v-else>
   <section v-if="restoration||restoring" class="ssb-recovery" aria-label="恢复任务状态"><p class="ssb-warning">{{restoreNotice}}</p><button v-if="restoration?.phase==='cleanup-pending'" data-cleanup-entry :disabled="!canCleanup" @click="openCleanup">清理所选恢复点</button><p v-if="restoration?.phase==='cleanup-pending'&&!canCleanup&&!pending" class="ssb-note">{{sandboxReason(source?.blockedActions?.cleanup||'等待核对原任务与清理资格。')}}</p><details v-if="restoration" class="ssb-secondary"><summary>原任务与核对记录</summary><p>原恢复任务：{{restoration.taskId}}<br>恢复来源：{{restorePoint?.name||'原恢复点'}}</p><button class="ssb-link" @click="$emit('task',restoration.taskId)">查看原恢复任务</button></details></section>
   <div class="ssb-section-title"><h3>恢复点</h3><small>{{pointCount}} 个</small></div>
   <div v-if="!status" class="ssb-empty">正在核对恢复点…</div><div v-else-if="!points.length" class="ssb-empty">尚无恢复点</div>
   <article v-for="point in points.slice(0,limit)" :key="point.id" class="ssb-point" :data-point-id="point.id"><div><strong>{{point.name}}</strong><small>{{localTime(point.createdAt)}}</small><small v-if="suspended||point.state!=='available'||point.reason">{{pointLabel(point)}}</small></div><button data-restore-entry :disabled="!canRestore(point)" @click="openRestore(point)">恢复</button><button :disabled="!canDelete(point)" :aria-label="'删除恢复点 '+point.name" @click="openDelete(point)">⋯</button></article>
   <button v-if="points.length>limit" class="ssb-link" @click="limit+=5">显示更多</button>
   <details v-if="deleted.length" class="ssb-secondary"><summary>已删除的恢复点记录</summary><p v-for="point in deleted" :key="point.id">{{point.name}} · 已删除</p></details>
  </template>
  <p v-if="issue" class="ssb-note" role="status">{{issue}}</p><p v-if="message" class="ssb-warning" role="status">{{message}}</p>
  <button v-if="task" class="ssb-link" @click="$emit('task',task.id)">查看原任务</button>
 </div>
</template>
<script setup lang="ts">
import {computed,nextTick,onBeforeUnmount,onMounted,ref} from 'vue'
import {localTime} from './presentation'
import {sandboxReason,type SandboxRestoration} from './sandboxClient'
import {sandboxSubmissionKey} from './sandboxPending'
import {mergeRecovery,type RecoveryPoint} from './recoveryClient'
import {rootPointBinding,bindRootPointReview,rootPointObserved,readRootPoints,preflightRootPoint,applyRootPoint,readRootPointTask,type RootPointOwner,type RootPointStatus,type RootPointBinding} from './rootPointClient'
import {readRootPointPending,saveRootPointPending,type RootPointPending} from './rootPointPending'
import type {StorageTask} from './taskTypes'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
const props=defineProps<{owner:RootPointOwner;canManage:boolean;confirmed:boolean;blocked?:boolean;suspended?:boolean;stopped?:boolean;restoration?:SandboxRestoration;volumeName?:string}>(),emit=defineEmits<{task:[id:string];refresh:[]}>()
const pendingLookup=ref<InstanceType<typeof StoragePendingSubmission>>()
const content=ref<HTMLElement>(),status=ref<RootPointStatus>(),view=ref<'list'|'create'|'delete'|'restore'|'cleanup'>('list'),name=ref(''),selected=ref<RecoveryPoint>(),limit=ref(5),busy=ref(false),error=ref(''),message=ref(''),pending=ref<RootPointPending|undefined>(readRootPointPending()),task=ref<StorageTask>()
let alive=true,refreshing=false,generation=0,timer:ReturnType<typeof setTimeout>|undefined,submission:AbortController|undefined,returnFocus:HTMLElement|undefined,returnScroll=0
const controllers=new Map<AbortController,ReturnType<typeof setTimeout>>()
function controller(timeout=15000){const c=new AbortController();controllers.set(c,setTimeout(()=>c.abort(),timeout));return c}
function finish(c:AbortController){clearTimeout(controllers.get(c));controllers.delete(c)}
const source=computed(()=>status.value?.sources.find(s=>s.id===props.owner.sourceId&&s.resourceId===props.owner.resourceId&&s.kind==='root_overlay'&&s.owner==='system'))
const records=computed(()=>status.value?.points.filter(p=>p.sourceId===props.owner.sourceId)||[])
const points=computed(()=>records.value.filter(p=>p.state!=='deleted').slice().reverse()),deleted=computed(()=>records.value.filter(p=>p.state==='deleted').slice().reverse()),available=computed(()=>props.suspended||props.stopped?[]:points.value.filter(p=>p.state==='available'&&!p.reason))
const pointCount=computed(()=>props.stopped||props.suspended?points.value.filter(p=>p.state!=='used'&&p.state!=='failed').length:available.value.length)
const editing=computed(()=>view.value!=='list')
const restoring=computed(()=>pending.value?.action==='restore'||pending.value?.action==='cleanup')
const restorePoint=computed(()=>records.value.find(p=>p.id===props.restoration?.pointId))
const restoreNotice=computed(()=>pending.value?.action==='cleanup'?'正在核对原清理任务，不会再次恢复或重启。':props.restoration?.phase==='cleanup-pending'?'当前系统已核实来自这次恢复。清理完成前，暂不能执行其他沙箱操作。':['interrupted','rejected'].includes(props.restoration?.phase||'')?'不自动回滚，也不直接启用可能只恢复了部分内容的卷。请保留原卷与恢复点并查看原任务。':'请勿重新提交恢复；受理结果未知不代表失败。关闭窗口后任务继续，重启期间连接会暂时中断。')
const baseIssue=computed(()=>props.suspended?'退出或维护期间保留恢复点，暂不能使用。':!props.canManage?'当前仅可查看，请核对登录与操作权限。':props.blocked?'另一个存储提交尚待核实，请先查询原任务。':!props.confirmed?'当前沙箱来源尚未核实，保留原记录。':error.value||status.value?.readState!=='fresh'?'恢复点状态尚未核实，保留原记录并等待后台核对。':!source.value?'原沙箱卷尚未核实。':'')
const cleanupEligible=computed(()=>!baseIssue.value&&props.restoration?.phase==='cleanup-pending'&&props.restoration.taskState==='failed'&&!!source.value&&source.value.blockedActions?.cleanup===''&&restorePoint.value?.state==='used')
const canCleanup=computed(()=>!busy.value&&!pending.value&&cleanupEligible.value)
const queryOnly=computed(()=>view.value==='list'&&!!(restoring.value||props.restoration))
const issue=computed(()=>queryOnly.value?'':pending.value?'正在核对原提交，关闭窗口后任务继续。':baseIssue.value||sandboxReason(view.value==='cleanup'?source.value?.blockedActions?.cleanup||(!cleanupEligible.value?'清理资格尚未核实。':''):source.value?.reason||source.value?.blockedActions?.[view.value==='delete'?'delete':view.value==='restore'?'restore':'create']||''))
const actionLabel=computed(()=>busy.value?'正在处理…':queryOnly.value?pending.value?.action==='cleanup'?'查询原清理任务':'查询原恢复任务':pending.value?'正在核对…':view.value==='cleanup'?'确认清理':view.value==='restore'?'恢复沙箱并重启':view.value==='delete'?'确认删除':'创建恢复点')
const actionDisabled=computed(()=>{if(busy.value)return true;if(queryOnly.value)return false;return !!issue.value||view.value==='create'&&(Array.from(name.value.trim()).length>48||/[\x00\r\n]/.test(name.value))||view.value==='delete'&&(!selected.value||!canDelete(selected.value))||view.value==='restore'&&(!selected.value||!canRestore(selected.value))||view.value==='cleanup'&&!canCleanup.value})
function pointLabel(p:RecoveryPoint){return props.suspended?'已保留 · 退出或维护期间不可使用':p.reason?sandboxReason(p.reason):p.state==='used'?'已用于恢复 · 历史保留':p.state==='unverified'?'一致性未核实':p.state==='failed'?'未完成 · 保留原记录':'状态待核实'}
function canDelete(p:RecoveryPoint){return !props.suspended&&!busy.value&&!pending.value&&!props.restoration&&props.canManage&&props.confirmed&&!props.blocked&&!error.value&&status.value?.readState==='fresh'&&!!source.value&&!source.value.reason&&!source.value.blockedActions?.delete&&(p.state==='available'&&!p.reason||p.state==='unknown'&&(p.reason?.startsWith('ROOT_RECOVERY_BASE_CHANGED:')===true||p.reason?.startsWith('ROOT_RECOVERY_RUNTIME_UNVERIFIED:')===true||props.stopped&&p.reason?.startsWith('ROOT_STOPPED_RETAINED:')===true))}
function canRestore(p:RecoveryPoint){return !props.stopped&&!busy.value&&!pending.value&&!props.restoration&&!baseIssue.value&&!!source.value&&!source.value.reason&&!source.value.blockedActions?.restore&&p.state==='available'&&p.consistency==='filesystem'&&!p.reason}
function openRestore(p:RecoveryPoint){if(!canRestore(p))return;rememberFocus();selected.value={...p};message.value='';view.value='restore';void focusStage()}
function openCleanup(){if(!canCleanup.value)return;rememberFocus();view.value='cleanup';message.value='';void focusStage()}
async function queryOriginal(){
 if(pending.value&&!pending.value.taskId){await pendingLookup.value?.check();return}
 if(pending.value?.taskId){await refresh();emit('refresh');return}
 const r=props.restoration;if(!r)return;const c=controller()
 try{const binding=rootPointBinding({sourceId:r.sourceId,resourceId:r.resourceId,rootTaskId:r.rootTaskId,bootId:r.beforeBootId},{action:'restore',pointId:r.pointId});task.value=await readRootPointTask(r.taskId,binding,c.signal);message.value=task.value.state==='failed'?sandboxReason(task.value.error||'原任务未完成，请保留现场。'):'已查询原恢复任务，正在核对实际状态。';emit('refresh');await refresh()}catch(e){if(alive)message.value=e instanceof Error?e.message:'原任务暂不可读，保留原卷与恢复点'}finally{finish(c)}
}
async function focusStage(){await nextTick();const body=content.value?.closest('.storage-drawer-body,.ssb-modal-body');if(body)body.scrollTop=0;content.value?.focus({preventScroll:true})}
function rememberFocus(){returnFocus=document.activeElement instanceof HTMLElement?document.activeElement:undefined;returnScroll=content.value?.closest('.storage-drawer-body,.ssb-modal-body')?.scrollTop||0}
function openDelete(p:RecoveryPoint){if(!canDelete(p))return;rememberFocus();selected.value={...p};message.value='';view.value='delete';void focusStage()}
function clearPending(){try{saveRootPointPending(undefined)}catch{}pending.value=undefined}
function cancelled(){clearPending();message.value='尚未受理的提交已撤销，未取消已受理操作。';void refresh()}
async function found(id:string){if(!pending.value)return;const c=controller();try{const next=await readRootPointTask(id,pending.value,c.signal);if(!alive)return;task.value=next;pending.value={...pending.value,taskId:id};saveRootPointPending(pending.value);await refresh()}catch(e){if(alive)message.value=e instanceof Error?e.message:'原任务尚未核实'}finally{finish(c)}}
function schedule(){clearTimeout(timer);if(alive)timer=setTimeout(()=>{if(!document.hidden)void refresh();else schedule()},pending.value||props.restoration||status.value?.readState!=='fresh'?3000:30000)}
async function refresh(){if(refreshing||!alive)return;refreshing=true;const c=controller()
 try{
  const next=await readRootPoints(c.signal);if(!alive)return
  status.value={...mergeRecovery(status.value,next),readState:next.readState,sampledAt:next.sampledAt};error.value=''
  if(pending.value?.taskId){const current=await readRootPointTask(pending.value.taskId,pending.value,c.signal);if(!alive)return;task.value=current
   if(current.state==='failed'){emit('refresh');message.value=sandboxReason(current.error||current.steps.find(s=>s.error)?.error||'操作未完成，请查看原任务。');clearPending()}
   else if(rootPointObserved(current,pending.value,status.value)){message.value=pending.value.action==='delete'?'恢复点已删除，历史记录保留。':pending.value.action==='restore'?'系统已恢复并核实，所选恢复点已用于恢复，历史保留。':pending.value.action==='cleanup'?'所选恢复点已清理，历史保留。没有再次恢复或重启。':'恢复点已创建。';clearPending();emit('refresh')}
   else if(current.state==='succeeded')message.value='原任务已完成，正在核对实际恢复点记录。'
   else if(current.state==='interrupted')message.value='原任务已中断，请先查看并核对原任务；不会重新执行。'
  }
 }catch(e){if(alive)error.value=e instanceof Error?e.message:'恢复点暂不可读，保留原记录'}finally{finish(c);refreshing=false;schedule()}
}
async function submit(){if(actionDisabled.value)return
 if(queryOnly.value){await queryOriginal();return}
 if(view.value==='list'){rememberFocus();view.value='create';message.value='';await focusStage();return}
 busy.value=true;message.value='';const currentGeneration=generation,c=controller(60000);submission=c
 try{
  const draft={action:view.value==='cleanup'?'cleanup':view.value==='restore'?'restore':view.value==='delete'?'delete':'create',pointId:view.value==='cleanup'?props.restoration?.pointId:selected.value?.id,name:name.value,restoreTaskId:props.restoration?.taskId} as const,initial=rootPointBinding(props.owner,draft),ready=await preflightRootPoint(initial,c.signal),binding:RootPointBinding=bindRootPointReview(ready,initial)
  if(!alive||generation!==currentGeneration)return
  const record:RootPointPending={...binding,key:sandboxSubmissionKey()};saveRootPointPending(record);pending.value=record
  view.value='list';selected.value=undefined;name.value=''
  const accepted=await applyRootPoint(ready,binding,record.key,c.signal);if(!alive)return
  task.value=accepted;pending.value={...record,taskId:accepted.id};saveRootPointPending(pending.value);message.value='已受理，后台继续执行并核对结果。'
 }catch(e){if(alive&&generation===currentGeneration)message.value=(e instanceof Error?sandboxReason(e.message):'请求结果尚未确认')+(pending.value?'；保留提交标识，只查询原任务。':'；尚未发送实际操作，请重新核对。')}
 finally{finish(c);submission=undefined;if(alive){busy.value=false;schedule();if(pending.value)void refresh()}}
}
function back(){
 if(view.value==='list')return false
 const previous=view.value,pointID=selected.value?.id;generation++;submission?.abort();view.value='list';selected.value=undefined;message.value=''
 void nextTick(()=>{
  const body=content.value?.closest('.storage-drawer-body,.ssb-modal-body');if(body)body.scrollTop=returnScroll
  const fallback=previous==='cleanup'?content.value?.querySelector<HTMLElement>('[data-cleanup-entry]'):pointID?content.value?.querySelector<HTMLElement>('[data-point-id="'+pointID+'"] '+(previous==='restore'?'[data-restore-entry]':'button[aria-label]')):content.value
  const target=returnFocus?.isConnected?returnFocus:fallback
  ;(target instanceof HTMLButtonElement&&target.disabled?content.value:target)?.focus({preventScroll:true})
 });return true
}
function visible(){if(!document.hidden)void refresh()}
onMounted(()=>{document.addEventListener('visibilitychange',visible);void refresh()})
onBeforeUnmount(()=>{alive=false;generation++;clearTimeout(timer);controllers.forEach((deadline,c)=>{clearTimeout(deadline);c.abort()});controllers.clear();document.removeEventListener('visibilitychange',visible)})
const hasPending=computed(()=>!!pending.value)
defineExpose({editing,submit,back,actionLabel,actionDisabled,restoring,hasPending})
</script>
