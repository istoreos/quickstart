<template><label class="storage-scope"><span class="storage-sr-only">资源显示范围</span><select :value="modelValue" aria-label="资源显示范围" @change="change"><option v-for="item in options" :key="item.id" :value="item.id">{{ item.title }}</option></select></label></template>
<script setup lang="ts">
import type {StorageScope} from './daily'
defineProps<{modelValue:StorageScope}>();const emit=defineEmits<{'update:modelValue':[scope:StorageScope]}>()
const options:{id:StorageScope;title:string}[]=[{id:'daily',title:'日常使用'},{id:'all',title:'全部资源'},{id:'test',title:'测试来源'}]
function change(event:Event){const value=(event.target as HTMLSelectElement).value;if(value==='daily'||value==='all'||value==='test')emit('update:modelValue',value)}
</script>
