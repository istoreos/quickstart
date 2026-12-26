<template>
  <section ref="reviewPanel" tabindex="-1" :aria-labelledby="poolDelete||singleVolumeOperation?'storage-detail-title':'storage-plan-title'" data-storage-plan-review>
    <div class="plan-review-body">
    <h2 v-if="!poolDelete&&!singleVolumeOperation" id="storage-plan-title">{{ $gettext('检查并应用') }}</h2>
    <p v-if="poolDelete" class="storage-notice">永久删除系统存储池、VG 和 PV 标记；来源分区及分区表保留。完成后可返回硬盘与分区重新设置。</p>
    <p v-else-if="poolRecover" class="storage-notice">只补回已核实空池的 Quickstart 归属登记。此步骤不会清空或格式化；删除存储池需要另行预检和确认。</p>
    <p v-else-if="!singleVolumeOperation">{{ $gettext('全部操作预检通过后才执行；失败会停止后续步骤，已完成步骤不会自动回滚。') }}</p>
    <div v-if="deleteVolume" class="plan-selected-volume"><small>已选中卷</small><strong>{{ preview?.volume?.name||drafts[0]?.name }}</strong><span v-if="preview?.volume">{{capacityLabel(preview.volume.bytes)}}</span></div>
    <p v-if="deleteVolume" class="plan-delete-warning">删除后，卷及其中的文件无法恢复。</p>
    <ol v-if="!poolDelete&&!singleVolumeOperation"><li v-for="(item,index) in drafts" :key="index">{{ item.name }} · {{ kindName(item.operation.kind) }} <span v-if="'mountPoint' in item.operation && item.operation.mountPoint">→ {{ item.operation.mountPoint }}</span><button :disabled="submitting || !!pendingKey" @click="$emit('remove',index)">{{ $gettext('移除') }}</button></li></ol>
    <p v-if="busy" role="status">正在检查卷与使用状态…</p>
    <button v-if="(!autoCheck&&!preview)||error" ref="checkButton" :disabled="busy || !drafts.length || submitting || !!pendingKey || inventoryReady===false" @click="check">{{ $gettext('重新检查') }}</button>
    <template v-if="preview">
      <p v-if="preview.plan&&!poolDelete&&!singleVolumeOperation" class="storage-muted">{{ $gettext('确认有效至') }}：{{ preview.plan?.expiresAt }}</p>
      <dl v-if="poolDelete" class="storage-volume-review"><dt>存储池</dt><dd>{{drafts[0]?.name}}</dd><dt>来源分区</dt><dd>/dev/{{preview.confirmation}}</dd><dt>卷</dt><dd>0 个 · 已核实</dd></dl>
      <article v-for="impact in deleteVolume?[]:preview.impacts" :key="impact.resourceId" class="storage-resource-card">
        <h3>{{ impact.name }} · {{ impact.path }}</h3><p>{{ impact.effect }}</p>
        <p>保留：{{impact.preserved.join('、')||'以所选范围及以下影响为准'}}</p><details><summary>身份与实际数据范围</summary><dl><dt>{{ $gettext('型号与稳定身份') }}</dt><dd>{{ impact.model || $gettext('型号未知') }} · {{ impact.identity.wwn || impact.identity.serial || impact.identity.key }}</dd><dt>{{ $gettext('实际数据范围') }}</dt><dd>{{ impact.range.startSector }} + {{ impact.range.lengthSectors }} × {{ impact.range.logicalSectorBytes }} bytes</dd><dt>{{ $gettext('保留分区') }}</dt><dd>{{ impact.preserved.join('、') || $gettext('以所选范围及以下影响为准') }}</dd></dl>
        <p v-for="(range,index) in impact.metadata" :key="index">{{ $gettext('分区表元数据更新') }}：{{ range.startSector }} + {{ range.lengthSectors }} × {{ range.logicalSectorBytes }} bytes</p></details>
      </article>
      <p v-for="(reason,index) in preview.blockedReasons" :key="'reason'+index" class="storage-notice">{{ reason.message }}</p>
      <template v-if="preview.volume&&!deleteVolume"><dl class="storage-volume-review" data-volume-plan-summary><dt>卷名称</dt><dd>{{preview.volume.name}}</dd><dt>容量上限</dt><dd>{{capacityLabel(preview.volume.bytes)}}</dd><template v-if="['create-system-volume','initialize-system-volume','finish-system-volume'].includes(drafts[0]?.operation.kind)"><dt>初始化方式</dt><dd>{{volumeInitializationText}}</dd></template><template v-if="preview.volume.mountPoint&&['create-system-volume','initialize-system-volume','mount-system-volume','finish-system-volume','unmount-system-volume'].includes(drafts[0]?.operation.kind)"><dt>挂载目录</dt><dd>{{preview.volume.mountPoint}}</dd><dt>开机自动挂载</dt><dd>{{drafts[0]?.operation.kind==='unmount-system-volume'?'保留现有配置':preview.volume.autoMount?'启用':'不启用'}}</dd></template></dl><details><summary>来源与容量技术信息</summary><p v-for="(description,index) in preview.descriptions" :key="index">{{description}}</p></details></template>
      <p v-else-if="!poolDelete&&!deleteVolume" v-for="(description,index) in preview.descriptions" :key="'description'+index">{{ description }}</p>
      <template v-if="preview.clear"><h3>{{ $gettext('本次清空范围') }}</h3><p>{{ rangeCapacity(preview.clear) }} · 仅以下已核对范围</p><details><summary>实际扇区范围</summary><p>{{ preview.clear.startSector }} + {{ preview.clear.lengthSectors }} × {{ preview.clear.logicalSectorBytes }} bytes</p></details><p>{{ $gettext('保留分区') }}：{{ preview.preserved?.map(r=>r.name).join('、') || $gettext('无所选范围外的分区') }}</p>
        <article v-for="part in preview.parts" :key="part.number" class="storage-resource-card"><h3>{{ $gettext(({files:'普通 EXT4 文件存储',host:'LightHost 主机存储',apps:'系统应用存储'} as Record<string,string>)[part.purpose]||part.purpose) }} · {{ capacityLabel(part.bytes) }}</h3><details><summary>容量预留与实际范围</summary><p>{{ part.bounds.start }} – {{ part.bounds.end }}</p><p v-if="part.poolCapacity">{{ $gettext('数据池 / 元数据 / 备用元数据 / VG 维护预留') }}：{{ capacityLabel(part.poolCapacity.dataBytes) }} / {{ capacityLabel(part.poolCapacity.metadataBytes) }} / {{ capacityLabel(part.poolCapacity.spareBytes) }} / {{ capacityLabel(part.poolCapacity.vgReserveBytes) }}</p></details></article>
        <p>{{ $gettext('未分配 / 对齐损耗') }}：{{ capacityLabel(preview.unusedBytes) }} / {{ capacityLabel(preview.alignmentBytes) }}</p><p v-for="(range,index) in preview.metadata" :key="'metadata'+index">{{ $gettext('分区表元数据更新') }}：{{ range.startSector }} + {{ range.lengthSectors }} × {{ range.logicalSectorBytes }} bytes</p>
      </template>
      <details v-if="poolDelete"><summary>执行步骤</summary><ol><li v-for="(step,index) in preview.steps" :key="index">{{step}}</li></ol></details>
      <details v-else-if="deleteVolume" class="plan-delete-technical"><summary>技术信息</summary><p v-for="(description,index) in preview.descriptions" :key="index">{{description}}</p><ol><li v-for="(step,index) in preview.steps" :key="index">{{step}}</li></ol></details>
      <details v-else-if="singleVolumeOperation" class="plan-delete-technical"><summary>执行步骤</summary><ol><li v-for="(step,index) in preview.steps" :key="index">{{step}}</li></ol></details>
      <ol v-else><li v-for="(step,index) in preview.steps" :key="index">{{ step }}</li></ol>
      <label v-if="preview.plan && preview.confirmation&&deleteVolume" class="storage-field plan-delete-confirm"><span>输入卷名 <strong>{{preview.confirmation}}</strong> 确认删除</span><input v-model="typed" autocomplete="off" aria-label="清空确认名称" /></label>
      <label v-else-if="preview.plan && preview.confirmation" class="storage-field">{{poolDelete?'输入来源分区名称以确认':$gettext('输入以上对象名称以确认本次修改')}}：<strong>{{ preview.confirmation }}</strong><input v-model="typed" autocomplete="off" aria-label="清空确认名称" /></label>
    </template>
    <p v-if="taskId" class="storage-notice">{{ $gettext('任务已持久接收，可在任务记录续看。') }} {{ taskId.slice(0,12) }} <button @click="$emit('task',taskId)">{{ $gettext('查看执行任务') }}</button></p>
    </div><footer class="plan-review-footer"><p v-if="error" ref="errorNotice" class="storage-notice" role="alert" tabindex="-1">{{error}}</p>
      <label v-if="preview&&!deleteVolume" class="storage-check"><input v-model="acknowledged" type="checkbox" />{{poolRecover?'我已核对来源和空池状态，同意仅恢复归属登记。':poolDelete?'我已确认池内无卷，并核对来源分区与影响范围。':$gettext(preview.volume?'我已核对目标、影响范围和必要的备份。':preview.confirmation?'我已核对修改、清空及保留范围，并备份所需文件。':'我确认本次挂载或卸载影响；原文件保留。') }}</label>
      <div><button :disabled="submitting||!!pendingKey" @click="$emit('back')">{{deleteVolume?'返回':backLabel}}</button>
      <button v-if="preview" :class="destructiveVolume?'plan-delete-button':'storage-primary-link'" :disabled="submitting || !!pendingKey || !preview.plan || !preview.confirmation&&deleteVolume || !deleteVolume&&!acknowledged || typed!==preview.confirmation" @click="apply">{{ submitting ? $gettext('提交中…') : confirmationLabel }}</button>
      </div></footer>
  </section>
</template>
<script setup lang="ts">
import {computed,ref,watch,nextTick,onMounted,onBeforeUnmount} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import {Ext4RejectedError} from './ext4Client'
import {preflightLayout,applyLayout,layoutLabels,type LayoutDraft,type LayoutPreview,type VolumePlanSummary} from './layoutClient'
import {capacityLabel} from './types'
const props=withDefaults(defineProps<{drafts:{operation:LayoutDraft;name:string}[];pendingKey?:string;inventoryRevision?:string;inventoryReady?:boolean;autoCheck?:boolean;backLabel?:string}>(),{autoCheck:false,backLabel:'返回检查'})
const emit=defineEmits<{remove:[index:number];task:[id:string];submitted:[id:string,volume?:VolumePlanSummary,action?:string];pending:[key:string];submissionSettled:[];rejected:[key:string];back:[]}>()
const {$gettext}=useGettext(),preview=ref<LayoutPreview|null>(null),busy=ref(false),submitting=ref(false),error=ref(''),typed=ref(''),acknowledged=ref(false),taskId=ref('')
const poolDelete=computed(()=>props.drafts.length===1&&['delete-system-pool','finish-delete-system-pool'].includes(props.drafts[0].operation.kind))
const poolRecover=computed(()=>props.drafts.length===1&&props.drafts[0].operation.kind==='recover-system-pool')
const deleteVolume=computed(()=>props.drafts.length===1&&props.drafts[0].operation.kind==='delete-system-volume')
const singleVolumeOperation=computed(()=>props.drafts.length===1&&(props.drafts[0].operation.kind.includes('system-volume')||props.drafts[0].operation.kind==='grow-system-filesystem'))
const destructiveVolume=computed(()=>['delete-system-volume','reformat-system-volume'].includes(props.drafts[0]?.operation.kind))
const confirmationLabel=computed(()=>poolRecover.value?'确认恢复归属登记':poolDelete.value?'确认删除存储池':props.drafts[0]?.operation.kind==='create-system-volume'?'确认创建':singleVolumeOperation.value?'确认'+kindName(props.drafts[0].operation.kind):'应用这份计划')
const volumeInitializationText=computed(()=>{const v=preview.value?.volume;if(!v)return '';if(v.filesystemReady)return v.initialization==='mount'?'保留已有 EXT4，仅继续挂载与配置':'保留已有 EXT4，仅核对剩余步骤';if(props.drafts[0]?.operation.kind==='finish-system-volume'&&v.initialization==='raw')return '保留原未格式化卷，仅继续登记';return {raw:'仅创建卷，稍后设置',format:'仅格式化为 EXT4',mount:'格式化为 EXT4 并挂载'}[v.initialization]})
const reviewPanel=ref<HTMLElement>(),checkButton=ref<HTMLButtonElement>(),errorNotice=ref<HTMLElement>()
watch(error,value=>{if(value)void nextTick(()=>errorNotice.value?.focus({preventScroll:true}))})
let controller:AbortController|undefined,disposed=false,generation=0,key='',reviewedRevision:string|undefined
const rangeCapacity=(r:{lengthSectors:string;logicalSectorBytes:string})=>capacityLabel(String(BigInt(r.lengthSectors)*BigInt(r.logicalSectorBytes)))
const labels=layoutLabels
const kindName=(kind:string)=>$gettext(labels[kind]||kind)
watch(()=>props.drafts,()=>{generation++;controller?.abort();preview.value=null;typed.value='';acknowledged.value=false;taskId.value='';error.value='';busy.value=false;key=''},{deep:true})
watch([()=>props.inventoryRevision,()=>props.inventoryReady],()=>{
  if(submitting.value||(!preview.value&&!busy.value))return
  const focused=document.activeElement,ownedFocus=!!focused&&reviewPanel.value?.contains(focused)
  generation++;controller?.abort();preview.value=null;typed.value='';acknowledged.value=false;busy.value=false;key=''
  error.value=$gettext('库存、能力或读取结果已变化，请重新核对计划。')
  void nextTick(()=>{if(ownedFocus&&(!focused?.isConnected||document.activeElement===document.body))(checkButton.value?.disabled?reviewPanel.value:checkButton.value)?.focus()})
})
async function check(){
  if(props.inventoryReady===false||props.pendingKey||submitting.value||busy.value)return
  reviewedRevision=props.inventoryRevision
  const current=++generation;controller?.abort();controller=new AbortController();busy.value=true;preview.value=null;error.value='';typed.value='';acknowledged.value=false
  try{const next=await preflightLayout(props.drafts.map(d=>d.operation),controller.signal);if(disposed||current!==generation)return;preview.value=next;key=props.pendingKey||Array.from(crypto.getRandomValues(new Uint8Array(16)),value=>value.toString(16).padStart(2,'0')).join('')}
  catch(e){if(!disposed&&current===generation&&!(e instanceof Error&&e.name==='AbortError'))error.value=e instanceof Error?e.message:$gettext('预检未完成')}
  finally{if(!disposed&&current===generation)busy.value=false}
}
async function apply(){
  if(props.inventoryReady===false||props.pendingKey||reviewedRevision!==props.inventoryRevision||!preview.value||submitting.value||!preview.value.confirmation&&deleteVolume.value||!deleteVolume.value&&!acknowledged.value||typed.value!==preview.value.confirmation)return
  submitting.value=true;error.value='';emit('pending',key)
  try{const id=await applyLayout(preview.value,key,typed.value,acknowledged.value||deleteVolume.value,controller?.signal);if(disposed)return;taskId.value=id;const volume=preview.value.volume,action=props.drafts[0]?.operation.kind;preview.value=null;emit('submitted',id,volume,action)}
  catch(e){if(!disposed){error.value=e instanceof Error?e.message:$gettext('未确认任务结果，请先查看任务记录，勿重新清盘');if(e instanceof Ext4RejectedError&&!e.message.includes('IDEMPOTENCY_CONFLICT'))emit('rejected',key)}}
  finally{emit('submissionSettled');if(!disposed)submitting.value=false}
}
onMounted(()=>{if(props.autoCheck)void check()})
onBeforeUnmount(()=>{disposed=true;controller?.abort();emit('submissionSettled')})
</script>

<style scoped>
:global(.storage-drawer-body:has(>[data-storage-plan-review])){padding:0;overflow:hidden;display:flex}[data-storage-plan-review]{display:flex;flex-direction:column;width:100%;height:100%;min-height:0}.plan-review-body{flex:1;min-height:0;overflow:auto;padding:24px}.plan-review-footer{flex:none;border-top:1px solid var(--storage-line);padding:16px 24px;background:var(--storage-panel)}.plan-review-footer>div{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-top:12px}.plan-review-footer .storage-check{display:flex;align-items:flex-start;gap:8px;font-size:12px}.plan-review-footer button{min-height:44px}.plan-review-footer .storage-notice{margin:0 0 12px;padding:9px 11px;font-size:12px;max-height:120px;overflow:auto}.plan-review-body li,.plan-review-body p{overflow-wrap:anywhere}.plan-review-body h2{font-size:18px}@media(max-width:760px){.plan-review-body{padding:20px}.plan-review-footer{padding:14px 20px}}
.plan-selected-volume{display:grid;gap:6px;padding:18px;border:1px solid var(--storage-line);border-left:3px solid var(--storage-accent,#5865d8);border-radius:8px;background:var(--storage-soft,#f6f8fc)}.plan-selected-volume small,.plan-selected-volume span{color:var(--storage-muted);font-size:12px}.plan-selected-volume strong{font-size:18px}.plan-delete-warning{margin:16px 0 24px;padding:12px 14px;border-radius:6px;background:#fff4e5;color:#8b4a18;font-size:13px}body[theme=dark] .plan-delete-warning{background:#483326;color:#ffd5a5}.plan-delete-technical{margin-bottom:24px;color:var(--storage-muted);font-size:12px}.plan-delete-technical summary{cursor:pointer}.plan-review-footer .plan-delete-button{border:1px solid #b43343;border-radius:6px;background:#b43343;color:#fff;padding:0 18px;font-weight:600}body[theme=dark] .plan-review-footer .plan-delete-button{background:#d95968;border-color:#d95968;color:#1c1020}
</style>
