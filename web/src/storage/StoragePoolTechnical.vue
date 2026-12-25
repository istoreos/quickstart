<template>
 <section class="storage-pool-technical" data-storage-pool-technical>
  <p>{{ name }} · 仅在排障或核对管理关系时使用。</p>
  <dl><dt>管理归属</dt><dd>{{ resource.details?.systemOwnershipState==='verified'?(resource.owner==='system'?'系统':'LightHost'):'未核实' }}</dd><dt>来源设备</dt><dd>{{ source }}</dd><dt>VG</dt><dd>{{ entry?.group?.name||'尚未核实' }}</dd><dt>数据 / 元数据</dt><dd>{{ percentage(resource.capacity.dataUsedPercent) }} / {{ percentage(resource.capacity.metadataUsedPercent) }}</dd><dt>内部池标识</dt><dd>{{ resource.id }}</dd></dl>
  <p>来源 → VG → thin-pool → 卷。卷文件占用与池实际分配分别核对。</p>
  <p v-if="resource.owner==='incus'">Incus 管理的 VG 与系统管理 VG 分开，通用页面不修改其内部卷。</p>
  <details><summary>原始指标</summary><dl><template v-for="(value,key) in resource.details" :key="key"><dt>{{ key }}</dt><dd>{{ value }}</dd></template></dl></details>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import type {StorageResource} from './types'
import {percentage} from './presentation'
import {poolEntries,poolName,poolSource} from './poolView'
const props=defineProps<{resource:StorageResource;resources:StorageResource[]}>()
const entry=computed(()=>poolEntries(props.resources).find(e=>e.resource.id===props.resource.id))
const name=computed(()=>entry.value?poolName(entry.value):props.resource.name)
const source=computed(()=>entry.value?poolSource(entry.value,props.resources):'尚未核实')
</script>
<style scoped>
.storage-pool-technical{font-size:12px;line-height:1.7;color:var(--storage-text)}
.storage-pool-technical>p{margin:0 0 20px;color:var(--storage-muted)}
.storage-pool-technical dl{display:grid;grid-template-columns:120px minmax(0,1fr);gap:12px;margin:20px 0 24px}
.storage-pool-technical dt,.storage-pool-technical dd{padding:0;margin:0;border:0;overflow-wrap:anywhere}.storage-pool-technical dt{color:var(--storage-muted)}
.storage-pool-technical details{margin-top:22px;border-top:1px solid var(--storage-line);padding-top:14px}.storage-pool-technical summary{cursor:pointer;color:var(--storage-muted)}
</style>
