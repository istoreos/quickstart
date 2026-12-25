<template>
 <section class="storage-pool-capacity-page" data-storage-pool-capacity>
  <div class="storage-pool-capacity-identity"><small>存储池 · {{ source }}</small><h2>{{ name }}</h2></div>
  <section class="storage-pool-capacity-summary" aria-label="存储池容量摘要">
   <div><span>池总容量</span><strong>{{ capacityLabel(resource.capacity.blockBytes) }}</strong></div>
   <div><span>可新建卷</span><strong>{{ budget===null?'尚未核实':capacityLabel(String(budget)) }}</strong></div>
   <progress :value="dataPercent" max="100" aria-label="池实际数据占用" />
   <p><span>实际数据占用 {{ percentage(resource.capacity.dataUsedPercent) }}</span><span>元数据 {{ percentage(resource.capacity.metadataUsedPercent) }}</span></p>
  </section>
  <p v-if="issue" class="storage-pool-capacity-issue" role="status">{{ issue }}</p>
  <section v-else class="storage-pool-capacity-conclusion"><strong>{{ budget!==null&&budget>0n?'当前仍可创建新卷':'当前没有可分配空间' }}</strong><p>{{ budget!==null&&budget>0n?'最多可继续分配 '+capacityLabel(String(budget))+'；卷容量上限与池的实际数据占用分别计算。':'已有卷和文件保持不变，需要更多空间时再处理存储池。' }}</p></section>
  <button v-if="resource.owner==='system'" class="storage-pool-capacity-action" :disabled="!!createIssue" :title="createIssue||undefined" @click="$emit('create',$event)">创建卷</button>
  <a v-else-if="resource.owner==='incus'" class="storage-pool-capacity-action" href="/cgi-bin/luci/admin/services/lighthost">在 LightHost 中管理</a>
  <details class="storage-pool-capacity-more"><summary>空间概念与扩容</summary><div><section><strong>扩大卷</strong><p>调整某个卷的容量上限，不会增加存储池的总容量。</p></section><section><strong>扩大存储池</strong><small>暂未支持</small><p>增加底层可用空间。当前版本暂不支持在线扩大此类池、扩大元数据或调整回收策略。</p></section><section><strong>需要更多空间时</strong><p>先核对具体卷和使用方，备份到独立存储并验证可恢复，再评估新增存储或迁移。</p></section></div></details>
  <button class="storage-pool-capacity-link" @click="$emit('technical')">技术信息 <span aria-hidden="true">›</span></button>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {percentage} from './presentation'
import {operationIssue,poolEntries,poolName,poolSource} from './poolView'
const props=defineProps<{resource:StorageResource;resources:StorageResource[];canManage:boolean;blocked:boolean}>()
defineEmits<{create:[event:Event];technical:[]}>()
const entry=computed(()=>poolEntries(props.resources).find(e=>e.resource.id===props.resource.id))
const name=computed(()=>entry.value?poolName(entry.value):props.resource.name)
const source=computed(()=>entry.value?poolSource(entry.value,props.resources):'来源待核实')
const budget=computed(()=>{const raw=props.resource.details?.systemVolumeAvailableBytes;return raw&&/^\d+$/.test(raw)?BigInt(raw):null})
const dataPercent=computed(()=>{const n=Number(props.resource.capacity.dataUsedPercent);return Number.isFinite(n)?Math.max(0,Math.min(100,n)):0})
const issue=computed(()=>props.resource.readState!=='fresh'?'当前读取失败，保留上次信息，暂停修改。':props.resource.details?.systemOwnershipState!=='verified'?'管理归属尚未核实，暂停通用修改。':props.resource.capacity.dataUsedPercent!=null&&Number(props.resource.capacity.dataUsedPercent)>=90||props.resource.capacity.metadataUsedPercent!=null&&Number(props.resource.capacity.metadataUsedPercent)>=90?'池空间紧张，暂停新增分配；已有卷与文件保留。':'')
const createIssue=computed(()=>issue.value||operationIssue(props.resource,'create-system-volume',props.canManage,props.blocked)||(budget.value===null?'新分配空间尚未核实，暂不能创建卷。':budget.value<=0n?'暂无可分配空间。':''))
</script>
<style scoped>
.storage-pool-capacity-page{font-size:12px;color:var(--storage-text)}
.storage-pool-capacity-identity{margin:0 0 20px}.storage-pool-capacity-identity small{display:block;color:var(--storage-muted);font-size:11px}.storage-pool-capacity-identity h2{font-size:20px;margin:3px 0 0}
.storage-pool-capacity-summary{display:grid;grid-template-columns:1fr 1fr;gap:14px;padding:18px;border:1px solid var(--storage-line);border-radius:8px;background:var(--storage-soft)}
.storage-pool-capacity-summary>div span,.storage-pool-capacity-summary>div strong{display:block}.storage-pool-capacity-summary>div span{color:var(--storage-muted);font-size:11px}.storage-pool-capacity-summary>div strong{font-size:18px;margin-top:8px}.storage-pool-capacity-summary progress{grid-column:1/-1;width:100%;height:5px;accent-color:var(--storage-accent);margin:8px 0 0}.storage-pool-capacity-summary p{grid-column:1/-1;display:flex;justify-content:space-between;gap:12px;margin:0;color:var(--storage-muted);font-size:10px}
.storage-pool-capacity-conclusion{margin:20px 0}.storage-pool-capacity-conclusion strong{font-size:12px}.storage-pool-capacity-conclusion p{color:var(--storage-muted);line-height:1.6;margin:6px 0 0}.storage-pool-capacity-issue{margin:20px 0;padding:12px;border:1px solid var(--storage-warning,#d7a05e);border-radius:6px;line-height:1.6}
.storage-pool-capacity-action{display:block;box-sizing:border-box;width:100%;margin:20px 0 26px;padding:12px;text-align:center;border:0;border-radius:6px;background:var(--storage-accent);color:white;text-decoration:none;font:inherit;cursor:pointer}.storage-pool-capacity-action:disabled{opacity:.55;cursor:not-allowed}
.storage-pool-capacity-more{border-bottom:1px solid var(--storage-line);margin-top:12px}.storage-pool-capacity-more summary{list-style:none;cursor:pointer;padding:16px 0}.storage-pool-capacity-more summary::-webkit-details-marker{display:none}.storage-pool-capacity-more summary:after{content:'›';float:right;color:var(--storage-muted)}.storage-pool-capacity-more[open] summary:after{transform:rotate(90deg)}.storage-pool-capacity-more>div{padding:0 0 12px}.storage-pool-capacity-more section{margin-bottom:16px}.storage-pool-capacity-more section p{color:var(--storage-muted);line-height:1.6;margin:5px 0}.storage-pool-capacity-more section small{margin-left:8px;color:var(--storage-muted)}
.storage-pool-capacity-link{width:100%;display:flex;justify-content:space-between;align-items:center;border:0;border-bottom:1px solid var(--storage-line);background:none;padding:16px 0;text-align:left;color:inherit;font:inherit;cursor:pointer}.storage-pool-capacity-link span{color:var(--storage-muted)}
</style>
