<!-- DESIGN ONLY: choose an object before preparing changes. No mutations here. -->
<template>
 <section class="dss" data-disk-scope>
  <h3>选择要操作的空间</h3>
  <p class="dss-intro">先选择分区或未分配空间，再检查对应范围。</p>
  <div class="dss-map" aria-label="选择调整范围的硬盘布局"><button v-for="p in disk.parts" :key="p.id" :class="[p.kind,{selected:selected===p.id}]" :style="{flexGrow:p.size}" :aria-pressed="selected===p.id" :aria-label="'选择范围 '+label(p)" :title="label(p)" @click="$emit('select',p.id)"><strong>{{p.kind==='free'?'未分配':p.id}}</strong><small>{{identityCapacity(p.size)}}</small></button></div>
  <div class="dss-list"><button v-for="p in disk.parts" :key="p.id" :data-scope-part="p.id" :aria-pressed="selected===p.id" :class="{selected:selected===p.id}" @click="$emit('select',p.id)"><span class="dss-row-title"><strong>{{label(p)}}</strong><span>{{identityCapacity(p.size)}} <span aria-hidden="true">{{selected===p.id?'✓':'›'}}</span></span></span><span class="dss-row-meta">{{description(p)}}</span></button></div>
  <p v-if="part?.kind==='free'&&!issue" class="dss-guidance">仅使用这 {{identityCapacity(part.size)}} 未分配空间，同盘其他分区与文件保留。</p>
  <p v-else-if="part?.kind==='files'&&!issue" class="dss-guidance">{{part.mount?'需要先确认卸载 '+part.id+'，再检查占用；现有文件不会在检查阶段被清除。':'先检查 '+part.id+' 是否有软件占用，原分区与文件保持保留。'}}</p>
  <p v-else-if="part" id="dss-reason" class="dss-warning">{{issue}}</p>
  <p v-else class="dss-guidance">请选择上方一个分区或未分配空间。</p>
  <details class="dss-more"><summary>整盘调整与设备信息</summary><p>整盘调整会检查整块硬盘。所有原分区先保留，删除仍需逐项安排并最终确认。</p><button v-if="disk.partitionTable==='gpt'" :disabled="!!wholeIssue" @click="$emit('whole')">调整整个硬盘</button><template v-else><button :disabled="!!gptIssue" @click="$emit('gpt')">{{disk.partitionTable==='none'?'初始化为 GPT':'重新规划为 GPT'}}</button><p class="dss-reason">{{gptIssue||'将删除全部原分区和原文件；不提供保留数据转换，最终核对前不写入。'}}</p></template><p v-if="wholeIssue" class="dss-reason">暂不能调整整盘：{{wholeIssue}}<template v-if="disk.partitionTable==='gpt'&&disk.parts.some(p=>p.kind==='free')"> 可选择上方独立未分配空间，检查后单独使用。</template></p><dl><dt>型号</dt><dd>{{disk.model}}</dd><dt>序列号</dt><dd>{{disk.serial||'未提供'}}</dd><dt>分区表</dt><dd>{{partitionTableName(disk)}}</dd></dl></details>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {type Drive,type Part,workbench} from './storageWorkbenchPrototype'
import {createDiskEditor,scopePartIssue,protectedPart,gptRebuildIssue,partitionTableName} from './storageDiskEditorPrototype'
import {freePartitionIssue} from './storageFreePartitionPrototype'
import {identityCapacity} from './storageDiskIdentityPrototype'
const props=defineProps<{disk:Drive;selected:string}>()
defineEmits<{select:[id:string];whole:[];gpt:[]}>()
// This probe is read-only. Only a subsequent editor can prepare or apply changes.
const probe=createDiskEditor(props.disk)
const part=computed(()=>props.disk.parts.find(p=>p.id===props.selected))
const label=(p:Part)=>p.kind==='free'?'未分配空间':p.id+' · '+(p.partitionName||p.name)
const description=(p:Part)=>protectedPart(p)?'系统保护 · 保留，不能修改':p.owner||['hosts','apps','raid','raw'].includes(p.kind)?p.fs+' · '+(p.owner?p.owner+' 管理':'结构尚未接管'):p.kind==='free'?(props.disk.partitionTable==='gpt'?'可用于创建分区':props.disk.partitionTable==='none'?'需先核实并初始化 GPT':'当前仅查看；整盘重建见下方高级信息'):p.fs+' · '+(p.mount?'已挂载到 '+p.mount:'尚未挂载')
const issue=computed(()=>!part.value?'请选择操作范围。':probe.baseIssue.value||(part.value.kind==='free'?freePartitionIssue(props.disk,part.value,['partition']):scopePartIssue(part.value))||'')
const ownerAction=computed(()=>part.value?.kind==='hosts'||part.value?.owner==='LightHost'?'host':part.value?.kind==='apps'?'pool':part.value?.kind==='raid'||part.value?.owner==='RAID'?'raid':'')
const primary=computed(()=>{
 if(!part.value||protectedPart(part.value))return undefined
 if(props.disk.partitionTable==='none'&&part.value.kind==='free')return {kind:'gpt',label:'初始化为 GPT',issue:gptIssue.value}
 if(ownerAction.value)return {kind:ownerAction.value,label:ownerAction.value==='host'?'前往 LightHost 管理':ownerAction.value==='raid'?'前往 RAID 管理':'查看所属存储池',issue:workbench.busy?'请等待当前任务完成。':''}
 if(part.value.kind==='raw')return undefined
 return {kind:'plan',label:part.value.kind==='free'?'使用这 '+identityCapacity(part.value.size):'检查此分区',issue:issue.value}
})
const gptIssue=computed(()=>gptRebuildIssue(props.disk))
const wholeIssue=computed(()=>probe.system?'系统盘不能整盘调整，请选择独立普通分区或未分配空间。':probe.occupancyIssue.value)
defineExpose({primary})
</script>
<style scoped>
.dss{--sw-muted:#5f6b7e;font-size:14px}:global(body[theme=dark] .dss){--sw-muted:#b2bdd0}.dss h3{font-size:17px;margin:0}.dss .dss-intro{font-size:12px;color:var(--sw-muted);margin:8px 0 20px}.dss-map{display:flex;gap:4px;margin:0 0 18px;overflow-x:auto;padding:3px}.dss .dss-map>button{min-width:64px;min-height:68px;flex-basis:0;text-align:left;border-top:4px solid #66af8a;border-radius:6px;padding:9px 7px}.dss-map strong,.dss-map small{display:block;overflow-wrap:anywhere}.dss-map strong{font-size:12px}.dss-map small{font-size:11px;margin-top:4px}.dss .dss-map>.hosts{border-top-color:#7881d9}.dss .dss-map>.apps{border-top-color:#729ed6}.dss .dss-map>.system{border-top-color:#a8b0bc}.dss .dss-map>.free{border-style:dashed;border-top-color:#bbc4d1;background:var(--sw-soft)}.dss .dss-map>.selected{outline:2px solid var(--sw-accent);outline-offset:-2px;background:var(--sw-tint)}.dss-list{border:1px solid var(--sw-line);border-radius:8px;overflow:hidden}.dss .dss-list>button{width:100%;display:block;text-align:left;border:0;border-bottom:1px solid var(--sw-line);border-radius:0;padding:15px 13px;min-height:76px}.dss .dss-list>button:last-child{border-bottom:0}.dss .dss-list>button.selected{box-shadow:inset 3px 0 var(--sw-accent);background:var(--sw-tint)}.dss-row-title{display:flex;align-items:baseline;justify-content:space-between;gap:10px}.dss-row-title strong{font-size:14px;overflow-wrap:anywhere;min-width:0}.dss-row-title>span{font-size:12px;white-space:nowrap}.dss-row-meta{display:block;margin-top:6px;font-size:12px;color:var(--sw-muted);overflow-wrap:anywhere}.dss .dss-guidance,.dss .dss-warning{margin:18px 0;font-size:12px;line-height:1.8}.dss .dss-warning{background:var(--sw-warn);color:var(--sw-warn-text);border-radius:7px;padding:12px}.dss-more{border-top:1px solid var(--sw-line);margin-top:24px!important;font-size:12px}.dss-more>summary{padding:12px 0;min-height:44px}.dss-more p{line-height:1.8;margin:10px 0}.dss-more button{min-height:44px}.dss-reason{color:var(--sw-warn-text)!important}.dss-more dl{font-size:12px}.dss-more dd{overflow-wrap:anywhere}
</style>
