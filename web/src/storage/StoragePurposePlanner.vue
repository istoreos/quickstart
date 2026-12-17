<template>
 <section data-storage-purpose-planner>
  <nav class="storage-purpose-steps" aria-label="设置步骤"><span v-for="(label,index) in ['选择用途','分配空间','核对规划']" :key="label" :class="{active:step===index+1}">{{index+1}} {{label}} <span v-if="index<2" aria-hidden="true">›</span></span></nav>
  <h3>{{ $gettext(step===1?'这块空间准备怎么用？':step===2?'安排所需空间':'检查这份规划') }}</h3><p class="storage-muted">{{resource.currentPath}} · {{capacityLabel(resource.capacity.blockBytes)}}</p>
  <template v-if="step===1"><div class="storage-purpose-choices"><button :class="{active:mode==='files'}" :aria-pressed="mode==='files'" @click="mode='files'"><strong>{{ $gettext(existing?'保留已有文件并使用':'普通文件存储') }}</strong><small>{{ $gettext(existing?'沿用 EXT4，仅处理挂载，不格式化。':'用于文件、共享和下载，直接使用 EXT4。') }}</small></button><button :class="{active:mode==='custom'}" :aria-pressed="mode==='custom'" @click="selectCustom"><strong>{{ $gettext(existing?'清空后重新规划':'按用途划分空间') }}</strong><small>{{ $gettext("可组合普通文件、LightHost 主机及系统应用存储。") }}</small></button></div><template v-if="mode==='custom'"><h3>{{ $gettext("需要哪些存储能力？") }}</h3><div class="storage-purpose-choices storage-purpose-subchoices"><button v-for="item in customChoices" :key="item.id" :class="{active:customPurpose===item.id}" :aria-pressed="customPurpose===item.id" :disabled="!!customIssue(item.id)" @click="setCustom(item.id)"><strong>{{item.name}}</strong><small>{{customIssue(item.id)||item.description}}</small></button></div><p v-if="existing" class="storage-notice">{{ $gettext("这不是无损升级。重新规划会清空所选空间，请先备份已有文件。") }}</p></template></template>
  <template v-else-if="step===2"><template v-if="mode==='custom'"><label class="storage-purpose-reserve"><input type="checkbox" v-model="uses[0].enabled">{{ $gettext("也保留普通文件存储") }}</label><p v-if="uses[0].enabled" class="storage-muted">{{ $gettext("这是重新划分后的新 EXT4 区域，不会自动保留原文件。") }}</p><div v-for="use in uses.filter(u=>u.enabled)" :key="use.purpose" class="storage-purpose-size"><strong>{{ $gettext(names[use.purpose]) }}</strong><p v-if="purposeIssue(use.purpose)" class="storage-muted">{{purposeIssue(use.purpose)}}</p><label v-if="use===uses.filter(u=>u.enabled).at(-1)"><input v-model="use.remaining" type="checkbox">{{ $gettext("分配全部剩余空间") }}</label><label v-if="!use.remaining" class="storage-field">{{ $gettext("容量（MiB）") }}<input v-model="use.mib" type="number" min="16" step="1" :aria-label="names[use.purpose]+'容量（MiB）'"></label></div><div class="storage-purpose-map"><span v-for="use in selectedUses" :key="use.purpose" :class="use.purpose" :style="{flexGrow:use.remaining?remainingWeight:Number(use.bytes||1)}">{{ $gettext(names[use.purpose]) }}<br>{{ $gettext(use.remaining?'剩余空间':capacityLabel(use.bytes)) }}</span></div><details><summary>{{ $gettext("管理方式与实际预留") }}</summary><p class="storage-muted">{{ $gettext("主机和系统应用分别由各自的 VG / thin-pool 管理，实际预留在统一核对时计算。此规划准备存储区域，管理卷和应用接入需随后在所属模块完成。") }}</p></details></template><p v-else>{{ $gettext(existing?'保留当前文件与 UUID，不更改分区。':'所选范围用于普通 EXT4 文件存储。') }}</p><label v-if="needsMount" class="storage-field">{{ $gettext("挂载目录") }}<input v-model.trim="mountPoint" pattern="/mnt/.+" aria-label="普通文件区挂载目录"></label></template>
  <template v-else><div class="storage-purpose-map"><span v-for="use in selectedUses" :key="use.purpose" :class="use.purpose" :style="{flexGrow:use.remaining?remainingWeight:Number(use.bytes||1)}">{{ $gettext(names[use.purpose]) }}<br>{{ $gettext(use.remaining?'剩余空间':capacityLabel(use.bytes)) }}</span></div><p :class="{'storage-notice':!preserve&&resource.kind!=='unallocated-range'}">{{ $gettext(preserve?'保留已有文件，仅加入挂载规划。':resource.kind==='unallocated-range'?'仅使用所选未分配范围；同盘其他分区与其他硬盘保留。':'仅重新准备所选范围；其中的现有内容将被清空。同盘其他分区和其他硬盘保留。') }}</p><p v-if="needsMount">{{ $gettext("挂载位置：") }}{{mountPoint}}</p><p class="storage-muted">{{ $gettext("此处只加入待执行。统一核对时再次检查身份、能力、空间和清空范围；执行失败不承诺自动回滚。") }}</p></template>
  <p v-if="error" class="storage-notice" role="alert">{{error}}</p><div class="storage-purpose-actions"><button @click="step>1?step--:$emit('close')">{{ $gettext(step>1?'上一步':'取消') }}</button><button :disabled="blocked||!fresh" @click="advance">{{ $gettext(step===3?'加入待执行':'下一步') }}</button></div>
 </section>
</template>
<script setup lang="ts">
import {useGettext} from "/@/plugins/i18n"
const {$gettext}=useGettext()
import {computed,ref,watch} from 'vue'
import {capacityLabel,type StorageResource,type StorageSnapshot} from './types'
import type {PurposeDraft,PurposeUse} from './layoutClient'
const props=defineProps<{resource:StorageResource;filesystem?:StorageResource;fresh:boolean;blocked:boolean;capabilities:StorageSnapshot['capabilities']}>(),emit=defineEmits<{stage:[draft:PurposeDraft];close:[]}>()
const existing=computed(()=>props.filesystem?.filesystem==='ext4'||props.resource.filesystem==='ext4'),step=ref(1),mode=ref('files'),mountPoint=ref(props.filesystem?.mounts[0]||props.filesystem?.details?.configuredMount||'/mnt/'+(props.resource.currentPath.split('/').at(-1)||'files').replace(/[^A-Za-z0-9_-]/g,'-')),error=ref('')
const names={files:'普通文件存储',host:'LightHost 主机存储',apps:'系统应用存储'}
const uses=ref<{purpose:PurposeUse['purpose'];enabled:boolean;remaining:boolean;mib:string}[]>([{purpose:'files',enabled:true,remaining:true,mib:'1024'},{purpose:'host',enabled:false,remaining:false,mib:'1024'},{purpose:'apps',enabled:false,remaining:true,mib:'1024'}])
type CustomPurpose='host'|'apps'|'both'
const customPurpose=ref<CustomPurpose>('both'),customChoices=[{id:'host' as const,name:'LightHost 主机存储',description:'主机磁盘由 LightHost / Incus 管理。'},{id:'apps' as const,name:'系统应用存储',description:'按需创建 Docker 数据卷、LightHost 管理卷。'},{id:'both' as const,name:'主机与应用组合',description:'分别安排空间，彼此独立管理。'}]
function customIssue(value:CustomPurpose){return value==='both'?purposeIssue('host')||purposeIssue('apps'):purposeIssue(value)}
function setCustom(value:CustomPurpose){customPurpose.value=value;uses.value[0].enabled=false;uses.value[0].remaining=false;uses.value[1].enabled=value!=='apps';uses.value[1].remaining=value==='host';uses.value[2].enabled=value!=='host';uses.value[2].remaining=true}
function selectCustom(){if(mode.value!=='custom'){setCustom(customPurpose.value);mode.value='custom'}}
watch(()=>uses.value.filter(u=>u.enabled).map(u=>u.purpose).join(','),()=>{const enabled=uses.value.filter(u=>u.enabled);for(const use of enabled.slice(0,-1))use.remaining=false})
const preserve=computed(()=>mode.value==='files'&&existing.value),needsMount=computed(()=>mode.value==='files'||uses.value.some(u=>u.enabled&&u.purpose==='files'))
const selectedUses=computed<PurposeUse[]>(()=>mode.value==='files'?[{purpose:'files',remaining:true}]:uses.value.filter(u=>u.enabled).map(u=>({purpose:u.purpose,...(u.remaining?{remaining:true}:{bytes:/^[1-9]\d*$/.test(u.mib)?String(BigInt(u.mib)*1048576n):'0'})})))
const remainingWeight=computed(()=>Math.max(1,Number(props.resource.capacity.blockBytes||1)-selectedUses.value.reduce((n,u)=>n+Number(u.bytes||0),0)))
function purposeIssue(purpose:PurposeUse['purpose']){const required=purpose==='files'?['partition','ext4','mount']:purpose==='host'?['lvm','thin','lighthost']:['lvm','thin','ext4'];for(const key of required){const c=props.capabilities.find(c=>c.feature===key);if(!c||c.state!=='ready')return c?.message||'系统未提供可信的所需能力结果。'}return ''}
function advance(){
 if(props.blocked||!props.fresh)return
 error.value=''
 if(mode.value==='custom'&&customIssue(customPurpose.value)){error.value=customIssue(customPurpose.value);return}
 const selected=selectedUses.value
 if(step.value>=2){
  const issue=preserve.value?(props.capabilities.find(c=>c.feature==='mount')?.state==='ready'?'':'挂载能力尚未确认。'):selected.map(u=>purposeIssue(u.purpose)).find(Boolean)
  if(issue){error.value=issue;return}
  if(!selected.length){error.value='请至少选择一种用途。';return}
  if(selected.some((u,i)=>u.remaining&&i!==selected.length-1)){error.value='全部剩余空间只能分配给最后一种用途。';return}
  if(selected.some(u=>!u.remaining&&BigInt(u.bytes||0)<16777216n)){error.value='容量须为至少 16 MiB 的整数。';return}
  const assigned=selected.reduce((n,u)=>n+BigInt(u.bytes||0),0n)
  if(!preserve.value&&(!props.resource.capacity.blockBytes||assigned>BigInt(props.resource.capacity.blockBytes))){error.value='所选容量不足或尚未核实，请调整规划。';return}
  if(needsMount.value&&!/^\/mnt\/.+/.test(mountPoint.value)){error.value='挂载目录须位于 /mnt 下。';return}
 }
 if(step.value<3){step.value++;return}
 emit('stage',{kind:'prepare-purpose-layout',resourceId:props.resource.id,keepExisting:preserve.value,uses:selected,...(needsMount.value?{mountPoint:mountPoint.value}:{})})
}
</script>
