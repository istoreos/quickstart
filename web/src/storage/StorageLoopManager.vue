<template>
 <section class="storage-loop-manager" aria-labelledby="storage-loop-title">
  <header class="storage-section-head"><div><h2 id="storage-loop-title">文件虚拟磁盘 <small>Loop</small></h2><p class="storage-subtle">把存储上的 raw 镜像关联为磁盘。用途与格式化在关联完成后单独规划。</p></div><button :disabled="loading" @click="load">更新清单</button></header>
  <p v-if="error" class="storage-notice" role="alert">{{ error }}；已有记录保留显示。</p>
  <StoragePendingSubmission v-if="pending" :submission-key="pending" @found="found" @cancelled="cancelPending"/>
  <p v-if="pending&&formError" class="storage-notice" role="alert">{{ formError }}</p>
  <p v-if="blocked&&!error" class="storage-notice">{{ blocked }}</p>
  <div class="storage-inline-actions"><button :disabled="!!blocked||!!pending" @click="begin('create')">新建空白镜像</button><button :disabled="!!blocked||!!pending" @click="begin('import')">关联已有镜像</button></div>
  <p v-if="loading&&!status" role="status">正在读取虚拟磁盘记录…</p><p v-else-if="!status?.items.length">还没有由本页面管理的镜像。</p>
  <article v-for="item in status?.items" :key="item.image.id" class="storage-loop-row">
   <div class="storage-daily-row"><div class="storage-row-main"><strong>{{ item.image.name }}</strong><p>{{ item.image.purpose==='test'?'测试用途':'数据用途' }} · {{ stateName(item.state) }} · {{ capacityLabel(item.image.bytes) }}</p><p v-if="item.consumers.length">{{ item.consumers.join('；') }}</p><p v-if="item.reason" class="storage-warn">{{ item.reason }}</p></div><button :disabled="!!pending" @click="manage(item)">管理</button></div>
  </article>
  <details class="storage-secondary-group"><summary>原有与外部映射（{{ external.length }}）</summary><p>这些映射的创建来源尚未由本页面核实，沿用原管理者；不会自动接管、解除或删除。</p><button v-for="r in external.slice(0,externalLimit)" :key="r.id" class="storage-partition-row" @click="$emit('select',r,$event)"><span>{{ r.details?.imageName||r.name }}</span><code>{{ r.currentPath }}</code><span>{{ capacityLabel(r.capacity.blockBytes) }}</span></button><button v-if="external.length>externalLimit" @click="externalLimit+=10">显示更多外部映射</button></details>
  <StorageDrawer :open="!!mode" :title="drawerTitle" @close="close" @modal="$emit('modal',$event)">
   <p v-if="working" role="status">正在核对或提交…</p><p v-if="formError" role="alert" class="storage-notice">{{ formError }}</p>
   <template v-if="mode==='manage'&&selected">
    <p>{{ stateName(selected.state) }} · {{ selected.image.readOnly?'只读':'可写' }} · {{ selected.image.autoAttach?'开机重新关联':'不自动关联' }}</p>
    <dl class="storage-definition-list"><dt>镜像容量</dt><dd>{{ capacityLabel(selected.image.bytes) }}</dd><dt>实际占用</dt><dd>{{ capacityLabel(selected.allocatedBytes) }}</dd><dt>镜像文件</dt><dd><code>{{ selected.image.path }}</code></dd><dt>设备关联</dt><dd>{{ selected.devices.join('、')||'当前未关联' }}</dd><dt>文件来源</dt><dd>{{ selected.image.created?'本产品新建':'外部导入，删除文件需自行管理' }}</dd></dl>
    <p v-if="selected.consumers.length" class="storage-notice">正在使用：{{ selected.consumers.join('；') }}。请先到使用者所属页面停用并卸载。</p>
    <p v-if="selected.reason" class="storage-notice">{{ selected.reason }}</p><a href="/cgi-bin/luci/admin/system/mounts">系统挂载设置</a>
    <fieldset class="storage-loop-fields" v-if="!selected.devices.length" :disabled="working||!!blocked"><label><input v-model="readOnly" type="checkbox">只读关联</label><label><input v-model="autoAttach" type="checkbox">开机重新关联</label></fieldset>
    <div v-for="action in ['attach','detach','forget','delete']" :key="action" class="storage-loop-action"><button :disabled="working||!!blocked||!!selected.allowed[action]" @click="review({action,id:selected.image.id,readOnly,autoAttach})">{{ actionName(action) }}</button><p class="storage-subtle">{{ selected.allowed[action]||actionHelp(action) }}</p></div>
   </template>
   <form v-else-if="mode==='create'||mode==='import'" @submit.prevent="prepareNew">
    <fieldset class="storage-loop-fields" :disabled="working||!!blocked"><label>名称<input v-model.trim="name" maxlength="80" required placeholder="例如：测试磁盘 1"></label>
     <label>承载存储<select v-model="carrierId" required aria-label="承载存储"><option value="">请选择已挂载的普通 EXT4 存储</option><option v-for="r in carriers" :key="r.id" :value="r.id">{{ dailyTitle(r,resources) }} · {{ r.mounts[0] }} · 可用 {{ capacityLabel(r.capacity.availableBytes) }}</option></select></label>
     <p class="storage-subtle">镜像保存在该存储的独立目录；不会使用系统 overlay 作为替代。</p>
     <label v-if="mode==='create'">容量（MiB）<input v-model="sizeMiB" type="number" min="32" max="65536" step="1" required></label><label v-else>已有 raw 镜像完整路径<input v-model.trim="path" required placeholder="/mnt/存储/独立目录/disk.img"></label>
     <details><summary>高级：用途、分配与启动</summary><label>用途<select v-model="purpose" aria-label="用途"><option value="test">测试用途（允许稀疏分配）</option><option value="data">数据用途（预留全部空间）</option></select></label><label v-if="mode==='create'">空间分配<select v-model="allocation" aria-label="空间分配"><option value="reserved">预留全部空间</option><option v-if="purpose==='test'" value="sparse">稀疏文件（仅测试）</option></select></label><label><input v-model="readOnly" type="checkbox">只读关联</label><label><input v-model="autoAttach" type="checkbox">开机重新关联</label><p class="storage-subtle">支持 32 MiB～64 GiB 完整 raw 镜像；数据用途创建时预留完整空间。开机恢复沿用已确认挂载配置，不会重放未完成任务。</p>
     </details><button type="submit">核对操作</button>
    </fieldset>
   </form>
   <template v-else-if="mode==='review'&&preview">
    <h3>{{ preview.image.name }}</h3><p>{{ preview.impact }}</p><dl class="storage-definition-list"><dt>文件</dt><dd><code>{{ preview.image.path }}</code></dd><dt>容量</dt><dd>{{ capacityLabel(preview.image.bytes) }}</dd><dt>用途</dt><dd>{{ preview.image.purpose==='test'?'测试':'数据' }} · {{ preview.image.readOnly?'只读':'可写' }}</dd><dt>启动</dt><dd>{{ preview.image.autoAttach?'按登记重新关联':'不自动关联' }}</dd></dl>
    <ol><li v-for="step in preview.steps" :key="step">{{ step }}</li></ol>
    <p v-if="invalidated" class="storage-notice">存储事实或权限已变化，请重新核对。</p>
    <fieldset class="storage-loop-fields" :disabled="working||!!blocked||invalidated"><label v-if="preview.confirmation">输入镜像名称以确认删除<input v-model="typed" :placeholder="preview.confirmation" autocomplete="off"></label><label><input v-model="ack" type="checkbox">已核对文件、用途和影响范围；失败时先查任务，不承诺自动回滚。</label><button :disabled="!ack||typed!==preview.confirmation" @click="submit">确认执行</button></fieldset>
    <button v-if="!working" @click="back">返回修改</button>
   </template>
  </StorageDrawer>
 </section>
</template>
<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref,watch} from 'vue'
import {capacityLabel,storageReviewKey,type StorageResource} from './types'
import {dailyTitle} from './daily'
import {applyLoop,loopPending,planLoop,readLoops,saveLoopPending,type LoopDraft,type LoopItem,type LoopPreview,type LoopStatus} from './loopClient'
import StorageDrawer from './StorageDrawer.vue'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import {useStorageQuery} from './useStorageQuery'
const props=defineProps<{resources:StorageResource[];canManage:boolean}>(),emit=defineEmits<{select:[r:StorageResource,event?:Event];task:[id:string];settled:[];modal:[open:boolean]}>(),query=useStorageQuery(false)
const externalLimit=ref(10)
const status=ref<LoopStatus>(),loading=ref(false),error=ref(''),pending=ref(loopPending()),mode=ref(''),previousMode=ref(''),selected=ref<LoopItem>(),working=ref(false),formError=ref(''),preview=ref<LoopPreview>(),invalidated=ref(false)
const name=ref(''),carrierId=ref(''),purpose=ref('test'),sizeMiB=ref('128'),allocation=ref('reserved'),path=ref(''),readOnly=ref(false),autoAttach=ref(false),typed=ref(''),ack=ref(false)
let disposed=false,loadController:AbortController|undefined,writeController:AbortController|undefined,expiry:ReturnType<typeof setTimeout>|undefined
const blocked=computed(()=>!props.canManage?'存储信息或操作权限尚未就绪，暂不可修改。':error.value||status.value?.error||status.value?.capabilities.manage||(!status.value?'尚未读取虚拟磁盘能力。':''))
const carriers=computed(()=>props.resources.filter(r=>r.kind==='filesystem'&&r.filesystem==='ext4'&&!r.protected&&!r.readOnly&&r.owner==='system'&&r.readState==='fresh'&&r.mounts.some(p=>p.startsWith('/mnt/'))))
const external=computed(()=>props.resources.filter(r=>r.kind==='disk'&&r.details?.blockType==='loop'&&!r.details?.imageID))
const drawerTitle=computed(()=>mode.value==='manage'?selected.value?.image.name||'管理虚拟磁盘':mode.value==='create'?'新建空白镜像':mode.value==='import'?'关联已有镜像':'核对虚拟磁盘操作')
const stateName=(state:string)=>({attached:'已关联',detached:'未关联','in-use':'使用中',unknown:'待核对'} as Record<string,string>)[state]||'待核对'
const actionName=(action:string)=>({attach:'重新关联',detach:'解除关联',forget:'移除管理记录',delete:'删除自建镜像文件'} as Record<string,string>)[action]||action
const actionHelp=(action:string)=>({attach:'仅恢复设备关联，不格式化。',detach:'保留文件与数据；关闭自动关联。',forget:'保留文件，不释放文件空间。',delete:'永久删除文件；仅本产品新建且无设备关联时可用。'} as Record<string,string>)[action]
async function load(){if(loading.value||disposed)return;loading.value=true;loadController=new AbortController();try{const value=await readLoops(loadController.signal);if(!disposed){status.value=value;error.value='';if(selected.value)selected.value=value.items.find(i=>i.image.id===selected.value?.image.id)||selected.value}}catch(e){if(!disposed)error.value=e instanceof Error?e.message:'读取失败'}finally{if(!disposed)loading.value=false}}
function begin(kind:string){if(blocked.value||pending.value)return;mode.value=kind;previousMode.value=kind;selected.value=undefined;name.value='';path.value='';carrierId.value='';purpose.value='test';sizeMiB.value='128';allocation.value='reserved';readOnly.value=false;autoAttach.value=false;formError.value=''}
function manage(item:LoopItem){selected.value=item;readOnly.value=item.image.readOnly;autoAttach.value=item.image.autoAttach;mode.value='manage';formError.value=''}
function close(){if(working.value)return;mode.value='';preview.value=undefined;clearTimeout(expiry)}
function back(){mode.value=previousMode.value;preview.value=undefined;clearTimeout(expiry)}
function prepareNew(){const carrier=carriers.value.find(r=>r.id===carrierId.value);if(!carrier)return;const amount=Number(sizeMiB.value);if(mode.value==='create'&&(!Number.isSafeInteger(amount)||amount<32||amount>65536)){formError.value='容量须为32～65536 MiB的整数';return};void review({action:mode.value,resourceId:carrier.id,mountPoint:carrier.mounts.find(p=>p.startsWith('/mnt/')),name:name.value,purpose:purpose.value,path:path.value,bytes:mode.value==='create'?String(amount*1048576):undefined,allocation:purpose.value==='data'?'reserved':allocation.value,readOnly:readOnly.value,autoAttach:autoAttach.value})}
async function review(draft:LoopDraft){if(working.value||blocked.value||pending.value)return;working.value=true;formError.value='';writeController=new AbortController();try{const value=await planLoop(draft,writeController.signal);if(disposed)return;previousMode.value=mode.value;preview.value=value;mode.value='review';typed.value='';ack.value=false;invalidated.value=false;clearTimeout(expiry);expiry=setTimeout(()=>{invalidated.value=true},Math.max(0,Date.parse(String(value.plan.expiresAt))-Date.now()))}catch(e){if(!disposed)formError.value=e instanceof Error?e.message:'核对失败'}finally{if(!disposed)working.value=false}}
async function submit(){if(working.value||blocked.value||invalidated.value||!preview.value||!ack.value||typed.value!==preview.value.confirmation||pending.value)return;working.value=true;formError.value='';const key=Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,'0')).join('');pending.value=key;saveLoopPending(key);writeController=new AbortController();try{const id=await applyLoop(preview.value,key,typed.value,ack.value,writeController.signal);if(!disposed)found(id)}catch(e){if(!disposed){formError.value=e instanceof Error?e.message:'提交结果待核对';mode.value='';preview.value=undefined}}finally{if(!disposed)working.value=false}}
function found(id:string){pending.value='';saveLoopPending('');mode.value='';preview.value=undefined;emit('settled');emit('task',id)}
function cancelPending(){pending.value='';saveLoopPending('');formError.value='';void load()}
watch(()=>[query.state.snapshot,query.state.error],()=>{if(!query.state.snapshot&&query.state.error){loadController?.abort();status.value=undefined;selected.value=undefined;preview.value=undefined;mode.value='';name.value='';path.value=''}})
watch(purpose,v=>{if(v==='data')allocation.value='reserved'})
watch(()=>storageReviewKey(query.state.snapshot),()=>{if(preview.value)invalidated.value=true})
watch(()=>props.canManage,v=>{if(!v&&preview.value)invalidated.value=true})
onMounted(()=>void load())
onBeforeUnmount(()=>{disposed=true;loadController?.abort();writeController?.abort();clearTimeout(expiry)})
</script>
