<template>
  <main class="system-page">
    <h1>Quickstart Rust</h1>
    <p>{{ english ? 'System overview' : '系统概览' }}</p>
    <p v-if="unsupported" role="status">{{ english ? 'This page is unavailable.' : '当前页面暂不支持。' }}</p>
    <template v-else>
      <p v-if="error" role="alert">{{ error === 'permission' ? (english ? 'Please sign in again.' : '请重新登录。') : (english ? 'System data is unavailable. Retry.' : '系统数据暂不可用，请重试。') }}</p>
      <p v-if="!Object.keys(records).length && !error" role="status">{{ english ? 'Loading…' : '正在加载…' }}</p>
      <section v-for="(record, key) in {version:records['system.version.read'],status:records['system.status.read']}" :key="key" v-show="record">
        <h2>{{ key === 'version' ? (english ? 'Version' : '版本') : (english ? 'Status' : '状态') }}</h2>
        <dl><template v-for="(value, field) in record" :key="field"><dt>{{ labels[field] || field }}</dt><dd>{{ value }}</dd></template></dl>
      </section>
      <p v-for="(reason,operation) in failures" :key="operation" role="status">{{ operation }}: {{ english ? 'Data unavailable' : '数据暂不可用' }}</p>
      <OverviewCards :network="records['network.overview.read']" :traffic="records['network.traffic.read']" :storage="records['storage.mounts.read']"/>
      <DeviceAppsCards :devices="records['devices.observed.read']" :apps="records['apps.catalog.read']"/>
      <button type="button" @click="refresh">{{ english ? 'Refresh' : '刷新' }}</button>
    </template>
  </main>
</template>
<script setup lang="ts">
import {onMounted,onUnmounted,ref,shallowReactive} from 'vue'
import {SystemReader,type Operation} from '../backend/capabilities'
import OverviewCards from './OverviewCards.vue'
import DeviceAppsCards from './DeviceAppsCards.vue'
const english=window.vue_lang==='en'
const error=ref('')
const records=shallowReactive<Partial<Record<Operation,Record<string,unknown>>>>({})
const failures=shallowReactive<Partial<Record<Operation,string>>>({})
function clear(){for(const key of Object.keys(records) as Operation[])delete records[key];for(const key of Object.keys(failures) as Operation[])delete failures[key]}
// No fallback to the full router: directly opening a missing route never mounts
// the old app and therefore cannot start its background readers or dialogs.
const path=window.location.pathname.replace(/\/$/,'')
const base=(window.vue_base||'/cgi-bin/luci/admin/quickstart').replace(/\/$/,'')
const unsupported=path!==''&&path!==base
const labels: Record<string,string>=english?{}:{model:'设备型号',firmwareVersion:'固件版本',kernelVersion:'内核版本',quickstart:'Quickstart 版本',cpuUsage:'CPU 使用率 (%)',memTotal:'总内存',memAvailable:'可用内存',memAvailablePercentage:'可用内存 (%)',localtime:'UTC 时间',uptime:'运行时间 (秒)',uptimeHuman:'运行时间'}
const reader=new SystemReader((operation,result)=>{
  delete failures[operation];records[operation]=result
},(reason,operation)=>{
  if(operation){delete records[operation];failures[operation]=reason}
  else{error.value=reason;clear()}
},allowed=>{
  error.value=allowed.size?'':'unavailable'
  for(const key of Object.keys(records) as Operation[])if(!allowed.has(key))delete records[key]
  for(const key of Object.keys(failures) as Operation[])if(!allowed.has(key))delete failures[key]
})
function refresh(){if(!unsupported&&!document.hidden)void reader.refresh()}
function visibility(){reader.pause();clear();refresh()}
onMounted(()=>{refresh();document.addEventListener('visibilitychange',visibility)})
onUnmounted(()=>{reader.close();document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
.system-page{max-width:900px;margin:24px auto;padding:20px;color:var(--c-text);background:var(--c-panel);border-radius:12px}dl{display:grid;grid-template-columns:minmax(120px,1fr) 2fr;gap:10px}dd{margin:0;overflow-wrap:anywhere}button{min-height:44px;padding:8px 20px;cursor:pointer}
</style>
