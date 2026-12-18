<template><section><header class="storage-heading"><h2>完整设备与结构</h2><label>查找 <input v-model="search" type="search" aria-label="查找完整设备" placeholder="名称、路径或类型"></label></header><p class="storage-muted">完整库存保留所有来源；显示范围不改变写入资格。</p><div v-for="r in filtered.slice(0,limit)" :key="r.id" class="storage-daily-row"><div><strong>{{ r.name }} · {{ kindLabel(r.kind) }}</strong><small>{{ r.currentPath }} · {{ ownerLabel(r.owner) }} · {{ r.readState==='fresh'?'已读取':'待核实' }}</small></div><span>{{ capacityLabel(r.capacity.blockBytes) }}</span><button @click="$emit('select',r,$event)">详情</button></div><button v-if="filtered.length>limit" @click="limit+=50">显示更多（{{ filtered.length-limit }}）</button></section></template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {capacityLabel,kindLabel,ownerLabel,type StorageResource} from './types'
const props=defineProps<{resources:StorageResource[]}>();defineEmits<{select:[r:StorageResource,event:Event]}>();const search=ref(''),limit=ref(50),filtered=computed(()=>props.resources.filter(r=>[r.name,r.currentPath,r.kind,r.owner,r.id].join(' ').toLowerCase().includes(search.value.toLowerCase())));watch(search,()=>limit.value=50)
</script>
