<template>
  <section class="home-editor">
    <h2>{{en?'Homepage preferences':'首页设置'}}</h2>
    <p>{{en?'Rust saves independently. Import copies the Go configuration; later changes are not synchronized.':'Rust 独立保存。导入只复制 Go 配置，此后的编辑不会自动同步。'}}</p>
    <p v-if="notice" role="status">{{notice}}</p>
    <p v-if="failure" role="alert">{{failure==='conflict'?(en?'Configuration changed. Reload before saving.':'配置已变化，请重新加载后保存。'):(en?'Operation failed or its outcome is unknown. Reload to inspect the current configuration.':'操作失败或结果尚未确定，请重新加载检查当前配置。')}} ({{failure}})</p>
    <p v-if="progress" role="status">{{progress}}</p>
    <button type="button" @click="reload">{{en?'Reload':'重新加载'}}</button>
    <fieldset v-for="domain in visibleDomains" :key="domain">
      <legend>{{domain==='layout'?(en?'Layout':'布局'):(en?'Favorites and links':'收藏与链接')}}</legend>
      <p>{{snap(domain)?.state|| (en?'Unavailable':'暂不可用')}}</p>
      <p v-if="dirty[domain]">{{en?'Unsaved changes':'有未保存的修改'}}</p>
      <template v-if="domain==='layout'&&draft.layout">
        <ol><li v-for="(row,index) in draft.layout.rows" :key="row.id">
          {{row.id}} · {{row.template}}
          <button type="button" :disabled="!writable(domain)||index===0" @click="reorder(Number(index),-1)">↑</button>
          <button type="button" :disabled="!writable(domain)||index===draft.layout.rows.length-1" @click="reorder(Number(index),1)">↓</button>
          <label>{{en?'Height':'高度'}} <input type="number" min="1" max="1600" v-model.number="row.height" :disabled="!writable(domain)" @input="dirty.layout=true"></label>
        </li></ol>
      </template>
      <template v-if="domain==='launcher'&&draft.launcher">
        <ul><li v-for="(id,index) in draft.launcher.favorites" :key="id">{{favoriteName(id)}} <button type="button" :disabled="!writable(domain)" @click="draft.launcher.favorites.splice(index,1);dirty.launcher=true">{{en?'Remove':'移除'}}</button></li></ul>
        <label>{{en?'Installed app':'已安装应用'}} <select v-model="favorite" :disabled="!writable(domain)"><option value="">—</option><option v-for="app in appRows" :key="app.name" :value="app.name">{{app.title||app.name}}</option></select></label>
        <button type="button" :disabled="!writable(domain)||!favorite||draft.launcher.favorites.length>=24" @click="addFavorite">{{en?'Pin':'收藏'}}</button>
        <ul><li v-for="(link,index) in draft.launcher.links" :key="link.id">{{link.name}} · {{link.url}} <button type="button" :disabled="!writable(domain)||draft.launcher.favorites.includes(link.id)||draft.launcher.favorites.length>=24" @click="pin(link.id)">{{en?'Pin':'收藏'}}</button><button type="button" :disabled="!writable(domain)" @click="removeLink(Number(index),link.id)">{{en?'Remove link':'移除链接'}}</button></li></ul>
        <label>{{en?'Link name':'链接名称'}} <input v-model="linkName" maxlength="64" :disabled="!writable(domain)"></label>
        <label>URL <input v-model="linkURL" maxlength="2048" type="url" :disabled="!writable(domain)"></label>
        <button type="button" :disabled="!writable(domain)||draft.launcher.links.length>=64" @click="addLink">{{en?'Add link':'添加链接'}}</button>
      </template>
      <button type="button" :disabled="!writable(domain)||!dirty[domain]" @click="apply(domain,'configure')">{{en?'Save':'保存'}}</button>
      <button type="button" :disabled="!can(domain,'import')||busy||!editableState(domain)" @click="apply(domain,'import')">{{en?'Import Go copy':'导入 Go 副本'}}</button>
      <template v-if="snap(domain)?.recoveryVersion">
        <p>{{en?'Explicit recovery is required. Inspect the preview before replacing data.':'需要显式恢复。请先检查显示的配置，再选择替换方式。'}}</p>
        <button type="button" :disabled="!can(domain,'recover')||busy||!recoverable(domain)||!snap(domain)?.backupAvailable" @click="apply(domain,'recover')">{{en?'Restore backup':'恢复备份'}}</button>
        <button type="button" :disabled="!can(domain,'recover')||busy||!recoverable(domain)" @click="apply(domain,'reset')">{{en?'Replace damaged configuration with defaults':'将损坏配置重置为默认值'}}</button>
      </template>
    </fieldset>
  </section>
</template>
<script setup lang="ts">
import {computed,onMounted,onUnmounted,reactive,ref,watch} from 'vue'
import type {Operation} from '../backend/capabilities'
import {HomeClient} from './homeClient'
import {moveRow,safeHomeURL,type HomeDomain,type HomeSnapshot} from './homeModel'
const props=defineProps<{layout?:HomeSnapshot,launcher?:HomeSnapshot,apps?:Record<string,any>,allowed:ReadonlySet<Operation>}>()
const emit=defineEmits<{reload:[]}>()
const en=window.vue_lang==='en',domains:HomeDomain[]=['layout','launcher']
const draft=reactive<Record<HomeDomain,any>>({layout:undefined,launcher:undefined}),versions=reactive({layout:'',launcher:''}),dirty=reactive({layout:false,launcher:false})
const busy=ref(false),failure=ref(''),notice=ref(''),progress=ref(''),favorite=ref(''),linkName=ref(''),linkURL=ref('')
let mounted=true
const client=new HomeClient(()=>props.allowed)
const visibleDomains=computed(()=>domains.filter(domain=>props.allowed.has(('home.'+domain+'.read') as Operation)))
const appRows=computed(()=>Array.isArray(props.apps?.apps)?props.apps.apps.slice(0,32):[])
function snap(domain:HomeDomain){return domain==='layout'?props.layout:props.launcher}
function can(domain:HomeDomain,operation:string){return props.allowed.has(('home.'+domain+'.'+operation) as Operation)&&props.allowed.has('home.jobs.read')}
function recoverable(domain:HomeDomain){return !snap(domain)?.recoveryDomain||snap(domain)?.recoveryDomain===domain}
function editableState(domain:HomeDomain){return ['saved','missing'].includes(snap(domain)?.state||'')}
function writable(domain:HomeDomain){return can(domain,'configure')&&!busy.value&&editableState(domain)}
for(const domain of domains)watch(()=>snap(domain),value=>{
  if(!value?.value)return
  if(dirty[domain]&&versions[domain]!==value.version){notice.value=en?'A newer configuration is available; reload to discard your draft.':'配置已有新版本；重新加载将放弃当前草稿。';return}
  if(!dirty[domain]){draft[domain]=JSON.parse(JSON.stringify(value.value));versions[domain]=value.version}
},{immediate:true})
function reload(){if(busy.value)return;dirty.layout=false;dirty.launcher=false;failure.value='';notice.value='';emit('reload')}
function reorder(index:number,delta:number){draft.layout=moveRow(draft.layout,index,delta);dirty.layout=true}
function favoriteName(id:string){return appRows.value.find((a:any)=>a.name===id)?.title||draft.launcher?.links?.find((l:any)=>l.id===id)?.name||id+' ('+(en?'retained; no supported entry':'已保留，当前无可用入口')+')'}
function pin(id:string){if(id&&!draft.launcher.favorites.includes(id)&&draft.launcher.favorites.length<24){draft.launcher.favorites.push(id);dirty.launcher=true}}
function addFavorite(){pin(favorite.value)}
function addLink(){
  const url=safeHomeURL(linkURL.value),name=linkName.value.trim()
  if(!url||!name){failure.value='invalid-link';return}
  const suffix=globalThis.crypto?.randomUUID?.()||Date.now().toString(36)+'-'+Math.random().toString(36).slice(2)
  draft.launcher.links.push({id:'user-link:'+suffix,name,url,glyph:'globe'});dirty.launcher=true;linkName.value='';linkURL.value=''
}
function removeLink(index:number,id:string){draft.launcher.links.splice(index,1);draft.launcher.favorites=draft.launcher.favorites.filter((v:string)=>v!==id);dirty.launcher=true}
async function apply(domain:HomeDomain,kind:'configure'|'import'|'recover'|'reset'){
  if(busy.value)return
  if((kind==='import'||kind==='recover'||kind==='reset')&&!window.confirm(en?'Replace the Rust copy? The Go original will be preserved.':'替换 Rust 配置副本？Go 原配置将保留。'))return
  busy.value=true;failure.value='';notice.value=''
  try{
    const body=kind==='configure'?{version:versions[domain],value:draft[domain]}:kind==='import'?{version:snap(domain)?.version}:{recoveryVersion:snap(domain)?.recoveryVersion}
    await client.apply(domain,kind,body,report=>{if(mounted)progress.value=report.state})
    if(mounted){dirty[domain]=false;emit('reload')}
  }catch(error){if(mounted&&!(error instanceof DOMException&&error.name==='AbortError'))failure.value=error instanceof Error?error.message:'unavailable'}
  finally{if(mounted)busy.value=false}
}
function visibility(){if(document.hidden)client.pause()}
onMounted(()=>document.addEventListener('visibilitychange',visibility))
onUnmounted(()=>{mounted=false;client.close();document.removeEventListener('visibilitychange',visibility)})
</script>
<style scoped>
.home-editor{margin-top:28px}fieldset{margin-top:16px;border:1px solid var(--c-border);padding:12px}label{display:inline-flex;gap:6px;align-items:center;margin:8px}input,select{max-width:100%;min-height:36px}button{margin:4px;min-height:36px}li{padding:6px;overflow-wrap:anywhere}
</style>
