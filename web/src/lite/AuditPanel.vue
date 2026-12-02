<template>
 <section aria-labelledby="audit-title"><h2 id="audit-title">{{english?'Audit and notifications':'审计与通知'}}</h2>
 <p>{{english?'Default LAN. Notifications include anonymous device IDs and exclude reasons or DNS content.':'默认局域网。通知使用匿名设备标识，不发送原因或 DNS 内容。'}}</p>
 <p>{{snapshot?.webhook?.enabled?(english?'Notifications enabled':'通知已启用'):(english?'Notifications disabled':'通知已关闭')}}</p>
 <form v-if="allowed.has('audit.webhook.configure')" @submit.prevent="save" @input="dirty=true" @change="dirty=true">
  <label><input v-model="enabled" type="checkbox" :disabled="busy"/>{{english?'Enable notifications':'启用通知'}}</label>
  <template v-if="enabled"><label>{{english?'Webhook URL (enter again to replace)':'Webhook 地址（更换时重新输入）'}}<input v-model="url" type="url" maxlength="2048" required autocomplete="off" :disabled="busy" :placeholder="snapshot?.webhook?.url==='configured'?'已配置，地址已隐藏':'https://example.com/hook'"/></label>
  <label v-for="event in webhookEvents" :key="event"><input v-model="selected" type="checkbox" :value="event" :disabled="busy"/>{{event}}</label></template>
  <button type="submit" :disabled="busy||enabled&&(!url||!selected.length)">{{busy?(english?'Saving…':'保存中…'):(english?'Save notification settings':'保存通知设置')}}</button>
 </form>
 <p v-if="message" role="status">{{message}}</p>
 <h3>{{english?'Recent audit events':'最近审计记录'}}</h3><p v-if="!events.length">{{english?'No events.':'暂无记录。'}}</p>
 <ul><li v-for="event in events" :key="event.id"><time>{{event.at}}</time> {{event.resource}} / {{event.action}} / {{event.state}} {{event.deviceId}}</li></ul>
 </section>
</template>
<script setup lang="ts">
import {computed,onUnmounted,ref,watch} from 'vue'
import type {Operation} from '../backend/capabilities'
import {AuditClient,webhookEvents} from './auditClient'
const props=defineProps<{snapshot?:Record<string,any>,allowed:ReadonlySet<Operation>}>()
const emit=defineEmits<{(e:'reload'):void}>()
const dirty=ref(false)
const english=window.vue_lang==='en',busy=ref(false),enabled=ref(false),url=ref(''),selected=ref<string[]>([]),message=ref('')
let active=true
const client=new AuditClient(()=>props.allowed)
const events=computed(()=>Array.isArray(props.snapshot?.events)?props.snapshot!.events.slice(0,20):[])
// Refreshes must not overwrite a form being edited; capability loss removes it.
watch(()=>props.snapshot?.webhook,value=>{if(!busy.value&&!dirty.value){enabled.value=Boolean(value?.enabled);selected.value=Array.isArray(value?.events)?value.events.filter((e:string)=>webhookEvents.includes(e as any)):[]}},{immediate:true})
function clear(){dirty.value=false;url.value='';message.value='';client.pause()}
watch(()=>props.allowed.has('audit.webhook.configure'),supported=>{if(!supported)clear()})
function visibility(){if(document.hidden)clear()}
document.addEventListener('visibilitychange',visibility)
async function save(){
 busy.value=true;message.value=''
 try{await client.configure(enabled.value,url.value,selected.value);if(active&&!document.hidden){dirty.value=false;message.value=english?'Settings saved; delivery is processed separately.':'设置已保存；通知投递单独处理。';emit('reload')}}
 catch(error){if(active&&!document.hidden)message.value=error instanceof Error&&error.message==='uncertain'?(english?'Result unknown. Refresh before another change.':'结果不确定，请刷新确认后再修改。'):(english?'Save failed.':'保存失败。')}
 finally{url.value='';busy.value=false}
}
onUnmounted(()=>{active=false;clear();document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
section{margin-top:20px}form{display:grid;gap:12px}label{display:block}input[type=url]{display:block;width:100%;box-sizing:border-box;padding:8px}li{padding:8px;overflow-wrap:anywhere}button{min-height:44px}
</style>
