<template>
  <aside class="storage-notice" role="status"><p>{{ $gettext('正在确认上次提交是否已接收。关闭页面不会取消后台任务；再次核对会沿用同一提交标识。') }}</p><p v-if="error">{{ error }}</p><button :disabled="loading" @click="check">{{ $gettext('查询原任务') }}</button> <button v-if="!queryOnly" :disabled="loading" @click="cancelUnaccepted">{{ $gettext('撤销尚未接收的提交') }}</button><p v-if="!queryOnly">{{ $gettext('若后台已经接收，将转到原任务；已接收的磁盘操作不会被撤销。') }}</p></aside>
</template>
<script setup lang="ts">
import {ref,onMounted,onBeforeUnmount} from 'vue'
import {useGettext} from '/@/plugins/i18n'
const props=defineProps<{submissionKey:string;queryOnly?:boolean}>(),emit=defineEmits<{found:[id:string];cancelled:[]}>(),{$gettext}=useGettext()
const loading=ref(false),error=ref('');let disposed=false,timer:ReturnType<typeof setTimeout>|undefined,controller:AbortController|undefined
function errorMessage(e:unknown,fallback:string){return e instanceof Error?/^(Failed to fetch|NetworkError|Load failed)/.test(e.message)?$gettext('暂时无法查询，请恢复连接后核对原任务。'):e.message:fallback}
async function check(){if(loading.value||disposed)return;loading.value=true;controller=new AbortController()
  try{const response=await fetch('/cgi-bin/luci/istore/storage/v1/task-by-key/?key='+encodeURIComponent(props.submissionKey),{credentials:'same-origin',signal:controller.signal});const body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.error||$gettext('暂时无法查询原任务'))
    if(!disposed&&body.result?.state==='found'&&typeof body.result.task?.id==='string'&&/^[a-f0-9]{64}$/.test(body.result.task.id)){if(body.result.task.plan?.request?.action==='cancelled-submission')emit('cancelled');else emit('found',body.result.task.id);return}
    if(!disposed)error.value=$gettext('尚未查到已接收记录；不会自动提交或重新执行。')
  }catch(e){if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))error.value=errorMessage(e,$gettext('查询中断'))}
  finally{if(!disposed){loading.value=false;clearTimeout(timer);timer=setTimeout(()=>{if(!document.hidden)void check();else schedule()},3000)}}
}
async function cancelUnaccepted(){
 if(loading.value||disposed)return;loading.value=true;controller=new AbortController()
 try{const response=await fetch('/cgi-bin/luci/istore/storage/v1/submission/cancel/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({key:props.submissionKey}),signal:controller.signal});const body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.error||$gettext('尚未确认撤销结果，请继续查询原任务'))
  const task=body.result;if(!task||typeof task.id!=='string'||!/^[a-f0-9]{64}$/.test(task.id))throw new Error($gettext('撤销响应不完整，请继续查询原任务'))
  if(!disposed){if(task.plan?.request?.action==='cancelled-submission')emit('cancelled');else emit('found',task.id)}
 }catch(e){if(!disposed&&!(e instanceof Error&&e.name==='AbortError'))error.value=errorMessage(e,$gettext('撤销结果待确认'))}
 finally{if(!disposed){loading.value=false;schedule()}}
}
function schedule(){clearTimeout(timer);if(!disposed)timer=setTimeout(()=>{if(!document.hidden)void check();else schedule()},3000)}
function visible(){if(!document.hidden)void check()}
onMounted(()=>{document.addEventListener('visibilitychange',visible);void check()})
onBeforeUnmount(()=>{disposed=true;clearTimeout(timer);controller?.abort();document.removeEventListener('visibilitychange',visible)})
defineExpose({check})
</script>
