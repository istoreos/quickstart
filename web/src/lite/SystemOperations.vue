<template>
<section>
 <h2>{{en?'System operations':'系统操作'}}</h2>
 <form @submit.prevent="submit">
  <label>{{en?'Operation':'操作'}}<select v-model="action" :disabled="busy"><option v-for="item in actions" :key="item" :value="item">{{labels[item]}}</option></select></label>
  <template v-if="action==='password'"><label>{{en?'New administrator password':'新管理员密码'}}<input v-model="password" type="password" autocomplete="new-password" maxlength="1024" required :disabled="busy"/></label><label>{{en?'Repeat password':'再次输入密码'}}<input v-model="repeat" type="password" autocomplete="new-password" maxlength="1024" required :disabled="busy"/></label></template>
  <template v-if="action==='modules'"><p>{{en?'One hidden module ID per line. Unknown IDs are preserved. This does not stop services.':'每行填写一个要隐藏的模块 ID，保留未知模块；此操作不停止服务。'}}</p><textarea v-model="modules" @input="modulesDirty=true" :disabled="busy||!snapshot" maxlength="4128" :aria-label="en?'Hidden modules':'隐藏模块'"/></template>
  <p v-if="action==='reboot'||action==='poweroff'">{{en?'This will disconnect this device. Do not automatically retry if the response is lost.':'此操作会断开设备连接。响应丢失时请先确认设备状态，不要重复提交。'}}</p>
  <label v-if="action!=='token'"><input v-model="confirmed" type="checkbox" :disabled="busy"/>{{en?'I confirm this operation.':'确认执行本次操作。'}}</label>
  <button :disabled="busy||!actions.includes(action)||action!=='token'&&!confirmed||action==='modules'&&!snapshot">{{busy?(en?'Submitting…':'正在提交…'):labels[action]}}</button>
 </form>
 <p v-if="message" :role="failed?'alert':'status'">{{message}}</p>
 <label v-if="token">{{en?'Current session token':'当前会话 Token'}}<input :value="token" type="password" readonly autocomplete="off" @blur="token=''"/></label>
</section>
</template>
<script setup lang="ts">
import {computed,ref,watch,onMounted,onUnmounted} from 'vue'
import type {Operation} from '../backend/capabilities'
import {SystemClient,systemOperations,type SystemAction} from './systemClient'
const props=defineProps<{allowed:ReadonlySet<Operation>,snapshot?:any}>(),emit=defineEmits<{(event:'reload'):void}>()
const en=window.vue_lang==='en',action=ref<SystemAction>('password'),password=ref(''),repeat=ref(''),modules=ref(''),confirmed=ref(false),busy=ref(false),message=ref(''),failed=ref(false),token=ref('')
const labels:Record<SystemAction,string>=en?{password:'Change administrator password',reboot:'Reboot',poweroff:'Shut down',modules:'Save hidden modules',token:'Read current session token'}:{password:'修改管理员密码',reboot:'重启',poweroff:'关机',modules:'保存模块显示设置',token:'读取当前会话 Token'}
const actions=computed(()=>(Object.keys(systemOperations) as SystemAction[]).filter(a=>props.allowed.has(systemOperations[a])))
let generation=0
const modulesDirty=ref(false)
const client=new SystemClient(()=>props.allowed)
function clear(){password.value='';repeat.value='';token.value='';confirmed.value=false}
watch(action,clear)
watch(actions,items=>{if(!items.includes(action.value)){generation++;client.pause();clear();if(items.length)action.value=items[0]}},{immediate:true})
watch(()=>props.snapshot,s=>{if(!busy.value&&!modulesDirty.value&&Array.isArray(s?.diableDisplay))modules.value=s.diableDisplay.slice(0,32).join('\n')},{immediate:true})
async function submit(){
 if(busy.value||!actions.value.includes(action.value)||action.value!=='token'&&!confirmed.value)return
 let body:unknown={}
 if(action.value==='password'){
  if(!password.value||password.value!==repeat.value||/[\u0000\r\n]/.test(password.value)||new TextEncoder().encode(password.value).length>1024){message.value=en?'Passwords must match and contain 1–1024 bytes without line breaks.':'密码需一致，长度为 1–1024 字节且不含换行。';failed.value=true;return}
  body={password:password.value}
 }
 if(action.value==='modules'){
  if(!props.snapshot)return
  const disabled=modules.value?modules.value.split('\n'):[]
  if(disabled.length>32||disabled.some(s=>new TextEncoder().encode(s).length>128||/[\u0000\r]/.test(s))){message.value=en?'Invalid module list.':'模块列表无效。';failed.value=true;return}
  body={diableDisplay:disabled}
 }
 busy.value=true;message.value='';failed.value=false
 const selected=action.value,epoch=generation;clear()
 try{const value=await client.run(selected,body);if(epoch===generation&&!document.hidden){if(selected==='token')token.value=value.result?.token||'';if(selected==='modules')modulesDirty.value=false;message.value=selected==='reboot'||selected==='poweroff'?(en?'System command accepted; wait for the device.':'系统命令已接受，请等待设备状态变化。'):(en?'Completed.':'操作完成。');emit('reload')}}
 catch(error){if(epoch===generation&&!document.hidden){failed.value=true;message.value=error instanceof Error&&error.message==='uncertain'?(en?'The result is unknown. Check device state before submitting again.':'结果尚无法确认，请先检查设备状态，再决定是否重新操作。'):en?'Operation failed or permission expired.':'操作失败或登录权限已失效。'}}
 finally{busy.value=false}
}
function hide(){if(document.hidden){generation++;client.pause();clear();message.value=''}}
onMounted(()=>document.addEventListener('visibilitychange',hide))
onUnmounted(()=>{generation++;client.pause();clear();document.removeEventListener('visibilitychange',hide)})
</script>
<style scoped>form{display:grid;gap:12px}label{display:block}input:not([type=checkbox]),select,textarea{display:block;max-width:100%;min-height:36px}textarea{width:100%;height:8em}button{min-height:44px}section{margin:20px 0}</style>
