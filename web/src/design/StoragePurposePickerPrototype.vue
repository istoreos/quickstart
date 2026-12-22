<!-- DESIGN ONLY: one purpose decision, with LightHost connection state shown separately. -->
<template><div class="purpose-picker" data-purpose-picker>
 <label>存储用途<select aria-label="存储用途" :value="modelValue" @change="emit('change',($event.target as HTMLSelectElement).value as AllocationPurpose)">
  <option value="files" :disabled="!!issue('files')">普通文件（EXT4）</option>
  <option value="apps" :disabled="!!issue('apps')">应用存储（LVM）</option>
  <option value="recovery" :disabled="!!issue('recovery')">文件存储与恢复点（LVM）</option>
  <option value="hosts" :disabled="hostMode!=='direct'||!!issue('hosts')">LightHost 主机存储 · 本次接入</option>
  <option value="host-reserve" :disabled="hostMode!=='reserve'||!!issue('host-reserve')">LightHost 主机存储 · 仅预留</option>
 </select></label>
 <p v-if="modelValue==='files'">EXT4 直接保存文件，无需 LVM。</p>
 <p v-else-if="modelValue==='host-reserve'">只创建未格式化的预留分区；不创建 VG、thin 池或 Incus 主机池。管理目录就绪后再单独核对接入。</p>
 <p v-else-if="modelValue==='hosts'">本次由 LightHost / Incus 接入独立主机池，通用磁盘管理不修改其中的卷。</p>
 <p v-else-if="modelValue==='recovery'">系统 LVM 池内创建文件卷；此项仍为设计示例，恢复点不等于独立备份。</p>
 <p v-else>只准备系统管理的 LVM 池，卷在下一步按需创建。</p>
 <p v-if="hostMode==='existing'">已有 LightHost 主机池；请在 LightHost 管理已有存储。</p>
 <p v-else-if="hostMode==='unknown'||hostMode==='checking'">LightHost 状态尚未核实；保留原方案，重新核对后再选择主机用途。</p>
 <details v-if="allocationPurposes.some(p=>!!issue(p.id))"><summary>查看不可用原因</summary><p v-for="purpose in allocationPurposes.filter(p=>!!issue(p.id))" :key="purpose.id">{{purpose.name}}：{{issue(purpose.id)}}</p></details>
 </div></template>
<script setup lang="ts">
import {allocationPurposes,type AllocationPurpose} from './storageAllocationPrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'
import type {LightHostMode} from '../storage/lightHostChoice'
defineProps<{modelValue:AllocationPurpose;hostMode:LightHostMode}>()
const emit=defineEmits<{change:[purpose:AllocationPurpose]}>()
const issue=(purpose:AllocationPurpose)=>requireFeatures(allocationPurposes.find(p=>p.id===purpose)!.features)
</script>
<style scoped>
.purpose-picker{margin:14px 0}.purpose-picker label{display:grid;gap:6px;font-size:12px;margin:10px 0}.purpose-picker select{width:100%;min-width:0;min-height:44px;padding:8px;border:1px solid var(--c-line);border-radius:6px;background:var(--c-panel);color:var(--c-text)}.purpose-picker p,.purpose-picker details{font-size:11px;line-height:1.7;color:var(--c-muted);margin:7px 0}.purpose-picker summary{cursor:pointer}
</style>
