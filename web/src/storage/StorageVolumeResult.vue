<template>
 <section class="storage-volume-result" data-storage-volume-result>
  <div class="volume-result-body">
   <h3 ref="heading" tabindex="-1">{{title}}</h3><p>{{summary?.name||name}}</p>
   <p v-if="!finished">任务已持久受理；关闭此页不会取消后台任务，请勿重复提交。</p>
   <p v-else-if="task?.state==='failed'||task?.state==='interrupted'" class="storage-notice" role="alert">{{task.error||'操作未全部完成，保留已完成步骤，不自动回滚。'}}</p>
   <p v-if="error" class="storage-notice" role="alert">{{error}} 请查询原任务，不要重复提交。</p>
   <p v-if="poolMode&&task?.state==='succeeded'&&poolDeleted">来源分区保留，LVM 标记已移除。现在可返回硬盘与分区重新设置。</p>
   <p v-if="poolRecover&&task?.state==='succeeded'&&resultVerified">空池归属登记已恢复。可返回存储池继续核对；删除存储池需要单独确认。</p>
   <dl v-if="resource"><dt>卷容量上限</dt><dd>{{capacityLabel(resource.capacity.blockBytes)}}</dd><dt>文件系统</dt><dd>{{fresh&&resource.readState==='fresh'?(filesystem?.readState==='fresh'?filesystem.filesystem:resource.details?.systemVolumeState==='unformatted'?'尚未格式化':'尚未核实'):'尚未核实'}}</dd><dt>实际挂载目录</dt><dd>{{fresh&&filesystem?.readState==='fresh'?filesystem.mounts.join('、')||'未挂载':'尚未核实'}}</dd></dl>
   <p v-if="task?.state==='succeeded'&&!resultVerified" role="status">正在核对实际结果；尚未核实前不提供下一步操作。</p>
   <template v-if="verified&&resource"><p v-if="action==='release-system-volume-mount'">开机挂载配置已解除，卷和文件保留。返回卷详情后可重新核对删除资格。</p><p v-else-if="primary==='initialize-system-volume'">卷已创建，尚未格式化。可以稍后初始化，不需要重新创建 LV。</p><p v-else-if="primary==='mount-system-volume'">EXT4 已核实且保持未挂载。下一步挂载会保留文件和 UUID。</p><p v-else-if="primary==='open-files'">已核实实际挂载。可以打开目录保存文件，不会自动接入应用。</p>
    <a v-if="primary==='open-files'&&filesReady" class="storage-primary-link" :href="volumeFileURL(resource,resources)" target="_blank" rel="noopener">打开文件</a>
    <button v-else-if="primary==='open-files'" disabled>打开文件</button>
    <button v-else-if="primary!=='view'" class="storage-primary-link" :disabled="!!issue(primary)" @click="$emit('operation',resource,primary,$event)">{{volumePrimaryLabel(primary)}}</button>
    <p v-if="primary==='open-files'&&!filesReady" class="storage-muted">文件管理组件尚未就绪；实际挂载目录如上，可从 iStore 安装组件。</p>
   </template>
   <button v-if="task?.state==='failed'&&resource&&action==='reformat-system-volume'&&!issue('finish-reformat-system-volume')" class="storage-primary-link" @click="$emit('operation',resource,'finish-reformat-system-volume',$event)">核实格式化结果</button>
   <button v-else-if="task?.state==='failed'&&resource&&!issue('finish-system-volume')" class="storage-primary-link" @click="$emit('operation',resource,'finish-system-volume',$event)">继续未完成步骤</button>
   <details v-if="task?.steps.length"><summary>执行步骤</summary><ol><li v-for="(step,index) in task.steps" :key="index">{{step.name}} · {{stepState(step.state)}}<p v-if="step.error">{{step.error}}</p></li></ol></details>
  </div>
  <footer><button @click="$emit('close')">{{poolMode?'返回':'返回存储池'}}</button><button @click="$emit('task',taskId)">查看任务记录</button><button v-if="poolMode&&poolDeleted" class="storage-primary-link" @click="$emit('disks')">前往硬盘与分区</button><button v-if="resource&&finished" @click="$emit('select',resource)">查看卷</button><button v-if="task?.state==='succeeded'&&!resultVerified" @click="$emit('settled')">刷新实际结果</button></footer>
 </section>
</template>
<script setup lang="ts">
import{computed,nextTick,onMounted,onBeforeUnmount,ref}from'vue'
import{capacityLabel,type StorageResource}from'./types'
import{filesystemFor}from'./diskLayout'
import{storageTask}from'./diskEditorClient'
import{volumePrimaryAction,volumePrimaryLabel,volumeFileURL,operationIssue}from'./poolView'
import type{VolumePlanSummary}from'./layoutClient'
import{verifiedVolumeDeletion,verifiedVolumeResult}from'./volumeResult'
const props=defineProps<{taskId:string;summary?:VolumePlanSummary;name:string;volumeId?:string;poolId?:string;sourceId?:string;action:string;resources:StorageResource[];fresh:boolean;canManage:boolean;filesReady:boolean}>(),emit=defineEmits<{settled:[];select:[r:StorageResource];operation:[r:StorageResource,action:string,event:Event];task:[id:string];close:[];disks:[]}>()
const task=ref<Awaited<ReturnType<typeof storageTask>>>(),error=ref(''),heading=ref<HTMLElement>(),finished=computed(()=>!!task.value&&!['queued','running'].includes(task.value.state))
const candidates=computed(()=>props.summary?props.resources.filter(r=>r.kind==='lv'&&r.details?.systemVolumeID===props.summary!.id):[]),resource=computed(()=>candidates.value.length===1?candidates.value[0]:undefined),filesystem=computed(()=>resource.value?filesystemFor(resource.value,props.resources):undefined)
const poolMode=computed(()=>['delete-system-pool','finish-delete-system-pool'].includes(props.action))
const poolRecover=computed(()=>props.action==='recover-system-pool')
const poolDeleted=computed(()=>poolMode.value&&props.fresh&&task.value?.state==='succeeded'&&!!props.sourceId&&!!props.poolId&&(props.poolId===props.sourceId||!props.resources.some(r=>r.id===props.poolId))&&props.resources.some(r=>r.id===props.sourceId&&r.readState==='fresh'&&!r.details?.pvUUID&&r.filesystem!=='LVM2_member'))
const primary=computed(()=>resource.value?volumePrimaryAction(resource.value,props.resources):'view')
const verified=computed(()=>!!props.summary&&verifiedVolumeResult(props.summary,props.action,props.resources,props.fresh,task.value?.state))
const deleteVerified=computed(()=>props.action==='delete-system-volume'&&verifiedVolumeDeletion(props.volumeId,props.resources,props.fresh,task.value?.state))
const resultVerified=computed(()=>poolRecover.value?props.fresh&&task.value?.state==='succeeded'&&props.resources.some(r=>r.id===props.poolId&&r.owner==='system'&&r.details?.systemOwnershipState==='verified'):poolMode.value?poolDeleted.value:props.action==='delete-system-volume'?deleteVerified.value:verified.value)
const title=computed(()=>!task.value?'正在查询原任务…':!finished.value?'正在执行…':task.value.state!=='succeeded'?'操作未全部完成':poolRecover.value?resultVerified.value?'归属登记已恢复':'正在核对实际结果…':poolMode.value?poolDeleted.value?'存储池已删除':'正在核对实际结果…':props.action==='delete-system-volume'?deleteVerified.value?'卷已删除':'正在核对实际结果…':verified.value?'操作已完成':'正在核对实际结果…')
const issue=(action:string)=>resource.value?operationIssue(resource.value,action,props.canManage&&props.fresh):'结果尚未核实'
const stepState=(state:string)=>({pending:'待执行',running:'执行中',succeeded:'完成',failed:'失败','not-run':'未执行',interrupted:'结果待核实'} as Record<string,string>)[state]||state
let timer:ReturnType<typeof setTimeout>|undefined,disposed=false
async function poll(){if(disposed)return;try{task.value=await storageTask(props.taskId);error.value='';if(finished.value){emit('settled');await nextTick();heading.value?.focus({preventScroll:true});return}}catch(e){error.value=e instanceof Error?e.message:'任务读取未确认'}timer=setTimeout(()=>void poll(),2000)}
onMounted(()=>void poll());onBeforeUnmount(()=>{disposed=true;clearTimeout(timer)})
</script>
<style scoped>
:global(.storage-drawer-body:has(>.storage-volume-result)){padding:0;overflow:hidden;display:flex}.storage-volume-result{display:flex;flex-direction:column;height:100%;width:100%;min-height:0}.volume-result-body{flex:1;overflow:auto;padding:24px;min-height:0}.volume-result-body h3{font-size:20px}.volume-result-body p,.volume-result-body li{overflow-wrap:anywhere;line-height:1.7}.volume-result-body li{margin:10px 0}.volume-result-body>a{display:inline-block}footer{flex:none;border-top:1px solid var(--storage-line);padding:16px 24px;display:flex;gap:10px;flex-wrap:wrap}footer button{min-height:44px}@media(max-width:760px){.volume-result-body{padding:20px}footer{padding:14px 20px}}
</style>
