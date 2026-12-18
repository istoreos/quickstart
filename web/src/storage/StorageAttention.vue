<template>
 <section v-if="compact" data-storage-attention><router-link v-if="active.length" :to="{path:'/storage',query:{attention:active[0].id}}">{{ active.length }} {{ $gettext("项存储状态需核对") }}</router-link></section>
 <section v-else-if="resource" data-storage-attention>
  <h3>{{ $gettext("当前资源提醒") }}</h3><p v-if="query.state.error" role="status">{{ query.state.error }}</p>
  <StorageAlertList :events="events" :resources="resources" :can-manage="canManage" :busy="busy" @read="id=>run(()=>writeAttention('read/',{id}))" />
  <details v-if="resource"><summary>{{ $gettext("名称与诊断资料") }}</summary><p>{{ $gettext("别名绑定唯一稳定身份，不改变UUID或系统配置；缺失或身份重复时暂停使用别名。") }}</p><label>{{ $gettext("设备用途别名") }} <input v-model="alias" maxlength="48"></label><button :disabled="!canManage||busy||!identityReady" @click="saveAlias">{{ $gettext("保存别名") }}</button><p v-if="!identityReady">{{ $gettext("稳定身份尚未唯一核实。") }}</p><button :disabled="busy" @click="run(exportDiagnostics)">{{ $gettext("导出脱敏诊断资料") }}</button></details>
 </section>
 <template v-else>
  <template v-if="summary"><button v-if="active.length" data-storage-attention-summary class="storage-attention-entry" :aria-label="'存储提醒：'+active.length+' 项状态需核对'" @click="open('active',true)">{{ $gettext("存储提醒") }} <strong>{{active.length}}</strong><span aria-hidden="true">›</span></button><button v-else-if="query.state.error||query.state.state&&query.state.state.observationState!=='fresh'" class="storage-attention-unknown" @click="open('active',true)">{{ $gettext("提醒待核实") }}</button></template>
  <button v-else data-storage-alerts-button :class="['storage-alert-trigger',{'storage-alert-pending':active.length}]" @click="open('active')">{{ active.length?'存储提醒 '+active.length+' 项':query.state.error?'提醒待核实':'存储提醒' }}</button>
  <StorageDrawer :open="opened" :title="'存储提醒'" @close="opened=false" @modal="emit('modal',$event)">
   <p v-if="view==='active'" class="storage-muted">{{ active.length }} 项状态仍需核对。已读只表示看过提醒，不会修复设备。</p>
   <nav v-if="!quick" class="storage-detail-tabs" aria-label="提醒分类"><button :aria-current="view==='active'?'page':undefined" @click="view='active'">{{ $gettext("当前状态（") }}{{ active.length }}）</button><button :aria-current="view==='history'?'page':undefined" @click="view='history'">{{ $gettext("历史（") }}{{ events.length-active.length }}）</button><button :aria-current="view==='settings'?'page':undefined" @click="view='settings'">{{ $gettext("通知设置") }}</button></nav>
   <p v-if="query.state.error" role="status">{{ query.state.error }}</p><p v-if="query.state.state?.observationState!=='fresh'" role="status">{{ $gettext("提醒采样待核实；已有问题保留，不能据此判断健康。") }}</p>
   <div class="storage-row-heading"><small class="storage-muted">{{ $gettext("更新于") }} {{ localTime(query.state.state?.sampledAt) }}</small><button :disabled="busy||query.state.loading" @click="query.refresh">{{ $gettext("刷新提醒") }}</button></div>
   <p v-if="error" role="alert">{{ error }}</p>
   <StorageAlertList v-if="view!=='settings'" :events="shown" :history="view==='history'" :grouped="view==='active'&&!resource" :resources="resources" :can-manage="canManage" :busy="busy" @navigate="opened=false" @read="id=>run(()=>writeAttention('read/',{id}))" />
   <section v-if="view==='settings'"><summary>{{ $gettext("通知设置与投递记录") }}</summary><p>{{ $gettext("关闭网页后由服务端处理；HTTP确认只表示接收方接受，不保证最终送达。同投递ID用于接收方去重，重试可能重复收到。") }}</p><p>{{ $gettext("当前目的主机：") }}{{ query.state.state?.channel.destination || '未配置' }} · {{ query.state.state?.channel.enabled?'已启用':'已停用' }}</p><label><input v-model="enabled" type="checkbox" :disabled="!canManage">{{ $gettext("启用Webhook通知") }}</label><label>{{ $gettext("新目的地址") }} <input v-model="url" placeholder="https://notify.example/events" :disabled="!canManage" autocomplete="off"></label><p>{{ $gettext("留空保留原地址。支持局域网及公网目的；禁止回环、链路本地和特殊地址，无账号、查询参数和重定向。") }}</p><label>{{ $gettext("新Bearer凭据") }} <input v-model="secret" type="password" autocomplete="new-password" :disabled="!canManage"></label><label><input v-model="clearSecret" type="checkbox" :disabled="!canManage">{{ $gettext("清除已有凭据") }}</label><p>{{ query.state.state?.channel.hasSecret?'已保存凭据，不回显':'未配置凭据' }}{{ $gettext("；凭据仅通过HTTPS发送。保存后用于尚未发送的提醒。") }}</p><button :disabled="!canManage||busy" @click="configure">{{ $gettext("保存通知设置") }}</button><button :disabled="!canManage||busy||!query.state.state?.channel.enabled" @click="run(()=>writeAttention('test/',{}))">{{ $gettext("登记测试通知") }}</button><button :disabled="busy" @click="run(exportDiagnostics)">{{ $gettext("导出脱敏诊断资料") }}</button><article v-for="delivery in (query.state.state?.deliveries.slice().reverse()||[]).slice(0,deliveryLimit)" :key="delivery.id"><p>{{ deliveryLabel(delivery.state) }} · {{ delivery.attempts }} {{ $gettext("次 ·") }} {{ localTime(delivery.updatedAt) }}</p><details><summary>{{ $gettext("投递详情") }}</summary><p>{{ delivery.message }} {{ $gettext("· 投递ID") }} {{ delivery.id }}</p></details><button v-if="['failed','unknown','disabled'].includes(delivery.state)" :disabled="!canManage||busy||!query.state.state?.channel.enabled" @click="run(()=>writeAttention('retry/',{id:delivery.id}))">{{ $gettext("重试此通知") }}</button></article><button v-if="(query.state.state?.deliveries.length||0)>deliveryLimit" @click="deliveryLimit+=10">{{ $gettext("显示更早投递记录") }}</button></section>
  </StorageDrawer>
 </template>
</template>
<script setup lang="ts">
import {useGettext} from "/@/plugins/i18n"
const {$gettext}=useGettext()
import {computed,ref,watch} from 'vue'
import StorageDrawer from './StorageDrawer.vue'
import StorageAlertList from './StorageAlertList.vue'
import {localTime} from './presentation'
import {useRoute} from 'vue-router'
import {exportDiagnostics,resourceAlias,useAttention,writeAttention} from './attentionClient'
import type {StorageResource} from './types'
const props=withDefaults(defineProps<{resource?:StorageResource;resources?:StorageResource[];canManage?:boolean;compact?:boolean;summary?:boolean}>(),{resources:()=>[],canManage:false,compact:false,summary:false})
const route=useRoute(),opened=ref(false),quick=ref(false),deliveryLimit=ref(10),view=ref<'active'|'history'|'settings'>('active')
const emit=defineEmits<{modal:[open:boolean]}>()
const query=useAttention(),busy=ref(false),error=ref(''),alias=ref(''),enabled=ref(false),url=ref(''),secret=ref(''),clearSecret=ref(false)
const events=computed(()=>query.state.state?.events.filter(e=>!props.resource||e.binding.id===props.resource.id).slice().sort((a,b)=>Number(b.active)-Number(a.active)||b.changedAt.localeCompare(a.changedAt))||[]),active=computed(()=>events.value.filter(e=>e.active))
function open(next:'active'|'history'|'settings'='history',currentOnly=false){quick.value=currentOnly;view.value=next;opened.value=true}
defineExpose({open})
const shown=computed(()=>events.value.filter(e=>view.value==='history'?!e.active:e.active))
watch(()=>route.query.attention,v=>{if(v&&!route.query.resource){open('active',props.summary)}},{immediate:true})
const identityReady=computed(()=>!!props.resource&&props.resource.identity.reliable&&props.resource.readState==='fresh'&&props.resources.filter(r=>r.kind===props.resource?.kind&&r.identity.key===props.resource?.identity.key).length===1)
watch(()=>props.resource?.id,()=>{alias.value=props.resource?resourceAlias(props.resource,props.resources):''},{immediate:true})
watch(()=>props.resource?resourceAlias(props.resource,props.resources):'',(value,old)=>{if(alias.value===old)alias.value=value})
watch(()=>query.state.state?.channel.enabled,v=>enabled.value=!!v,{immediate:true})
async function run(operation:()=>Promise<unknown>){if(busy.value)return;busy.value=true;error.value='';try{await operation();await query.refresh()}catch(e){error.value=String(e)}finally{busy.value=false}}
async function saveAlias(){if(!props.resource)return;await run(()=>writeAttention('alias/',{binding:{id:props.resource!.id,identity:props.resource!.identity.key},name:alias.value}))}
async function configure(){await run(async()=>{await writeAttention('channel/',{enabled:enabled.value,url:url.value,secret:secret.value,clearSecret:clearSecret.value});secret.value='';url.value='';clearSecret.value=false})}
const deliveryLabel=(state:string)=>({pending:'等待重试/发送',sending:'正在发送',unknown:'确认未知',failed:'投递失败',accepted:'接收方HTTP已确认',disabled:'通道未启用，未发送'} as Record<string,string>)[state]||'待核实'
</script>
<style scoped>
label{display:flex;gap:.5rem;flex-wrap:wrap;margin:.7rem 0}input{max-width:100%;padding:.4rem}details{padding:.5rem 0}
</style>
