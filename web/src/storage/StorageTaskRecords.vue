<template>
 <section class="storage-jobs-panel" aria-labelledby="storage-tasks-title">
  <header class="storage-jobs-heading"><span>任务记录</span><h2 id="storage-tasks-title" tabindex="-1">先看需要操作的任务</h2><p>计划尚未执行；已完成的操作收在历史记录中。</p></header>
  <nav class="storage-task-filters" aria-label="任务分类"><button :aria-pressed="filter==='active'" @click="filter='active'">{{ activeLabel }} {{ activeCount }}</button><button :aria-pressed="filter==='attention'" @click="filter='attention'">需核对 {{ attentionCount }}</button><button :aria-pressed="filter==='history'" @click="filter='history'">历史记录 {{ historyCount }}</button></nav>
  <p v-if="filter==='attention'&&filtered.length" class="storage-task-guidance">打开一项查看失败原因和处理步骤；任务不会自动重试。</p>
  <p v-if="route.query.filterResource">正在查看与指定存储相关的任务。<router-link :to="{path:'/storage',query:{tab:'jobs'}}">查看全部任务</router-link></p>
  <p v-if="error" role="status">{{ error }} {{ tasks.length?'保留上次记录。':'' }}</p>
  <p v-if="!filtered.length" class="storage-empty">{{ loading?'正在读取任务…':error?'任务尚未取得':filter==='active'?'当前没有进行中的任务':filter==='attention'?'当前没有需要核对的任务':'还没有历史记录' }}<button v-if="!loading&&filter==='active'&&historyCount" class="storage-text-action" @click="filter='history'">查看 {{ historyCount }} 条历史记录 ›</button></p>
  <article v-for="task in filtered.slice(0,limit)" :key="task.id" :id="'storage-task-'+task.id" class="storage-task-row" data-storage-task>
   <div class="storage-task-main"><span :class="['storage-task-state',viewState(task)==='failed'?'danger':viewState(task)==='interrupted'?'warning':'']">{{ viewState(task)==='succeeded'?'已完成':label(viewState(task)) }}</span><strong>{{ actionTitle(task) }} · {{ names(task) }}</strong><small>{{ localTime(task.updatedAt) }}</small></div>
   <p v-if="filter==='active'" class="storage-task-next"><strong>下一步：</strong>{{ nextAction(task) }}</p>
   <details :open="task.id===target"><summary>{{filter==='history'?'查看执行结果':'查看执行详情'}}</summary>
    <p v-if="viewState(task)==='succeeded'" class="storage-task-message">{{ actionTitle(task) }}已完成。可返回对应业务查看当前资源状态。</p>
    <p v-else-if="viewState(task)==='cancelled'" class="storage-task-message">任务已取消；需要继续时请重新预检。</p>
    <p v-else-if="task.error" class="storage-task-message">{{ reasonText(task.error) }}</p>
    <p v-else class="storage-task-message">{{ nextAction(task) }}</p>
    <details class="storage-task-technical"><summary>技术详情</summary><p>已完成步骤不会自动回滚；结果不明时先核对原任务，不自动重放。</p>
    <dl><dt>任务标识</dt><dd>{{ task.id }}</dd><dt>技术操作 / 状态</dt><dd>{{ task.plan.request.action }} / {{ task.state }}</dd><dt>创建时间</dt><dd>{{ localTime(task.createdAt) }}</dd></dl>
    <p v-for="resource in task.plan.check.resources" :key="resource.id">{{ resource.name }} · {{ resource.currentPath }}</p>
    <details v-if="task.error"><summary>原始错误</summary><pre>{{ task.error }}</pre></details>
    <ol><li v-for="(step,index) in task.steps" :key="index">{{ step.name }}：{{ label(step.state) }} <span v-if="step.commandsSucceeded">（已完成命令 {{ step.commandsSucceeded }}）</span><details v-if="step.error"><summary>步骤错误</summary><pre>{{ step.error }}</pre></details></li></ol>
    <p v-if="task.state==='awaiting-reboot'" class="storage-task-message">等待设备重启并核实。返回后任务仍保留。</p>
    <p v-if="task.state==='interrupted'&&task.observedTopology">已核对当前拓扑；未重放写命令。</p>
    </details>
    <button v-if="['queued','running','interrupted'].includes(task.state)" :disabled="loading||queryLoading||!canManage" @click="reconcile(task.id,false)">读取中断后的实际状态</button>
    <button v-if="task.state==='interrupted'&&task.observedTopology" :disabled="queryLoading||!canManage" @click="reconcile(task.id,true)">确认已核对，后续重新预检</button>
    <p v-if="!canManage">当前账号仅可查看任务记录。</p>
   </details>
  </article>
  <button v-if="filtered.length>limit" @click="limit+=10">显示更多记录（还有 {{ filtered.length-limit }} 条）</button>
  <details class="storage-task-tools"><summary>查找或刷新记录</summary><div class="storage-filter-bar"><label>查找对象或操作 <input v-model="search" aria-label="查找对象或操作" type="search" placeholder="名称、挂载位置或操作"></label><button :disabled="loading" @click="refreshAll">刷新任务</button></div></details>
 </section>
</template>
<script setup lang="ts">
import {computed,ref,watch,nextTick,onMounted,onBeforeUnmount} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {useGettext} from '/@/plugins/i18n'
import type {StorageResource} from './types'
import {decodeBackups} from './recoveryClient'
import {localTime,operationName,reasonText,resourceTitle} from './presentation'
import {resourceAlias} from './attentionClient'
import {decodeTasks,taskStateName,loopTaskLabel,type StorageTask} from './taskTypes'
import {layoutLabels} from './layoutClient'
import {dailyTitle} from './daily'
const props=withDefaults(defineProps<{canManage:boolean;resources?:StorageResource[]}>(),{resources:()=>[]})
const emit=defineEmits<{settled:[]}>();const knownTerminal=new Set<string>()
const route=useRoute(),router=useRouter(),{$gettext}=useGettext();let scrolled=''

const search=ref(''),filter=ref<'active'|'attention'|'history'>('active'),limit=ref(10),business=ref<Record<string,string>>({})
const target=computed(()=>String(route.query.task||''))
function viewState(task:StorageTask){return business.value[task.id]==='cancelled'?'cancelled':['unknown','interrupted'].includes(business.value[task.id])?'interrupted':task.state}
const label=(state:string)=>state==='cancelled'?'已取消':taskStateName(state)
function systemOperation(task:StorageTask){
 if(task.plan.request.action!=='system-lvm')return
 const parameters=task.plan.request.parameters
 if(!parameters||typeof parameters!=='object'||!('operations' in parameters)||!Array.isArray(parameters.operations)||parameters.operations.length!==1)return
 const operation=parameters.operations[0]
 if(!operation||typeof operation!=='object'||typeof operation.kind!=='string')return
 return operation as {kind:string;label?:string;volume?:{name?:string}}
}
const actionTitle=(task:StorageTask)=>loopTaskLabel(task)?.action||layoutLabels[systemOperation(task)?.kind||'']||operationName(task.plan.request.action)
function nextAction(task:StorageTask){
 const state=viewState(task)
 if(state==='queued')return '等待系统开始执行；长时间没有变化时读取原任务状态，不要重复提交。'
 if(state==='running')return '等待当前步骤完成；可以读取实际状态，关闭页面不会取消任务。'
 if(state==='awaiting-reboot')return '完成设备重启后返回本页刷新，并核实原任务与实际资源。'
 if(state==='failed')return '查看失败步骤并保留现场；处理原因后从原业务重新预检，不直接重放。'
 if(state==='interrupted')return task.observedTopology?'当前实际状态已读取；确认核对后，从原业务重新预检。':'先读取中断后的实际状态，不要重复提交。'
 if(state==='succeeded')return '返回对应业务核对实际资源、挂载与文件。'
 if(state==='cancelled')return '需要继续时从原业务重新发起并预检。'
 return '先刷新并核对原任务状态。'
}
function names(task:StorageTask){const image=loopTaskLabel(task);if(image)return image.name;const operation=systemOperation(task);if(operation?.label){const name=operation.label.trim();if(name)return name==='存储卷'&&operation.volume?.name?`${name} · ${operation.volume.name.slice(-6)}`:name}return [...new Set(task.plan.check.resources.map(r=>{const current=props.resources.find(x=>x.id===r.id);return current?(resourceAlias(current,props.resources)||dailyTitle(current,props.resources)):r.name}))].join('、')||'文件虚拟磁盘'}
const activeCount=computed(()=>tasks.value.filter(t=>['queued','running','awaiting-reboot'].includes(viewState(t))).length)
const activeLabel=computed(()=>tasks.value.some(t=>viewState(t)==='running')?'进行中':tasks.value.some(t=>viewState(t)==='awaiting-reboot')?'待继续':'待执行')
const attentionCount=computed(()=>tasks.value.filter(t=>['failed','interrupted'].includes(viewState(t))).length)
const historyCount=computed(()=>tasks.value.filter(t=>['succeeded','cancelled'].includes(viewState(t))).length)
const filtered=computed(()=>tasks.value.filter(t=>(!route.query.filterResource||t.plan.check.resources.some(r=>r.id===route.query.filterResource))&&(filter.value==='active'&&['queued','running','awaiting-reboot'].includes(viewState(t))||filter.value==='attention'&&['failed','interrupted'].includes(viewState(t))||filter.value==='history'&&['succeeded','cancelled'].includes(viewState(t)))&&(!search.value||[actionTitle(t),names(t),t.id,...t.plan.check.resources.map(r=>r.currentPath)].join(' ').toLowerCase().includes(search.value.toLowerCase()))).sort((a,b)=>Number(b.id===target.value)-Number(a.id===target.value)||b.createdAt.localeCompare(a.createdAt)))
watch([search,filter,()=>route.query.filterResource],()=>limit.value=10)
watch(target,()=>{search.value='';filter.value='active';limit.value=10;scrolled=''})
async function loadBusiness(){try{const r=await fetch(base+'backups/',{credentials:'same-origin',signal:controller?.signal});const wire=await r.json();if(r.ok&&wire.success===0&&!disposed){const state=decodeBackups(wire.result).state;business.value=Object.fromEntries([...state.jobs,...state.restores].map(j=>[j.id,j.state]))}}catch{/* Domain status unavailable: keep original task facts. */}}
const tasks=ref<StorageTask[]>([]),error=ref(''),loading=ref(false),queryLoading=ref(false)
let observedTasks=false
let controller:AbortController|undefined,disposed=false,timer:ReturnType<typeof setTimeout>|undefined
const base='/cgi-bin/luci/istore/storage/v1/'
async function refresh(){
  if(loading.value||disposed)return
  loading.value=true;controller=new AbortController()
  try{
    const response=await fetch(base+'tasks/',{credentials:'same-origin',signal:controller.signal})
    if(response.status===401||response.status===403){tasks.value=[];throw new Error($gettext('无权读取任务记录'))}
    const body=await response.json()
    if(!response.ok||body.success!==0){if(body.success===-1001)tasks.value=[];throw new Error(body.error||$gettext('任务读取失败'))}
    const next=decodeTasks(body.result)
    if(!disposed){tasks.value=next;error.value='';let settled=false;for(const task of next){if(['succeeded','failed','interrupted'].includes(task.state)&&!knownTerminal.has(task.id)){knownTerminal.add(task.id);if(observedTasks)settled=true}};observedTasks=true;if(settled)emit('settled');const id=String(route.query.task||'');const match=next.find(t=>t.id===id);if(/^[a-f0-9]{64}$/.test(id)&&id!==scrolled&&match){scrolled=id;filter.value=['succeeded','cancelled'].includes(viewState(match))?'history':['failed','interrupted'].includes(viewState(match))?'attention':'active';void nextTick(()=>document.getElementById('storage-task-'+id)?.scrollIntoView({block:'start'}))}}
  }catch(e){if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))error.value=e instanceof Error?e.message:$gettext('任务读取失败')}
  finally{if(!disposed){loading.value=false;clearTimeout(timer);timer=setTimeout(()=>{if(!document.hidden)void refresh();else schedule()},5000)}}
}
function schedule(){clearTimeout(timer);if(!disposed)timer=setTimeout(()=>{if(!document.hidden)void refresh();else schedule()},5000)}
async function refreshAll(){await refresh();await loadBusiness()}
async function reconcile(id:string,acknowledge:boolean){
  if(queryLoading.value)return
  queryLoading.value=true
  try{
    const response=await fetch(base+'task/reconcile/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({id,acknowledge}),signal:controller?.signal})
    const body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.error||$gettext('无法核对，任务可能仍在执行'))
    await refresh()
  }catch(e){if(!disposed)error.value=e instanceof Error?e.message:$gettext('无法核对')}
  finally{if(!disposed)queryLoading.value=false}
}
function visible(){if(!document.hidden)void refresh()}
onMounted(()=>{document.addEventListener('visibilitychange',visible);void refresh().then(()=>loadBusiness())})
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer);controller?.abort();document.removeEventListener('visibilitychange',visible)})
defineExpose({refreshAll})
</script>
