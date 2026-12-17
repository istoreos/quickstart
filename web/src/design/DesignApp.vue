<template>
  <IStoreHostShellPrototype>
  <div class="design-content-region" data-quickstart-content>
  <aside class="design-tools" v-if="legacy && tools">
    <strong>Quickstart Vue 设计预览 · 示例数据</strong>
    <label>布局 <select aria-label="布局" :value="route.query.layout || 'baseline'" @change="change('layout',$event)"><option value="baseline">当前首页</option><option value="below-network">设备摘要：网络区下方（推荐）</option><option value="above-network">设备摘要：网络区上方</option></select></label>
    <label>场景 <select aria-label="场景" :value="demo.scenario" @change="change('scenario',$event)"><option v-for="item in scenarios" :key="item[0]" :value="item[0]">{{item[1]}}</option></select></label>
    <label>地址分配 <select aria-label="地址分配" :value="demo.authority" @change="change('authority',$event)"><option value="external">外部分配</option><option value="local">本机分配</option><option value="unknown">尚不明确</option></select></label>
    <ThemeSelector/><button @click="language">{{english?'中文':'English'}}</button><button @click="tools=false">收起评审工具</button>
    <span>真实 Vue/CSS · 模拟 LuCI 外壳 · 操作仅作用于示例</span>
  </aside>
  <button class="design-reopen" v-else-if="legacy && route.query.tools!=='0'" @click="tools=true">设计工具</button>
  <details v-if="!legacy&&tools&&route.path==='/'" class="card-preview-tools home-semantic-colors" data-design-preview-tools><summary>设计示例</summary><div class="preview-tool-body"><p>合成数据与交互状态，不改变正式产品头部。</p><label>首页数据场景<select aria-label="首页数据场景" :value="demo.scenario" @change="changeHomeScene"><option v-for="scene in homeScenes" :key="scene[0]" :value="scene[0]">{{scene[1]}}</option></select></label><label>FastNet 卡片<select aria-label="FastNet 场景" :value="previewScene" @change="changeCardScene"><option v-for="scene in cardScenes" :key="scene[0]" :value="scene[0]">{{scene[1]}}</option></select></label><div class="preview-tool-actions"><ThemeSelector/><button @click="language">中文 / English</button><button @click="tools=false">隐藏</button></div></div></details>
  <button v-if="!legacy&&!tools&&route.query.tools!=='0'" class="card-preview-reopen" @click="tools=true">设计工具</button>
  <div class="qs-product" :class="{'studio-shell':!legacy && route.path==='/'}"><App /></div>
  </div>
  </IStoreHostShellPrototype>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import App from '../App.vue'
import IStoreHostShellPrototype from './IStoreHostShellPrototype.vue'
import ThemeSelector from '../home/ThemeSelector.vue'
import { demo } from './fixtures'
import { useNetworkStore } from '../plugins/store'
const tools=ref(new URLSearchParams(location.search).get('tools')!=='0')
const route=useRoute(),router=useRouter()
const legacy=computed(()=>['baseline','above-network','below-network'].includes(String(route.query.layout||'studio')))
const english=ref(window.vue_lang==='en')
const cardScenes=[['uninstalled','未安装'],['ready','上次结果'],['empty','尚未测速'],['stale','旧结果'],['running','运行中'],['failed','测速失败'],['partial','部分检测异常'],['disabled','服务未启用'],['permission','登录/权限失败'],['poll-error','查询连续失败'],['install-error','安装失败'],['discovery-error','发现失败'],['incompatible','需要升级 Quickstart']]
const homeScenes=[['normal','正常'],['sharing-empty','文件共享：空状态'],['sharing-loading','文件共享：读取中'],['sharing-error','文件共享：读取失败'],['sharing-write-error','文件共享：提交失败'],['sharing-package-missing','文件共享：组件未安装'],['sharing-package-error','文件共享：安装失败'],['network-error','网络模块失败'],['storage-error','存储读取失败'],['services-error','服务读取失败'],['disk-safety','磁盘安全状态'],['disk-write-error','磁盘操作失败'],['disk-result-unknown','磁盘结果未知'],['many-disks','24 块磁盘']]
const previewScene=computed(()=>route.query.external==='present'?String(route.query.scene||'ready'):String(route.query.scene||route.query.external||'uninstalled'))
function changeHomeScene(event:Event){demo.recovered=false;void router.replace({query:{...route.query,scenario:(event.target as HTMLSelectElement).value}})}
function changeCardScene(event:Event){const scene=(event.target as HTMLSelectElement).value,url=new URL(location.href);url.searchParams.delete('theme');url.searchParams.delete('fastnet');if(['uninstalled','install-error'].includes(scene)){url.searchParams.delete('external');url.searchParams.set('scene',scene==='uninstalled'?'empty':scene)}else if(['incompatible','discovery-error'].includes(scene)){url.searchParams.set('external',scene);url.searchParams.delete('scene')}else{url.searchParams.set('external','present');url.searchParams.set('scene',scene)}location.assign(url.href)}
const scenarios=[['normal','正常'],['many','128 台设备'],['empty','没有设备'],['loading','首次加载'],['error','设备 API 失败'],['stale','过期快照'],['old','旧后端'],['permission','登录/权限失败'],['no-speed','服务未安装'],['disabled','服务未启用'],['speed-error','服务异常'],['unsupported','固件不支持']]
const change=(key:string,event:Event)=>{const value=(event.target as HTMLSelectElement).value;demo.recovered=false;router.replace({query:{...route.query,[key]:value,device:undefined}})}
const language=()=>{location.href=router.resolve({path:route.path,query:{...route.query,lang:english.value?'zh-cn':'en'}}).href}
watch(()=>route.query,()=>{demo.layout=String(route.query.layout||'studio');demo.authority=String(route.query.authority||'external');demo.scenario=String(route.query.scenario||'normal');if(legacy.value)useNetworkStore().requestDeviceList()})
</script>

<style scoped>
.card-preview-tools,.card-preview-reopen{position:fixed;right:14px;bottom:14px;z-index:1800;max-height:calc(100dvh - 28px);overflow:auto;background:var(--qs-card-panel,var(--c-panel,#fff));color:var(--qs-card-text,var(--c-text,#263650));border:1px solid var(--qs-card-line,var(--c-line,#dce2ea));border-radius:10px;padding:0;font-size:12px;box-shadow:0 8px 28px #13223b38}.card-preview-tools>summary{min-height:42px;display:flex;align-items:center;padding:0 13px;cursor:pointer;list-style:none;font-weight:600}.card-preview-tools>summary::-webkit-details-marker{display:none}.preview-tool-body{width:min(280px,calc(100vw - 48px));box-sizing:border-box;padding:0 13px 13px;border-top:1px solid var(--qs-card-line,var(--c-line,#dce2ea));background:inherit}.card-preview-tools label{display:grid;gap:6px;margin-top:12px}.card-preview-tools select{width:100%;background:var(--qs-card-panel,var(--c-panel,#fff));color:var(--qs-card-text,var(--c-text,#263650));padding:8px;border:1px solid var(--qs-card-line,var(--c-line,#dce2ea));border-radius:6px}.card-preview-tools p{color:var(--qs-card-muted,var(--c-muted,#738095));font-size:11px;line-height:1.6}.preview-tool-actions{display:flex;align-items:center;gap:7px;margin-top:13px}.card-preview-tools button,.card-preview-reopen{min-height:36px;padding:6px 9px;background:var(--qs-card-soft,var(--c-soft,#f2f4f7));color:inherit;border:1px solid var(--qs-card-line,var(--c-line,#dce2ea));border-radius:6px}.preview-tool-actions :deep(.theme-selector>summary){min-width:36px;min-height:36px}.card-preview-reopen{padding:7px 11px}@media(max-width:600px){.card-preview-tools,.card-preview-reopen{right:10px;bottom:10px;max-height:calc(100dvh - 20px)}.preview-tool-actions{flex-wrap:wrap}}
</style>
