<!-- Shared by the production homepage and the isolated product-design preview. -->
<template>
  <Card class="unified-sharing-card" :title="t('文件共享','File sharing')" :home-menu="menu">
    <template #icon><StudioGlyph name="folder" class="share-title-icon" /></template>
    <template #settings><WidgetPrimaryAction icon="devices" class="btn_settings" data-home-share-manage @click="openHeaderAction">{{activeTab==='folders'?t('查看全部','View all'):activeTab==='users'?t('用户详情','User details'):t('高级设置','Advanced settings')}}</WidgetPrimaryAction></template>

    <section class="sharing-summary" data-home-sharing-summary :data-share-active-tab="activeTab" :data-share-scenario="state.scenario">
      <nav class="mini-tabs" role="tablist" :aria-label="t('文件共享分类','File sharing sections')">
        <button v-for="item in tabs" :key="item.id" type="button" role="tab" :aria-selected="activeTab===item.id" :class="{'qs-share-current-tab':activeTab===item.id}" :data-share-tab="item.id" @click="activeTab=item.id"><span class="tab-label">{{item.label}}</span><b v-if="item.count!==''">{{item.count}}</b></button>
      </nav>
      <div v-if="state.dependency!=='ready'" class="dependency-state" role="status">
        <StudioGlyph name="tune"/><span><strong>{{state.dependency==='installing'?t('正在准备文件共享','Preparing file sharing'):state.dependency==='error'?t('文件共享组件安装失败','File sharing setup failed'):t('需要安装文件共享组件','File sharing components required')}}</strong><small>{{t('需要 UniShare、Samba 与 WebDAV 服务，已有磁盘数据不会被改动。','UniShare, Samba and WebDAV are required. Existing disk data is not changed.')}}</small></span><button type="button" :disabled="state.dependency==='installing'" @click="installPackages">{{state.dependency==='error'?t('重试','Retry'):state.dependency==='installing'?t('安装中…','Installing…'):t('安装并继续','Install and continue')}}</button>
      </div>

      <template v-if="activeTab==='folders'">
        <section class="lan-quick-access" :aria-label="t('从局域网访问','Access from your LAN')">
          <span class="access-glyph"><StudioGlyph name="network"/></span>
          <span class="access-identity"><strong>{{t('从局域网访问','Access from your LAN')}}</strong><small>{{addressSource}}</small></span>
          <span class="qs-share-path access-host">{{accessHost}}</span>
          <details ref="copyMenu" class="access-copy-menu" data-home-share-copy @keydown.esc="closeCopyMenu" @toggle="copyError=''"><summary>{{copied==='smb'?t('已复制 SMB 地址','SMB address copied'):copied==='webdav'?t('已复制 WebDAV 地址','WebDAV address copied'):t('复制连接地址','Copy connection address')}}</summary><div><button type="button" :title="smbRoot" @click="copyAddress('smb',smbRoot)">{{t('复制 SMB 地址','Copy SMB address')}}</button><button type="button" :title="webdavRoot" @click="copyAddress('webdav',webdavRoot)">{{t('复制 WebDAV 地址','Copy WebDAV address')}}</button><p v-if="copyError" role="status">{{copyError}}</p></div></details>
        </section>
        <div class="section-heading"><span><strong>{{t('共享目录','Shared folders')}}</strong><small>{{folderCount}} {{t('个目录可从局域网访问','folders available on your LAN')}}</small></span><button v-if="folderRows.length" type="button" class="create-share-link" @click="openWizard">＋ {{t('创建共享','Create share')}}</button></div>
        <div class="folder-list">
          <button v-for="folder in folderRows.slice(0,3)" :key="folder.path" type="button" @click="openShareDetail(folder.path)">
            <span class="folder-glyph"><StudioGlyph name="folder"/></span><span class="item-name"><strong>{{folder.name}}</strong><span class="qs-share-path">{{folder.path}}</span></span>
            <span class="protocols"><span v-if="folder.smb">SMB</span><span v-if="folder.webdav">WebDAV</span></span><StudioGlyph name="arrow"/>
          </button>
          <div v-if="!folderRows.length" class="sharing-empty"><strong>{{t('还没有共享目录','No shared folders')}}</strong><button type="button" @click="openWizard">{{t('创建第一个共享','Create first share')}}</button></div>
        </div>
      </template>

      <template v-else-if="activeTab==='users'">
        <div class="section-heading"><span><strong>{{t('共享用户','Share users')}}</strong><small>{{t('仅用于 SMB 与 WebDAV 文件访问','Used only for SMB and WebDAV file access')}}</small></span><button type="button" @click="openActive">{{t('管理','Manage')}} ›</button></div>
        <div class="user-list">
          <button v-for="user in users" :key="user.id" type="button" @click="openUserDetail(user.id)"><span class="avatar">{{user.name[0].toUpperCase()}}</span><span class="item-name"><strong>{{user.name}}</strong><small>{{user.comment}}</small></span><span class="user-access"><strong>{{userShareCount(user.id)}}</strong><small>{{t('个目录','folders')}}</small></span><StudioGlyph name="arrow"/></button>
          <div v-if="!users.length" class="sharing-empty"><strong>{{t('还没有共享用户','No share users')}}</strong><button type="button" @click="openUserManagement">{{t('创建第一个用户','Create first user')}}</button></div>
        </div>
      </template>

      <template v-else>
        <div class="section-heading"><span><strong>{{t('连接与服务','Connections and service')}}</strong><small>{{t('常用状态可在首页直接查看与切换','View and switch common services directly on the homepage')}}</small></span></div>
        <div class="service-list">
          <article><span class="service-mark">SMB</span><span class="service-info"><strong>Samba / SMB <i :class="{'qs-share-service-on':smbEnabled}">{{smbEnabled?t('已启用','Enabled'):t('已停用','Disabled')}}</i></strong><span class="qs-share-path">{{smbRoot}}</span></span><button type="button" @click="copyAddress('smb-service',smbRoot)">{{copied==='smb-service'?t('已复制','Copied'):t('复制','Copy')}}</button><SwitchBox v-model="smbEnabled" class="qs-share-service-switch"/></article>
          <article><span class="service-mark">DAV</span><span class="service-info"><strong>WebDAV <i :class="{'qs-share-service-on':webdavEnabled}">{{webdavEnabled?t('已启用','Enabled'):t('已停用','Disabled')}}</i></strong><span class="qs-share-path">{{webdavRoot}}</span></span><button type="button" @click="copyAddress('dav-service',webdavRoot)">{{copied==='dav-service'?t('已复制','Copied'):t('复制','Copy')}}</button><SwitchBox v-model="webdavEnabled" class="qs-share-service-switch"/></article>
          <button type="button" class="advanced-entry" @click="openLuci"><StudioGlyph name="tune"/><span><strong>{{t('高级设置','Advanced settings')}}</strong><small>{{t('兼容性、端口与高级服务参数继续由 LuCI 管理','Compatibility, ports and advanced parameters remain in LuCI')}}</small></span><StudioGlyph name="arrow"/></button>
        </div>
        <p v-if="serviceNotice" class="service-notice" role="status">{{serviceNotice}}</p>
      </template>
    </section>
  </Card>
  <HomeShareWizard v-if="wizardOpen" :disks="allDisks" :submit="created" :runtime="{enabled:state.enabled,samba:state.sambaEnabled,webdav:state.webdavEnabled}" :seed-path="wizardSeed" :users="wizardUsers" :shares="state.shares" :access-host="accessHost" :webdav-port="state.webdavPort" :simulate-write-failure="writeFailure" @close="closeWizard"/>
</template>

<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import request from '../request'
import appUtils from '../utils/app'
import StudioGlyph from './StudioGlyph.vue'
import HomeShareWizard from './HomeShareWizard.vue'
import Card from '../pages/index/components/Card.vue'
import WidgetPrimaryAction from '../home/WidgetPrimaryAction.vue'
import SwitchBox from '../components/switch/index.vue'
import {useHomeSnapshot} from '../home/widgetContext'
import {mergePreviewDisk} from './homeStorageSession'
import {previewWizardDisks} from './businessFixtures'
import {sharingWizardDisks} from './sharingStorageLocations'
import {addShareFromWizard,ensureSharingPreviewState,sharingPreviewState,type ShareWizardResult} from './sharingPreviewState'
import {sharingAccessAddress} from './sharingAccessAddress'
import {writeSharingAddress} from './sharingClipboard'
import type {StorageSnapshot} from '../storage/types'
type HomeTab='folders'|'users'|'settings'
const props=withDefaults(defineProps<{sharing?:any;live?:boolean}>(),{live:false})
const route=useRoute(),router=useRouter(),english=window.vue_lang==='en',t=(zh:string,en:string)=>english?en:zh
const designPreview=Boolean((window as any).__quickstartDesign)
const snapshot=ref<any>(),storage=ref<StorageSnapshot>(),network=ref<any>(),interfaces=ref<NetworkInterfaceStatusItem[]>([]),disks=ref<any[]>([]),raids=ref<any[]>([]),wizardOpen=ref(false),wizardSeed=ref(''),copied=ref(''),copyError=ref(''),copyMenu=ref<HTMLDetailsElement>(),activeTab=ref<HomeTab>('folders'),serviceNotice=ref('')
const state=sharingPreviewState
if(!props.live)ensureSharingPreviewState(String(route.query.scenario||'normal'))
const users=computed(()=>state.users),wizardUsers=computed(()=>users.value.map(user=>({name:user.name,note:user.comment})))
const writeFailure=computed(()=>['sharing-write-error','business-write-error','business-http-error'].includes(String(route.query.scenario||'')))
const smbEnabled=computed({get:()=>state.sambaEnabled,set:value=>void saveRuntime('SMB',{samba:value})})
const webdavEnabled=computed({get:()=>state.webdavEnabled,set:value=>void saveRuntime('WebDAV',{webdav:value})})
const scenario=computed(()=>String(route.query.scenario||'normal'))
const sharing=computed(()=>props.sharing||snapshot.value),allDisks=computed(()=>designPreview?previewWizardDisks(scenario.value).map(mergePreviewDisk):props.live?sharingWizardDisks(storage.value):[...disks.value,...raids.value].map(mergePreviewDisk))
useHomeSnapshot('sharing',value=>snapshot.value=value);useHomeSnapshot('network',value=>network.value=value)
useHomeSnapshot('storage',value=>storage.value=value)
useHomeSnapshot('disks',value=>disks.value=value.disks||[]);useHomeSnapshot('raid',value=>raids.value=value.disks||[])
const folderRows=computed(()=>{
 return state.shares.map(item=>({name:item.name,path:item.path,smb:item.samba,webdav:item.webdav}))
})
const folderCount=computed(()=>folderRows.value.length)
const tabs=computed<Array<{id:HomeTab;label:string;count:number|string}>>(()=>[{id:'folders',label:t('共享目录','Folders'),count:folderCount.value},{id:'users',label:t('共享用户','Users'),count:users.value.length},{id:'settings',label:t('连接与服务','Connections'),count:''}])
const access=computed(()=>sharingAccessAddress({...network.value,interfaces:interfaces.value},state.webdavPort))
const accessHost=computed(()=>access.value.host),addressSource=computed(()=>access.value.source),smbRoot=computed(()=>access.value.smbRoot),webdavRoot=computed(()=>access.value.webdavRoot)
const menu=computed(()=>[{label:t('创建共享','Create share'),action:openWizard},{label:t('高级设置','Advanced settings'),action:openLuci}])
function openActive(){void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list',tab:activeTab.value}})}
function openHeaderAction(){if(activeTab.value==='settings')openLuci();else openActive()}
function openShareDetail(path:string){void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list',tab:'folders',share:path}})}
function openUserDetail(user:string){void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list',tab:'users',user}})}
function openUserManagement(){void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list',tab:'users',createUser:'1'}})}
function openLuci(){window.location.assign('/cgi-bin/luci/admin/nas/unishare')}
function openWizard(){wizardSeed.value='';wizardOpen.value=true}
function closeWizard(){wizardOpen.value=false;wizardSeed.value=''}
async function created(payload:ShareWizardResult){
 if(!props.live){addShareFromWizard(payload);return}
 const response=await request.Share.QuickSetup.POST({name:payload.name,path:payload.path,samba:payload.samba,webdav:payload.webdav,userName:payload.user,password:payload.newUser?.password,comment:payload.newUser?.comment,permission:payload.permission})
 if(response.data?.error)throw new Error(String(response.data.error))
 await loadLive()
}
function userShareCount(user:string){return state.shares.filter(share=>share.permissions[user]&&share.permissions[user]!=='none').length}
function saveService(label:string,apply:()=>void){if(writeFailure.value){serviceNotice.value=t(`${label} 保存失败，当前设置保持不变`,`${label} save failed; the current setting was kept`);return}apply();serviceNotice.value=t(`${label} 设置已保存`,`${label} setting saved`);window.setTimeout(()=>serviceNotice.value='',1800)}
async function saveRuntime(label:string,patch:Partial<ShareRuntimeConfig>){
 if(!props.live){saveService(label,()=>Object.assign(state,patch));return}
 const next={enabled:state.enabled,samba:state.sambaEnabled,webdav:state.webdavEnabled,...patch}
 try{const response=await request.Share.Runtime.POST(next);if(response.data?.error)throw new Error(String(response.data.error));Object.assign(state,{enabled:next.enabled,sambaEnabled:next.samba,webdavEnabled:next.webdav});serviceNotice.value=t(`${label} 设置已保存`,`${label} setting saved`)}catch{serviceNotice.value=t(`${label} 保存失败，当前设置保持不变`,`${label} save failed; the current setting was kept`)}
}
async function installPackages(){
 state.dependency='installing'
 if(!props.live){window.setTimeout(()=>{state.dependency=String(route.query.scenario)==='sharing-package-error'?'error':'ready'},700);return}
 try{for(const pkg of ['luci-app-unishare','unishare','samba4-server','webdav2'])if(!await appUtils.installApp(pkg))throw new Error();state.dependency='ready';await loadLive()}catch{state.dependency='error'}
}
async function loadLive(){
 if(!props.live)return
 try{
  const [usersResponse,sharesResponse,runtimeResponse,statusResponse,interfacesResponse]=await Promise.all([request.Share.User.List.GET(),request.Share.Service.List.GET(),request.Share.Runtime.GET(),request.Nas.Service.Status.GET(),request.Network.InterfaceStatus.GET()])
  const responses:any[]=[usersResponse,sharesResponse,runtimeResponse,statusResponse,interfacesResponse];const failed=responses.find(response=>response.data?.error);if(failed)throw new Error(String(failed.data.error))
  const apiUsers=usersResponse.data?.result?.users||[]
  state.users.splice(0,state.users.length,...apiUsers.filter((item:ShareUserInfo)=>item.userName).map((item:ShareUserInfo)=>({id:String(item.userName),name:String(item.userName),comment:item.comment||t('共享用户','Share user')})))
  const apiShares=sharesResponse.data?.result?.services||[]
  state.shares.splice(0,state.shares.length,...apiShares.filter((item:ShareServiceInfo)=>item.name&&item.path).map((item:ShareServiceInfo)=>{const permissions:Record<string,'rw'|'ro'|'none'>={};for(const user of state.users)permissions[user.id]='none';for(const permission of item.users||[])if(permission.userName)permissions[permission.userName]=permission.rw?'rw':permission.ro?'ro':'none';return {id:String(item.name),name:String(item.name),path:String(item.path),samba:Boolean(item.samba),webdav:Boolean(item.webdav),guest:'none' as const,permissions}}))
  const runtime=runtimeResponse.data?.result;if(runtime)Object.assign(state,{enabled:Boolean(runtime.enabled),sambaEnabled:Boolean(runtime.samba),webdavEnabled:Boolean(runtime.webdav)})
  state.webdavPort=Number(statusResponse.data?.result?.webdav?.port)||8888
  interfaces.value=interfacesResponse.data?.result?.interfaces||[]
  const checks=await Promise.all(['luci-app-unishare','unishare','samba4-server','webdav2'].map(name=>request.App.Check.POST({name})));state.dependency=checks.every(response=>response.data?.result?.status==='installed'||response.data?.result?.status==='running')?'ready':'missing'
 }catch{serviceNotice.value=t('共享配置读取失败，请进入详情重试','Sharing data could not be loaded; open details to retry')}
}
function closeCopyMenu(){if(copyMenu.value)copyMenu.value.open=false}
async function copyAddress(kind:string,value:string){
 try{
  await writeSharingAddress(value)
  copied.value=kind;closeCopyMenu();window.setTimeout(()=>{if(copied.value===kind)copied.value=''},1600)
 }catch{copied.value='';copyError.value=t('复制失败，请在连接与服务中查看地址','Copy failed. View the address in Connections and service.')}
}
function resumeWizard(event:Event){const detail=(event as CustomEvent).detail||{};wizardSeed.value=String(detail.path||'');wizardOpen.value=true}
onMounted(()=>{window.addEventListener('quickstart-resume-sharing-wizard',resumeWizard);if(props.live)void loadLive();if(route.query.shareWizard==='1'){wizardSeed.value=String(route.query.sharePath||'');wizardOpen.value=true}})
onUnmounted(()=>window.removeEventListener('quickstart-resume-sharing-wizard',resumeWizard))
watch(()=>route.query.scenario,value=>{if(!props.live)ensureSharingPreviewState(String(value||'normal'))})
</script>

<style scoped>
.unified-sharing-card{height:100%;min-height:100%;font-family:var(--home-font-family,Arial,"Microsoft YaHei",sans-serif)}
.share-title-icon{width:20px;height:20px;color:var(--c-muted,#5b687a)}
.sharing-summary{display:flex;min-width:0;width:100%;min-height:0;height:100%;box-sizing:border-box;flex-direction:column;color:var(--c-text,#27364d);font:14px/1.45 var(--home-font-family,Arial,"Microsoft YaHei",sans-serif)}
.unified-sharing-card :deep(.card-body){display:flex;min-height:0}.unified-sharing-card :deep(.settings-wrapper){align-self:center}
.mini-tabs{display:flex;align-items:stretch;gap:20px;border-bottom:1px solid var(--c-line,#e0e3e8)}
.mini-tabs button{display:inline-flex;align-items:center;gap:7px;min-height:44px;padding:0 2px;border:0;border-bottom:2px solid transparent;background:none;color:var(--c-muted,#6a7280);font:inherit;white-space:nowrap;cursor:pointer}

.mini-tabs button.qs-share-current-tab{border-bottom-color:var(--c-accent,#42639e);color:var(--c-accent,#42639e)}.mini-tabs button:focus-visible{outline:2px solid var(--c-accent,#42639e);outline-offset:-3px}.tab-label{font-size:13px;font-weight:600}.mini-tabs b{min-width:18px;color:var(--c-muted,#6a7280);font-size:11px;font-weight:500;text-align:center}
.lan-quick-access{display:grid;grid-template-columns:28px minmax(116px,1fr) auto auto;align-items:center;gap:8px;margin-top:10px;padding:6px 9px;border-radius:7px;background:var(--c-soft,#f5f7fa)}.access-glyph{width:27px;height:27px;display:grid;place-items:center;border-radius:6px;background:var(--c-panel,#fff);color:var(--c-muted,#6a7280)}.access-glyph svg{width:15px}.access-identity{display:flex;min-width:0;flex-direction:column}.access-identity strong{font-size:13px;line-height:1.3}.access-identity small{color:var(--c-muted,#6a7280);font-size:11px;line-height:1.3}.qs-share-path{display:block;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:transparent!important;border:0!important;padding:0!important;color:var(--c-muted,#6a7280);font:12px/1.4 var(--home-font-family,Arial,"Microsoft YaHei",sans-serif);box-shadow:none!important}.access-host{max-width:170px;color:var(--c-text,#27364d);font-weight:600}.access-copy-menu{position:relative;z-index:2;font-size:12px}.access-copy-menu summary{min-height:34px;display:flex;align-items:center;padding:4px 9px;border:1px solid var(--c-line,#e0e3e8);border-radius:5px;background:var(--c-panel,#fff);color:var(--c-text,#27364d);cursor:pointer;white-space:nowrap;list-style:none}.access-copy-menu summary::-webkit-details-marker{display:none}.access-copy-menu summary::after{content:"⌄";margin-left:8px;color:var(--c-muted,#6a7280)}.access-copy-menu>div{position:absolute;right:0;top:calc(100% + 4px);min-width:176px;padding:5px;border:1px solid var(--c-line,#e0e3e8);border-radius:6px;background:var(--c-panel,#fff);box-shadow:0 8px 22px #0002}.access-copy-menu button{display:block;width:100%;min-height:36px;padding:7px 9px;border:0;border-radius:4px;background:none;color:var(--c-text,#27364d);font:inherit;text-align:left;cursor:pointer}.access-copy-menu button:hover{background:var(--c-soft,#f5f7fa)}.access-copy-menu p{max-width:180px;margin:5px;color:var(--c-warning,#8d601a);font-size:11px}
.section-heading{display:flex;align-items:flex-end;justify-content:space-between;gap:10px;margin:13px 1px 7px}.section-heading>span{display:flex;min-width:0;flex-direction:column}.section-heading strong{font-size:14px;line-height:1.4}.section-heading small{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--c-muted,#6a7280);font-size:12px;line-height:1.4}.section-heading>button,.heading-buttons button{padding:3px 0;border:0;background:none;color:var(--c-muted,#6a7280);font:12px/1.4 var(--home-font-family,Arial,"Microsoft YaHei",sans-serif);cursor:pointer}.section-heading>.create-share-link{min-height:34px;padding:6px 11px;border:1px solid var(--c-accent,#42639e);border-radius:5px;background:var(--c-accent,#42639e);color:var(--c-panel,#fff);font-size:12px;font-weight:600}.unified-sharing-card .section-heading>.create-share-link:hover{color:var(--c-panel,#fff);filter:brightness(.93)}
.folder-list,.user-list,.service-list{display:grid;align-content:start;overflow:hidden;border:1px solid var(--c-line,#e0e3e8);border-radius:8px}.folder-list,.user-list{grid-auto-rows:auto}.service-list{grid-auto-rows:minmax(56px,auto)}.folder-list>button,.user-list>button{width:100%;height:56px;display:grid;grid-template-columns:34px minmax(0,1fr) auto 14px;align-items:center;gap:10px;padding:8px 11px;border:0;background:var(--c-panel,#fff);color:inherit;font:inherit;text-align:left;cursor:pointer}.folder-list>button+button,.user-list>button+button,.service-list>*+*{border-top:1px solid var(--c-line,#e0e3e8)}.folder-list>button:hover,.user-list>button:hover,.advanced-entry:hover{background:var(--c-soft,#f5f7fa)}.folder-list>button>svg,.user-list>button>svg{width:13px;color:var(--c-muted,#6a7280)}
.folder-glyph,.avatar{width:32px;height:32px;display:grid;place-items:center;border-radius:6px;background:var(--c-soft,#f5f7fa);color:var(--c-muted,#6a7280)}.folder-glyph :deep(svg){width:17px;height:17px}.avatar{border-radius:50%;font-size:12px;font-weight:700}.item-name{display:flex;min-width:0;flex-direction:column}.item-name strong{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:14px;line-height:1.35}.item-name :is(.qs-share-path,small){font-size:12px;line-height:1.35}.protocols{display:flex;gap:5px;color:var(--c-muted,#6a7280);font-size:11px;white-space:nowrap}.protocols span+span::before{content:"·";margin-right:5px}.user-access{display:flex;align-items:baseline;gap:3px;color:var(--c-muted,#6a7280)}.user-access strong{color:var(--c-text,#27364d);font-size:14px}.user-access small{font-size:12px}
.service-list article{min-height:56px;box-sizing:border-box;display:grid;grid-template-columns:36px minmax(0,1fr) auto 34px;align-items:center;gap:10px;padding:8px 11px;background:var(--c-panel,#fff)}.service-mark{width:34px;height:32px;display:grid;place-items:center;border-radius:6px;background:var(--c-soft,#f5f7fa);color:var(--c-muted,#6a7280);font-size:10px;font-weight:700}.service-info{display:flex;min-width:0;flex-direction:column}.service-info strong{font-size:14px;line-height:1.35}.service-info i{margin-left:6px;color:var(--c-muted,#6a7280);font-size:12px;font-style:normal;font-weight:400}.service-info i.qs-share-service-on{color:#008236}.service-list article>button{padding:4px 6px;border:0;background:none;color:var(--c-muted,#6a7280);font:12px/1.3 var(--home-font-family,Arial,"Microsoft YaHei",sans-serif);cursor:pointer}.qs-share-service-switch{justify-self:end;font-size:17px}.advanced-entry{width:100%;min-height:56px;display:grid;grid-template-columns:30px minmax(0,1fr) 13px;align-items:center;gap:10px;padding:9px 11px;border:0;background:var(--c-panel,#fff);color:inherit;font:inherit;text-align:left;cursor:pointer}.advanced-entry>svg{width:18px;color:var(--c-muted,#6a7280)}.advanced-entry>svg:last-child{width:12px;color:var(--c-muted,#6a7280)}.advanced-entry>span{display:flex;min-width:0;flex-direction:column}.advanced-entry strong{font-size:14px;line-height:1.35}.advanced-entry small{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--c-muted,#6a7280);font-size:12px;line-height:1.35}
.sharing-empty{display:flex;min-height:118px;box-sizing:border-box;flex-direction:column;align-items:center;justify-content:center;padding:18px;text-align:center}.sharing-empty button{margin-top:8px;padding:6px 10px;border:1px solid var(--c-accent,#42639e);border-radius:5px;background:var(--c-accent,#42639e);color:var(--c-panel,#fff);font:inherit;cursor:pointer}.dependency-state{display:grid;grid-template-columns:28px minmax(0,1fr) auto;align-items:center;gap:9px;margin-top:9px;padding:9px;border:1px solid #f0d99c;border-radius:8px;background:#fff8e6}.dependency-state>svg{width:17px;color:#a66a00}.dependency-state>span{display:flex;min-width:0;flex-direction:column}.dependency-state strong{font-size:13px}.dependency-state small{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:#876a32;font-size:11px}.dependency-state button{padding:5px 8px;border:1px solid #d6ae4f;border-radius:4px;background:#fff;color:#875b00;font:inherit;font-size:12px;cursor:pointer}.dependency-state button:disabled{opacity:.55}.service-notice{margin:6px 0 0;color:#16803b;font-size:12px;text-align:right}
@container (max-width:520px){.mini-tabs{gap:14px}.mini-tabs button{min-width:0}.mini-tabs b{display:none}.tab-label{font-size:12px}.lan-quick-access{grid-template-columns:28px minmax(0,1fr) auto}.access-host{display:none}.access-copy-menu{grid-column:2/4;justify-self:start}.folder-list>button{grid-template-columns:32px minmax(0,1fr) 13px}.protocols{grid-column:2}.folder-list>button>svg{grid-column:3;grid-row:1/3}}
</style>
