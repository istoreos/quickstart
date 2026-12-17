<!-- DESIGN ONLY: one short ordinary-EXT4 flow on home and A. No device requests. -->
<template>
 <StorageDiskManagerPrototype v-if="planning" :drive="drive" :initial-part="part.id" intent="setup" :initial-size="size" :initial-alignment="alignment" :suspended="!!mountTarget" return-label="返回创建设置" @close="returnFromPlanning" @part="$emit('layout',$event)" @pool="openPool" @mount="mountTarget=drive.parts.find(p=>p.id===$event)" />
 <NetworkWidgetDialog v-if="mountTarget" title="挂载文件系统" @close="mountTarget=undefined"><StorageExistingMountPrototype :disk="drive" :part="mountTarget" operation="mount" @close="mountTarget=undefined" /><footer class="fp-return"><button @click="mountTarget=undefined">返回调整结果</button></footer></NetworkWidgetDialog>
 <component v-else-if="!planning" :is="embedded?'div':NetworkWidgetDialog" :title="stage==='result'?'普通文件分区已就绪':stage==='review'?'核对方案':quickOnly?'格式化并挂载':'创建普通文件分区'" @close="close">
  <section ref="root" class="file-partition" data-file-partition :aria-busy="stage==='running'">
   <h3 v-if="embedded">{{stage==='result'?'普通文件分区已就绪':stage==='review'?'核对方案':stage==='running'?'正在创建普通文件分区':stage==='failed'?'操作结果':'创建普通文件分区'}}</h3>
   <template v-if="stage==='edit'">
    <p class="fp-target" data-fixed-free-target><strong>{{drive.id.toUpperCase()}}</strong> · 剩余空间 {{identityCapacity(part.size)}}</p>
    <form @submit.prevent="review">
     <StorageCapacityControlPrototype :model-value="size" :capacity="part.size" :start="part.start" :alignment="alignment" @change="changeCapacity" />
     <div class="fp-filesystem"><span>文件系统</span><strong>EXT4</strong><small>用于保存和共享文件</small><button v-if="!quickOnly" type="button" class="fp-link" @click="planning=true">更多用途 ›</button></div>
     <fieldset><legend>挂载位置</legend><div class="fp-options"><label><input v-model="mountMode" type="radio" value="auto" />自动生成（推荐）</label><label><input v-model="mountMode" type="radio" value="manual" />手动设置</label></div><p v-if="mountMode==='auto'&&automatic.state==='ready'" class="fp-path">预计 {{automatic.path}}</p><p v-else-if="mountMode==='auto'" class="fp-message" role="status">{{automatic.reason}} <button v-if="automatic.state!=='checking'" type="button" class="fp-link" @click="resolveName">重试</button></p><label v-if="mountMode==='manual'" class="fp-manual"><span class="fp-muted">使用 /mnt 下的目录</span><input v-model.trim="manualPath" placeholder="/mnt/my-files" aria-label="挂载点" /></label><p v-if="pathIssue" class="fp-message" role="status">{{pathIssue}}</p></fieldset>
     <label class="fp-boot"><input v-model="autoMount" type="checkbox" />开机自动挂载</label>
     <p class="fp-preserved">{{preserved}}</p><p v-if="issue||error" class="fp-message" role="alert">{{issue||error}}</p>
     <footer><button type="button" @click="close">取消</button><button type="submit" class="fp-primary" :disabled="!!issue||!!sizeIssue||!!pathIssue||!mountPath">核对方案</button></footer>
    </form>
   </template>
   <template v-else-if="stage==='review'">
    <p class="fp-target"><strong>{{drive.id.toUpperCase()}}</strong> · 仅使用所选未分配空间</p>
    <ol class="fp-steps"><li>创建普通分区</li><li>格式化为 EXT4</li><li>挂载并使用</li></ol>
    <dl><dt>本次容量</dt><dd>{{identityCapacity(size)}}</dd><dt>完成后剩余</dt><dd>{{identityCapacity(remaining)}}</dd><dt>挂载位置</dt><dd>{{mountPath}}</dd><dt>开机自动挂载</dt><dd>{{autoMount?'启用':'不启用，仅本次挂载'}}</dd></dl>
    <p class="fp-preserved">{{preserved}}</p><p class="fp-muted">{{quickOnly?'仅使用所选未分配空间；执行失败不自动回滚。':'仅新建所选未分配范围，不卸载或修改其他分区。执行前再次核对身份、范围、占用、目录和能力；检查不通过时停止，失败不承诺自动回滚。'}}</p>
    <p v-if="reviewIssue||error" class="fp-message" role="alert">{{reviewIssue||error}}</p>
    <footer><button @click="edit">返回修改</button><button class="fp-primary" :disabled="!!reviewIssue" @click="run">创建并挂载</button></footer>
   </template>
   <template v-else-if="stage==='running'"><h3>正在创建并挂载…</h3><p class="fp-muted">请等待任务结果。</p></template>
   <template v-else-if="stage==='failed'"><h3>创建未完成</h3><p class="fp-message" role="alert">{{error}}</p><p class="fp-muted">请核对任务记录与当前布局，已完成的操作不自动回滚。</p><footer><button @click="close">关闭</button><button v-if="drive.parts.includes(part)" @click="edit">返回检查</button></footer></template>
   <template v-else-if="actual">
    <dl><dt>分区</dt><dd>{{actual.id}} · {{identityCapacity(actual.size)}}</dd><dt>文件系统</dt><dd>{{actual.fs}}</dd><dt>挂载位置</dt><dd>{{actual.mount}}</dd><dt>开机自动挂载</dt><dd>{{actual.mountConfig?.enabled?'已配置':'未启用，仅本次挂载'}}</dd><dt>剩余未分配</dt><dd>{{identityCapacity(actualRemaining)}}</dd></dl>
    <p class="fp-preserved">{{preserved}}</p><p class="fp-muted">{{actual.mountConfig?.enabled?'已保存开机挂载配置。':'本次已挂载，未启用开机自动挂载。'}}内存演示，未操作真实硬盘。</p>
    <button v-if="!quickOnly&&freeAfter" class="fp-link fp-continue" @click="$emit('next',freeAfter.id)">继续创建分区 ›</button>
    <footer><button @click="$emit('layout',actual.id)">查看分区</button><button class="fp-primary" @click="$emit('files',actual.mount)">打开文件</button><button @click="close">完成</button></footer>
   </template>
  </section>
 </component>
</template>
<script setup lang="ts">
import {computed,nextTick,onUnmounted,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import StorageCapacityControlPrototype from './StorageCapacityControlPrototype.vue'
import StorageDiskManagerPrototype from './StorageDiskManagerPrototype.vue'
import StorageExistingMountPrototype from './StorageExistingMountPrototype.vue'
import {alignedExtent,alignedSize,alignedValue} from './storageAllocationPrototype'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import {workbench,nextPartition,queueSetup,applyChanges,reason,mountPathIssue,type Drive,type Part} from './storageWorkbenchPrototype'
import {freePartitionIssue,freePartitionFingerprint} from './storageFreePartitionPrototype'
import {quickIssue} from './storageLegacyHomePrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'
import {identityCapacity} from './storageDiskIdentityPrototype'
import {previewMountName,type MountNameResult} from './storageMountNamePrototype'
const props=defineProps<{drive:Drive;part:Part;useAll?:boolean;embedded?:boolean;quickOnly?:boolean}>(),emit=defineEmits<{close:[];layout:[id:string];next:[id:string];files:[path:string]}>(),route=useRoute(),router=useRouter()
const root=ref<HTMLElement>(),alignment=ref(4),planning=ref(false),mountTarget=ref<Part>()
function changeCapacity(value:{size:number;alignment:number}){alignment.value=value.alignment;capacityMode.value='custom';customSize.value=value.size}
function returnFromPlanning(){planning.value=false;if(!props.drive.parts.includes(props.part))emit('close')}
function openPool(id:string){void router.push({path:'/storage',query:{...route.query,review:'pools',tab:'pools',pool:id,'identity-scene':route.query['identity-scene']||'a',part:undefined,disk:undefined,adjust:undefined}})}
const stage=ref<'edit'|'review'|'running'|'result'|'failed'>('edit'),capacityMode=ref(props.useAll?'all':'custom'),customSize=ref(alignedSize(Math.min(32,props.part.size),alignedExtent(props.part.start,props.part.size,4).size,4)),mountMode=ref('auto'),autoMount=ref(true),manualPath=ref(''),error=ref(''),planId=ref<number>(),actual=ref<Part>(),automatic=ref<MountNameResult>({state:'checking',path:'',reason:'正在生成挂载目录…'})
const initialFingerprint=freePartitionFingerprint(props.drive)
const sourceIssue=()=>freePartitionIssue(props.drive,props.part)||(freePartitionFingerprint(props.drive)!==initialFingerprint?'布局、身份或挂载状态已变化，请返回重新选择未分配空间。':'')
const plannedPart=computed(()=>nextPartition(props.drive)),extent=computed(()=>alignedExtent(props.part.start,props.part.size,alignment.value)),size=computed(()=>capacityMode.value==='all'?extent.value.size:Number(customSize.value)),remaining=computed(()=>Math.max(0,props.part.size-size.value)),mountPath=computed(()=>mountMode.value==='auto'?automatic.value.path:manualPath.value)
const sizeIssue=computed(()=>!Number.isFinite(size.value)||size.value<.015625||size.value>extent.value.size?'容量须至少 16 MiB，且不超过所选剩余空间。':!alignedValue(size.value,alignment.value)?'容量未满足所选对齐粒度。':'')
const pathIssue=computed(()=>mountMode.value==='auto'&&automatic.value.state!=='ready'?'':mountPathIssue(mountPath.value,props.part))
const issue=computed(()=>stage.value==='edit'?(sourceIssue()||quickIssue(props.drive,props.part,'format')):'')
const reviewIssue=computed(()=>sourceIssue()||requireFeatures(['partition','ext4','mount'])||reason(props.part)||(!workbench.changes.some(c=>c.id===planId.value)||workbench.changes.some(c=>c.id!==planId.value)?'待执行计划已变化，请返回重新核对。':'')||pathIssue.value)
const preserved=computed(()=>props.drive.parts.some(p=>p.protected||p.kind==='system')?'系统分区与其他分区保留。':'同盘其他分区与文件保留。')
const actualRemaining=computed(()=>props.drive.parts.filter(p=>p.kind==='free'&&p.start>=props.part.start-1e-8&&p.start+p.size<=props.part.start+props.part.size+1e-8).reduce((sum,p)=>sum+p.size,0))
const freeAfter=computed(()=>props.drive.parts.find(p=>p.kind==='free'&&Math.abs(p.start-(extent.value.start+size.value))<1e-8&&alignedExtent(p.start,p.size,alignment.value).size>=16/1024))
watch(stage,async()=>{await nextTick();root.value?.closest<HTMLElement>('[role=dialog]')?.focus()})
let generation=0
async function resolveName(){const current=++generation;automatic.value={state:'checking',path:'',reason:'正在生成挂载目录…'};const result=await previewMountName(props.drive,plannedPart.value,String(route.query['mount-name']||'ready'));if(current===generation)automatic.value=result}
watch([plannedPart,()=>route.query['mount-name']],()=>{if(stage.value==='edit')void resolveName()},{immediate:true})
defineExpose({leave:()=>{if(stage.value==='running')return false;if(stage.value==='review'){removePlan();stage.value='edit'}return true},result:actual})
function removePlan(){if(planId.value!==undefined){workbench.changes=workbench.changes.filter(c=>c.id!==planId.value);planId.value=undefined}}
function close(){if(stage.value==='running')return;removePlan();emit('close')}
function edit(){removePlan();error.value='';stage.value='edit';void resolveName()}
function review(){if(issue.value||sizeIssue.value||pathIssue.value||!mountPath.value)return;error.value='';const predicted=plannedPart.value,ok=queueSetup(props.part.id,{purpose:'files',files:size.value,hosts:0,apps:0,management:'existing',managementSize:0,fileMount:mountPath.value,fileAutoMount:autoMount.value,fileStart:extent.value.start});if(!ok){error.value=workbench.feedback;return}const change=workbench.changes.at(-1)!;planId.value=change.id;const verify=change.verify;change.verify=()=>sourceIssue()||verify()||(nextPartition(props.drive)!==predicted?'分区编号已变化，请重新核对挂载目录。':'');change.title='创建普通文件分区';change.impact=`在 ${props.drive.id} 的未分配范围创建 ${identityCapacity(size.value)} EXT4，挂载到 ${mountPath.value}；剩余 ${identityCapacity(remaining.value)}。${preserved.value}开机自动挂载：${autoMount.value?'启用':'不启用，仅本次挂载'}。`;stage.value='review'}
async function run(){if(stage.value!=='review'||reviewIssue.value)return;const expectedPath=mountPath.value,expectedSize=size.value,id=planId.value;stage.value='running';await applyChanges();const job=workbench.jobs.find(j=>j.id===id);if(job?.status!=='完成'){error.value=job?.detail||'未取得成功的任务结果，请查看任务记录。';stage.value='failed';return}const result=props.drive.parts.find(p=>p.kind==='files'&&Math.abs(p.start-extent.value.start)<1e-8);if(!result||result.fs!=='EXT4'||result.mount!==expectedPath||Math.abs(result.size-expectedSize)>1e-8||result.mountConfig?.enabled!==autoMount.value){error.value='任务结果与方案不一致，请查看当前布局。';stage.value='failed';return}actual.value=result;stage.value='result'}
onUnmounted(()=>{generation++;removePlan()})
</script>
<style scoped>
.file-partition{font:13px/1.65 system-ui;color:var(--c-text,#263143)}.file-partition p{margin:0 0 12px}.fp-target{font-size:14px}.fp-return{display:flex;justify-content:flex-end;margin-top:16px}.fp-boot{display:flex;align-items:center;gap:8px;min-height:40px;margin:8px 0 12px}.fp-boot input{accent-color:var(--c-accent,#625be8)}.file-partition fieldset{border:0;padding:0;margin:18px 0}.file-partition legend{font-weight:600;margin-bottom:8px;padding:0}.fp-options{display:flex;flex-wrap:wrap;gap:8px 20px}.fp-options label{display:flex;align-items:center;gap:6px;cursor:pointer}.fp-options input{margin:0;accent-color:var(--c-accent,#625be8)}.file-partition input:not([type=radio]):not([type=checkbox]){box-sizing:border-box;border:1px solid var(--c-line,#dfe5ee);background:var(--c-panel,#fff);color:inherit;border-radius:6px;padding:9px;font:inherit;min-width:0}.fp-size{display:flex;align-items:center;gap:8px;margin:12px 0}.fp-size input{width:135px}.file-partition .fp-muted{font-size:12px;color:var(--c-muted,#64748b);margin-top:8px}.fp-filesystem{display:flex;align-items:center;gap:16px;padding:12px 0;border-block:1px solid var(--c-line,#dfe5ee)}.fp-filesystem small{color:var(--c-muted,#64748b)}.file-partition .fp-path{margin-top:10px;font-family:ui-monospace,monospace;overflow-wrap:anywhere}.fp-manual{display:grid;gap:6px;margin-top:10px}.file-partition .fp-preserved{padding:10px 12px;border-radius:6px;background:var(--c-soft,#f3f6fa);font-size:12px}.file-partition .fp-message{font-size:12px;margin-top:8px;color:var(--c-text,#263143)}.file-partition button{font:inherit;color:inherit;border:1px solid var(--c-line,#dfe5ee);background:var(--c-panel,#fff);border-radius:6px;padding:8px 12px;cursor:pointer}.file-partition button:disabled{opacity:.5;cursor:not-allowed}.file-partition .fp-primary{background:var(--c-accent,#625be8);color:var(--c-panel,#fff);border-color:var(--c-accent,#625be8)}.file-partition .fp-link{border:0;padding:4px 0;background:none;color:var(--c-accent,#625be8)}.file-partition footer{display:flex;justify-content:flex-end;gap:8px;margin-top:20px;flex-wrap:wrap}.file-partition dl{display:grid;grid-template-columns:100px minmax(0,1fr);gap:12px;margin:20px 0}.file-partition dt{color:var(--c-muted,#64748b)}.file-partition dd{margin:0;overflow-wrap:anywhere}.fp-steps{display:flex;flex-wrap:wrap;gap:8px 24px;padding-left:18px;font-size:12px}.fp-continue{margin-top:8px}@media(max-width:600px){.fp-options label{min-height:40px}.file-partition button{min-height:44px}.fp-filesystem{gap:12px;flex-wrap:wrap}.fp-filesystem small{margin-left:auto}.file-partition dl{grid-template-columns:85px minmax(0,1fr)}}
</style>
