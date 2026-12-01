<template>
  <section v-if="network&&(!kind||kind==='connection'||kind==='networkInterface')" class="overview">
    <h2>{{en?'Network interfaces':'网络接口'}}</h2>
    <p>{{en?'Link and address state; Internet reachability has not been probed.':'显示链路与地址状态；未探测互联网可达性。'}}</p>
    <p v-if="network.complete===false" role="status">{{en?'Partial data: configured limits were reached.':'数据不完整：已达到读取上限。'}}</p>
    <table><thead><tr><th>{{en?'Interface':'接口'}}</th><th>{{en?'State':'状态'}}</th><th>IPv4 / IPv6</th></tr></thead><tbody><tr v-for="item in list(network.interfaces)" :key="String(item.name)"><td>{{item.name}} · {{item.proto}}</td><td>{{item.up==null?'—':item.up?'UP':'DOWN'}}</td><td>{{item.ipv4Addr||'—'}}<br>{{item.ipv6Addr||'—'}}</td></tr></tbody></table>
    <h3>{{en?'Ports':'端口'}}</h3>
    <table><tbody><tr v-for="item in list(network.ports)" :key="String(item.name)"><th>{{item.name}}</th><td>{{item.linkState||'—'}} {{item.linkSpeed||''}}</td><td>RX {{bytes(item.rxBytes)}} / TX {{bytes(item.txBytes)}}</td></tr></tbody></table>
  </section>
  <section v-if="traffic&&(!kind||kind==='traffic')"><h2>{{en?'WAN total traffic':'WAN 总流量'}}</h2>
    <p v-if="traffic.available!==true">{{en?'Waiting for a valid counter difference.':'等待有效计数器差分样本。'}}</p>
    <p v-else>↓ {{bytes(last.downloadSpeed)}}/s · ↑ {{bytes(last.uploadSpeed)}}/s</p>
    <svg v-if="list(traffic.items).length>1" viewBox="0 0 300 52" role="img" :aria-label="en?'WAN traffic window':'WAN 流量窗口'" class="traffic-chart"><polyline :points="trafficSeries(traffic.items,'downloadSpeed')" fill="none" stroke="var(--c-accent)"/><polyline :points="trafficSeries(traffic.items,'uploadSpeed')" fill="none" stroke="var(--c-muted)"/></svg>
    <p>{{en?'Fixed window samples':'固定窗口样本'}}: {{list(traffic.items).length}} / 60</p>
  </section>
  <section v-if="storage&&(!kind||kind==='storage')"><h2>{{en?'Mounted storage':'挂载空间'}}</h2>
    <table><tbody><tr v-for="item in list(storage.mounts)" :key="String(item.path)"><th>{{item.path}}</th><td>{{item.filesystem}} {{item.readOnly?'RO':'RW'}}</td><td>{{en?'Available':'可用'}} {{bytes(item.availableBytes)}} / {{bytes(item.totalBytes)}}</td></tr></tbody></table>
  </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {trafficSeries} from './trafficSeries'
const props=defineProps<{network?:Record<string,unknown>;traffic?:Record<string,unknown>;storage?:Record<string,unknown>;kind?:string}>()
const en=window.vue_lang==='en'
const list=(value:unknown):Record<string,unknown>[]=>Array.isArray(value)?value.filter(v=>v&&typeof v==='object'):[]
const last=computed(()=>list(props.traffic?.items).slice(-1)[0]||{})
function bytes(value:unknown){if(typeof value!=='number'||!Number.isFinite(value)||value<0)return '—';if(value<1024)return value+' B';const index=Math.min(4,Math.floor(Math.log(value)/Math.log(1024)));return (value/1024**index).toFixed(1)+' '+['B','KiB','MiB','GiB','TiB'][index]}
</script>
<style scoped>section{margin-top:24px}table{width:100%;border-collapse:collapse}th,td{text-align:left;padding:8px;border-bottom:1px solid var(--c-line);overflow-wrap:anywhere}@media(max-width:600px){td,th{padding:5px;font-size:12px}}</style>
