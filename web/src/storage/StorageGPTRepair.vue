<template>
 <section class="gpt-repair" data-gpt-repair :aria-busy="loading||stage==='running'">
  <p class="gpt-identity"><strong>{{deviceName(disk).toUpperCase()}}</strong> · {{disk.model||'型号尚未核实'}} · {{capacityLabel(disk.capacity.blockBytes)}}<br><span>{{disk.identity.serial?'序列号尾号 '+disk.identity.serial.slice(-4):disk.identity.wwn||'稳定身份待核实'}}</span></p>
  <div v-if="loading" class="gpt-card" role="status">正在核对主 GPT、旧备份和盘尾记录…</div>
  <template v-else-if="stage==='review'&&preview">
   <div class="gpt-card gpt-warning"><span class="storage-status warning">分区表需要整理</span><h3>保留现有分区，整理备份位置</h3><p>当前分区表仍指向旧的盘尾。修复只更新 GPT 元数据，系统、引导、根目录及其他分区保持原位置和文件。</p></div>
   <dl class="gpt-facts"><dt>当前备份位置</dt><dd>扇区 {{preview.health.oldBackup}}</dd><dt>调整后备份位置</dt><dd>扇区 {{preview.health.newBackup}}</dd><dt>预计新增可规划空间</dt><dd>{{extraCapacity}}</dd><dt>盘尾历史记录</dt><dd>{{preview.health.tailConflict?'检测到另一份分区表；执行时会覆盖':'未发现冲突分区表'}}</dd></dl>
   <div class="gpt-card"><h3>这些分区将保持不变</h3><ul><li v-for="part in preview.health.partitions" :key="part.number"><strong>{{deviceName(disk).toUpperCase()}}{{disk.currentPath.match(/\d$/)?'p':''}}{{part.number}}</strong><span>{{capacityLabel(partBytes(part))}} · {{partLabel(part.number)}} · {{partMount(part.number)}}</span></li></ul></div>
   <p class="gpt-note">系统盘仍不能整盘重建。修复成功后会重新读取空闲范围；创建分区与格式化须另行核对和确认。</p>
   <button class="gpt-download" @click="downloadBackup">下载修复前分区表备份</button>
   <label class="gpt-check"><input v-model="acknowledged" type="checkbox">我已核对保留分区，并确认覆盖盘尾历史分区表记录</label>
   <label class="gpt-type"><span>输入 {{preview.confirmation}} 确认这块硬盘</span><input v-model.trim="typed" :aria-label="'输入 '+preview.confirmation+' 确认硬盘'" autocomplete="off"></label>
   <p v-if="stale||error" class="gpt-error" role="alert">{{stale||error}}</p>
   <footer><button @click="$emit('back')">返回硬盘概览</button><button class="primary" :disabled="!!stale||working||!!blocked||!acknowledged||typed!==preview.confirmation" @click="apply">{{working?'正在提交…':'确认整理分区表'}}</button></footer>
  </template>
  <template v-else-if="stage==='running'"><div class="gpt-card"><span class="storage-status">正在执行</span><h3>整理 GPT 分区表</h3><p>任务在后台继续。请等待读回核验，期间不要开始分区或格式化。</p><ol><li v-for="(step,index) in preview?.steps" :key="index">{{step}}<span> · {{task?.steps?.[index]?.state||'待执行'}}</span></li></ol></div><p v-if="error" class="gpt-error" role="status">{{error}}</p><button v-if="taskId" @click="$emit('task',taskId)">查看原任务</button></template>
  <template v-else-if="stage==='succeeded'"><div class="gpt-card gpt-success"><span class="storage-status">已核验</span><h3>分区表已整理</h3><p>主备 GPT 已一致，原有分区条目和内核分区位置保持不变。可以继续规划已重新核实的未分配空间。</p></div><footer><button @click="$emit('back')">返回硬盘概览</button><button class="primary" @click="$emit('continue')">继续使用未分配空间</button></footer></template>
  <template v-else><div class="gpt-card gpt-warning"><h3>{{stage==='failed'?'修复未全部完成':stage==='needs-review'?'写入完成，布局待核对':'当前不能安全修复'}}</h3><p class="gpt-error" role="alert">{{task?.error||error||'分区表证据尚未核实。'}}</p><p>核对结果确认前，请暂停分区与格式化。原任务及修复前备份仍可查看。</p></div><footer><button @click="$emit('back')">返回硬盘概览</button><button v-if="taskId" @click="$emit('task',taskId)">查看原任务</button><button :disabled="loading" @click="stage==='needs-review'?recheck():load()">重新检测</button></footer></template>
  <StoragePendingSubmission v-if="submissionKey&&!taskId" :submission-key="submissionKey" @found="accepted" @cancelled="cancelled" />
 </section>
</template>
<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref,watch} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {deviceName} from './diskLayout'
import {previewGPTRepair,submitGPTRepair,inspectGPTHealth,type GPTRepairPreview} from './gptRepairClient'
import {storageTask} from './diskEditorClient'
import {Ext4RejectedError} from './ext4Client'
import {readPending,savePending} from './ext4Pending'
import {storageRandomID} from './randomID'
import StoragePendingSubmission from './StoragePendingSubmission.vue'

const props=defineProps<{disk:StorageResource;resources:StorageResource[];blocked:boolean;refresh:()=>Promise<unknown>}>()
const emit=defineEmits<{back:[];continue:[];task:[id:string]}>()
const stage=ref<'review'|'running'|'succeeded'|'failed'|'needs-review'|'unavailable'>('unavailable'),loading=ref(false),working=ref(false),error=ref(''),stale=ref(''),preview=ref<GPTRepairPreview>(),typed=ref(''),acknowledged=ref(false),submissionKey=ref(''),taskId=ref(''),task=ref<Awaited<ReturnType<typeof storageTask>>>()
const originalKey=JSON.stringify([props.disk.id,props.disk.identity,props.disk.revision,props.disk.capacity.blockBytes])
let disposed=false,timer:ReturnType<typeof setTimeout>|undefined
watch(()=>JSON.stringify([props.disk.id,props.disk.identity,props.disk.revision,props.disk.capacity.blockBytes]),value=>{if(value!==originalKey&&!taskId.value)stale.value='硬盘身份或布局已变化，请返回重新检查。'})
const sector=computed(()=>BigInt(props.disk.details?.logicalSectorBytes||'512'))
const extraCapacity=computed(()=>{const h=preview.value?.health;if(!h?.oldBackup||!h.newLast||!sector.value)return'待核实';const sectors=BigInt(h.newLast)-BigInt(h.oldBackup)+16384n/sector.value+1n;return sectors>0n?capacityLabel(String(sectors*sector.value)):'待核实'})
function partBytes(part:{bounds:{start:string;end:string}}){return String((BigInt(part.bounds.end)-BigInt(part.bounds.start)+1n)*sector.value)}
function partResource(number:number){return props.resources.find(r=>r.kind==='partition'&&r.parents.includes(props.disk.id)&&r.details?.partitionNumber===String(number))}
function partLabel(number:number){const r=partResource(number);return r?.protected?'系统保护':r?.filesystem?.toUpperCase()||'原有分区'}
function partMount(number:number){return partResource(number)?.mounts.join('、')||'未挂载'}
function message(e:unknown){return e instanceof Error?e.message:'请求未完成，请查询原任务。'}
async function load(){if(loading.value)return;loading.value=true;error.value='';try{const value=await previewGPTRepair(props.disk.id);if(disposed)return;preview.value=value;taskId.value='';task.value=undefined;typed.value='';acknowledged.value=false;stage.value='review'}catch(e){if(!disposed){error.value=message(e);stage.value='unavailable'}}finally{if(!disposed)loading.value=false}}
async function recheck(){if(loading.value)return;loading.value=true;try{await props.refresh();const health=await inspectGPTHealth(props.disk.id);if(disposed)return;if(health.state==='healthy'){error.value='';stage.value='succeeded'}else error.value='分区表和内核布局仍未一致，请查看原任务记录。'}catch(e){if(!disposed)error.value=message(e)}finally{if(!disposed)loading.value=false}}
function downloadBackup(){if(!preview.value)return;const payload={schema:'quickstart-gpt-before-v1',disk:{path:preview.value.disk.currentPath,identity:preview.value.disk.identity,capacity:preview.value.disk.capacity.blockBytes},health:preview.value.health,before:preview.value.backup};const blob=new Blob([JSON.stringify(payload,null,2)],{type:'application/json'}),url=URL.createObjectURL(blob),anchor=document.createElement('a');anchor.href=url;anchor.download='quickstart-gpt-'+preview.value.confirmation.toLowerCase()+'-before.json';document.body.append(anchor);anchor.click();anchor.remove();setTimeout(()=>URL.revokeObjectURL(url),1000)}
async function apply(){if(!preview.value||working.value||stale.value||props.blocked||!acknowledged.value||typed.value!==preview.value.confirmation)return;working.value=true;error.value='';const key=storageRandomID();try{if(readPending().key)throw new Ext4RejectedError('请先核对原提交。');savePending(key,[]);submissionKey.value=key;stage.value='running';await accepted(await submitGPTRepair(preview.value,key,typed.value))}catch(e){if(!disposed){error.value=message(e);if(e instanceof Ext4RejectedError){savePending('',[]);submissionKey.value='';stage.value='review'}}}finally{if(!disposed)working.value=false}}
async function accepted(id:string){if(disposed)return;taskId.value=id;submissionKey.value='';savePending('',[]);stage.value='running';void poll()}
function cancelled(){submissionKey.value='';savePending('',[]);stale.value='原提交已撤销，请重新检查分区表状态。';stage.value='review'}
async function poll(){if(disposed||!taskId.value)return;try{task.value=await storageTask(taskId.value);if(!['queued','running'].includes(task.value.state)){await props.refresh();if(disposed)return;if(task.value.state!=='succeeded'){stage.value='failed';return}const health=await inspectGPTHealth(props.disk.id);if(health.state==='healthy'){error.value='';stage.value='succeeded';return}error.value='任务写入已完成，但分区表或内核布局仍未核实；可能需要重启后重新检测。';stage.value='needs-review';return}}catch(e){if(!disposed)error.value=message(e)}if(!disposed)timer=setTimeout(()=>void poll(),3000)}
onMounted(()=>void load())
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer)})
</script>
<style scoped>
.gpt-repair{font:13px/1.6 system-ui;color:var(--storage-text,#263143)}.gpt-identity{margin:0 0 16px}.gpt-identity span,.gpt-note{color:var(--c-muted,#64748b)}.gpt-card{padding:16px;margin:12px 0;border:1px solid var(--c-line,#dfe5ee);border-radius:9px;background:var(--c-panel,#fff)}.gpt-card h3{margin:7px 0;font-size:16px}.gpt-card p{margin:6px 0}.gpt-warning{border-color:var(--c-warn,#b45a26)}.gpt-success{border-color:#3c9b68}.gpt-facts{display:grid;grid-template-columns:minmax(110px,38%) 1fr;gap:7px 12px;margin:18px 0}.gpt-facts dt{color:var(--c-muted,#64748b)}.gpt-facts dd{margin:0;overflow-wrap:anywhere}.gpt-card ul{list-style:none;margin:10px 0 0;padding:0}.gpt-card li{display:flex;justify-content:space-between;gap:12px;padding:7px 0;border-top:1px solid var(--c-line,#dfe5ee)}.gpt-card li span{color:var(--c-muted,#64748b);text-align:right}.gpt-note{padding:10px;background:var(--c-soft,#8881);border-radius:6px}.gpt-check{display:flex;gap:9px;align-items:flex-start;margin:15px 0;min-height:44px}.gpt-check input{margin-top:4px;accent-color:var(--c-accent,#625be8)}.gpt-type{display:grid;gap:5px}.gpt-type input{box-sizing:border-box;width:100%;padding:10px;border:1px solid var(--c-line,#dfe5ee);border-radius:6px;background:var(--c-panel,#fff);color:inherit;font:inherit}.gpt-error{color:#a33d24}.gpt-repair footer{display:flex;justify-content:flex-end;gap:8px;flex-wrap:wrap;margin-top:20px}.gpt-repair button{min-height:44px;padding:8px 12px;border:1px solid var(--c-line,#dfe5ee);border-radius:6px;background:var(--c-panel,#fff);color:inherit;font:inherit;cursor:pointer}.gpt-repair button:disabled{opacity:.55;cursor:not-allowed}.gpt-repair button.primary{background:#515dcb;color:#fff;border-color:#515dcb}.gpt-download{margin-top:4px;color:var(--c-accent,#625be8)!important}.gpt-card ol{padding-left:20px}.gpt-card ol span{color:var(--c-muted,#64748b)}@media(max-width:600px){.gpt-card li{display:grid;gap:0}.gpt-card li span{text-align:left}.gpt-type input{font-size:16px}}
</style>
