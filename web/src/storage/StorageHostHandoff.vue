<template>
 <section data-storage-host :aria-busy="statusBusy">
  <span class="host-tag">{{ $gettext('LightHost 存储') }}</span>
  <p>{{ $gettext('管理程序的数据位置与主机磁盘统一在 LightHost 内设置。已有 EXT4 目录可以直接使用，无需单独创建管理卷。') }}</p>
  <p v-if="preferred" class="host-muted">{{ $gettext('待核对资源') }}：{{ preferred.name }}<template v-if="preferred.mounts.length"> · {{ preferred.mounts.join('、') }}</template>。{{ $gettext('保留现有卷与引用，不自动迁移或释放。') }}</p>
  <p v-if="error" class="storage-notice" role="alert">{{ error }}</p>
  <p v-if="statusMessage" class="storage-notice" role="status">{{ statusMessage }}</p>
  <dl v-if="status"><dt>{{ $gettext('存储位置') }}</dt><dd>{{ status.state?.management.path||$gettext('尚未设置或核实') }}</dd><template v-if="status.state"><dt>{{ $gettext('文件系统 UUID') }}</dt><dd>{{ status.state.management.uuid }}</dd></template><dt>{{ $gettext('主机磁盘') }}</dt><dd>{{ status.state?.pool?$gettext('由 LightHost / Incus 独立管理'):$gettext('由 LightHost 核对，尚未准备或接入待核实') }}</dd></dl>
  <details v-if="status?.state" class="host-secondary"><summary>{{ $gettext('归属与原交接记录') }}</summary><dl><dt>{{ $gettext('交接阶段') }}</dt><dd>{{ status.state.phase }}</dd><dt>{{ $gettext('原挂载位置') }}</dt><dd>{{ status.state.management.mountPoint }}</dd><template v-if="status.state.pool"><dt>{{ $gettext('Incus 专属主机池') }}</dt><dd>{{ status.state.pool.name }} · {{ status.state.pool.vgUUID }}</dd></template></dl><p>{{ $gettext('已有位置和主机不在此处迁移，不重建或清空原存储。') }}</p><router-link :to="{path:'/storage',query:{tab:'jobs'}}">{{ $gettext('查看存储任务记录') }}</router-link></details>
  <details v-if="status?.reason" class="host-secondary"><summary>{{ $gettext('诊断详情') }}</summary><p>{{ status.reason }}</p></details>
  <section v-if="reserved.length" class="host-secondary" aria-label="预留的 LightHost 主机分区"><h3>预留的主机分区</h3><p>这些分区尚未格式化，也未归属 Incus。管理目录接收并核实就绪后，可单独检查来源并创建主机池。</p><label>选择分区<select v-model="candidateId" :disabled="attachBusy||!!pending||!!taskId"><option v-for="item in reserved" :key="item.id" :value="item.id">{{item.currentPath}} · {{capacityLabel(item.capacity.blockBytes)}}</option></select></label><p v-if="!canAttach" class="host-muted">{{status?.state?.pool?'已有主机池；后续池维护请进入 LightHost。':status?.reason||'请先完成可信 EXT4 管理目录接收并刷新状态。'}}</p><button :disabled="!canAttach||attachBusy||!candidateId" @click="checkPool">{{attachBusy?'正在核对…':'检查接入方案'}}</button><div v-if="poolPreview" class="host-secondary"><p><strong>将由 Incus 在 {{candidate?.currentPath}} 创建独立 LVM thin 池。</strong> 预留分区保持独立；原有管理目录和其他分区不迁移。</p><ol><li v-for="step in poolPreview.steps" :key="step">{{step}}</li></ol><label>输入 {{poolPreview.confirmation}} 确认来源<input v-model="typed" :disabled="attachBusy" /></label><label><input v-model="acknowledged" type="checkbox" :disabled="attachBusy" />我已核对来源与现有数据；确认将此空白分区交给 Incus。</label><button :disabled="attachBusy||typed!==poolPreview.confirmation||!acknowledged||!canAttach" @click="submitPool">确认接入 LightHost</button></div></section>
  <StoragePendingSubmission v-if="pending" :key="pending" :submission-key="pending" query-only @found="found" @cancelled="clearPending" />
  <p v-if="receiptInvalid" class="storage-notice" role="alert">原提交回执无法核实，保留原记录；请在所属模块核对，不重新提交。</p>
 <p v-if="taskId" class="storage-notice">{{ $gettext('原交接任务已接收，关闭页面不会取消。') }} <router-link :to="{path:'/storage',query:{tab:'jobs',task:taskId}}">{{ $gettext('查看原交接任务') }}</router-link></p>
  <div class="host-actions"><a v-if="status&&statusFresh" class="host-owner" :href="hostSettingsURL(status.ownerURL,props.preferredResourceId)" target="_blank" rel="noopener" @click="ownerVisited=true">{{ $gettext('进入 LightHost 管理主机和存储') }}</a><button :disabled="statusBusy" @click="returned">{{ ownerVisited?$gettext('已返回，刷新归属与就绪'):$gettext('重新读取 LightHost 状态') }}</button></div>
  <p class="host-muted">{{ $gettext('由 LightHost 核对实际目录、运行时及当前引用；进入页面不代表接收或运行已经就绪。通用页面不修改 Incus 内部卷。') }}</p>
 </section>
</template>
<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref,watch} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import {useStorageQuery} from './useStorageQuery'
import {applyHost,planHost,readHostStatus,type HostPreview,type HostStatus} from './hostClient'
import {capacityLabel} from './types'
import {storageRandomID} from './randomID'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import {acceptHostReceipt,clearHostPending,hostAcceptedStore,hostPendingStore,hostSettingsURL,readHostReceipt} from './hostReceipt'
const props=defineProps<{preferredResourceId?:string;canManage:boolean;blocked:boolean}>(),{$gettext}=useGettext(),query=useStorageQuery()
const status=ref<HostStatus|null>(null),statusBusy=ref(false),statusFresh=ref(false),error=ref(''),ownerVisited=ref(false),taskId=ref('')
const preferred=computed(()=>query.state.snapshot?.resources.find(r=>r.id===props.preferredResourceId))
const reserved=computed(()=>query.state.snapshot?.resources.filter(r=>r.kind==='partition'&&r.details?.partitionName==='LightHost reserved'&&!r.filesystem&&!r.details?.pvUUID&&r.details?.holdersState==='fresh'&&!r.mounts.length&&!r.consumers.length&&!r.protected&&r.readState==='fresh'&&!r.readOnly&&r.owner!=='incus')||[])
const candidateId=ref(props.preferredResourceId||''),candidate=computed(()=>reserved.value.find(r=>r.id===candidateId.value))
const poolPreview=ref<HostPreview>(),typed=ref(''),acknowledged=ref(false),attachBusy=ref(false)
const initialReceipt=readHostReceipt(localStorage,sessionStorage),pending=ref(initialReceipt.pending),receiptInvalid=ref(initialReceipt.invalid)
taskId.value=initialReceipt.taskId
watch(reserved,items=>{if(!items.some(item=>item.id===candidateId.value))candidateId.value=items[0]?.id||''},{immediate:true})
watch(candidateId,()=>{poolPreview.value=undefined;typed.value='';acknowledged.value=false})
watch(()=>query.state.snapshot?.usageRevision,()=>{poolPreview.value=undefined})
const canAttach=computed(()=>props.canManage&&!props.blocked&&query.state.readState==='fresh'&&statusFresh.value&&!!status.value?.ready&&!!status.value?.canPlan&&status.value?.state?.phase==='active'&&!status.value.state.pool&&!pending.value&&!taskId.value)
let statusController:AbortController|undefined,disposed=false,generation=0
function syncReceipt(){const value=readHostReceipt(localStorage,sessionStorage);pending.value=value.pending;receiptInvalid.value=value.invalid;taskId.value=value.taskId}
function receiptChanged(event:StorageEvent){if([hostPendingStore,hostAcceptedStore,null].includes(event.key)){syncReceipt();void refresh()}}
const statusMessage=computed(()=>{
 if(!statusFresh.value)return statusBusy.value?$gettext('正在读取 LightHost 状态…'):$gettext('状态尚未核实，保留原记录，请重新读取。')
 if(query.state.readState!=='fresh')return $gettext('库存尚未核实，保留原卷和引用；当前挂载与就绪需要重新读取。')
 if(status.value?.reason.startsWith('LIGHTHOST_RUNTIME_NOT_INSTALLED'))return $gettext('尚未检出兼容的 LightHost 配套运行时。请在 LightHost 核实安装与设置，保留现有目录和数据。')
 if(status.value?.ready)return $gettext('已由所有者核实就绪。更换已有位置仍需 LightHost 的专门迁移流程。')
 if(status.value?.state&&!status.value.canPlan)return $gettext('原配置或归属尚未核实，保留原交接、目录和主机池；请在 LightHost 核对，不覆盖或重新初始化。')
 if(status.value?.state&&status.value.state.phase!=='active')return $gettext('原交接尚未完成，请先核对原任务和所属模块；保留原位置，不另起交接。')
 return $gettext('接收或运行就绪尚未核实，请在 LightHost 查看当前事实。')
})
async function refresh(){if(statusBusy.value||disposed)return;statusBusy.value=true;statusFresh.value=false;error.value='';const current=++generation;statusController?.abort();statusController=new AbortController();try{const value=await readHostStatus(statusController.signal);if(!disposed&&current===generation){status.value=value;statusFresh.value=true}}catch(e){if(!disposed&&current===generation&&!(e instanceof Error&&e.name==='AbortError'))error.value=e instanceof Error?e.message:'LightHost 状态读取失败'}finally{if(!disposed&&current===generation)statusBusy.value=false}}
async function checkPool(){if(!canAttach.value||!candidate.value||attachBusy.value)return;attachBusy.value=true;poolPreview.value=undefined;typed.value='';acknowledged.value=false;error.value='';try{poolPreview.value=await planHost({kind:'create-pool',resourceId:candidate.value.id})}catch(e){error.value=e instanceof Error?e.message:'接入预检未完成'}finally{attachBusy.value=false}}
async function submitPool(){if(!canAttach.value||!poolPreview.value||!candidate.value||typed.value!==poolPreview.value.confirmation||!acknowledged.value||attachBusy.value)return;attachBusy.value=true;error.value='';const key=storageRandomID();try{localStorage.setItem(hostPendingStore,key);pending.value=key;const id=await applyHost(poolPreview.value,key,typed.value,true);acceptHostReceipt(localStorage,sessionStorage,key,id);syncReceipt();poolPreview.value=undefined;void query.refresh(true);void refresh()}catch(e){error.value=e instanceof Error?e.message:'接入提交结果未确认，请查询原任务'}finally{attachBusy.value=false}}
function returned(){ownerVisited.value=false;void query.refresh(true);void refresh()}
function clearPending(){try{clearHostPending(localStorage,sessionStorage,pending.value);syncReceipt()}catch{receiptInvalid.value=true}}
function found(id:string){try{acceptHostReceipt(localStorage,sessionStorage,pending.value,id);syncReceipt();error.value='';void refresh()}catch(e){receiptInvalid.value=true;error.value=e instanceof Error?e.message:'原提交回执待核实'}}
onMounted(()=>{window.addEventListener('storage',receiptChanged);void refresh()});onBeforeUnmount(()=>{disposed=true;statusController?.abort();window.removeEventListener('storage',receiptChanged)})
</script>
<style scoped>
[data-storage-host]{min-width:0;max-width:100%;overflow-wrap:anywhere}
.host-tag,.host-muted,dt{color:var(--qs-card-muted,#64748b)}
.host-tag{font-size:13px}
p{line-height:1.7}
dl{display:grid;grid-template-columns:minmax(85px,120px) minmax(0,1fr);gap:10px;margin:16px 0}
dd{margin:0;min-width:0;overflow-wrap:anywhere}
.host-secondary{margin:16px 0;padding:12px;border:1px solid var(--qs-card-line,#dce2ea);border-radius:10px}
summary{cursor:pointer;min-height:24px;line-height:24px}
:deep(button),.host-owner{box-sizing:border-box;min-height:44px;padding:10px 14px;border-radius:8px;font:inherit;line-height:24px;white-space:normal}
:deep(button:disabled){cursor:not-allowed;opacity:.55}
.host-actions{display:flex;flex-wrap:wrap;gap:10px;margin:18px 0}
.host-actions>*{flex:1;min-width:0;text-align:center}
.host-owner{display:flex;align-items:center;justify-content:center;text-decoration:none;background:var(--qs-accent,#3567e9);color:#fff!important}
:focus-visible{outline:2px solid var(--qs-accent,#2563eb);outline-offset:3px}
</style>
