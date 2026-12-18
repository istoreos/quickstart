<!-- DESIGN ONLY. Same simple select/confirm flow as one-click sandbox; memory mutations only. -->
<template>
 <div ref="content" class="ssb" tabindex="-1" data-sandbox-prototype :data-commit-phase="sandboxCommitReview.phase" :data-commit-source-blocked="sandboxCommitReview.retainedSource" :data-commit-submissions="sandboxCommitReview.submissions" :data-commit-reboots="sandboxCommitReview.reboots" :data-reset-submissions="sandboxResetReview.submissions" :data-reset-reboots="sandboxResetReview.reboots">
  <template v-if="view==='choose'&&!current">
   <p class="ssb-intro">将系统配置和软件改动保存在独立存储卷中，方便创建恢复点。</p>
   <div v-if="preferred" class="ssb-target"><small>已选存储卷</small><strong>{{selected?.volume.name||'原卷不可用'}}</strong><span v-if="selected">{{capacity(selected.volume.size)}} · {{selected.pool.name}} · {{selected.volume.filesystem?.format==='none'?'未格式化':selected.volume.filesystem?.format==='ext4'?'EXT4':'状态待核实'}}</span></div>
   <label v-else-if="candidates.length" class="sc-field">存储卷<select v-model="selectedId" aria-label="沙箱存储卷"><option value="">选择未格式化的卷</option><option v-for="item in candidates" :key="item.volume.id" :value="item.volume.id" :disabled="!!sandboxIssue(item.pool,item.volume)">{{item.volume.name}} · {{capacity(item.volume.size)}} · {{item.pool.name}} · 未格式化</option></select></label>
   <div v-else class="ssb-empty"><h3>还没有未格式化的存储卷</h3><p>创建一个卷，选择“仅创建卷，稍后设置”，再回来开启沙箱。</p><button @click="$emit('pools')">前往存储池与卷</button></div>
   <p v-if="selected" class="ssb-note">开启时自动初始化为 EXT4，挂载由系统管理，无需填写目录。</p>
   <p v-if="issue" class="ssb-warning" role="status">{{issue}}</p>
   <details class="ssb-secondary"><summary>沙箱保护哪些内容？</summary><p>保护系统配置和软件改动；独立挂载的 Docker、文件盘和 LightHost 主机数据不包含在内。原系统区保留必要的启动管理写入。</p></details>
  </template>
  <template v-else-if="view==='enable'&&selected">
   <h3>确认开启沙箱</h3><div class="ssb-target"><strong>{{selected.volume.name}}</strong><span>{{capacity(selected.volume.size)}} · {{selected.pool.name}}</span></div>
   <ol class="ssb-steps"><li>初始化此卷为 EXT4</li><li>由系统管理沙箱挂载</li><li>重启后启用并核对状态</li></ol><p class="ssb-warning">设备将重启。仅处理所选卷，其他卷与硬盘上的文件保留。</p><p v-if="issue" class="ssb-warning" role="alert">{{issue}}</p>
  </template>
  <template v-else-if="view==='point'">
   <h3>创建恢复点</h3><label class="sc-field">名称 <small>选填</small><input v-model.trim="pointName" maxlength="48" aria-label="沙箱恢复点名称" placeholder="例如：安装软件前"></label><p>保存当前沙箱卷的状态，方便之后恢复。</p><p class="ssb-note">不包含独立挂载的 Docker、文件盘和主机数据；同池恢复点不替代独立备份。</p><p v-if="pointIssue" class="ssb-warning" role="status">{{pointIssue}}</p>
  </template>
  <template v-else-if="view==='cleanup'">
   <h3>清理已用于恢复的点</h3><div class="ssb-target"><strong>{{current?.volume.name}}</strong><span>{{restorePoint?.name}}</span></div><p class="ssb-warning">系统恢复已经完成。本次仅删除这个已用于恢复的点并保留历史，不会再次恢复或重启。</p><p class="ssb-note">其他恢复点、当前系统与独立挂载数据保持现状。</p>
  </template>
  <template v-else-if="maintenance">
   <h3>{{maintenanceTitle}}</h3><div class="ssb-target"><strong>{{current?.volume.name}}</strong><span v-if="point">{{point.name}} · {{point.at}}</span></div><p class="ssb-warning">{{maintenanceImpact}}</p><p v-if="maintenance==='commit'" class="ssb-note">回写与恢复点不同；会修改原系统。沙箱卷恢复点无法撤销对基础系统的修改。</p><section v-if="maintenance==='reset'&&resetIssue" class="ssb-recovery" data-reset-config-blocked :data-reset-submissions="sandboxResetReview.submissions" :data-reset-reboots="sandboxResetReview.reboots" aria-label="重置前的独立存储检查"><p class="ssb-warning" role="status">{{resetIssue}}</p><p class="ssb-note">独立数据、当前沙箱和已有恢复点均保留；此处不会自动改写挂载配置。</p><p class="ssb-note">当前未提交重置，也未模拟重启。</p></section><section v-if="maintenance==='commit'&&commitSourceIssue" class="ssb-recovery" data-commit-source-blocked aria-label="回写前的来源检查"><p class="ssb-warning" role="status">{{commitSourceIssue}}</p><p class="ssb-note">原目录、当前沙箱、恢复点和正在使用的 Docker 数据目录均保留。不会自动删除或移动原目录。</p><p class="ssb-note">尚未提交回写，未创建回写任务，也未请求重启。</p><details class="ssb-secondary"><summary>查看检查原因</summary><p>原目录中含当前回写不支持的特殊文件。请保留现状，不直接删除这些文件或强行继续。</p></details></section><p v-if="maintenance==='restore'" class="ssb-note">恢复需要重启，网络与系统配置也可能回到当时状态。独立挂载的数据保持现状。</p><p v-if="manageIssue" class="ssb-warning" role="status">{{manageIssue}}</p>
  </template>
  <template v-else-if="current">
   <span class="ssb-state" :class="{warning:sandbox.state==='failed'||restorePending||commitPending}">{{stateLabel}}</span><dl class="ssb-facts"><dt>存储卷</dt><dd>{{current.volume.name}} · {{capacity(current.volume.size)}}</dd><dt>所属</dt><dd>{{current.pool.name}}</dd><dt>文件系统</dt><dd>{{current.volume.filesystem?.format==='ext4'?'EXT4':'未格式化'}}</dd><dt>挂载</dt><dd>{{commitPending?'启动来源待核实 · 暂不启用沙箱卷':sandboxRestore.phase==='unknown'?'正在核对原任务':sandboxRestore.phase==='interrupted'?'基础系统运行 · 沙箱卷未启用':sandbox.state==='running'?'系统管理 · /ext_overlay':sandbox.state==='starting'?'系统正在准备':'未启用 · 系统保留关联'}}</dd></dl>
   <p v-if="sandbox.message" class="ssb-result" role="status">{{sandbox.message}}</p>
   <section v-if="commitPending" class="ssb-recovery" data-commit-pending aria-label="回写任务状态"><p class="ssb-warning">{{sandboxCommitReview.phase==='cleanup'?'不再次回写基础系统，不直接启用可能只清理了部分内容的卷。':sandboxCommitReview.phase==='unknown'?'受理结果未知不代表失败，请勿重新提交。':'恢复点不能撤销对基础系统的修改；不承诺自动回滚，也不直接启用尚未核实的卷。'}}</p><p class="ssb-note">保留原卷、恢复点与任务，核对完成前暂停其他沙箱修改。不自动回写、清理或重启，也不提供忽略继续。</p><p v-if="sandboxCommitReview.notice" role="status">{{sandboxCommitReview.notice}}</p><details class="ssb-secondary"><summary>原回写任务与核对记录</summary><p>原任务：{{sandboxCommitReview.task}}<br>本页查询：{{sandboxCommitReview.queries}} 次 · 新提交：{{sandboxCommitReview.submissions}} 次 · 再次重启：{{sandboxCommitReview.reboots}} 次</p><p>交互提案，尚待人工确认；仅内存演示，不发送设备请求。</p></details></section>
   <section v-if="restorePending" class="ssb-recovery" aria-label="恢复任务状态"><p class="ssb-warning">{{sandboxRestore.phase==='unknown'?'请勿重新提交恢复；受理结果未知不代表失败。':sandboxRestore.phase==='interrupted'?'不自动回滚，也不直接启用可能只恢复了部分内容的卷。请保留现场并查看原任务。':'当前系统已核实来自这次恢复。清理完成前，暂不能执行其他沙箱操作。'}}</p><button v-if="sandboxRestore.phase==='cleanup'" data-cleanup-entry @click="openCleanup">清理所选恢复点</button><p v-if="sandboxRestore.notice" role="status">{{sandboxRestore.notice}}</p><details class="ssb-secondary"><summary>原任务与核对记录</summary><p>原恢复任务：{{sandboxRestore.task}}<br>恢复来源：{{restorePoint?.name}}<br>查询次数：{{sandboxRestore.queries}} · 清理次数：{{sandboxRestore.cleanupWrites}}</p><p>交互提案，尚待确认；此页仅内存演示，不发送设备请求。</p></details></section>
   <p v-if="workbench.busy" class="ssb-note">此处模拟启用和重启，不会重启真实设备。返回后任务继续保留。</p>
   <p v-if="manageIssue&&!restorePending&&!commitPending" class="ssb-warning" role="status">{{manageIssue}}</p>
   <template v-if="sandbox.state==='running'||sandbox.state==='stopped'"><div class="ssb-section-title"><h3>恢复点</h3><small>{{commitPending?points.length:availablePoints.length}} 个</small></div><div v-if="!visiblePoints.length" class="ssb-empty">尚无恢复点</div><article v-for="item in visiblePoints" :key="item.id" class="ssb-point"><div><strong>{{item.name}}</strong><small>{{item.at}}</small><small v-if="commitPending||item.state!=='available'||item.baseline!==sandbox.baseline">{{pointState(item)}}</small></div><button :disabled="sandbox.state!=='running'||item.state!=='available'||item.baseline!==sandbox.baseline||!!manageIssue" @click="point=item;maintenance='restore';view='maintenance'">恢复</button><button :disabled="item.state!=='available'||!!manageIssue" :aria-label="'删除恢复点 '+item.name" @click="point=item;maintenance='delete';view='maintenance'">⋯</button></article><button v-if="points.length>pointLimit" class="ssb-link" @click="pointLimit+=5">显示更多</button></template>
   <details v-if="deletedPoints.length" class="ssb-secondary"><summary>已删除的恢复点记录</summary><p v-for="item in deletedPoints" :key="item.id">{{item.name}} · 已删除</p></details>
   <details v-if="sandbox.state==='running'||sandbox.state==='stopped'" class="ssb-secondary" data-sandbox-more><summary>更多维护</summary><template v-if="sandbox.state==='running'"><button @click="openMaintenance('exit')" :disabled="!!manageIssue">退出沙箱</button><button data-reset-maintenance-entry @click="openMaintenance('reset')" :disabled="!!manageIssue">重置沙箱</button><button data-commit-maintenance-entry @click="openMaintenance('commit')" :disabled="!!manageIssue">回写基础系统</button></template><template v-else><button :disabled="!!manageIssue||!!current.volume.snapshots" @click="openMaintenance('release')">解除沙箱关联</button><p>退出后保留卷、文件和恢复点。解除关联后可作普通文件存储；请先删除仍保留的恢复点。</p></template></details>
   <details class="ssb-secondary"><summary>保护范围与技术信息</summary><p>系统改动保存在此卷；独立挂载的 Docker、文件盘与主机数据分别管理。原系统区保留必要的启动控制写入。</p><p>目录由沙箱模块管理；卷名不决定用途。此处所有状态和恢复点都是设计示例，实际接入由后端负责。</p></details>
  </template>
  <p v-if="message" class="ssb-warning" role="status">{{message}}</p>
 </div>
</template>
<script setup lang="ts">
import {computed,nextTick,ref,watch} from 'vue'
import {workbench} from './storageWorkbenchPrototype'
import {reviewCapacity as capacity,type ReviewPool} from './storagePoolsReviewPrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'
import {sandbox,sandboxCommitReview,sandboxCommitSourceIssue,sandboxCommitPending,querySandboxCommit,sandboxResetReview,sandboxResetIssue,sandboxRestore,querySandboxRestore,cleanupSandboxRestore,sandboxVolume,sandboxCandidates,sandboxIssue,sandboxManageIssue,enableSandbox,createSandboxPoint,maintainSandbox,deleteSandboxPoint,releaseSandbox,type SandboxPoint,type SandboxMaintenance} from './storageSandboxPrototype'
const props=defineProps<{preferred?:string}>(),emit=defineEmits<{pools:[];released:[]}>()
const content=ref<HTMLElement>()
const current=computed(sandboxVolume),candidates=computed(sandboxCandidates),selectedId=ref(props.preferred||''),view=ref('choose'),pointName=ref(''),pointLimit=ref(5),point=ref<SandboxPoint>(),maintenance=ref<SandboxMaintenance|'delete'|'release'|''>(''),message=ref('')
const selected=computed(()=>{for(const pool of workbench.pools as ReviewPool[]){const volume=pool.volumes.find(v=>v.id===selectedId.value);if(volume)return {pool,volume}}})
watch(candidates,list=>{if(!props.preferred&&!selectedId.value){const first=list.find(c=>!sandboxIssue(c.pool,c.volume));if(first)selectedId.value=first.volume.id}},{immediate:true})
const issue=computed(()=>selected.value?sandboxIssue(selected.value.pool,selected.value.volume):requireFeatures(['sandbox','lvm','thin','ext4','mount'])||(props.preferred?'原卷不可用，请返回重新选择。':candidates.value.length?sandboxIssue(candidates.value[0].pool,candidates.value[0].volume)||'请选择未格式化的存储卷。':''))
const resetIssue=computed(sandboxResetIssue),commitSourceIssue=computed(sandboxCommitSourceIssue)
const manageIssue=computed(()=>current.value?sandboxManageIssue():''),pointIssue=computed(()=>manageIssue.value||requireFeatures(['freeze']))
const deletedPoints=computed(()=>sandbox.points.filter(p=>p.volume===sandbox.volume&&p.state==='deleted'))
const points=computed(()=>sandbox.points.filter(p=>p.volume===sandbox.volume&&p.state!=='deleted')),visiblePoints=computed(()=>points.value.slice(0,pointLimit.value)),availablePoints=computed(()=>points.value.filter(p=>p.state==='available'&&p.baseline===sandbox.baseline))
const commitPending=computed(sandboxCommitPending)
const restorePending=computed(()=>['unknown','interrupted','cleanup'].includes(sandboxRestore.phase)),restorePoint=computed(()=>sandbox.points.find(p=>p.id===sandboxRestore.point))
const stateLabel=computed(()=>commitPending.value?({none:'',unknown:'回写受理待核实',interrupted:'回写中断',cleanup:'回写后清理未完成'}[sandboxCommitReview.phase]):sandboxRestore.phase==='unknown'?'恢复受理待核实':sandboxRestore.phase==='interrupted'?'恢复中断':sandboxRestore.phase==='cleanup'?'使用中 · 待清理恢复点':({off:'未开启',starting:'正在开启',running:'使用中',stopped:'已退出',failed:'开启未完成'}[sandbox.state]))
function pointState(p:SandboxPoint){return commitPending.value&&sandboxCommitReview.phase!=='cleanup'?'已保留 · 待核实基础系统':p.state==='used'?'已用于恢复 · 历史保留':p.baseline!==sandbox.baseline?'基础系统已变化 · 仅供查看':'可恢复'}
let reviewReturnAction:''|'reset'|'commit'='',reviewReturnScroll=0
function openMaintenance(value:typeof maintenance.value){if(value==='reset'||value==='commit')reviewReturnScroll=content.value?.closest('.sc-body,.ssb-modal-body')?.scrollTop||0;maintenance.value=value;view.value='maintenance'}
const maintenanceTitle=computed(()=>({exit:'退出沙箱',reset:'重置沙箱',commit:'回写基础系统',restore:'恢复沙箱',delete:'删除恢复点',release:'解除沙箱关联','':''}[maintenance.value]))
const maintenanceImpact=computed(()=>({exit:'重启后退出沙箱。保留此卷、文件与恢复点，不再作为当前系统的可写层。',reset:'清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。',commit:'将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。',restore:'将沙箱恢复到此时间点并重启。本次恢复后，此恢复点标记为已用于恢复，历史保留。',delete:'永久删除这个恢复点，不删除当前卷或文件。',release:'移除沙箱关联，保留 EXT4 和文件。之后可以在存储卷详情中正常挂载。','':''}[maintenance.value]))
const actionLabel=computed(()=>maintenance.value==='commit'&&commitSourceIssue.value?'暂不能回写':maintenance.value==='reset'&&resetIssue.value?'暂不能重置':workbench.busy?'正在处理…':commitPending.value?'查询原回写任务':view.value==='cleanup'?'确认清理':restorePending.value?'查询原恢复任务':maintenance.value?maintenance.value==='delete'?'确认删除':maintenance.value==='release'?'解除关联':maintenanceTitle.value+'并重启（演示）':view.value==='enable'?'开启并重启（演示）':view.value==='point'?'创建恢复点（演示）':!current.value?'开启沙箱':sandbox.state==='running'?'创建恢复点':sandbox.state==='stopped'?'重新开启（演示）':sandbox.state==='failed'?'继续开启（演示）':'')
const actionDisabled=computed(()=>workbench.busy||(!restorePending.value&&!commitPending.value&&(!current.value?!selected.value||!!issue.value:maintenance.value?!!manageIssue.value||maintenance.value==='reset'&&!!resetIssue.value||maintenance.value==='commit'&&!!commitSourceIssue.value:view.value==='point'||sandbox.state==='running'?!!pointIssue.value:!!manageIssue.value)))
async function submit(){
 if(actionDisabled.value)return;message.value=''
 if(commitPending.value){querySandboxCommit();return}
 if(view.value==='cleanup'){if(await cleanupSandboxRestore())view.value='choose';return}
 if(restorePending.value){querySandboxRestore();return}
 if(maintenance.value){const action=maintenance.value;let ok=false;if(action==='delete')ok=!!point.value&&deleteSandboxPoint(point.value);else if(action==='release')ok=releaseSandbox();else ok=await maintainSandbox(action,point.value);if(ok){maintenance.value='';view.value='choose';if(action==='release')emit('released')}else message.value='状态已变化，请返回核对。';return}
 if(view.value==='point'){if(createSandboxPoint(pointName.value)){view.value='choose';pointName.value=''}return}
 if(current.value){if(sandbox.state==='running'){view.value='point';return}await enableSandbox(current.value.pool,current.value.volume);return}
 if(view.value==='choose'){view.value='enable';return}
 if(selected.value){view.value='choose';await enableSandbox(selected.value.pool,selected.value.volume)}
}
let cleanupReturnFocus=false,cleanupReturnScroll=0
function openCleanup(){cleanupReturnScroll=content.value?.closest('.sc-body,.ssb-modal-body')?.scrollTop||0;view.value='cleanup'}
function back(){const cleanup=view.value==='cleanup';reviewReturnAction=maintenance.value==='reset'||maintenance.value==='commit'?maintenance.value:'';if(view.value!=='choose'){view.value='choose';maintenance.value='';message.value='';cleanupReturnFocus=cleanup;return true}return false}
watch([view,maintenance,()=>sandbox.state],async()=>{await nextTick();const body=content.value?.closest('.sc-body,.ssb-modal-body');if(cleanupReturnFocus){cleanupReturnFocus=false;if(body)body.scrollTop=cleanupReturnScroll;content.value?.querySelector<HTMLButtonElement>('[data-cleanup-entry]')?.focus({preventScroll:true})}else if(reviewReturnAction){const action=reviewReturnAction;reviewReturnAction='';const more=content.value?.querySelector<HTMLDetailsElement>('[data-sandbox-more]');if(more)more.open=true;if(body)body.scrollTop=reviewReturnScroll;content.value?.querySelector<HTMLButtonElement>('[data-'+action+'-maintenance-entry]')?.focus({preventScroll:true})}else{if(body)body.scrollTop=0;content.value?.focus({preventScroll:true})}})
defineExpose({back,submit,actionLabel,actionDisabled})
</script>
<style src="./storageSandboxPrototype.css"></style>
