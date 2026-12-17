<template>
 <section class="native-business-card" :class="{'native-summary':summary&&id!=='system'}" :data-native-widget="id" :data-system-presentation="id==='system'?(summary?'summary':'standard'):undefined">
  <BusinessSurface v-if="id==='system'&&!details" :id="id" :data="data" :errors="errors" :compact="summary" @details="details=true" @retry="$emit('retry')"/>
  <template v-else-if="summary"><header><h2><StudioGlyph :name="widget(id).glyph"/>{{title}}</h2></header><p v-if="failure" role="status">{{t('信息暂不可用','Information unavailable')}} <button @click="$emit('retry')">{{t('重试','Retry')}}</button></p><template v-else><p v-for="line in summaryLines" :key="line">{{line}}</p></template></template>
  <BusinessSurface v-else-if="!details" :id="id" :data="data" :errors="errors" @details="details=true" @retry="$emit('retry')"/>
  <NetworkWidgetDialog v-if="details" :title="title" @close="details=false"><BusinessSurface :id="id" :data="data" :errors="errors" unbounded @retry="$emit('retry')"/></NetworkWidgetDialog>
 </section>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import BusinessSurface from './BusinessSurface.vue'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import StudioGlyph from './HomeGlyph.vue'
import {widget,type WidgetId} from './layout/rowLayout'
import {serviceState,domainState,stateLabel} from './servicePresentation'
import {projectStorage} from '../storage/projection'
const props=defineProps<{id:WidgetId;data:Record<string,any>;errors:Record<string,string>;summary?:boolean}>()
defineEmits<{(e:'retry'):void}>()
const details=ref(false),english=window.vue_lang==='en',t=(zh:string,en:string)=>english?en:zh
const titles:Record<string,[string,string]>={storage:['硬盘与存储','Disks & storage'],sharing:['存储服务','Storage services'],docker:['Docker','Docker'],downloads:['下载服务','Download services'],remote:['远程域名','Remote domains'],system:['系统信息','System information']}
const title=computed(()=>t(...titles[props.id])),aliases:Record<string,string>={downloads:'download'},channel=computed(()=>aliases[props.id]||props.id),failure=computed(()=>props.errors[channel.value]||props.id==='system'&&props.errors.version)
const summaryLines=computed(()=>{
 const d=props.data
 if(props.id==='system'&&!d.system)return [t('读取中','Loading')]
 if(props.id==='system')return [t('CPU使用率','CPU usage')+' '+(d.system?.cpuUsage||0)+'% · '+t('CPU温度','CPU temperature')+' '+(d.system?.cpuTemperature||0)+'℃',t('内存使用率','Memory usage')+' '+(100-(d.system?.memAvailablePercentage||100))+'%',d.version?.firmwareVersion||t('读取中','Loading')]
 if(props.id==='storage')return [`${!d.storage?'—':projectStorage(d.storage).physicalDisks.length} ${t('块磁盘','disks')} · RAID ${!d.storage?'—':projectStorage(d.storage).arrays.length}`,...(d.storage?.readState!=='fresh'?[t('存储信息尚未确认或已过期','Storage information is unconfirmed or stale')]:[])]
 if(props.id==='sharing')return d.sharing?[`易有云 · ${d.sharing.linkease?.enabel?t('已配置','Configured'):t('未配置','Not configured')}`,`SAMBA · ${d.sharing.sambas?.length?t('已启用','Enabled'):t('未启用','Disabled')}`,`WEBDAV · ${d.sharing.webdav?.path?t('已启用','Enabled'):t('未启用','Disabled')}`]:[t('读取中','Loading')]
 if(props.id==='docker')return [d.docker?stateLabel(serviceState(d.docker.status),english):t('读取中','Loading'),d.docker?.status==='running'?d.docker.path:''].filter(Boolean)
 if(props.id==='downloads')return ['aria2','qbittorrent','transmission'].map(name=>`${name} · ${d.download?stateLabel(serviceState(d.download[name]?.status),english):t('读取中','Loading')}`)
 return d.remote?['DDNSTO · '+stateLabel(domainState(d.remote.ddnstoDomain),english),...['ipv4Domain','ipv6Domain'].filter(k=>d.remote[k]).map(k=>k.slice(0,4).toUpperCase()+' · '+stateLabel(domainState(d.remote[k]),english)+(['Stopped','Disabled'].includes(d.remote[k])?'':' · '+d.remote[k]))]:[t('读取中','Loading')]
})
</script>
<style scoped>
.native-business-card{height:100%;min-height:0;min-width:0;box-sizing:border-box}.native-summary{padding:14px 18px;background:var(--c-panel);border:1px solid var(--c-line);border-radius:12px;color:var(--c-text);overflow:auto;font:14px/1.5 Arial,"Microsoft YaHei",sans-serif}.native-summary header{display:flex;align-items:center;justify-content:space-between;gap:10px}.native-summary h2{font-size:14px;font-weight:600;margin:0}.native-summary p{margin:8px 0;overflow-wrap:anywhere}.native-summary small{font-size:12px;color:var(--c-muted)}.native-summary button{border:0;background:none;color:var(--c-accent);cursor:pointer;font:inherit;font-size:12px}
</style>
