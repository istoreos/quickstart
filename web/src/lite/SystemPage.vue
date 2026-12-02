<template>
  <main class="system-page">
    <h1>Quickstart Rust</h1>
    <nav><a :href="base">{{english?'Home':'首页'}}</a> · <a v-if="allowed.has('downloads.status.read')" :href="base+'/downloads'">{{english?'Downloaders':'下载器'}}</a> · <a v-if="allowed.has('settings.read')" :href="base+'/settings'">{{english?'Network settings':'网络设置'}}</a> · <a v-if="systemSupported" :href="base+'/system'">{{english?'System operations':'系统操作'}}</a></nav>
    <nav v-if="allowed.has('audit.events.read')"><a :href="base+'/audit'">{{english?'Audit and notifications':'审计与通知'}}</a></nav>
    <p>{{ english ? 'System overview' : '系统概览' }}</p>
    <p v-if="unsupported" role="status">{{ english ? 'This page is unavailable.' : '当前页面暂不支持。' }}</p>
    <template v-else>
      <p v-if="error" role="alert">{{ error === 'permission' ? (english ? 'Please sign in again.' : '请重新登录。') : (english ? 'System data is unavailable. Retry.' : '系统数据暂不可用，请重试。') }}</p>
      <p v-if="!Object.keys(records).length && !error" role="status">{{ english ? 'Loading…' : '正在加载…' }}</p>
      <p v-for="(reason,operation) in failures" :key="operation" role="status">{{ operation }}: {{ english ? 'Data unavailable' : '数据暂不可用' }}</p>
      <DownloaderCards v-if="downloadPage&&allowed.has('downloads.status.read')" :status="records['downloads.status.read']" :partitions="records['downloads.partitions.read']" :allowed="allowed" @reload="refresh"/>
      <p v-if="auditPage&&!allowed.has('audit.events.read')" role="status">{{english?'Audit notifications are not enabled on this backend.':'当前后端未启用审计通知模块。'}}</p>
      <AuditPanel v-if="auditPage&&allowed.has('audit.events.read')" :snapshot="records['audit.events.read']" :allowed="allowed" @reload="refresh"/>
      <SystemOperations v-if="systemPage&&systemSupported" :snapshot="records['system.modules.read']" :allowed="allowed" @reload="refresh"/>
      <SettingsEditor v-if="settingsPage&&allowed.has('settings.read')" :snapshot="records['settings.read']" :allowed="allowed" @reload="refresh"/>
      <template v-if="!downloadPage&&!settingsPage&&!systemPage&&!auditPage">
      <p v-if="homeLayout&&!homeLayout.value" role="status">{{english?'Saved layout is unavailable; showing a read-only overview.':'已保存布局暂不可用，当前仅展示只读概览。'}}</p>
      <section v-if="favorites.length"><h2>{{english?'Favorites':'收藏'}}</h2><ul><li v-for="item in favorites" :key="item.id"><a :href="item.href" target="_blank" rel="noopener noreferrer">{{item.name}}</a></li></ul></section>
      <div v-for="row in rows" :key="row.id" class="home-row" :style="{minHeight:row.height+'px',gridTemplateColumns:row.columns.map(col=>col.weight+'fr').join(' ')}">
        <div v-for="(column,index) in row.columns" :key="index">
          <template v-for="card in column.cards" :key="card">
            <template v-if="card==='system'">
              <section v-for="(record,key) in {version:records['system.version.read'],status:records['system.status.read']}" :key="key" v-show="record">
                <h2>{{key==='version'?(english?'Version':'版本'):(english?'Status':'状态')}}</h2>
                <dl><template v-for="(value,field) in record" :key="field"><dt>{{labels[field]||field}}</dt><dd>{{value}}</dd></template></dl>
              </section>
            </template>
            <OverviewCards v-else-if="['traffic','connection','networkInterface','storage'].includes(card)" :kind="card" :network="records['network.overview.read']" :traffic="records['network.traffic.read']" :storage="records['storage.mounts.read']"/>
            <DownloaderCards v-else-if="card==='downloads'" :status="records['downloads.status.read']" :partitions="records['downloads.partitions.read']" :allowed="allowed" @reload="refresh"/>
            <DeviceAppsCards v-else :kind="card" :devices="records['devices.observed.read']" :apps="records['apps.catalog.read']"/>
          </template>
        </div>
      </div>
      <HomeEditor v-if="allowed.has('home.layout.read')||allowed.has('home.launcher.read')" :allowed="allowed" :layout="homeLayout" :launcher="homeLauncher" :apps="records['apps.catalog.read']" @reload="refresh"/>
      </template>
      <button type="button" @click="refresh">{{ english ? 'Refresh' : '刷新' }}</button>
    </template>
  </main>
</template>
<script setup lang="ts">
import {onMounted,onUnmounted,ref,shallowReactive,computed,shallowRef} from 'vue'
import {SystemReader,type Operation} from '../backend/capabilities'
import OverviewCards from './OverviewCards.vue'
import DeviceAppsCards from './DeviceAppsCards.vue'
import HomeEditor from './HomeEditor.vue'
import DownloaderCards from './DownloaderCards.vue'
import SettingsEditor from './SettingsEditor.vue'
import SystemOperations from './SystemOperations.vue'
import AuditPanel from './AuditPanel.vue'
import {homeSnapshot,visibleRows,safeHomeURL,cardOperations} from './homeModel'
import {applicationEntry} from './applicationEntry'
const english=window.vue_lang==='en'
const error=ref('')
const allowed=shallowRef<ReadonlySet<Operation>>(new Set())
const homeLayout=computed(()=>homeSnapshot(records['home.layout.read']))
const homeLauncher=computed(()=>homeSnapshot(records['home.launcher.read']))
const hiddenModules=computed(()=>new Set(Array.isArray(records['system.modules.read']?.diableDisplay)?records['system.modules.read']!.diableDisplay as string[]:[]))
const rows=computed(()=>allowed.value.has('system.modules.read')&&!records['system.modules.read']?[]:visibleRows(homeLayout.value?.value,allowed.value).map(row=>({...row,columns:row.columns.map(col=>({...col,cards:col.cards.filter(card=>!hiddenModules.value.has(card))})).filter(col=>col.cards.length)})).filter(row=>row.columns.length))
const favorites=computed(()=>{
 const doc=homeLauncher.value?.value,apps=records['apps.catalog.read']?.apps
 if(!Array.isArray(doc?.favorites)||!Array.isArray(doc?.links))return []
 return doc.favorites.slice(0,24).flatMap((id:string)=>{
  const link=doc.links.slice(0,64).find((v:any)=>v.id===id),app=Array.isArray(apps)?apps.slice(0,32).find((v:any)=>v.name===id):undefined
  const href=link?safeHomeURL(link.url):applicationEntry(app?.entry)
  return href?[{id,name:link?.name||app?.title||id,href}]:[]
 })
})
const records=shallowReactive<Partial<Record<Operation,Record<string,unknown>>>>({})
const failures=shallowReactive<Partial<Record<Operation,string>>>({})
function clear(){for(const key of Object.keys(records) as Operation[])delete records[key];for(const key of Object.keys(failures) as Operation[])delete failures[key]}
// No fallback to the full router: directly opening a missing route never mounts
// the old app and therefore cannot start its background readers or dialogs.
const path=window.location.pathname.replace(/\/$/,'')
const base=(window.vue_base||'/cgi-bin/luci/admin/quickstart').replace(/\/$/,'')
const downloadPage=path===base+'/downloads'
const settingsPage=path===base+'/settings'
const auditPage=path===base+'/audit'
const systemPage=path===base+'/system'
const systemSupported=computed(()=>['system.password.configure','system.reboot','system.poweroff','system.modules.configure','system.token.read'].some(op=>allowed.value.has(op as Operation)))
const unsupported=path!==''&&path!==base&&!downloadPage&&!settingsPage&&!systemPage&&!auditPage
const labels: Record<string,string>=english?{}:{model:'设备型号',firmwareVersion:'固件版本',kernelVersion:'内核版本',quickstart:'Quickstart 版本',cpuUsage:'CPU 使用率 (%)',memTotal:'总内存',memAvailable:'可用内存',memAvailablePercentage:'可用内存 (%)',localtime:'UTC 时间',uptime:'运行时间 (秒)',uptimeHuman:'运行时间'}
const reader=new SystemReader((operation,result)=>{
  delete failures[operation];records[operation]=result
},(reason,operation)=>{
  if(operation){delete records[operation];failures[operation]=reason}
  else{allowed.value=new Set();error.value=reason;clear()}
},operations=>{
  allowed.value=operations
  error.value=operations.size?'':'unavailable'
  for(const key of Object.keys(records) as Operation[])if(!operations.has(key))delete records[key]
  for(const key of Object.keys(failures) as Operation[])if(!operations.has(key))delete failures[key]
},operation=>{
 if(auditPage)return operation==='audit.events.read'
 if(operation==='audit.events.read')return false
 if(systemPage)return operation==='system.modules.read'
 if(settingsPage)return operation==='settings.read'
 if(downloadPage)return operation.startsWith('downloads.')
 if(operation==='settings.read')return false
 if(operation==='system.modules.read')return true
 if(allowed.value.has('system.modules.read')&&!records['system.modules.read'])return false
 const cards=Object.entries(cardOperations).filter(([,op])=>op===operation).map(([id])=>id)
 if(operation==='system.version.read')cards.push('system')
 if(cards.length&&cards.every(card=>hiddenModules.value.has(card)))return false
 return !operation.startsWith('downloads.')||rows.value.some(row=>row.columns.some(col=>col.cards.includes('downloads')))
})
function refresh(){if(!unsupported&&!document.hidden)void reader.refresh()}
function visibility(){reader.pause();clear();refresh()}
onMounted(()=>{refresh();document.addEventListener('visibilitychange',visibility)})
onUnmounted(()=>{reader.close();document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
.home-row{display:grid;gap:20px;margin-top:16px}.home-row>div{min-width:0}@media(max-width:650px){.home-row{grid-template-columns:1fr!important}}
.system-page{max-width:900px;margin:24px auto;padding:20px;color:var(--c-text);background:var(--c-panel);border-radius:12px}dl{display:grid;grid-template-columns:minmax(120px,1fr) 2fr;gap:10px}dd{margin:0;overflow-wrap:anywhere}button{min-height:44px;padding:8px 20px;cursor:pointer}
</style>
