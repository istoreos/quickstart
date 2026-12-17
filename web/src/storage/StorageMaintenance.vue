<template>
 <section data-storage-maintenance>
  <h3>{{ resource.kind==='md'?'阵列健康维护':'S.M.A.R.T. 自检与维护记录' }}</h3>
  <p>计划由服务端执行；关闭网页后仍运行。同物理来源重建或重 I/O 时延后。历史不因缺工具而删除。</p>
  <p v-if="state?.pendingLegacy" role="alert">SMART 配置更新未完成，服务端调度已暂停；请重新核对并保存 SMART 配置。</p>
  <p v-if="error" role="alert">{{ error }}</p>
  <button :disabled="loading" @click="read">重新读取维护记录</button>
  <button :disabled="disabledReason!=='' || loading" @click="refresh">读取并保存当前设备结果</button><p v-if="disabledReason">{{ disabledReason }}</p>
  <article v-if="report"><strong>{{ maintenanceLabel(report.state) }}</strong><p>{{ report.message }}</p><p>{{ report.sampledAt }} · 健康：{{ report.health || '未知' }}</p><p v-if="report.action">内核动作：{{ report.action }} · {{ progress(report) }}</p><p v-if="report.degraded!==undefined">降级成员：{{ report.degraded }} · 差异扇区：{{ report.mismatchSectors ?? '未知' }}</p><details v-if="report.details"><summary>设备属性与自检日志</summary><pre>{{ report.details }}</pre></details></article>
  <aside v-if="hasTracking && report?.state==='unknown'"><p>原维护结果仍未知。如设备已经空闲，可核对后结束跟踪；不会改判成功。</p><label>输入稳定身份 <input v-model="trackingConfirm"></label><button :disabled="loading || !!disabledReason || trackingConfirm!==resource.identity.key" @click="acknowledge">核对当前状态并结束未知跟踪</button></aside>
  <label>维护类型 <select v-model="action" @change="invalidate"><option v-for="item in actions" :key="item.value" :value="item.value">{{ item.label }}</option></select></label>
  <button :disabled="operationReason!=='' || loading || !!pending" @click="plan">核对维护范围</button>
  <p v-if="operationReason">{{ operationReason }}</p>
  <aside v-if="preview"><p>{{ preview.impact }}</p><p>设备：{{ resource.currentPath }} · {{ preview.binding.identity }}</p><p v-for="source in preview.binding.physical" :key="source">{{ source }}</p><label>输入稳定身份确认 <input v-model="confirmation" autocomplete="off"></label><label><input v-model="ack" type="checkbox">已了解维护影响</label><button :disabled="loading || !ack || confirmation!==preview.binding.identity || !!pending" @click="apply">确认执行维护</button><button @click="invalidate">取消</button></aside>
  <StoragePendingSubmission v-if="pending" :submission-key="pending" @found="found" @cancelled="clearPending" />
  <p v-if="pending">提交结果待核实，原键 {{ pending }}。请查询原任务，不要再次提交。<router-link :to="{path:'/storage',query:{tab:'jobs'}}">任务记录</router-link></p>
  <p v-if="task">已接收任务 <router-link :to="{path:'/storage',query:{tab:'jobs',task}}">查看真实进度与结果</router-link>；请求接收不等于维护完成。</p>
  <details><summary>定时维护</summary><label>间隔小时 <input v-model.number="hours" type="number" min="1" max="8784"></label><label>下次执行 <input v-model="nextAt" type="datetime-local"></label><button :disabled="!!operationReason || loading" @click="schedule">保存定时计划</button><article v-for="entry in schedules" :key="entry.id"><p>{{ entry.action }} · {{ entry.nextAt }} · {{ entry.enabled?'已启用':'已停用' }}</p><p v-if="entry.deferred">已延后：{{ entry.deferred }}</p><button :disabled="!!disabledReason || loading || !!entry.calendar" @click="toggle(entry)">{{ entry.enabled?'停用':'启用' }}</button><p v-if="entry.calendar">日历计划在 SMART 计划任务中修改。</p></article></details>
  <details v-if="preferences.length"><summary>已保存的设备设置</summary><p v-for="entry in preferences" :key="entry.binding.id">{{ entry.binding.identity }} · 温度差 {{ entry.tmpDiff }} · 最高温度 {{ entry.tmpMax }}</p></details>
  <details><summary>历史记录</summary><p v-for="(entry,index) in events" :key="index">{{ entry.at }} · {{ maintenanceLabel(entry.state) }} · {{ entry.message }}</p></details>
 </section>
</template>
<script setup lang="ts">
import{storageRandomID}from'./randomID'
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import type {StorageResource} from './types'
import {acknowledgeMaintenance,applyMaintenance,maintenanceLabel,planMaintenance,readMaintenance,refreshMaintenance,saveMaintenanceSchedule,type MaintenancePreview,type MaintenanceReport,type MaintenanceSchedule,type MaintenanceState} from './maintenanceClient'
const props=defineProps<{resource:StorageResource;canManage:boolean;toolsReady:boolean}>()
const state=ref<MaintenanceState>(),error=ref(''),loading=ref(false),preview=ref<MaintenancePreview>(),confirmation=ref(''),ack=ref(false),task=ref(''),pending=ref(''),hours=ref(168),nextAt=ref(new Date(Date.now()+3600000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16)),action=ref(props.resource.kind==='md'?'check':'short')
const trackingConfirm=ref(''),hasTracking=computed(()=>state.value?.active.some(a=>a.binding.id===props.resource.id))
const controller=new AbortController();let disposed=false
const disabledReason=computed(()=>!props.canManage?'当前会话仅可查看历史':!props.toolsReady?'所需工具尚未就绪，历史仍可查看':props.resource.readState!=='fresh'||!props.resource.identity.reliable?'设备身份或来源待核实':props.resource.readOnly?'设备只读，暂停维护':'')
const operationReason=computed(()=>disabledReason.value||(state.value?.pendingLegacy?'SMART配置更新未完成':props.resource.kind==='md'&&props.resource.details?.mdDegraded&&props.resource.details.mdDegraded!=='0'?'阵列降级，先核对成员恢复':hasTracking.value?'该设备维护中或结果待核实，先查看记录':report.value?.state==='unsupported'?report.value.message:''))
const actions=computed(()=>props.resource.kind==='md'?[{value:'check',label:'检查冗余一致性（check）'},{value:'repair',label:'修正冗余差异（repair，会写入）'}]:[{value:'short',label:'短自检'},{value:'long',label:'长自检'},{value:'conveyance',label:'运输自检'},{value:'offline',label:'离线数据收集'}])
const preferences=computed(()=>state.value?.devicePreferences?.filter(p=>p.binding.id===props.resource.id)||[])
const report=computed(()=>state.value?.active.find(x=>x.binding.id===props.resource.id)?.report||state.value?.samples.find(x=>x.binding.id===props.resource.id)?.report)
const schedules=computed(()=>state.value?.schedules.filter(x=>x.binding.id===props.resource.id)||[]),events=computed(()=>state.value?.events.filter(x=>x.resourceId===props.resource.id).slice().reverse()||[])
function progress(r:MaintenanceReport){if(!r.completed||!r.total)return '无百分比来源';try{const total=BigInt(r.total);return total>0n?String(BigInt(r.completed)*10000n/total/100n)+'%':'无百分比来源'}catch{return '无百分比来源'}}
function clearPending(){pending.value='';sessionStorage.removeItem('quickstart.maintenance.pending')}
function found(id:string){task.value=id;clearPending();invalidate();void read()}
function invalidate(){preview.value=undefined;confirmation.value='';ack.value=false}
async function run(operation:()=>Promise<void>){if(loading.value)return;loading.value=true;error.value='';try{await operation()}catch(e){if(!disposed)error.value=String(e)}finally{if(!disposed)loading.value=false}}
async function read(){await run(async()=>{const value=await readMaintenance(controller.signal);if(!disposed)state.value=value})}
async function acknowledge(){await run(async()=>{await acknowledgeMaintenance(props.resource.id,trackingConfirm.value,controller.signal);state.value=await readMaintenance(controller.signal)})}
async function refresh(){await run(async()=>{await refreshMaintenance(props.resource.id,controller.signal);state.value=await readMaintenance(controller.signal)})}
async function plan(){invalidate();await run(async()=>{preview.value=await planMaintenance(props.resource.id,action.value,controller.signal)})}
async function apply(){if(!preview.value||!ack.value||confirmation.value!==preview.value.binding.identity)return;await run(async()=>{const key=storageRandomID();pending.value=key;sessionStorage.setItem('quickstart.maintenance.pending',key);task.value=await applyMaintenance(preview.value!,key,confirmation.value,controller.signal);pending.value='';sessionStorage.removeItem('quickstart.maintenance.pending');invalidate();state.value=await readMaintenance(controller.signal)})}
async function schedule(){await run(async()=>{const date=new Date(nextAt.value);if(!Number.isFinite(date.getTime()))throw new Error('下次执行时间无效');state.value=await saveMaintenanceSchedule({id:'',binding:{id:props.resource.id,identity:props.resource.identity.key,physical:[]},action:action.value,intervalHours:hours.value,nextAt:date.toISOString(),enabled:true},controller.signal)})}
async function toggle(entry:MaintenanceSchedule){await run(async()=>{state.value=await saveMaintenanceSchedule({...entry,enabled:!entry.enabled,nextAt:new Date(Math.max(Date.now()+60000,Date.parse(entry.nextAt))).toISOString()},controller.signal)})}
watch(()=>[props.resource.id,props.resource.revision],()=>{invalidate();action.value=props.resource.kind==='md'?'check':'short';void read()})
pending.value=sessionStorage.getItem('quickstart.maintenance.pending')||'';void read()
onBeforeUnmount(()=>{disposed=true;controller.abort()})
</script>
<style scoped>
section{display:grid;gap:.8rem;overflow-wrap:anywhere}label{display:flex;gap:.6rem;align-items:center;flex-wrap:wrap}input,select{max-width:100%;padding:.5rem}pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:24rem;overflow:auto}article,aside{border:1px solid var(--storage-border,#9996);padding:.8rem}button{width:fit-content}
</style>
