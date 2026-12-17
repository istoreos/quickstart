<!-- DESIGN ONLY: whole-disk recognition, separate from partition actions. -->
<template>
 <section class="sdo" data-whole-disk :data-disk="disk.id">
  <span class="sdo-device">{{array?'RAID 逻辑设备':system?'系统盘':'硬盘'}} · /dev/{{disk.id}}</span>
  <h2>{{disk.id.toUpperCase()}} <span>· {{diskCapacity(disk)}}</span></h2>
  <p class="sdo-model">{{hardware.model}}</p>
  <p class="sdo-identity"><span v-if="connection">{{connection}}</span><span>{{diskSerial(disk)}}</span></p>
  <p class="sdo-status"><span :class="disk.connected?'sw-ok':'sw-danger-text'">{{disk.connected?'● 在线':'● 未连接'}}</span><span v-if="disk.connected&&disk.temperature!==null&&!array">{{disk.temperature}}°C</span></p>
  <p v-if="!disk.connected||workbench.readState!=='fresh'" class="sdo-note">{{!disk.connected?'设备未连接，以下为上次记录。':'当前状态尚未核实，以下信息仅供参考。'}}</p>
  <p v-if="system" class="sdo-note">系统、引导及根目录受保护；普通分区与未分配空间可单独查看。</p>
  <section v-if="wholeUnallocated" class="sdo-empty" data-whole-unallocated><h3>整盘未分配</h3><div class="sdo-empty-map"><strong>未分配空间</strong><span>{{diskCapacity(disk)}}</span></div><p>尚未创建分区，可按数量和容量规划。</p><p>分区表：{{partitionTableName(disk)}}<span v-if="disk.partitionTable!=='gpt'"> · 将初始化为 GPT</span></p></section>
  <template v-else>
  <div class="sdo-section-title"><h3>{{wholeFilesystem?'整盘文件系统':'分区与空间'}}</h3><small v-if="!wholeFilesystem">{{disk.parts.filter(p=>p.kind!=='free').length}} 个分区</small></div>
  <button v-for="p in disk.parts" :key="p.id" class="sdo-part" :data-disk-part="p.id" @click="$emit('part',p.id)">
   <span class="sdo-part-header"><strong>{{p.kind==='free'?'未分配空间':p.id+(p.partitionName?' · '+p.partitionName:'')}} <small v-if="p.protected||p.kind==='system'">系统保护</small></strong><span>{{identityCapacity(p.size)}} <i aria-hidden="true">›</i></span></span>
   <template v-if="p.kind!=='free'">
    <span class="sdo-part-meta">{{p.fs}} · {{p.owner?p.owner+' 管理':p.mount||'尚未挂载'}}</span>
    <template v-if="fileUsage(disk,p)"><progress :value="p.used" :max="fileUsage(disk,p)!.total" :aria-label="p.id+' 文件系统使用率'"></progress><span class="sdo-usage"><span>已使用 {{identityCapacity(p.used)}} / {{identityCapacity(fileUsage(disk,p)!.total)}}</span><span>可用 {{p.available===undefined?'待读取':identityCapacity(p.available)}}</span></span></template>
    <span v-else-if="p.kind==='files'" class="sdo-part-meta">{{p.mount?'用量待读取':'挂载后查看用量'}}</span>
   </template>
   <span v-else class="sdo-part-meta">{{disk.partitionTable==='gpt'?'尚未创建分区，可单独使用此范围':disk.partitionTable==='none'?'未分配空间；需先核实并初始化分区表':'未分配空间；当前仅查看'}}</span>
  </button>
  </template>
  <p v-if="primary?.issue" id="sdo-primary-reason" class="sdo-note" role="status">{{primary.issue}}</p>
  <button v-if="array" class="sdo-action" @click="$emit('raid')">管理 RAID 阵列 <span>›</span></button>
  <template v-else><button v-if="!primary" class="sdo-action" @click="$emit('adjust')">调整分区 <span>›</span></button><button class="sdo-action" @click="$emit('health')">硬盘健康与检测 <span>›</span></button></template>
  <details class="sdo-technical"><summary>设备识别信息</summary><dl><dt>设备路径</dt><dd>/dev/{{disk.id}}</dd><dt>型号</dt><dd>{{hardware.model}}</dd><dt>序列号</dt><dd>{{hardware.serial||'未提供'}}</dd><dt>连接类型</dt><dd>{{connection||'未提供'}}</dd><dt>分区表</dt><dd>{{partitionTableName(disk)}}</dd></dl><template v-if="!array&&!wholeUnallocated&&disk.partitionTable!=='gpt'"><button class="sdo-action" :disabled="!!gptIssue" @click="$emit('gpt')">{{disk.partitionTable==='none'?'初始化为 GPT':'重新规划为 GPT'}} <span>›</span></button><p class="sdo-note">{{gptIssue||'删除全部原分区和原文件，重新规划为 GPT；不提供保留数据转换。'}}</p></template></details>
 </section>
</template>
<script setup lang="ts">
import {emptyDiskPrimary,isWholeUnallocated} from './storageDiskEntryPrototype'
import {gptRebuildIssue,partitionTableName} from './storageDiskEditorPrototype'
import {computed} from 'vue'
import {workbench,type Drive} from './storageWorkbenchPrototype'
import {diskCapacity,diskHardware,diskSerial,fileUsage,identityCapacity} from './storageDiskIdentityPrototype'
const props=defineProps<{disk:Drive}>()
defineEmits<{part:[id:string];adjust:[];gpt:[];health:[];raid:[]}>()
const wholeUnallocated=computed(()=>isWholeUnallocated(props.disk))
const primary=computed(()=>emptyDiskPrimary(props.disk)||(!array.value&&!wholeFilesystem.value&&!props.disk.parts.some(p=>p.kind==='files'&&!['—','未格式化','未知'].includes(p.fs))?{kind:'manage' as const,label:'管理分区',issue:''}:undefined))
defineExpose({primary})
const gptIssue=computed(()=>gptRebuildIssue(props.disk))
const hardware=computed(()=>diskHardware(props.disk)),connection=computed(()=>/未提供|未知/.test(hardware.value.connection)?'':hardware.value.connection)
const system=computed(()=>props.disk.parts.some(p=>p.protected||p.kind==='system')),array=computed(()=>workbench.raids.some(r=>r.id===props.disk.id)),wholeFilesystem=computed(()=>props.disk.parts.length===1&&props.disk.parts[0].id===props.disk.id)
</script>
<style scoped>
.sdo-empty{margin:24px 0}.sdo-empty h3{font-size:14px}.sdo-empty-map{border:1px dashed var(--sw-line);border-top:4px solid #b1bccd;border-radius:6px;padding:14px;margin:12px 0;background:var(--sw-soft);display:flex;justify-content:space-between;gap:10px;font-size:13px}.sdo-empty p{font-size:12px;color:var(--sw-muted);margin:8px 0;line-height:1.7}.sdo .sdo-device{font-size:11px;color:var(--sw-muted);margin:0 0 8px;overflow-wrap:anywhere}.sdo h2{display:flex;align-items:baseline;gap:8px;flex-wrap:wrap}.sdo h2>span{font-size:17px;font-weight:500}.sdo .sdo-model{margin:8px 0;color:var(--sw-muted);overflow-wrap:anywhere}.sdo-identity,.sdo-status{display:flex;gap:6px 14px;flex-wrap:wrap;font-size:12px;color:var(--sw-muted)}.sdo .sdo-status{margin:12px 0 20px}.sdo .sdo-note{font-size:12px;color:var(--sw-muted);background:var(--sw-soft);border-radius:6px;padding:10px 12px;margin:12px 0}.sdo-section-title{display:flex;align-items:center;justify-content:space-between;gap:10px;margin:24px 0 8px}.sdo-section-title h3{font-size:14px}.sdo button.sdo-part{display:block;width:100%;text-align:left;border:0;border-bottom:1px solid var(--sw-line);border-radius:0;background:none;padding:15px 0;min-height:64px}.sdo-part-header{display:flex;justify-content:space-between;align-items:baseline;gap:10px}.sdo-part-header>span{white-space:nowrap;font-size:12px}.sdo-part-header strong{font-size:13px;overflow-wrap:anywhere}.sdo-part-header small{display:inline-block;margin-left:4px;font-weight:400}.sdo-part-header i{font-style:normal;color:var(--sw-muted);margin-left:5px}.sdo-part-meta{display:block;font-size:11px;color:var(--sw-muted);overflow-wrap:anywhere;margin-top:5px}.sdo progress{display:block;appearance:none;width:100%;height:6px;border:0;border-radius:4px;background:var(--sw-soft);overflow:hidden;margin:10px 0 6px}.sdo progress::-webkit-progress-bar{background:var(--sw-soft)}.sdo progress::-webkit-progress-value{background:#22c55e;border-radius:4px}.sdo progress::-moz-progress-bar{background:#22c55e}.sdo-usage{display:flex;justify-content:space-between;gap:4px 12px;flex-wrap:wrap;font-size:11px;color:var(--sw-muted)}.sdo button.sdo-action{width:100%;display:flex;justify-content:space-between;align-items:center;text-align:left;border:0;background:none;padding:13px 0;min-height:44px}.sdo-part+.sdo-action{margin-top:16px}.sdo-technical{border-top:1px solid var(--sw-line);padding-top:15px}.sdo-technical summary{min-height:30px}
</style>
