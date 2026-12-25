<template>
 <div class="storage-alert-list">
  <p v-if="!events.length" class="storage-muted">{{ history?'暂无已解除的提醒':'当前没有需要核对的存储状态。' }}</p>
  <p v-if="history" class="storage-muted">告警解除不代表原任务成功，也不代表文件已经恢复。</p>
  <section v-if="grouped&&missing.length>1" class="storage-alert-group"><div class="storage-row-heading"><strong>{{ missing.length }} 块已登记硬盘未连接</strong><span class="storage-status warning">需核对</span></div><p>先检查硬盘连接；如果已经主动移除，可展开核对原记录。</p><details><summary>查看这 {{ missing.length }} 块硬盘</summary><div v-for="event in missing" :key="event.id" class="storage-alert-group-item"><strong>{{ title(event) }}</strong><small>{{ localTime(event.changedAt) }}</small><button v-if="!event.read" :disabled="!canManage||busy" @click="$emit('read',event.id)">标记已读</button><details><summary>离线记录</summary><p>{{ reasonText(event.message) }}</p><p>稳定身份：{{ event.binding.identity }}</p></details></div></details></section>
  <article v-for="event in displayEvents.slice(0,limit)" :key="event.id" :data-alert-state="event.active?'active':'resolved'">
   <div class="storage-row-heading"><strong>{{ title(event) }}</strong><span :class="['storage-status',event.active?'warning':'muted']">{{ event.active?'需核对':'告警已解除' }}</span></div>
   <p>{{ reasonText(event.message) }}</p><p v-if="!event.active&&event.resolution" class="storage-muted">{{ event.resolution }}</p><small class="storage-muted">{{ localTime(event.recoveredAt||event.changedAt) }}<template v-if="!event.read"> · 未读</template></small>
   <div class="storage-inline-actions">
    <router-link v-if="current(event)" :to="{path:'/storage',query:{tab:['vg','lv','thin-pool'].includes(current(event)!.kind)?'pools':'disks',resource:event.binding.id,attention:event.id}}" @click="$emit('navigate')">查看存储资源</router-link>
    <router-link v-if="event.kind==='backup-failed'" :to="{path:'/storage',query:{tab:'jobs',filterResource:event.binding.id}}" @click="$emit('navigate')">查看相关任务</router-link>
    <button v-if="!event.read" :disabled="!canManage||busy" @click="$emit('read',event.id)">标记已读</button>
   </div>
   <details><summary>{{ current(event)?'技术详情':'查看离线记录' }}</summary><p v-if="!current(event)">当前未找到同一稳定身份的存储。保留原记录，请核对连接及来源，不能按复用盘符定位。</p><dl><dt>稳定身份</dt><dd>{{ event.binding.identity }}</dd><dt>记录类型</dt><dd>{{ event.kind }}</dd><dt>最后变化</dt><dd>{{ event.changedAt }}</dd><dt>出现次数</dt><dd>{{ event.occurrence }}</dd></dl></details>
  </article>
  <button v-if="displayEvents.length>limit" @click="limit+=10">显示更早记录（还有 {{ displayEvents.length-limit }} 条）</button>
 </div>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import type {AttentionEvent} from './attentionClient'
import {resourceAlias} from './attentionClient'
import type {StorageResource} from './types'
import {localTime,reasonText,resourceTitle} from './presentation'
const props=defineProps<{events:AttentionEvent[];resources:StorageResource[];history?:boolean;grouped?:boolean;canManage:boolean;busy:boolean}>(),limit=ref(10)
const missing=computed(()=>props.grouped?props.events.filter(event=>event.active&&event.kind==='device-missing'):[])
const displayEvents=computed(()=>missing.value.length>1?props.events.filter(event=>event.kind!=='device-missing'):props.events)
defineEmits<{read:[id:string];navigate:[]}>()
const current=(event:AttentionEvent)=>props.resources.find(r=>r.id===event.binding.id&&r.identity.key===event.binding.identity)
function title(event:AttentionEvent){const r=current(event);return r?(resourceAlias(r,props.resources)||resourceTitle(r)):'离线存储记录 · '+event.binding.identity.slice(-8)}
</script>
