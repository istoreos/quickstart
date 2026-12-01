<template>
  <main class="system-page">
    <h1>Quickstart Rust</h1>
    <p>{{ english ? 'System overview' : '系统概览' }}</p>
    <p v-if="unsupported" role="status">{{ english ? 'This page is unavailable.' : '当前页面暂不支持。' }}</p>
    <template v-else>
      <p v-if="error" role="alert">{{ error === 'permission' ? (english ? 'Please sign in again.' : '请重新登录。') : (english ? 'System data is unavailable. Retry.' : '系统数据暂不可用，请重试。') }}</p>
      <p v-if="!version && !status && !error" role="status">{{ english ? 'Loading…' : '正在加载…' }}</p>
      <section v-for="(record, key) in {version,status}" :key="key" v-show="record">
        <h2>{{ key === 'version' ? (english ? 'Version' : '版本') : (english ? 'Status' : '状态') }}</h2>
        <dl><template v-for="(value, field) in record" :key="field"><dt>{{ labels[field] || field }}</dt><dd>{{ value }}</dd></template></dl>
      </section>
      <OverviewCards :network="network" :traffic="traffic" :storage="storage"/>
      <button type="button" @click="refresh">{{ english ? 'Refresh' : '刷新' }}</button>
    </template>
  </main>
</template>
<script setup lang="ts">
import {onMounted,onUnmounted,ref} from 'vue'
import {SystemReader} from '../backend/capabilities'
import OverviewCards from './OverviewCards.vue'
const english=window.vue_lang==='en'
const error=ref(''),version=ref<Record<string,unknown>>(),status=ref<Record<string,unknown>>()
const network=ref<Record<string,unknown>>(),traffic=ref<Record<string,unknown>>(),storage=ref<Record<string,unknown>>()
// No fallback to the full router: directly opening a missing route never mounts
// the old app and therefore cannot start its background readers or dialogs.
const path=window.location.pathname.replace(/\/$/,'')
const base=(window.vue_base||'/cgi-bin/luci/admin/quickstart').replace(/\/$/,'')
const unsupported=path!==''&&path!==base
const labels: Record<string,string>=english?{}:{model:'设备型号',firmwareVersion:'固件版本',kernelVersion:'内核版本',quickstart:'Quickstart 版本',cpuUsage:'CPU 使用率 (%)',memTotal:'总内存',memAvailable:'可用内存',memAvailablePercentage:'可用内存 (%)',localtime:'UTC 时间',uptime:'运行时间 (秒)',uptimeHuman:'运行时间'}
const reader=new SystemReader((operation,result)=>{error.value='';if(operation==='system.version.read')version.value=result;else if(operation==='system.status.read')status.value=result;else if(operation==='network.overview.read')network.value=result;else if(operation==='network.traffic.read')traffic.value=result;else if(operation==='storage.mounts.read')storage.value=result},reason=>{error.value=reason;version.value=undefined;status.value=undefined;network.value=undefined;traffic.value=undefined;storage.value=undefined},allowed=>{if(!allowed.has('system.version.read'))version.value=undefined;if(!allowed.has('system.status.read'))status.value=undefined;if(!allowed.has('network.overview.read'))network.value=undefined;if(!allowed.has('network.traffic.read'))traffic.value=undefined;if(!allowed.has('storage.mounts.read'))storage.value=undefined;if(!allowed.size)error.value='unavailable'})
function refresh(){if(!unsupported&&!document.hidden)void reader.refresh()}
function visibility(){reader.pause();version.value=undefined;status.value=undefined;network.value=undefined;traffic.value=undefined;storage.value=undefined;refresh()}
onMounted(()=>{refresh();document.addEventListener('visibilitychange',visibility)})
onUnmounted(()=>{reader.close();document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
.system-page{max-width:900px;margin:24px auto;padding:20px;color:var(--c-text);background:var(--c-panel);border-radius:12px}dl{display:grid;grid-template-columns:minmax(120px,1fr) 2fr;gap:10px}dd{margin:0;overflow-wrap:anywhere}button{min-height:44px;padding:8px 20px;cursor:pointer}
</style>
