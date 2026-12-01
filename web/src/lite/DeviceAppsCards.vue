<template>
  <section v-if="devices&&(!kind||kind==='devices')" aria-labelledby="devices-title">
    <h2 id="devices-title">{{ english ? 'Observed devices' : '当前观察到的设备' }}</h2>
    <p>{{ english ? 'Current observations only; this is not a complete online inventory.' : '仅展示当前数据源的观察结果，不代表完整在线清单。' }}</p>
    <p v-if="!devices.complete" role="status">{{ english ? 'Some sources are unavailable or limited.' : '部分数据源不可用或已达到数量上限。' }}</p>
    <p v-if="devices.manufacturers?.state==='not-installed'" role="status">{{english?'The manufacturer library is not installed.':'厂商识别库尚未安装。'}}</p>
    <p v-else-if="devices.manufacturers?.state==='unavailable'" role="status">{{english?'The manufacturer library is unavailable.':'厂商识别库暂不可用。'}}</p>
    <dl><template v-for="(state,source) in devices.sources" :key="source"><dt>{{ source }}</dt><dd>{{ state }}</dd></template></dl>
    <div class="table-scroll"><table><thead><tr><th>{{ english ? 'Device' : '设备' }}</th><th>{{ english ? 'Manufacturer' : '厂商' }}</th><th>{{ english ? 'Network' : '网络' }}</th><th>{{ english ? 'Addresses' : '地址' }}</th><th>{{ english ? 'Observation' : '观察状态' }}</th></tr></thead>
      <tbody><tr v-for="device in deviceRows" :key="device.id"><td>{{ device.name || device.mac }}</td><td>{{ device.manufacturer || (english?'Unknown':'未知') }}</td><td>{{ device.networkId }}</td><td>{{ device.addresses?.join(', ') }}</td><td>{{ device.state }}</td></tr></tbody></table></div>
  </section>
  <section v-if="apps&&(!kind||kind==='applications')" aria-labelledby="apps-title">
    <h2 id="apps-title">{{ english ? 'Installed applications' : '已安装应用' }}</h2>
    <p v-if="apps.status==='metadata-unavailable'" role="status">{{ english ? 'Application metadata is unavailable.' : '应用元数据不可用。' }}</p>
    <p v-else-if="!apps.complete" role="status">{{ english ? 'Application list is incomplete.' : '应用清单不完整。' }}</p>
    <p v-else-if="!appRows.length">{{ english ? 'No application metadata.' : '暂无应用元数据。' }}</p>
    <ul><li v-for="app in appRows" :key="app.name"><a v-if="applicationEntry(app.entry)" :href="applicationEntry(app.entry)">{{ app.title || app.name }}</a><span v-else>{{ app.title || app.name }}</span> {{ app.version }}</li></ul>
  </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {applicationEntry} from './applicationEntry'
const props=defineProps<{devices?:Record<string,any>,apps?:Record<string,any>,kind?:string}>()
const english=window.vue_lang==='en'
const deviceRows=computed(()=>Array.isArray(props.devices?.devices)?props.devices.devices.slice(0,64):[])
const appRows=computed(()=>Array.isArray(props.apps?.apps)?props.apps.apps.slice(0,32):[])
</script>
<style scoped>
section{margin-top:24px}dl{display:grid;grid-template-columns:1fr 2fr;gap:6px}dd{margin:0}.table-scroll{overflow:auto}table{width:100%;border-collapse:collapse}th,td{text-align:left;padding:8px;overflow-wrap:anywhere;border-bottom:1px solid var(--c-border)}li{padding:8px}
</style>
