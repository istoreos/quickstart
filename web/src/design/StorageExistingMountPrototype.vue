<!-- DESIGN ONLY: mount states inside the original A detail language. -->
<template>
 <section class="spr-resource-overview spr-mount-flow">
  <span class="spr-eyebrow">{{disk.id.toUpperCase()}} · {{part.id}}</span>
  <template v-if="stage==='result'"><h2>{{operation==='unmount'?'卸载完成':'挂载成功'}}</h2><p class="spr-context">{{operation==='unmount'?'文件和原开机挂载配置保留，退出不会自动重新挂载。':'原文件已保留，挂载位置与所选开机策略已记录。'}}所有操作仅为内存演示。</p></template>
  <template v-else>
   <h2>{{operation==='unmount'?'卸载文件系统':stage==='review'?'核对挂载':'挂载并保留文件'}}</h2>
   <dl class="spr-facts"><dt>所选空间</dt><dd>{{part.id}} · {{capacity(part.size)}}</dd><dt>文件系统</dt><dd>{{part.fs}}</dd><dt>{{operation==='unmount'?'挂载位置':'文件占用'}}</dt><dd>{{operation==='unmount'?part.mount:capacity(part.used)+' / '+capacity(part.filesystemSize??part.size)}}</dd><template v-if="stage==='review'&&operation==='mount'"><dt>挂载位置</dt><dd>{{path}}</dd><dt>开机自动挂载</dt><dd>{{autoMount?'启用':'不启用，仅本次挂载'}}</dd></template></dl>
   <form v-if="operation==='mount'&&stage==='edit'" @submit.prevent="review">
    <fieldset><legend>挂载位置</legend><label class="spr-choice"><input v-model="mode" type="radio" value="auto" />自动生成（推荐）</label><label class="spr-choice"><input v-model="mode" type="radio" value="manual" />手动设置</label><p v-if="mode==='auto'" class="spr-context">{{recommended}}</p><label v-else class="spr-field">挂载点<input v-model.trim="path" aria-label="挂载点" placeholder="/mnt/my-files" /></label><button v-if="part.mountConfig?.path" type="button" class="spr-link" @click="mode='manual';path=part.mountConfig!.path">沿用原目录 {{part.mountConfig.path}}</button></fieldset>
    <label class="spr-choice"><input v-model="autoMount" type="checkbox" />开机自动挂载</label>
    <p v-if="issue||pathIssue" class="spr-context" role="status">{{issue||pathIssue}}</p>
    <button type="submit" class="primary spr-main-action" :disabled="!!issue||!!pathIssue">核对挂载</button>
   </form>
   <template v-else><p class="spr-context">{{operation==='unmount'?'仅本次卸载；保留分区、文件、UUID 和已有开机挂载配置。':'保留现有分区、文件和 UUID；按所选目录与开机策略记录配置。'}}</p>
    <label class="spr-choice"><input v-model="ack" type="checkbox" />{{operation==='unmount'?'我确认中断此目录访问，仅本次卸载。':'我已核对来源和挂载位置，保留已有文件。'}}</label>
    <p v-if="error||issue||pathIssue" class="spr-context" role="status">{{error||issue||pathIssue}}</p>
    <button class="primary spr-main-action" :disabled="busy||!ack||!!issue||!!pathIssue" @click="apply">{{busy?'正在核对…':operation==='unmount'?'仅本次卸载':'确认挂载'}}</button>
   </template>
  </template>
 <button v-if="part.mountConfigState" class="spr-section-link" @click="emit('settings')">系统挂载设置 <span>›</span></button>
 </section>
</template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useRoute} from 'vue-router'
import {previewMountName,type MountNameResult} from './storageMountNamePrototype'
import {existingMountIssue,applyExistingMount} from './storageExistingMountPrototype'
import {mountPathIssue,type Drive,type Part} from './storageWorkbenchPrototype'
import {reviewCapacity as capacity} from './storagePoolsReviewPrototype'
const props=defineProps<{disk:Drive;part:Part;operation:'mount'|'unmount'}>(),emit=defineEmits<{close:[];settings:[];complete:[]}>()
const stage=ref<'edit'|'review'|'result'>(props.operation==='unmount'?'review':'edit'),mode=ref('auto'),path=ref(props.part.mountConfig?.path||''),autoMount=ref(props.part.mountConfig?.enabled??true),ack=ref(false),busy=ref(false),error=ref('')
const route=useRoute(),automatic=ref<MountNameResult>({state:'checking',path:'',reason:'正在生成挂载目录…'}),recommended=computed(()=>automatic.value.path||automatic.value.reason)
let namingVersion=0
watch(()=>[props.disk.serial,props.part.id],async()=>{const current=++namingVersion;automatic.value={state:'checking',path:'',reason:'正在生成挂载目录…'};const result=props.part.mountConfig?.path?{state:'ready' as const,path:props.part.mountConfig.path,reason:''}:await previewMountName(props.disk,props.part.id,String(route.query['mount-name']||'ready'));if(current===namingVersion){automatic.value=result;if(mode.value==='auto')path.value=result.path}},{immediate:true})
const issue=computed(()=>existingMountIssue(props.disk,props.part)),pathIssue=computed(()=>props.operation==='mount'?(mode.value==='auto'&&automatic.value.state!=='ready'?automatic.value.reason:mountPathIssue(path.value,props.part)):'')
watch([path,autoMount],()=>{ack.value=false})
watch(mode,value=>{if(value==='auto')path.value=automatic.value.path})
function review(){if(issue.value||pathIssue.value)return;ack.value=false;stage.value='review'}
async function apply(){if(busy.value||!ack.value||issue.value||pathIssue.value)return;busy.value=true;try{error.value=await applyExistingMount(props.disk,props.part,props.operation,path.value,autoMount.value);if(!error.value){stage.value='result';emit('complete')}}finally{busy.value=false}}
defineExpose({back(){if(busy.value)return;if(stage.value==='review'&&props.operation==='mount'){stage.value='edit';return}emit('close')}})
</script>
<style scoped>
.spr-mount-flow fieldset{border:0;padding:0;margin:24px 0}.spr-mount-flow legend{font-size:13px;margin-bottom:10px}.spr-choice{display:flex;align-items:flex-start;gap:8px;font-size:12px;margin:14px 0}.spr-choice input{flex:none;accent-color:var(--sw-accent);margin-top:3px}.spr-mount-flow form>.spr-main-action{width:100%;min-height:44px}.spr-mount-flow>button{margin-top:14px}@media(max-width:540px){.spr-mount-flow fieldset .spr-choice{min-height:36px}}
</style>
