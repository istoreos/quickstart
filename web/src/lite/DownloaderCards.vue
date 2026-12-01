<template><div><p>{{en?'Manage installed downloaders. Missing packages can be installed in Software Center.':'管理已安装的下载器，缺少软件包请前往软件中心安装。'}}</p><DownloaderForm v-for="service in services" :key="service" :service="service" :status="status?.[service]" :volumes="volumes" :recovery-service="status?.recoveryService" :recovery-version="status?.recoveryVersion" :allowed="allowed" @reload="$emit('reload')"/></div></template>
<script setup lang="ts">
import {computed} from 'vue'
import DownloaderForm from './DownloaderForm.vue'
import type {Operation} from '../backend/capabilities'
const props=defineProps<{status?:Record<string,unknown>,partitions?:Record<string,unknown>,allowed:ReadonlySet<Operation>}>()
defineEmits<{(event:'reload'):void}>()
const en=window.vue_lang==='en',services=['aria2','qbittorrent','transmission'] as const
const volumes=computed(()=>Array.isArray(props.partitions?.partitions)?props.partitions.partitions.filter((v:any)=>v&&typeof v.path==='string'&&typeof v.availableBytes==='number').slice(0,32):[])
</script>
