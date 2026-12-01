<template>
<section class="settings">
  <h2>{{en?'Network settings':'网络设置'}}</h2>
  <p v-if="!snapshot">{{en?'Loading configuration…':'正在读取配置…'}}</p>
  <p v-else-if="snapshot.state==='applying'" role="status">{{en?'A configuration operation is running.':'配置操作正在执行，请等待任务结果。'}}</p>
  <template v-else-if="snapshot.state==='recovery_required'">
    <p role="alert">{{en?'An interrupted operation requires recovery.':'此前操作尚未完成，需要恢复原配置。'}}</p>
    <button v-if="canRecover" :disabled="busy" @click="recover">{{en?'Restore previous configuration':'恢复原配置'}}</button>
  </template>
  <template v-else-if="snapshot.state==='ready'">
    <p>LAN: {{snapshot.lan?.lanIp}} · WAN: {{snapshot.wan?.wanProto||'—'}}</p>
    <p v-if="!kinds.length" role="status">{{en?'Configuration is read-only.':'当前配置仅供查看。'}}</p>
    <form v-if="kinds.length" @submit.prevent="preview">
      <label>{{en?'Operation':'设置项目'}}<select v-model="kind" :disabled="busy"><option v-for="item in kinds" :key="item" :value="item">{{names[item]}}</option></select></label>
      <p v-if="kind==='wifi'">{{en?'Re-enter the wireless password when changing an encrypted network.':'修改加密无线网络时，请重新输入无线密码。'}}</p>
      <p v-if="kind==='finish_guide'">{{en?'Finish the setup guide without changing network configuration.':'结束设置引导，不再显示首次设置提示。'}}</p>
      <fieldset :disabled="busy">
        <label v-for="field in fields" :key="field.key">
          {{field.label}}
          <select v-if="field.options" v-model="draft[field.key]"><option v-for="item in field.options" :key="item.value" :value="item.value">{{item.label}}</option></select>
          <input v-else-if="field.type==='checkbox'" v-model="draft[field.key]" type="checkbox"/>
          <input v-else v-model="draft[field.key]" :type="field.type||'text'" :maxlength="field.max||256" :autocomplete="field.type==='password'?'new-password':'off'" :required="field.required"/>
        </label>
      </fieldset>
      <button :disabled="busy||!canConfigure" type="submit">{{en?'Preview changes':'预览修改'}}</button>
    </form>
    <div v-if="plan" role="status">
      <p>{{en?'Ready to apply: ':'待应用：'}}{{names[kind]}}</p>
      <p v-if="plan.mayDisconnect">{{en?'The current connection may be interrupted. Reconnect after the new configuration takes effect.':'当前连接可能中断，请在新配置生效后重新连接。'}}</p>
      <p v-if="plan.services?.some((s:string)=>s==='dnsmasq'||s==='odhcpd')">{{en?'DNS and DHCP services will restart.':'DNS 和 DHCP 服务将重启。'}}</p>
      <label><input v-model="confirmed" type="checkbox"/>{{en?'I have checked these changes.':'已核对本次修改。'}}</label>
      <button :disabled="busy||!confirmed||!canConfigure" @click="apply">{{en?'Confirm and apply':'确认并应用'}}</button>
    </div>
    <details v-if="snapshot.leases?.length"><summary>{{en?'Static leases':'静态租约'}}</summary><ul><li v-for="(item,index) in snapshot.leases.slice(0,64)" :key="index">{{item.assignedMac}} · {{item.assignedIP}} · {{item.hostname}}</li></ul></details>
  </template>
  <p v-if="message" :role="failed?'alert':'status'">{{message}}</p>
  <p v-if="reconnect"><a :href="reconnect">{{en?'Reconnect at the new LAN address':'通过新的 LAN 地址重新连接'}}</a></p>
  <button v-if="lastJob" :disabled="busy" @click="resume">{{en?'Check previous operation':'继续查看上次任务'}}</button>
</section>
</template>
<script setup lang="ts">
import {computed,reactive,ref,shallowRef,watch,onMounted,onUnmounted} from 'vue'
import {JobClient,type Progress} from './jobClient'
import {settingsKinds,settingsDraft,settingsAction,reconnectURL,type Draft} from './settingsModel'
import type {Operation,SettingsKind} from '../backend/capabilities'
const props=defineProps<{snapshot?:any,allowed:ReadonlySet<Operation>}>(),emit=defineEmits<{(event:'reload'):void}>()
const en=window.vue_lang==='en',kind=ref<SettingsKind>('wan')
const names:Record<SettingsKind,string>=en?{wan:'WAN (DHCP/static)',pppoe:'PPPoE',lan:'LAN',dns:'DNS',wifi:'Wi-Fi',wifi_enable:'Enable/disable Wi-Fi',dhcp:'DHCP server',lease:'Static lease',finish_guide:'Finish setup guide'}:{wan:'WAN（DHCP/静态地址）',pppoe:'PPPoE 拨号',lan:'LAN 地址',dns:'DNS',wifi:'Wi-Fi 名称与密码',wifi_enable:'Wi-Fi 启停',dhcp:'DHCP 服务',lease:'静态租约',finish_guide:'完成设置引导'}
const kinds=computed(()=>settingsKinds.filter(k=>props.allowed.has(`settings.${k}.configure`)))
const capability=computed<Operation>(()=>`settings.${kind.value}.configure`)
const permitted=computed(()=>props.allowed.has(capability.value)&&props.allowed.has('settings.plan')&&props.allowed.has('home.jobs.read'))
const canConfigure=computed(()=>permitted.value&&props.snapshot?.state==='ready')
const canRecover=computed(()=>props.allowed.has('settings.recover')&&props.allowed.has('home.jobs.read'))
const draft=reactive<Draft>(settingsDraft(kind.value,props.snapshot)),plan=shallowRef<any>(),planned=shallowRef<Record<string,unknown>>(),confirmed=ref(false),busy=ref(false),failed=ref(false),message=ref(''),reconnect=ref<string>()
const client=new JobClient(()=>props.allowed),storageKey='quickstart-rust:settings:last-job'
const lastJob=ref<{jobId:string,capability:Operation}>()
try{const raw=sessionStorage.getItem(storageKey);if(raw&&raw.length<256){const item=JSON.parse(raw);if(/^[a-f0-9-]{1,80}$/.test(item.jobId)&&['settings.recover',...settingsKinds.map(k=>`settings.${k}.configure`)].includes(item.capability))lastJob.value=item}}catch{}
function forget(){lastJob.value=undefined;try{sessionStorage.removeItem(storageKey)}catch{}}
function clearPlan(){plan.value=undefined;planned.value=undefined;confirmed.value=false}
function reset(){clearPlan();Object.assign(draft,settingsDraft(kind.value,props.snapshot));draft.password='';draft.key=''}
watch(kind,reset)
watch(kinds,items=>{if(items.length&&!items.includes(kind.value))kind.value=items[0]},{immediate:true})
watch(()=>props.snapshot?.version,(next,previous)=>{if(next!==previous&&!busy.value)reset()},{immediate:true})
watch(draft,clearPlan,{flush:'sync'})
watch(permitted,(allowed)=>{if(!allowed){client.pause();clearPlan();draft.password='';draft.key=''}})
type Field={key:string,label:string,type?:string,options?:{value:string,label:string}[],max?:number,required?:boolean}
const fields=computed<Field[]>(()=>{
 const field=(key:string,zh:string,english:string,type='text',required=false,max=256):Field=>({key,label:en?english:zh,type,required,max})
 const choice=(key:string,zh:string,english:string,values:string[]):Field=>({key,label:en?english:zh,options:values.map(value=>({value,label:value}))})
 const pool=[field('start','地址池起点','Pool start'),field('end','地址池终点（含）','Pool end (inclusive)')]
 const wifi=[{key:'iface',label:en?'Wireless interface':'无线接口',options:(props.snapshot?.wireless?.ifaces||[]).slice(0,16).map((v:any)=>({value:v.ifaceName,label:v.ssid||v.ifaceName}))}]
 switch(kind.value){
 case 'wan':return [choice('proto','配置方式','Protocol',['dhcp','static']),...(draft.proto==='static'?[field('ip','静态地址','Static IP','text',true),field('mask','子网掩码','Subnet mask','text',true),field('gateway','网关','Gateway','text',true)]:[]),choice('dns_mode','DNS 配置','DNS mode',['auto','manual']),...(draft.dns_mode==='manual'?[field('dns','DNS 服务器（逗号分隔，最多4个）','DNS servers (comma-separated, max 4)','text',true)]:[]),field('enable_lan_dhcp','启用 LAN DHCP','Enable LAN DHCP','checkbox')]
 case 'pppoe':return [field('account','拨号账号','Account','text',true,128),field('password','拨号密码','Password','password',true),field('enable_lan_dhcp','启用 LAN DHCP','Enable LAN DHCP','checkbox')]
 case 'lan':return [field('ip','LAN 地址','LAN IP','text',true),field('mask','子网掩码','Subnet mask','text',true),field('enable_dhcp','同时启用并更新 DHCP','Enable and update DHCP too','checkbox'),...(draft.enable_dhcp?pool:[])]
 case 'dns':return [choice('interface','接口','Interface',['wan','lan']),choice('mode','DNS 配置','DNS mode',['auto','manual']),...(draft.mode==='manual'?[field('servers','DNS 服务器（逗号分隔，最多4个）','DNS servers (comma-separated, max 4)','text',true)]:[])]
 case 'wifi':return [...wifi,field('ssid','无线名称','SSID','text',true,32),choice('encryption','加密方式','Encryption',['none','psk2','psk-mixed','sae','sae-mixed']),...(draft.encryption!=='none'?[field('key','无线密码（8–63字节）','Wireless password (8–63 bytes)','password',true,63)]:[]),field('hidden','隐藏无线名称','Hide SSID','checkbox')]
 case 'wifi_enable':return [...wifi,field('enable','启用此无线接口','Enable this wireless interface','checkbox')]
 case 'dhcp':return [field('enabled','启用 DHCP 服务','Enable DHCP server','checkbox'),...(draft.enabled?[...pool,field('lease_time','租约时间（例如 12h、30m）','Lease time (e.g. 12h, 30m)','text',true,8)]:[])]
 case 'lease':return [choice('action','操作','Action',['add','modify','delete']),field('mac','MAC 地址','MAC address','text',true,17),...(draft.action!=='delete'?[field('hostname','主机名','Hostname','text',false,63),field('bind','绑定固定 IP','Assign a fixed IP','checkbox'),...(draft.bind?[field('ip','固定 IP','Assigned IP','text',true)]:[])]:[])]
 default:return []
 }
})
const errors:Record<string,string>={invalid:'输入不合法，请检查地址、子网、DNS 和密码。',unsupported:'当前配置或平台不支持此操作。',conflict:'配置或运行状态已变化，请重新预览。',verification_failed:'运行验证未通过，请刷新检查配置与恢复状态。',recovery_required:'仍需恢复，请刷新后执行恢复操作。',permission:'登录已失效，请重新登录。','outcome-unknown':'任务结果尚未确认，请刷新配置并核对，避免重复提交。'}
function progress(report:Progress,observedCapability:Operation=capability.value){const phases:Record<string,string>={validating:'正在校验',staging:'正在准备配置',committing:'正在保存',applying:'正在应用',verifying:'正在验证',compensating:'正在恢复原配置'};message.value=en?'Operation: '+(report.phase||report.state):(phases[report.phase||'']||'任务：'+report.state);lastJob.value={jobId:report.jobId,capability:observedCapability};try{sessionStorage.setItem(storageKey,JSON.stringify(lastJob.value))}catch{};if(['succeeded','failed','expired','interrupted'].includes(report.state))forget()}
async function run(action:()=>Promise<void>){busy.value=true;failed.value=false;message.value='';try{await action()}catch(e){failed.value=true;const reason=e instanceof Error?e.message:'unavailable';message.value=e instanceof DOMException&&e.name==='AbortError'?(en?'Stopped waiting. Reconnect and check the previous operation.':'等待已中断，请重新连接后继续查看上次任务。'):en?'Operation failed: '+reason:errors[reason]||'操作暂不可用，请刷新重试。';emit('reload')}finally{busy.value=false}}
function preview(){if(!canConfigure.value)return;void run(async()=>{const action=settingsAction(kind.value,draft);const next=await client.preview('/cgi-bin/luci/istore/rust/v1/settings/plan/','settings.plan',{action});if(!canConfigure.value||typeof next.version!=='string'||!/^[a-f0-9]{64}$/.test(next.version))throw Error('invalid-response');planned.value=action;plan.value=next})}
function completed(){forget();clearPlan();draft.password='';draft.key='';message.value=en?'Configuration applied and verified.':'配置已应用，运行验证通过。';emit('reload')}
function apply(){if(!canConfigure.value||!plan.value||!planned.value||!confirmed.value)return;const action=planned.value,version=plan.value.version;if(action.kind==='lan')reconnect.value=reconnectURL(action.ip,window.location);void run(async()=>{await client.submit('/cgi-bin/luci/istore/rust/v1/settings/apply/',capability.value,{action,version},progress);completed()})}
function recover(){if(!canRecover.value)return;void run(async()=>{await client.submit('/cgi-bin/luci/istore/rust/v1/settings/recover/','settings.recover',{version:props.snapshot?.recoveryVersion},report=>progress(report,'settings.recover'));completed();message.value=en?'Previous configuration restored and verified.':'原配置已恢复，运行验证通过。'})}
function resume(){const previous=lastJob.value;if(!previous||!props.allowed.has(previous.capability))return;void run(async()=>{await client.resume(previous.jobId,previous.capability,report=>progress(report,previous.capability));completed()})}
function visibility(){if(document.hidden){client.pause();clearPlan();draft.password='';draft.key=''}}
onMounted(()=>{document.addEventListener('visibilitychange',visibility);if(lastJob.value&&props.allowed.has(lastJob.value.capability))resume()})
onUnmounted(()=>{client.close();clearPlan();draft.password='';draft.key='';document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
.settings{border:1px solid currentColor;border-radius:8px;padding:16px;margin:16px 0}label{display:block;margin:12px 0}input:not([type=checkbox]),select{display:block;width:100%;padding:8px;box-sizing:border-box}fieldset{border:0;padding:0}button{padding:8px 16px;min-height:44px;margin:8px 0}p,li{overflow-wrap:anywhere}
</style>
