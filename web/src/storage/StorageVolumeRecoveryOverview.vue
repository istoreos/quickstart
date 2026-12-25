<template>
 <section class="storage-volume-recovery-overview" data-volume-recovery-overview>
  <div class="volume-recovery-identity"><small>{{poolLabel}} · {{resource.name}}</small><h2>{{title}}</h2></div>
  <div class="volume-recovery-summary"><div><strong>{{count??'—'}}</strong><small>个恢复点</small></div><p><strong>{{count===null?'恢复点数量待核实':count?'已有可管理的恢复点':'尚无恢复点'}}</strong><span>{{count===null?'可进入管理页查看实际状态。':count?'可继续查看、使用或备份其中的目录。':'可进入管理页创建恢复点。'}}</span></p></div>
  <button class="volume-recovery-primary" @click="emit('manage')">管理恢复点与备份</button>
  <div class="volume-recovery-boundaries"><section><strong>恢复点保护范围</strong><p>仅包含当前卷内的数据；其他卷、外部挂载和应用跨卷状态不自动包含。</p></section><section><strong>仍需独立备份</strong><p>同一存储池内的恢复点依赖原存储，不能替代另一块存储上的独立备份。</p></section></div>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import type {StorageResource} from './types'
import {poolForResource} from './projection'
import {poolEntries,poolName} from './poolView'
import {useVolumePointCount} from './useVolumePointCount'

const props=defineProps<{resource:StorageResource;resources:StorageResource[];title:string}>()
const emit=defineEmits<{manage:[]}>()
const poolLabel=computed(()=>{const pool=poolForResource(props.resource,props.resources),entry=poolEntries(props.resources).find(e=>e.resource.id===pool?.id);return entry?poolName(entry):'存储池待核实'})
const count=useVolumePointCount(()=>props.resource,()=>props.resources)
</script>
<style scoped>
.storage-volume-recovery-overview{color:var(--storage-text);font-size:12px}
.volume-recovery-identity{margin:0 0 22px}.volume-recovery-identity small{display:block;color:var(--storage-muted);font-size:11px;line-height:1.6;overflow-wrap:anywhere}.volume-recovery-identity h2{margin:3px 0 0;font-size:22px;line-height:1.35;overflow-wrap:anywhere}
.volume-recovery-summary{display:grid;grid-template-columns:auto minmax(0,1fr);align-items:center;gap:17px;padding:17px 18px;border:1px solid var(--storage-line);border-radius:8px;background:var(--storage-soft,#f5f7fa)}
.volume-recovery-summary>div{display:grid;justify-items:center;min-width:54px}.volume-recovery-summary>div strong{font-size:27px;font-weight:600;line-height:1.1}.volume-recovery-summary>div small{margin-top:3px;font-size:10px}
.volume-recovery-summary>p{display:grid;gap:5px;margin:0;line-height:1.55}.volume-recovery-summary>p strong{font-size:13px;font-weight:600}.volume-recovery-summary>p span{color:var(--storage-muted);font-size:11px}
.volume-recovery-primary{width:100%;min-height:44px;margin-top:18px;border:0;border-radius:7px;background:var(--storage-accent);color:#fff;font-weight:600}
.volume-recovery-boundaries{margin-top:18px;border-top:1px solid var(--storage-line)}.volume-recovery-boundaries section{padding:15px 2px;border-bottom:1px solid var(--storage-line)}.volume-recovery-boundaries strong{font-size:12px;font-weight:500}.volume-recovery-boundaries p{margin:5px 0 0;color:var(--storage-muted);font-size:11px;line-height:1.65}
</style>
