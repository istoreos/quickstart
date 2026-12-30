<template>
  <aside :class="operationLabel?'storage-pending-raid':'storage-notice'" role="status">
    <template v-if="operationLabel"><strong>{{ operationLabel }}{{ targetLabel?' · '+targetLabel:'' }}</strong><p>{{ error?'任务查询暂不可用，请恢复连接后重试。':notFound?'暂未找到这次操作的任务记录。可以结束待确认提交，再读取当前阵列状态。':'正在核对操作结果；页面不会重复执行。' }}</p><p v-if="!queryOnly&&notFound&&!error" class="storage-pending-detail">服务器会原子核对：若已接收则打开原任务；若未接收，仅停止这个提交标识。</p></template>
    <template v-else><p>{{ notFound?$gettext('服务器尚无这次提交的任务记录。可解除这条待确认提交，再重新核对操作；页面不会自动重新执行。'):$gettext('正在确认上次提交是否已接收。关闭页面不会取消后台任务；再次核对会沿用同一提交标识。') }}</p><p v-if="!queryOnly">{{ $gettext('服务器会再次核对：若已接收，将打开原任务；若未接收，只撤销这次提交标识，不删除已有磁盘或 RAID。') }}</p></template>
    <p v-if="error">{{ error }}</p><button :disabled="loading" @click="check">{{ $gettext(notFound?'重新查询':'查询原任务') }}</button> <button v-if="!queryOnly&&(!operationLabel||notFound&&!error)" :disabled="loading" @click="cancelUnaccepted">{{ operationLabel?$gettext('结束待确认提交并刷新'):notFound?$gettext('解除未接收提交并继续'):$gettext('撤销尚未接收的提交') }}</button>
  </aside>
</template>
<script setup lang="ts">
import {ref,onMounted,onBeforeUnmount} from 'vue'
import {useGettext} from '/@/plugins/i18n'
type PendingTask={id:string;state?:string;plan?:{request?:{action?:string}}}
const props=defineProps<{submissionKey:string;queryOnly?:boolean;operationLabel?:string;targetLabel?:string;detailed?:boolean}>(),emit=defineEmits<{found:[id:string];foundDetails:[task:PendingTask];cancelled:[]}>(),{$gettext}=useGettext()
const loading=ref(false),error=ref(''),notFound=ref(false);let disposed=false,timer:ReturnType<typeof setTimeout>|undefined,controller:AbortController|undefined
function errorMessage(e:unknown,fallback:string){return e instanceof Error?/^(Failed to fetch|NetworkError|Load failed)/.test(e.message)?$gettext('暂时无法查询，请恢复连接后核对原任务。'):e.message:fallback}
function deliver(task:PendingTask){if(task.plan?.request?.action==='cancelled-submission')emit('cancelled');else if(props.detailed)emit('foundDetails',task);else emit('found',task.id)}
async function check(){if(loading.value||disposed)return;loading.value=true;controller=new AbortController()
  try{const response=await fetch('/cgi-bin/luci/istore/storage/v1/task-by-key/?key='+encodeURIComponent(props.submissionKey),{credentials:'same-origin',signal:controller.signal});const body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.error||$gettext('暂时无法查询原任务'))
    if(!disposed&&body.result?.state==='found'&&typeof body.result.task?.id==='string'&&/^[a-f0-9]{64}$/.test(body.result.task.id)){notFound.value=false;deliver(body.result.task);return}
    if(!disposed){notFound.value=true;error.value=''}
 }catch(e){if(!disposed&&!(e instanceof Error&&e.name==='AbortError')){notFound.value=false;error.value=errorMessage(e,$gettext('查询中断'))}}
  finally{if(!disposed){loading.value=false;clearTimeout(timer);timer=setTimeout(()=>{if(!document.hidden)void check();else schedule()},3000)}}
}
async function cancelUnaccepted(){
 if(loading.value||disposed)return;loading.value=true;controller=new AbortController()
 try{const response=await fetch('/cgi-bin/luci/istore/storage/v1/submission/cancel/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({key:props.submissionKey}),signal:controller.signal});const body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.error||$gettext('尚未确认撤销结果，请继续查询原任务'))
  const task=body.result;if(!task||typeof task.id!=='string'||!/^[a-f0-9]{64}$/.test(task.id))throw new Error($gettext('撤销响应不完整，请继续查询原任务'))
  if(!disposed)deliver(task)
 }catch(e){if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))error.value=errorMessage(e,$gettext('撤销结果待确认'))}
 finally{if(!disposed){loading.value=false;schedule()}}
}
function schedule(){clearTimeout(timer);if(!disposed)timer=setTimeout(()=>{if(!document.hidden)void check();else schedule()},3000)}
function visible(){if(!document.hidden)void check()}
onMounted(()=>{document.addEventListener('visibilitychange',visible);void check()})
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer);controller?.abort();document.removeEventListener('visibilitychange',visible)})
defineExpose({check})
</script>
<style scoped>
.storage-pending-raid{border:1px solid var(--qs-card-line,#dce2ea);border-radius:10px;background:var(--qs-card-soft,#f5f7fb);padding:14px 18px;margin:16px 0}.storage-pending-raid strong{display:block}.storage-pending-raid p{margin:6px 0 12px}.storage-pending-raid .storage-pending-detail{font-size:12px;color:var(--qs-card-muted,#738095)}
</style>
