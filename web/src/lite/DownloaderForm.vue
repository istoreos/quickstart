<template>
  <section :data-service="service">
    <h2>{{ names[service] }}</h2>
    <p>{{ summary }}</p>
    <p v-if="status?.installed===false"><a href="/cgi-bin/luci/admin/store">{{en?'Install in Software Center':'前往软件中心安装'}}</a></p>
    <template v-else-if="status?.installed===true">
      <p v-if="status.configState==='invalid'" role="alert">{{en?'Package configuration is invalid. Repair it in LuCI first.':'软件包配置无效，请先在 LuCI 修复。'}}</p>
      <form v-else-if="canConfigure&&!recoveryService" @submit.prevent="preview">
        <label>{{en?'Storage volume':'存储卷'}}<select v-model="volume" @change="chooseVolume"><option value="">{{en?'Choose…':'请选择…'}}</option><option v-for="v in volumes.slice(0,32)" :key="v.path" :value="v.path">{{v.path}} · {{Math.floor(v.availableBytes/1048576)}} MiB {{en?'free':'可用'}}</option></select></label>
        <label>{{en?'Configuration directory':'配置目录'}}<input v-model="draft.configPath" maxlength="512" required :disabled="busy"/></label>
        <label>{{en?'Download directory':'下载目录'}}<input v-model="draft.downloadPath" maxlength="512" required :disabled="busy"/></label>
        <template v-if="service==='aria2'">
          <label>RPC Token <input v-model="token" type="password" autocomplete="new-password" maxlength="256" :placeholder="status.hasRpcToken?(en?'Blank keeps existing token':'留空保留原 Token'):''" :required="!status.hasRpcToken" :disabled="busy"/></label>
          <label>BT Trackers <textarea v-model="trackers" maxlength="16384" :disabled="busy" :placeholder="en?'Blank uses the default HTTPS list; max 64 URLs':'留空使用默认 HTTPS 列表，最多 64 条网址'"/></label>
        </template>
        <button :disabled="busy" type="submit">{{en?'Preview configuration':'预览配置'}}</button>
      </form>
      <div v-if="plan" role="status">
        <p>{{en?'This saves configuration, enables at boot, and restarts the service.':'将保存配置、设为开机启用，并重启该服务。'}}</p>
        <p>{{plan.configPath}} → {{plan.downloadPath}}</p>
        <p>{{en?'Run as':'运行用户'}}: {{plan.runUser}}</p>
        <p v-if="plan.trackerSource==='default-https'">{{en?'The default tracker list needs Internet access.':'默认 Tracker 列表需要联网获取。'}}</p>
        <button type="button" :disabled="busy" @click="apply">{{en?'Confirm and restart':'确认并重启'}}</button>
      </div>
      <div v-if="recoveryService===service&&canRecover">
        <p role="alert">{{en?'An earlier operation needs recovery. Restore its original configuration and service state.':'此前操作需要恢复，将还原原配置和服务状态。'}}</p>
        <label><input v-model="keepDirectories" type="checkbox"/>{{en?'Keep directories created by the interrupted operation':'保留中断操作创建的目录'}}</label>
        <button type="button" :disabled="busy" @click="recover">{{en?'Restore previous configuration':'恢复原配置'}}</button>
      </div>
    </template>
    <p v-if="message" :role="failed?'alert':'status'">{{message}}</p>
  </section>
</template>
<script setup lang="ts">
import {computed,reactive,ref,shallowRef,watch,onMounted,onUnmounted} from 'vue'
import {JobClient,type Progress} from './jobClient'
import type {Operation} from '../backend/capabilities'
const props=defineProps<{service:'aria2'|'qbittorrent'|'transmission',status?:any,volumes:any[],recoveryService?:unknown,recoveryVersion?:unknown,allowed:ReadonlySet<Operation>}>()
const emit=defineEmits<{(event:'reload'):void}>()
const en=window.vue_lang==='en',names={aria2:'aria2',qbittorrent:'qBittorrent',transmission:'Transmission'}
const configure=computed(()=>('downloads.'+props.service+'.configure') as Operation),recovery=computed(()=>('downloads.'+props.service+'.recover') as Operation)
const canConfigure=computed(()=>props.allowed.has(configure.value)&&props.allowed.has('home.jobs.read')),canRecover=computed(()=>props.allowed.has(recovery.value)&&props.allowed.has('home.jobs.read'))
function stateText(value:unknown,yes:string,no:string){return value===true?yes:value===false?no:(en?'Unknown':'未知')}
const summary=computed(()=>props.status?.installed===false?(en?'Not installed':'未安装'):props.status?.installed!==true?(en?'Status unavailable':'状态暂不可用'):(en?'Installed':'已安装')+' · '+stateText(props.status.enabled,en?'Enabled':'已启用',en?'Disabled':'未启用')+' · '+stateText(props.status.running,en?'Running':'运行中',en?'Stopped':'未运行')+' · '+(en?'Boot: ':'开机启动：')+stateText(props.status.autostart,en?'Yes':'是',en?'No':'否'))

const draft=reactive({configPath:'',downloadPath:''}),token=ref(''),trackers=ref(''),volume=ref(''),busy=ref(false),failed=ref(false),message=ref(''),keepDirectories=ref(false),plan=shallowRef<any>(),planned=shallowRef<Record<string,unknown>>()
const client=new JobClient(()=>props.allowed)
watch(()=>[props.status?.configPath,props.status?.downloadPath],()=>{if(!busy.value&&!plan.value){draft.configPath=props.status?.configPath||draft.configPath;draft.downloadPath=props.status?.downloadPath||draft.downloadPath}},{immediate:true})
watch(()=>[draft.configPath,draft.downloadPath,token.value,trackers.value],()=>{plan.value=undefined;planned.value=undefined},{flush:'sync'})
watch([canConfigure,canRecover],()=>{client.pause();plan.value=undefined;planned.value=undefined})
function chooseVolume(){if(!volume.value)return;draft.configPath=(volume.value==='/'?'/root':volume.value.replace(/\/$/,''))+'/.quickstart/'+props.service;draft.downloadPath=(volume.value==='/'?'/root':volume.value.replace(/\/$/,''))+'/downloads/'+props.service}
function input(){return {...draft,...(props.service==='aria2'?{rpcToken:token.value||null,btTracker:trackers.value||null}:{})}}
const errors:Record<string,string>={conflict:'配置或目录已变化，请重新预览。',not_installed:'软件包未安装，请前往软件中心。',invalid:'输入不合法，请检查 Token 和 Tracker。',invalid_path:'目录不在允许范围内，或包含符号链接。',directory_unavailable:'目录不可写或空间不足。',invalid_config:'软件包配置无法处理，请先在 LuCI 修复。',tracker_unavailable:'默认 Tracker 获取失败，可填写手动列表后重试。',restart_failed:'重启失败，已还原原状态。',verification_failed:'运行验证失败，已还原原状态。',recovery_required:'操作需要恢复，请刷新后执行恢复。',permission:'登录已失效，请重新登录。','outcome-unknown':'结果尚未确认，请刷新查看状态，避免重复提交。'}
function progress(r:Progress){const phases:Record<string,string>={validating:'正在校验',directories:'正在准备目录',staging:'正在生成配置',committing:'正在保存',restarting:'正在重启',verifying:'正在验证',compensating:'正在恢复原状态'};message.value=en?'Operation: '+(r.phase||r.state):(phases[r.phase||'']||'任务：'+r.state)}
async function run(action:()=>Promise<void>){busy.value=true;failed.value=false;message.value='';try{await action()}catch(e){if(e instanceof DOMException&&e.name==='AbortError'){message.value=en?'Stopped waiting. Refresh to check the result.':'已停止等待，请刷新确认结果。'}else{failed.value=true;const reason=e instanceof Error?e.message:'unavailable';message.value=en?'Operation failed: '+reason:errors[reason]||'操作暂不可用，请刷新重试。'}}finally{busy.value=false}}
function preview(){void run(async()=>{const next=input();const value=await client.preview('/cgi-bin/luci/istore/rust/v1/downloads/'+props.service+'/plan/',configure.value,next);if(value.service!==props.service||typeof value.version!=='string'||!/^[a-f0-9]{64}$/.test(value.version))throw Error('invalid-response');planned.value=next;plan.value=value})}
function apply(){if(!plan.value||!planned.value)return;const body={version:plan.value.version,input:planned.value};void run(async()=>{await client.submit('/cgi-bin/luci/istore/rust/v1/downloads/'+props.service+'/init/',configure.value,body,progress);token.value='';planned.value=undefined;plan.value=undefined;message.value=en?'Configuration saved and service verified.':'配置已保存，服务运行验证通过。';emit('reload')})}
function recover(){void run(async()=>{await client.submit('/cgi-bin/luci/istore/rust/v1/downloads/'+props.service+'/recover/',recovery.value,{version:props.recoveryVersion,keepDirectories:keepDirectories.value},progress);message.value=en?'Previous configuration restored.':'原配置已恢复。';emit('reload')})}
function visibility(){if(document.hidden){client.pause();planned.value=undefined;plan.value=undefined;token.value=''}}
onMounted(()=>document.addEventListener('visibilitychange',visibility))
onUnmounted(()=>{client.close();token.value='';planned.value=undefined;document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>section{border:1px solid var(--c-text);border-radius:8px;padding:16px;margin:16px 0}label{display:block;margin:12px 0}input:not([type=checkbox]),textarea,select{display:block;box-sizing:border-box;width:100%;padding:8px}button{min-height:44px;margin:8px;padding:8px 16px}p{overflow-wrap:anywhere}</style>
