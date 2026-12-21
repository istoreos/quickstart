<template>
  <section ref="root" data-storage-docker :aria-busy="busy">
    <template v-if="props.classic">
      <div class="docker-classic" data-docker-classic>
        <h2>{{ $gettext('Docker迁移向导') }}</h2>
        <StoragePendingSubmission v-if="pending&&!submitting" :submission-key="pending" query-only @found="found" @cancelled="clearPending" />
        <template v-else-if="taskId">
          <div class="classic-result" role="status"><span><i v-if="taskRunning" class="docker-spinner" aria-hidden="true" />{{ taskRunning?'':taskVerified?'✓':'!' }}</span><strong>{{ taskRunning?(taskStep||$gettext('后台迁移中…')):taskVerified?$gettext('Docker 迁移已完成'):$gettext('迁移未完成或待核对') }}</strong><p>{{ progressIssue|| (taskRunning?$gettext('任务仍在后台执行；关闭窗口不会取消任务。'):taskVerified?$gettext('已核实 Docker 正在使用新目录，原目录保留。'):$gettext('请查看失败步骤或重新读取 Docker 状态。')) }}</p><router-link :to="{path:'/storage',query:{tab:'jobs',task:taskId}}">{{ $gettext('查看任务进度') }}</router-link></div>
          <div class="classic-actions"><button type="button" class="classic-secondary" @click="props.onClose?.()">{{ $gettext('确定') }}</button></div>
        </template>
        <template v-else-if="preview">
          <h3 ref="reviewHeading" tabindex="-1">{{ $gettext('确认迁移位置') }}</h3>
          <p class="classic-intro">{{ modeSummary(preview.mode) }}</p>
          <dl class="classic-summary"><dt>{{ $gettext('Docker根目录：') }}</dt><dd>{{ preview.source.path }}</dd><dt>{{ $gettext('迁移到：') }}</dt><dd>{{ preview.target.path }}</dd><dt>{{ $gettext('所需 / 可用空间') }}</dt><dd>{{ capacityLabel(preview.requiredBytes) }} / {{ capacityLabel(preview.availableBytes) }}</dd></dl>
          <p v-if="preview.backupPath" class="classic-note">{{ $gettext('目标旧数据保留在：') }}{{ preview.backupPath }}</p>
          <label class="storage-check"><input v-model="acknowledged" :disabled="submitting" type="checkbox" />{{ $gettext('我已核对目标位置和停机影响。') }}</label>
          <p v-if="confirmationBlockedReason" class="storage-notice" role="status">{{ confirmationBlockedReason }}</p>
          <p v-if="error" class="storage-notice" role="alert">{{ friendlyError }}</p>
          <div class="classic-actions"><button class="primary" type="button" :disabled="!canReview||!acknowledged||submitting" @click="apply">{{ submitting?$gettext('正在提交…'):$gettext('确定迁移') }}</button><button class="classic-secondary" type="button" :disabled="submitting" @click="back">{{ $gettext('返回') }}</button></div>
        </template>
        <template v-else>
          <p class="classic-intro">{{ $gettext('当系统根目录空间不足时，可将 Docker 根目录迁移到外置硬盘，以保证系统正常运行（目标分区不支持 NTFS、FAT 等文件系统）。') }}</p>
          <div class="classic-row"><strong>{{ $gettext('Docker根目录：') }}</strong><span>{{ status?.runtime?.path||$gettext('正在读取…') }}</span></div>
          <template v-if="incomplete">
            <div class="classic-row"><strong>{{ $gettext('迁移到：') }}</strong><span>{{ status?.handoff?.parameters.target.path }}</span></div>
            <p class="classic-note">{{ $gettext('上次迁移尚未完成。保留原目标位置，核对后继续未完成的步骤。') }}</p>
          </template>
          <template v-else>
            <label class="classic-target">{{ $gettext('迁移到：') }}
              <select ref="targetSelect" v-model="resourceId" :disabled="busy||!canPlan" aria-label="迁移到">
                <option value="">{{ $gettext('请选择迁移路径') }}</option>
                <option v-for="item in classicCandidates" :key="item.resource.id" :value="item.resource.id">{{ item.resource.mounts[0] }}/docker</option>
              </select>
            </label>
            <p v-if="!classicCandidates.length" class="classic-note">{{ $gettext('没有可用的 EXT4 目标。请先在磁盘管理中准备并挂载数据分区。') }}</p>
            <details v-if="selected" class="classic-custom"><summary>{{ $gettext('自定义目标目录') }}</summary><label class="storage-field">{{ $gettext('Docker 目标目录') }}<input v-model.trim="targetPath" :disabled="busy||!canPlan" :placeholder="selected.mounts[0]+'/docker'" /></label></details>
            <fieldset v-if="selected" class="docker-mode"><legend>{{ $gettext('如何使用目标目录') }}</legend><label><input v-model="mode" type="radio" value="copy" :disabled="busy" @change="modeTouched=true" />{{ $gettext('迁移当前数据') }}</label><label><input v-model="mode" type="radio" value="switch" :disabled="busy" @change="modeTouched=true" />{{ $gettext('仅修改目录（不复制旧数据）') }}</label><label><input v-model="mode" type="radio" value="replace" :disabled="busy" @change="modeTouched=true" />{{ $gettext('保留目标旧数据，再覆盖迁移') }}</label></fieldset>
            <p v-if="resourceId&&selectedIssue" class="storage-notice">{{ selectedIssue }}</p>
          </template>
          <p v-if="availabilityIssue" class="storage-notice" role="status"><i v-if="statusBusy" class="docker-spinner" aria-hidden="true" /> {{ availabilityIssue }}</p>
          <p v-if="error" class="storage-notice" role="alert">{{ friendlyError }}</p>
          <div class="classic-actions"><button v-if="statusFresh&&!classicCandidates.length&&!incomplete" class="primary" type="button" @click="props.onClose?.()">{{ $gettext('确定') }}</button><template v-else><button ref="planButton" class="primary" type="button" :disabled="!canReview" @click="preflight">{{ planBusy?$gettext('正在核对…'):incomplete?$gettext('核对并继续原迁移'):$gettext('确定') }}</button><button class="classic-secondary" type="button" @click="props.onClose?.()">{{ $gettext('取消') }}</button></template></div>
        </template>
      </div>
    </template>
    <template v-else>
    <p v-if="error" class="storage-notice" role="alert">{{ error }}</p>
    <p v-if="availabilityIssue" class="storage-notice" role="status"><i v-if="statusBusy" class="docker-spinner" aria-hidden="true" /> {{ availabilityIssue }}</p>
    <details v-if="status?.reason" class="docker-secondary"><summary>{{ $gettext('诊断详情') }}</summary><p>{{ status.reason }}</p></details>

    <template v-if="!editing&&!preview">
      <span class="docker-tag">{{ $gettext('Docker 当前存储') }}</span>
      <dl v-if="status"><dt>{{ $gettext('data-root') }}</dt><dd>{{ status.runtime?.path || $gettext('尚未核实') }}</dd><dt>{{ $gettext('当前文件逻辑大小') }}</dt><dd>{{ status.runtime?.bytesKnown===false?$gettext('制定迁移计划时计算'):capacityLabel(status.runtime?.bytes) }}</dd><dt>{{ $gettext('应用运行') }}</dt><dd>{{ status.ready?$gettext('已核实当前接入'):status.runtime?.running?$gettext('Docker 正在运行；新接入尚未核实'):$gettext('未核实运行') }}</dd><dt>{{ $gettext('新存储接入') }}</dt><dd>{{ $gettext('创建卷不会自动切换当前目录') }}</dd></dl>
      <p v-if="status?.recovery">{{ status.recovery }}</p>
      <details v-if="status?.handoff" class="docker-secondary"><summary>{{ $gettext('原迁移记录与保留位置') }}</summary><dl><dt>{{ $gettext('迁移阶段') }}</dt><dd>{{ status.handoff.phase==='active'?$gettext('当前存储已接入'):status.handoff.phase }}</dd><dt>{{ $gettext('原目录（保留）') }}</dt><dd>{{ status.handoff.parameters.source.path }}</dd><dt>{{ $gettext('目标目录 / UUID') }}</dt><dd>{{ status.handoff.parameters.target.path }} · {{ status.handoff.parameters.target.uuid }}</dd></dl></details>
    </template>

    <StoragePendingSubmission v-if="pending&&!submitting" :submission-key="pending" query-only @found="found" @cancelled="clearPending" />
    <p v-else-if="taskId" class="storage-notice" role="status"><i v-if="taskRunning" class="docker-spinner" aria-hidden="true" />{{ taskRunning?(taskStep||$gettext('后台迁移中…')):taskVerified?$gettext('Docker 迁移已完成'):$gettext('迁移未完成或待核对') }}。{{ progressIssue|| (taskRunning?$gettext('任务仍在后台执行；关闭窗口不会取消任务。'):taskVerified?$gettext('已核实 Docker 正在使用新目录，原目录保留。'):$gettext('请查看失败步骤或重新读取 Docker 状态。')) }} <router-link :to="{path:'/storage',query:{tab:'jobs',task:taskId}}">{{ $gettext('查看原迁移任务') }}</router-link></p>
    <template v-else>
      <template v-if="!editing&&!preview">
        <div class="docker-actions"><button ref="entryButton" class="primary" :disabled="!canPlan" @click="begin">{{ incomplete?$gettext('核对并继续原迁移'):status?.runtime?$gettext('更换 Docker 存储'):$gettext('接入 Docker 存储') }}</button><button :disabled="busy" @click="refresh">{{ $gettext('重新读取 Docker 状态') }}</button></div>
        <p class="docker-muted">{{ $gettext('普通 EXT4、已挂载通用卷或历史 Docker 卷均可使用。外部 bind mount 不包含在 data-root 迁移中，需要另外备份。') }}</p>
        <router-link v-if="statusFresh&&!incomplete&&!status?.runtime?.running" to="/">{{ $gettext('返回首页管理 Docker 服务') }}</router-link>
      </template>
      <form v-else @submit.prevent="preview?apply():preflight()">
        <button type="button" class="docker-back" @click="returnToStatus">{{ $gettext('‹ 返回存储状态') }}</button>
        <template v-if="!preview">
          <p v-if="incomplete">{{ $gettext('仅继续原迁移的未完成阶段；保留原位置，重新核对身份和外部配置，不自动回退。') }}</p>
          <template v-else>
            <label class="storage-field">{{ $gettext('目标文件存储') }}<select ref="targetSelect" aria-label="目标 EXT4 文件系统" v-model="resourceId" :disabled="busy||!canPlan"><option value="">{{ $gettext('选择已核实的 EXT4 文件系统') }}</option><option v-for="item in candidates" :key="item.resource.id" :value="item.resource.id" :disabled="!!item.reason">{{ item.resource.currentPath||item.resource.name }} · {{ capacityLabel(item.resource.capacity.filesystemBytes) }}{{ item.reason?' · '+item.reason:'' }}</option></select></label>
            <p v-if="selected?.mounts.length" class="docker-muted">{{ $gettext('当前挂载位置') }}：{{ selected.mounts.join('、') }}</p>
            <details v-else-if="selected" class="docker-secondary"><summary>{{ $gettext('挂载位置（可选）') }}</summary><label class="storage-field">{{ $gettext('手动挂载位置') }}<input v-model.trim="mountPoint" :disabled="busy||!canPlan" placeholder="/mnt" /></label><p>{{ $gettext('留空由后端按实际规则生成；手动设置推荐 /mnt 下的独立目录。统一核对将显示实际位置。') }}</p></details>
            <label class="storage-field">{{ $gettext('Docker 目标目录') }}<input v-model.trim="targetPath" :disabled="busy||!canPlan" :placeholder="selected&&!selected.mounts.length?$gettext('留空由后端生成'):''" /></label>
            <fieldset v-if="selected" class="docker-mode"><legend>{{ $gettext('如何使用目标目录') }}</legend><label><input v-model="mode" type="radio" value="copy" :disabled="busy" @change="modeTouched=true" />{{ $gettext('迁移当前数据') }}</label><label><input v-model="mode" type="radio" value="switch" :disabled="busy" @change="modeTouched=true" />{{ $gettext('仅修改目录（不复制旧数据）') }}</label><label><input v-model="mode" type="radio" value="replace" :disabled="busy" @change="modeTouched=true" />{{ $gettext('保留目标旧数据，再覆盖迁移') }}</label></fieldset>
            <p v-if="selectedIssue" class="storage-notice">{{ selectedIssue }}</p>
          </template>
          <p>{{ modeSummary(mode) }}</p>
          <button ref="planButton" class="primary" :disabled="!canReview" type="submit">{{ planBusy?$gettext('正在核对…'):incomplete?$gettext('核对并继续原迁移'):$gettext('核对迁移计划') }}</button>
        </template>
        <template v-else>
          <h3 ref="reviewHeading" tabindex="-1">{{ $gettext('统一核对') }}</h3>
          <p>{{ modeSummary(preview.mode) }}</p>
          <dl><dt>{{ $gettext('原位置（保留）') }}</dt><dd>{{ preview.source.path }} · {{ preview.source.uuid }}</dd><dt>{{ $gettext('新位置 / UUID') }}</dt><dd>{{ preview.target.path }} · {{ preview.target.uuid }}</dd><dt>{{ $gettext('目标挂载位置') }}</dt><dd>{{ preview.target.mountPoint }}</dd><dt>{{ $gettext('所需 / 可用空间') }}</dt><dd>{{ capacityLabel(preview.requiredBytes) }} / {{ capacityLabel(preview.availableBytes) }}</dd><dt>{{ $gettext('有效至') }}</dt><dd>{{ preview.plan.expiresAt }}</dd></dl>
          <p v-if="preview.backupPath">{{ $gettext('目标旧数据保留在：') }}{{ preview.backupPath }}</p>
          <p v-if="preview.availableBytes===null">{{ $gettext('目标尚未挂载；挂载后再次核对真实可用空间，不足时停止，不切换当前目录。') }}</p>
          <ol><li v-for="step in preview.steps" :key="step">{{ step }}</li></ol>
          <p>{{ $gettext('失败会停止后续步骤，不自动回滚。切换后的新写入可能与原目录不同，恢复时不能直接覆盖或回退。任务已接收后，关闭窗口不取消后台执行。') }}</p>
          <label class="storage-check"><input v-model="acknowledged" :disabled="submitting" type="checkbox" />{{ preview.mode==='switch'&&preview.targetContents==='empty'&&previewWorkloadEmpty?$gettext('我已核对新目录、UUID 与 Docker 重启影响；旧目录保留，不复制旧数据。'):$gettext('我已核对目录、UUID、容量与停机影响，并准备了独立备份。') }}</label>
          <p v-if="confirmationBlockedReason" class="storage-notice" role="status">{{ confirmationBlockedReason }}</p>
          <div class="docker-actions"><button type="button" :disabled="submitting" @click="back">{{ $gettext('返回修改') }}</button><button class="primary" type="submit" :disabled="!canReview||!acknowledged||submitting">{{ submitting?$gettext('正在提交…'):$gettext('确认执行 Docker 迁移') }}</button></div>
        </template>
      </form>
    </template>
    </template>
  </section>
</template>
<script setup lang="ts">
import {computed,nextTick,onBeforeUnmount,onMounted,ref,watch} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import {useStorageQuery} from './useStorageQuery'
import {capacityLabel,storageReviewKey,type StorageResource} from './types'
import {applyDocker,planDocker,readDockerStatus,readDockerTask,recommendedDockerMode,verifyDockerPreview,type DockerDraft,type DockerMode,type DockerPreview,type DockerStatus} from './dockerClient'
import {Ext4RejectedError} from './ext4Client'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import {dockerTargetIssue} from './dockerTarget'
const props=defineProps<{preferredResourceId?:string;classic?:boolean;onClose?:()=>void}>(),{$gettext}=useGettext(),query=useStorageQuery()
const root=ref<HTMLElement>(),entryButton=ref<HTMLButtonElement>(),targetSelect=ref<HTMLSelectElement>(),planButton=ref<HTMLButtonElement>(),reviewHeading=ref<HTMLElement>()
const editing=ref(false),statusFresh=ref(false)
const status=ref<DockerStatus|null>(null),preview=ref<DockerPreview|null>(null),statusBusy=ref(false),planBusy=ref(false),submitting=ref(false),error=ref(''),resourceId=ref(props.preferredResourceId||''),mountPoint=ref(''),targetPath=ref(''),mode=ref<DockerMode>('copy'),acknowledged=ref(false),taskId=ref('')
const modeTouched=ref(false)
const previewWorkloadEmpty=computed(()=>{const request=preview.value?.plan.request as {parameters?:{runtime?:{workloadKnown?:boolean;workloadEmpty?:boolean}}}|undefined;return request?.parameters?.runtime?.workloadKnown===true&&request.parameters.runtime.workloadEmpty===true})
const busy=computed(()=>statusBusy.value||planBusy.value||submitting.value)
const taskState=ref('queued'),taskStep=ref(''),progressIssue=ref(''),taskVerified=ref(false),taskRunning=computed(()=>['queued','running'].includes(taskState.value))
let taskTimer:ReturnType<typeof setTimeout>|undefined,taskController:AbortController|undefined
async function pollTask(){
 if(disposed||!taskId.value)return
 taskController=new AbortController()
 try{
  const task=await readDockerTask(taskId.value,taskController.signal)
  if(disposed)return
  taskState.value=task.state
  const failed=task.steps.find(step=>step.state==='failed')
  taskStep.value=task.steps.find(step=>step.state==='running')?.name||''
  progressIssue.value=failed?failed.name+'：'+(failed.error==='APP_VOLUME_TARGET_APPLICATION_BUSY'?$gettext('旧任务使用了过时的目标校验；请重新核对并继续原迁移。'):failed.error||$gettext('执行失败')):''
  if(!taskRunning.value){
   try{
    const actual=await readDockerStatus(taskController.signal)
    if(disposed)return
    status.value=actual
    statusFresh.value=true
    taskVerified.value=task.state==='succeeded'&&actual.ready&&actual.handoff?.phase==='active'&&actual.runtime?.path===task.targetPath&&actual.handoff.parameters.target.path===task.targetPath
    if(task.state==='succeeded'&&!taskVerified.value)progressIssue.value=$gettext('任务已结束，但 Docker 实际目录尚未核实为目标目录。')
    window.dispatchEvent(new Event('quickstart:docker-status-changed'))
   }catch(e){
    if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))progressIssue.value=progressIssue.value||$gettext('任务已结束，但 Docker 状态暂不可读，请重新核对。')
   }
  }
 }catch(e){
  if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))progressIssue.value=$gettext('进度暂不可读，请到任务记录核对。')
 }finally{
  if(!disposed&&taskRunning.value)taskTimer=setTimeout(()=>void pollTask(),progressIssue.value?5000:2000)
 }
}
watch(taskId,id=>{clearTimeout(taskTimer);taskController?.abort();if(id){taskState.value='queued';taskStep.value='';progressIssue.value='';taskVerified.value=false;void pollTask()}})
const pendingStore='quickstart.storage.docker.pending.v1'
function stored(){try{const key=sessionStorage.getItem(pendingStore)||'';return /^[a-f0-9]{32}$/.test(key)?key:''}catch{return ''}}
const pending=ref(stored());let controller:AbortController|undefined,statusController:AbortController|undefined,disposed=false,generation=0,statusGeneration=0,key=''
const canManage=computed(()=>query.state.readState==='fresh'&&!!query.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready'))
const candidates=computed(()=>{const resources=query.state.snapshot?.resources||[];return resources.filter(r=>r.kind==='filesystem'&&r.filesystem==='ext4').map(r=>({resource:r,reason:reason(r,resources)}))})
const reason=(r:StorageResource,resources:StorageResource[])=>$gettext(dockerTargetIssue(r,resources))
// Size depends on the operation: switch needs little free space, while copy
// must fit the source. Let the signed backend plan decide with live capacity.
const classicCandidates=computed(()=>candidates.value.filter(({resource,reason})=>!reason&&resource.mounts.length===1&&Number(resource.capacity?.filesystemBytes||0)>0&&!status.value?.runtime?.path.startsWith(resource.mounts[0]+'/')))
const selected=computed(()=>candidates.value.find(c=>c.resource.id===resourceId.value)?.resource)
const selectedIssue=computed(()=>props.classic&&resourceId.value&&!classicCandidates.value.some(c=>c.resource.id===resourceId.value)?$gettext('该目标现在不可用，请重新选择。'):candidates.value.find(c=>c.resource.id===resourceId.value)?.reason||(!selected.value?$gettext('请选择已核实的 EXT4 文件系统。'):''))
const friendlyError=computed(()=>error.value.includes('APP_VOLUME_TARGET_NOT_EMPTY')?$gettext('目标已有数据。可选择“只切换路径”使用原有 Docker 数据，或“保留目标旧数据，再覆盖迁移”。'):error.value)
function modeSummary(value:DockerMode){
 if(value==='switch'){
  if(preview.value?.targetContents==='docker')return $gettext('切换到已有 Docker 数据目录，不复制当前目录；当前目录保留，Docker 会短暂停止。')
  if(preview.value?.targetContents==='empty'&&previewWorkloadEmpty.value||!preview.value&&status.value?.runtime?.workloadEmpty===true)return $gettext('仅修改 Docker 目录，不复制旧数据；会短暂停止 Docker，旧目录保留。')
  return $gettext('仅切换 Docker 目录，不复制旧数据。空目标会作为全新 Docker 目录，旧容器、镜像和卷不会在新目录出现；旧目录保留。')
 }
 return value==='replace'?$gettext('先保留目标旧数据，再复制当前 Docker 数据。操作期间 Docker 会暂停，当前源目录也会保留。'):$gettext('暂停 Docker，复制当前数据到空目标目录；原目录保留。')
}
const incomplete=computed(()=>!!status.value?.handoff&&status.value.handoff.phase!=='active')
const availabilityIssue=computed(()=>{
 if(query.state.readState!=='fresh')return $gettext('库存尚未核实，保留当前选择并暂停修改。')
 if(!canManage.value)return $gettext('当前会话没有存储操作权限。')
 if(!statusFresh.value)return statusBusy.value?$gettext('正在读取 Docker 状态…'):$gettext('Docker 状态尚未核实，请重新读取；原记录与选择保留。')
 if(!status.value?.canPlan){const raw=status.value?.reason||'';return raw.startsWith('APP_PATH_UNTRUSTED')?$gettext('Docker 配置目录尚未通过可信性核对，暂时不能迁移。请先核实当前配置，原数据与记录保留。'):raw.includes('NOT_INSTALLED')?$gettext('尚未检出可用的 Docker 运行时，暂时不能迁移。'):$gettext('Docker 当前不满足迁移条件，请核实诊断详情和原迁移记录。')}
 return ''
})
const canPlan=computed(()=>!availabilityIssue.value&&!busy.value&&!pending.value&&!taskId.value)
const canReview=computed(()=>canPlan.value&&(incomplete.value||!!selected.value&&!selectedIssue.value))
const confirmationBlockedReason=computed(()=>preview.value&&!canReview.value?(availabilityIssue.value||selectedIssue.value||$gettext('当前状态已变化，请返回重新核对迁移计划。')):'')
function invalidate(){generation++;controller?.abort();preview.value=null;acknowledged.value=false;planBusy.value=false;key=''}
function focusStage(target:()=>HTMLElement|undefined){void nextTick(()=>{if(disposed)return;root.value?.closest('.storage-drawer-body')?.scrollTo({top:0});target()?.focus({preventScroll:true})})}
function begin(){if(!canPlan.value)return;editing.value=true;error.value='';focusStage(()=>incomplete.value?planButton.value:targetSelect.value)}
function returnToStatus(){if(submitting.value||pending.value||taskId.value)return;invalidate();editing.value=false;focusStage(()=>entryButton.value)}
function back(){if(submitting.value||pending.value||taskId.value)return false;if(preview.value){invalidate();focusStage(()=>planButton.value);return true}if(editing.value){returnToStatus();return true}return false}
defineExpose({back})
watch(resourceId,()=>{const fs=selected.value;mountPoint.value=fs?.mounts.length===1?fs.mounts[0]:'';targetPath.value=mountPoint.value?mountPoint.value+(props.classic?'/docker':'/docker-new'):'';modeTouched.value=false;mode.value=recommendedDockerMode(statusFresh.value?status.value?.runtime:null);error.value='';invalidate()},{immediate:true})
watch([statusFresh,()=>status.value?.runtime?.workloadKnown,()=>status.value?.runtime?.workloadEmpty],()=>{if(statusFresh.value&&!modeTouched.value&&!preview.value)mode.value=recommendedDockerMode(status.value?.runtime)})
let defaultTargetChosen=false
watch([classicCandidates,statusFresh],()=>{if(props.classic&&statusFresh.value&&!defaultTargetChosen&&classicCandidates.value.length){defaultTargetChosen=true;resourceId.value=classicCandidates.value[0].resource.id}},{immediate:true})
watch([mountPoint,targetPath],()=>{error.value='';if(preview.value||planBusy.value)invalidate()})
watch(mode,()=>{error.value='';if(preview.value||planBusy.value)invalidate()})
watch([()=>storageReviewKey(query.state.snapshot),()=>canManage.value],()=>{if(!submitting.value&&(preview.value||planBusy.value))invalidate()})
async function refresh(){if(busy.value||disposed)return;invalidate();statusFresh.value=false;statusBusy.value=true;error.value='';const current=++statusGeneration;statusController?.abort();statusController=new AbortController();try{const value=await readDockerStatus(statusController.signal);if(!disposed&&current===statusGeneration){status.value=value;statusFresh.value=true}}catch(e){if(!disposed&&current===statusGeneration&&!(e instanceof Error&&e.name==='AbortError'))error.value=e instanceof Error?e.message:'Docker 状态读取失败'}finally{if(!disposed&&current===statusGeneration)statusBusy.value=false}}
function draft():DockerDraft{return incomplete.value?{kind:'resume'}:{kind:'migrate',mode:mode.value,resourceId:resourceId.value,mountPoint:mountPoint.value||undefined,path:targetPath.value||undefined}}
async function preflight(){if(!canReview.value)return;invalidate();const current=++generation,operation=draft();planBusy.value=true;error.value='';controller=new AbortController();try{const value=await planDocker(operation,controller.signal);if(disposed||current!==generation)return;verifyDockerPreview(value,operation,status.value!,selected.value);preview.value=value;key=Array.from(crypto.getRandomValues(new Uint8Array(16)),v=>v.toString(16).padStart(2,'0')).join('');focusStage(()=>reviewHeading.value)}catch(e){if(!disposed&&current===generation&&!(e instanceof Error&&e.name==='AbortError'))error.value=e instanceof Error?e.message:'迁移预检失败'}finally{if(!disposed&&current===generation)planBusy.value=false}}
function clearPending(){pending.value='';try{sessionStorage.removeItem(pendingStore)}catch{}}
function found(id:string){clearPending();error.value='';taskId.value=id;editing.value=false;preview.value=null;void refresh()}
async function apply(){if(!canReview.value||!preview.value||!acknowledged.value)return;try{verifyDockerPreview(preview.value,draft(),status.value!,selected.value)}catch(e){invalidate();error.value=e instanceof Error?e.message:'请重新核对迁移计划';return}submitting.value=true;error.value='';pending.value=key;try{sessionStorage.setItem(pendingStore,key)}catch{};try{const id=await applyDocker(preview.value,key,preview.value.confirmation,true,controller?.signal);if(!disposed){clearPending();taskId.value=id;editing.value=false;preview.value=null}}catch(e){if(!disposed){error.value=e instanceof Error&&e instanceof Ext4RejectedError?e.message:$gettext('提交结果待核实，请先查询原任务。');if(e instanceof Ext4RejectedError&&!e.message.includes('IDEMPOTENCY_CONFLICT'))clearPending();else{editing.value=false;preview.value=null}}}finally{if(!disposed)submitting.value=false}}
onMounted(()=>void refresh());onBeforeUnmount(()=>{disposed=true;clearTimeout(taskTimer);taskController?.abort();controller?.abort();statusController?.abort()})
</script>
<style scoped>
[data-storage-docker]{min-width:0;max-width:100%;overflow-wrap:anywhere}
[data-storage-docker] h3{margin:18px 0 12px!important;padding:0!important;border:0!important;background:transparent!important;box-shadow:none!important;font-size:17px!important;line-height:1.5!important}
dl{display:grid;grid-template-columns:minmax(85px,120px) minmax(0,1fr);gap:10px;margin:16px 0}
dt,.docker-muted{color:var(--qs-card-muted,#64748b)}
dd{margin:0;min-width:0;overflow-wrap:anywhere}
label{display:flex;flex-direction:column;gap:8px;margin:16px 0}
select,input:not([type=checkbox]):not([type=radio]){min-width:0;min-height:44px;width:100%;max-width:100%;box-sizing:border-box;padding:10px;border:1px solid var(--qs-card-line,#dce2ea);border-radius:8px;color:inherit;background:var(--qs-card-panel,#fff);font:inherit}
label.storage-check{flex-direction:row;align-items:flex-start;line-height:1.6}
.storage-check input{flex:none;margin-top:5px}
:deep(button){min-height:44px;padding:10px 14px;white-space:normal;font:inherit;cursor:pointer;border-radius:8px}
:deep(button:disabled){cursor:not-allowed;opacity:.55}
button.primary{background:var(--qs-accent,#3567e9)!important;color:#fff!important;border:1px solid var(--qs-accent,#3567e9)!important}
.docker-actions{display:flex;flex-wrap:wrap;gap:10px;margin:18px 0}
.docker-actions>*{flex:1}
.docker-back{padding-left:0;border:0;background:transparent!important;color:inherit}
.docker-tag{display:inline-block;font-size:13px;color:var(--qs-card-muted,#64748b)}
.docker-secondary{margin:16px 0;padding:12px;border:1px solid var(--qs-card-line,#dce2ea);border-radius:10px}
summary{cursor:pointer;min-height:24px;line-height:24px}
:focus-visible{outline:2px solid var(--qs-accent,#2563eb);outline-offset:3px}
.docker-classic{max-width:100%;font:14px/1.6 Arial,"Microsoft YaHei",sans-serif}
.docker-classic h2{margin:0!important;padding:0!important;border:0!important;background:none!important;box-shadow:none!important;color:inherit;font-size:21px!important;line-height:1.4!important;text-align:center}
.classic-intro{margin:18px 0 25px;color:var(--qs-card-muted,#64748b)}
.classic-row,.classic-target{display:grid!important;grid-template-columns:120px minmax(0,1fr);gap:14px;align-items:center;margin:18px 0!important}
.classic-row strong,.classic-target{font-weight:600}.classic-row span{min-width:0;overflow-wrap:anywhere}
.classic-target select{margin:0}.classic-note{margin:12px 0;color:var(--qs-card-muted,#64748b);font-size:13px}
.classic-custom{margin:12px 0}.classic-custom summary{color:var(--qs-accent,#3567e9)}.classic-custom label{margin:12px 0}
.classic-summary{margin:18px 0}.classic-summary dd{overflow-wrap:anywhere}
.classic-actions{display:grid;gap:9px;margin-top:24px}.classic-actions button{width:100%}.classic-secondary{border:1px solid var(--qs-card-line,#dce2ea);background:var(--qs-card-panel,#fff);color:inherit}
.classic-result{text-align:center;padding:22px 0 4px}.classic-result>span{display:grid;width:48px;height:48px;margin:0 auto 13px;place-items:center;border-radius:50%;background:#e7f6ea;color:#197642;font-size:25px}.classic-result strong{font-size:17px}.classic-result p{color:var(--qs-card-muted,#64748b)}
.docker-spinner{display:inline-block;width:22px;height:22px;border:3px solid var(--qs-card-line,#dce2ea);border-top-color:var(--qs-accent,#3567e9);border-radius:50%;animation:docker-spin .9s linear infinite;vertical-align:middle}@keyframes docker-spin{to{transform:rotate(360deg)}}@media(prefers-reduced-motion:reduce){.docker-spinner{animation-duration:2.5s}}
.docker-mode{border:1px solid var(--qs-card-line,#dce2ea);border-radius:10px;padding:12px 14px;margin:14px 0}.docker-mode legend{padding:0 6px;font-weight:600}.docker-mode label{display:flex;flex-direction:row;align-items:center;gap:9px;margin:7px 0;line-height:1.5}.docker-mode input{flex:none;width:18px;height:18px;margin:0;accent-color:var(--qs-accent,#3567e9)}
@media(max-width:620px){.classic-row,.classic-target{grid-template-columns:1fr;gap:4px}}
</style>
