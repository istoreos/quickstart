<template>
 <section class="storage-mount-flow" :class="{'storage-inline-unmount':inlinePreparation}" data-storage-mount-flow>
  <template v-if="inlinePreparation&&operation==='unmount'">
   <template v-if="!taskId">
    <p class="storage-inline-target">• {{deviceName(resource)}} · {{resource.mounts.join('、')}}</p>
    <p class="storage-muted">卸载会暂时中断这些目录的访问；取消或返回后不会自动重新挂载。</p>
    <label class="storage-mount-ack"><input v-model="ack" type="checkbox" />我确认卸载这 {{unmountCount}} 个文件系统，开始调整所选范围。</label>
    <button class="storage-primary-link" :disabled="!!qualificationIssue||loading||stale||!ack||!preview||!!submissionKey" @click="apply">{{loading?'正在提交…':'卸载并检查'}}</button>
   </template>
  </template>
  <template v-else>
   <div class="storage-mount-intro"><h3>{{operation==='unmount'?'卸载文件系统':'挂载并保留文件'}}</h3><p class="storage-mount-target">{{resource.currentPath}} · {{capacityLabel(resource.capacity.blockBytes)}}</p><p class="storage-muted">{{operation==='unmount'?'仅本次卸载；保留分区、文件、UUID 和已有开机挂载配置。退出不会自动重新挂载。':'保留原文件和 UUID，不格式化、不重新分区。'}}</p></div>
  <template v-if="!taskId&&operation==='mount'&&!preview"><fieldset class="storage-mount-location"><legend>挂载位置</legend><div class="storage-mount-options"><label><input v-model="mode" type="radio" value="auto" />自动生成（推荐）</label><label><input v-model="mode" type="radio" value="manual" />手动设置</label></div><p v-if="mode==='auto'" class="storage-mount-recommended">{{naming?'正在推荐目录…':recommended||nameError||'推荐目录尚未确认，可手动设置'}}</p><input v-else v-model.trim="manualPath" placeholder="/mnt/my-files" aria-label="挂载目录" /><p class="storage-mount-help">目录须位于 /mnt 下；不能覆盖已有数据、符号链接或其他挂载。</p><button v-if="previousPath" type="button" class="storage-mount-previous" @click="mode='manual';manualPath=previousPath">沿用原目录 {{previousPath}}</button></fieldset><label class="storage-mount-boot"><input v-model="autoMount" type="checkbox"><span><strong>开机自动挂载</strong><small>推荐开启，设备接入后自动恢复此挂载位置。</small></span></label></template>
   <template v-if="preview&&!taskId"><h4>核对操作</h4><p v-for="impact in preview.impacts" :key="impact.resourceId">{{impact.path}} · {{impact.effect}}</p><p>{{operation==='mount'?'挂载到 '+mountPoint:'卸载 '+resource.mounts.join('、')}}</p><p v-if="operation==='mount'">开机自动挂载：{{autoMount?'启用':'不启用，仅本次挂载'}}</p><label class="storage-mount-ack"><input v-model="ack" type="checkbox" />{{operation==='mount'?'我已核对来源和挂载位置，保留文件挂载。':'我确认现在卸载，相关目录会暂时无法访问。'}}</label></template>
   <footer v-if="!taskId"><button :disabled="loading||!!submissionKey" @click="back">{{preview&&operation==='mount'?'返回修改':'返回'}}</button><button v-if="!preview" class="storage-primary-link" :disabled="!!qualificationIssue||loading||naming||!mountPoint&&operation==='mount'" @click="check">{{loading?'正在核对…':'核对'+(operation==='unmount'?'卸载':'挂载')}}</button><button v-else class="storage-primary-link" :disabled="!!qualificationIssue||loading||stale||!ack||!!submissionKey" @click="apply">{{loading?'正在提交…':'确认'+(operation==='unmount'?'卸载':'挂载')}}</button></footer>
  </template>
  <p v-if="!taskId&&qualificationIssue" class="storage-notice" role="status">{{qualificationIssue}}</p>
  <p v-if="stale" class="storage-notice" role="alert">来源、挂载或权限已变化，请返回后重新核对。</p><p v-if="error" class="storage-notice" role="alert">{{error}}</p>
  <StoragePendingSubmission v-if="submissionKey&&!taskId" :submission-key="submissionKey" @found="accepted" @cancelled="cancelled" />
  <template v-if="taskId"><h4>{{finished?task?.state==='succeeded'?'操作已完成':'操作未全部完成':'正在执行…'}}</h4><p>{{task?.error||'结果以实际读回为准；已完成的操作不会自动回滚。'}}</p><button @click="$emit('task',taskId)">查看任务记录</button></template>
 </section>
</template>
<script setup lang="ts">
import{storageRandomID}from'./randomID'
import{computed,onMounted,onBeforeUnmount,ref,watch}from'vue'
import{capacityLabel,type StorageResource}from'./types'
import{deviceName}from'./diskLayout'
import{preflightEXT4,applyEXT4,Ext4RejectedError,verifyExistingMountPreview,type Ext4Preview}from'./ext4Client'
import{recommendedMount,storageTask}from'./diskEditorClient'
import{savePending}from'./ext4Pending'
import{mountOperationIssue}from'./mountQualification'
import StoragePendingSubmission from'./StoragePendingSubmission.vue'
const props=defineProps<{resource:StorageResource;filesystem?:StorageResource;operation:'mount'|'unmount';fresh:boolean;canManage:boolean;blocked?:boolean;inlinePreparation?:boolean;initialPreview?:Ext4Preview}>(),emit=defineEmits<{cancel:[];task:[id:string];settled:[]}>()
const autoMount=ref(true),mode=ref('auto'),manualPath=ref(''),recommended=ref(''),naming=ref(false),nameError=ref(''),loading=ref(false),error=ref(''),ack=ref(false),stale=ref(false),preview=ref<Ext4Preview|undefined>(props.initialPreview),submissionKey=ref(''),taskId=ref(''),task=ref<Awaited<ReturnType<typeof storageTask>>>(),finished=ref(false)
const previousPath=computed(()=>props.filesystem?.details?.configuredMount||props.resource.details?.configuredMount||''),mountPoint=computed(()=>mode.value==='auto'?recommended.value:manualPath.value)
const unmountCount=computed(()=>preview.value?.impacts.length||1)
const qualificationIssue=computed(()=>mountOperationIssue(props.resource,props.filesystem,props.operation,props))
const factKey=computed(()=>JSON.stringify([props.resource.identity,props.resource.revision,props.resource.readState,props.resource.mounts,props.resource.consumers,props.filesystem?.identity,props.filesystem?.revision,props.resource.operations,props.filesystem?.operations,props.fresh,props.canManage,props.blocked]))
let bound='',disposed=false,timer:ReturnType<typeof setTimeout>|undefined
watch(factKey,key=>{if(preview.value&&!taskId.value&&bound!==key)stale.value=true})
watch([mode,manualPath,autoMount],()=>{preview.value=undefined;ack.value=false})
onMounted(async()=>{if(props.initialPreview)bound=factKey.value;if(props.operation==='mount'){naming.value=true;try{recommended.value=await recommendedMount(props.resource.id)}catch(e){nameError.value=message(e)}finally{naming.value=false}}})
async function check(){if(loading.value||qualificationIssue.value)return;error.value='';loading.value=true;try{preview.value=await preflightEXT4([{kind:props.operation==='mount'?'mount-existing-ext4':'unmount',resourceId:props.resource.id,...(props.operation==='mount'?{mountPoint:mountPoint.value,...(!autoMount.value?{autoMount:false}:{})}:{})}]);if(props.operation==='mount')verifyExistingMountPreview(preview.value,{resourceId:props.resource.id,fsUUID:props.filesystem?.identity.uuid||'',mountPoint:mountPoint.value,autoMount:autoMount.value});bound=factKey.value;stale.value=false;ack.value=false}catch(e){preview.value=undefined;error.value=message(e)}finally{loading.value=false}}
function back(){if(preview.value&&props.operation==='mount'){preview.value=undefined;ack.value=false;error.value=''}else emit('cancel')}
async function apply(){if(!preview.value||!ack.value||stale.value||!!qualificationIssue.value||loading.value||submissionKey.value||taskId.value)return;loading.value=true;error.value='';submissionKey.value=storageRandomID();savePending(submissionKey.value,[]);try{await accepted(await applyEXT4(preview.value,submissionKey.value,preview.value.confirmation,true))}catch(e){error.value=message(e);if(e instanceof Ext4RejectedError){submissionKey.value='';savePending('',[])}}finally{loading.value=false}}
async function accepted(id:string){taskId.value=id;submissionKey.value='';savePending('',[]);void poll()}
function cancelled(){submissionKey.value='';savePending('',[]);stale.value=true}
async function poll(){if(disposed)return;try{task.value=await storageTask(taskId.value);finished.value=!['queued','running'].includes(task.value.state);if(finished.value){emit('settled');return}}catch(e){error.value=message(e)}timer=setTimeout(()=>void poll(),2000)}
function message(e:unknown){return e instanceof Error?e.message:'操作未完成，请查询原任务'}
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer)})
</script>
<style scoped>
.storage-mount-flow{color:var(--c-text,var(--storage-text,#263143))}.storage-mount-flow h3,.storage-mount-flow h4{padding:0;background:none;color:inherit;border:0;border-radius:0;box-shadow:none;line-height:1.5}.storage-mount-flow h3{font-size:16px;margin:0}.storage-mount-flow h4{font-size:14px;margin:20px 0 10px}.storage-mount-flow .storage-mount-ack{display:flex;align-items:flex-start;gap:8px;min-height:44px}.storage-mount-flow input[type=checkbox],.storage-mount-flow input[type=radio]{width:auto;min-height:0;flex:none;margin:3px 0 0;accent-color:var(--c-accent,#625be8)}.storage-mount-flow button{font:inherit;min-height:40px;padding:8px 12px;border:1px solid var(--c-line,#dfe5ee);border-radius:6px;background:var(--c-panel,#fff);color:inherit;cursor:pointer}.storage-mount-flow button:disabled{opacity:.55;cursor:not-allowed}.storage-mount-flow button.storage-primary-link{background:#515dcb;color:#fff;border-color:#515dcb}.storage-mount-flow :focus-visible{outline:2px solid var(--c-accent,#625be8);outline-offset:2px}:global(body[theme=dark] .storage-mount-flow button.storage-primary-link){background:#9baaff;color:#18213a;border-color:#9baaff}
.storage-inline-unmount{display:grid;justify-items:start;gap:8px}.storage-inline-unmount p{margin:0}.storage-inline-unmount .storage-inline-target{margin:0 0 4px 12px}.storage-inline-unmount .storage-mount-ack{margin:5px 0 0}
.storage-mount-intro{display:grid;gap:4px;margin-bottom:18px}.storage-mount-intro p{margin:0}.storage-mount-target{font-weight:600}.storage-mount-location{border:1px solid var(--c-line,#dfe5ee);border-radius:10px;padding:14px 16px 15px;margin:0}.storage-mount-location legend{padding:0 6px;margin-left:-6px;font-weight:600}.storage-mount-options{display:flex;flex-wrap:wrap;gap:8px 24px}.storage-mount-options label{display:inline-flex;gap:7px;align-items:flex-start}.storage-mount-recommended{margin:10px 0 0;padding:9px 11px;border-radius:7px;background:var(--c-soft,#8881);font-weight:600;overflow-wrap:anywhere}.storage-mount-help{font-size:12px;color:var(--c-muted,#64748b);margin:9px 0 0;overflow-wrap:anywhere}.storage-mount-previous{margin-top:10px}.storage-mount-boot{display:flex;align-items:flex-start;gap:10px;min-height:44px;margin:14px 0 0;padding:12px 14px;border:1px solid var(--c-line,#dfe5ee);border-radius:10px;background:var(--c-soft,#8881)}.storage-mount-boot span{display:grid;gap:2px}.storage-mount-boot strong{font-size:13px}.storage-mount-boot small{font-size:11px;line-height:1.5;color:var(--c-muted,#64748b)}section{font-size:13px;line-height:1.7}input:not([type=radio]):not([type=checkbox]){box-sizing:border-box;width:100%;max-width:400px;padding:9px;border:1px solid var(--line-color,#dfe5ee);border-radius:6px;color:inherit;background:transparent;font:inherit}footer{display:flex;gap:10px;justify-content:flex-end;margin-top:22px}p{overflow-wrap:anywhere}@media(max-width:600px){.storage-mount-location{padding:12px}.storage-mount-options{display:grid;gap:8px}.storage-mount-flow button{min-height:44px}}
</style>
