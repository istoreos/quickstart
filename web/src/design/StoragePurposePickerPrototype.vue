<!-- DESIGN ONLY: storage type, owner and volume intent are separate decisions. -->
<template><div class="purpose-picker" data-purpose-picker>
 <label>存储类型<select aria-label="存储类型" :value="modelValue==='files'?'files':'lvm'" @change="selectType(($event.target as HTMLSelectElement).value)"><option value="files" :disabled="!!issue('files')">普通文件（EXT4）</option><option value="lvm" :disabled="!!lvmIssue">LVM 存储</option></select></label>
 <template v-if="modelValue!=='files'"><label>管理方式<select aria-label="LVM 管理方式" :value="modelValue==='hosts'?'hosts':'system'" @change="emit('change',($event.target as HTMLSelectElement).value==='hosts'?'hosts':'apps')"><option value="system" :disabled="!!issue('apps')">系统管理</option><option v-if="!lighthostAbsent||modelValue==='hosts'" value="hosts" :disabled="!!issue('hosts')">LightHost 专用</option></select></label><label v-if="modelValue!=='hosts'">完成后使用<select aria-label="系统 LVM 用途" :value="modelValue" @change="emit('change',($event.target as HTMLSelectElement).value as AllocationPurpose)"><option value="apps" :disabled="!!issue('apps')">稍后创建文件或应用卷</option><option value="recovery" :disabled="!!issue('recovery')">文件存储，可使用恢复点</option></select></label></template>
 <p v-if="modelValue==='files'">EXT4，直接保存文件，无需 LVM。</p><p v-else-if="modelValue==='hosts'">创建 LightHost / Incus 专用池，后续由 LightHost 管理；不与系统池共用 VG。</p><p v-else-if="modelValue==='recovery'">系统管理 LVM 池内创建文件卷；设计示例，真实后端待接入。恢复点不等于独立备份。</p><p v-else>这里只准备系统存储池；文件卷与应用卷在池内按需创建。</p>
 <details v-if="lvmIssue||allocationPurposes.some(p=>!!issue(p.id))"><summary>查看不可用原因</summary><p v-for="p in allocationPurposes.filter(p=>p.id!=='hosts'||!lighthostAbsent)" :key="p.id"><template v-if="issue(p.id)">{{p.name}}：{{issue(p.id)}}</template></p></details>
 </div></template>
<script setup lang="ts">
import {computed} from 'vue'
import {allocationPurposes,type AllocationPurpose} from './storageAllocationPrototype'
import {requireFeatures,lighthostAbsent} from './storageCapabilitiesPrototype'
defineProps<{modelValue:AllocationPurpose}>()
const emit=defineEmits<{change:[purpose:AllocationPurpose]}>(),issue=(purpose:AllocationPurpose)=>requireFeatures(allocationPurposes.find(p=>p.id===purpose)!.features),lvmIssue=computed(()=>requireFeatures(['partition','lvm','thin']))
function selectType(value:string){emit('change',value==='files'?'files':'apps')}
</script>
<style scoped>
.purpose-picker{margin:14px 0}.purpose-picker label{display:grid;gap:6px;font-size:12px;margin:10px 0}.purpose-picker select{width:100%;min-width:0;padding:8px;border:1px solid var(--c-line);border-radius:6px;background:var(--c-panel);color:var(--c-text)}.purpose-picker p,.purpose-picker details{font-size:11px;line-height:1.7;color:var(--c-muted);margin:7px 0}.purpose-picker summary{cursor:pointer}
</style>
