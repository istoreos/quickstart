<template>
  <details class="storage-capabilities"><summary>{{ $gettext('已保存配置与只读识别') }}</summary>
    <p>{{ $gettext('只读识别读取配置和当前 RAID 成员，不保存、不组装、不重启服务。扫描恢复需要另行核对后执行。') }}</p><button :disabled="loading" @click="refresh">{{ $gettext(loading?'识别中…':'只读识别阵列') }}</button>
    <p v-if="error" class="storage-notice" role="status">{{ error }}</p>
    <template v-if="view"><p>{{ $gettext('采样时间') }}：{{ view.sampledAt }}</p><h3>{{ $gettext('已保存配置') }}</h3><p v-if="view.configured.state!=='fresh'" class="storage-notice">{{ view.configured.error || $gettext('配置读取失败') }}</p><p v-for="array in view.configured.data" :key="array.uuid">{{ array.device }} · {{ array.uuid }} · {{ $gettext(view.active.state!=='fresh'?'激活状态尚未核实':view.active.data.some(a=>a.uuid===array.uuid)?'已激活':'当前未激活；保留已有配置') }}</p><p v-if="view.configured.state==='fresh'&&!view.configured.data.length">{{ $gettext('未发现保存的阵列配置。') }}</p>
      <h3>{{ $gettext('当前成员签名') }}</h3><p v-if="view.members.state!=='fresh'" class="storage-notice">{{ view.members.error || $gettext('成员读取失败') }}</p><p v-for="uuid in view.members.data" :key="uuid">{{ uuid }}</p><p v-if="view.members.state==='fresh'&&!view.members.data.length">{{ $gettext('未发现 RAID 成员签名。') }}</p><p v-if="view.active.state!=='fresh'" class="storage-notice">{{ view.active.error || $gettext('当前阵列读取失败') }}</p>
    </template>
  </details>
</template>
<script setup lang="ts">
import {ref,onMounted,onBeforeUnmount} from 'vue'
import {useGettext} from '/@/plugins/i18n'
const {$gettext}=useGettext()
interface ArrayInfo{device:string;uuid:string}
interface Source<T>{state:'fresh'|'failed';data:T[];error?:string}
interface Discovery{sampledAt:string;configured:Source<ArrayInfo>;active:Source<ArrayInfo>;members:Source<string>}
const loading=ref(false),error=ref(''),view=ref<Discovery>();let disposed=false,aborter:AbortController|undefined
function decode(raw:unknown):Discovery{
  const v=raw as Discovery
  const source=(s:Source<unknown>)=>s&&['fresh','failed'].includes(s.state)&&Array.isArray(s.data)&&s.data.length<=4096&&(s.error===undefined||typeof s.error==='string')
  const arrays=(items:ArrayInfo[])=>items.every(a=>a&&typeof a.device==='string'&&typeof a.uuid==='string')
  if(!v||typeof v.sampledAt!=='string'||!Number.isFinite(Date.parse(v.sampledAt))||!source(v.configured)||!source(v.active)||!source(v.members)||!arrays(v.configured.data)||!arrays(v.active.data)||v.members.data.some(u=>typeof u!=='string'))throw new Error($gettext('只读识别响应不完整，保留上次信息。'))
  return v
}
async function refresh(){if(loading.value||disposed)return;loading.value=true;aborter=new AbortController()
  try{const response=await fetch('/cgi-bin/luci/istore/storage/v1/raid/discovery/',{credentials:'same-origin',signal:aborter.signal}),body=await response.json();if(!response.ok||body.success!==0)throw new Error(body.detail||body.error||$gettext('只读识别失败，保留上次信息。'));const next=decode(body.result);if(!disposed){if(view.value){for(const key of ['configured','active','members'] as const){if(next[key].state==='failed')Object.assign(next[key],{data:view.value[key].data})}}view.value=next;error.value=''}}
  catch(e){if(!disposed)error.value=e instanceof Error?e.message:String(e)}
  finally{if(!disposed)loading.value=false}
}
onMounted(()=>void refresh());onBeforeUnmount(()=>{disposed=true;aborter?.abort()})
</script>
