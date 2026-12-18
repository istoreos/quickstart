<!-- DESIGN ONLY: explicit scope before destructive disk preparation. -->
<template>
 <section data-disk-adjust>
  <h2>{{stage===1?'如何调整这块硬盘？':'清空整盘重新准备'}}</h2>
  <p>{{drive.id.toUpperCase()}} · {{diskCapacity(drive)}} · {{drive.model}}</p>
  <template v-if="stage===1">
   <div class="adjust-choice"><strong>保留其他分区</strong><p>从布局中选择一个分区或未分配范围。删除旧分区需先应用，再使用释放的空间。</p><button class="primary" @click="$emit('layout')">选择分区或空闲空间</button></div>
   <div class="adjust-choice"><strong>清空整盘重新准备</strong><p>删除这块盘上的全部分区和文件，重新创建普通 EXT4 文件存储。</p><p v-if="issue" role="status">{{issue}}</p><button :disabled="!!issue" @click="stage=2">设置整盘文件存储</button></div>
   <ul v-if="mounted.length"><li v-for="p in mounted" :key="p.id"><button @click="$emit('part',p.id)">查看 {{p.id}} · {{p.mount}} ›</button></li></ul>
  </template>
  <template v-else>
   <p class="sw-note warning">将清空 {{drive.id}} 的全部分区和文件；其他硬盘保留。请先备份，失败不承诺自动回滚。</p>
   <ul><li v-for="p in drive.parts" :key="p.id">{{p.id}} · {{p.size}} GiB · {{p.kind==='free'?'未分配':p.fs}}</li></ul>
   <StorageMountFieldsPrototype v-model="path" :recommended="recommended" :issue="pathIssue" />
   <label class="adjust-target">输入 {{drive.id}} 确认整盘<input v-model="typed" aria-label="输入整盘名称确认" /></label>
   <label class="sw-check"><input v-model="ack" type="checkbox" />我已备份所需文件，确认清空整块硬盘。</label>
   <p v-if="issue||error" role="alert">{{issue||error}}</p>
  </template>
  <footer><button @click="direct?$emit('close'):stage===2?stage=1:$emit('close')">{{stage===2?'返回':'取消'}}</button><button v-if="stage===2" class="danger" :disabled="!!issue||!!pathIssue||typed!==drive.id||!ack" @click="submit">清空并重新准备</button></footer>
 </section>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import {resetDiskIssue,queueResetDisk,mountPathIssue,type Drive} from './storageWorkbenchPrototype'
import {diskCapacity} from './storageDiskIdentityPrototype'
import StorageMountFieldsPrototype from './StorageMountFieldsPrototype.vue'
const props=defineProps<{drive:Drive;direct?:boolean}>(),emit=defineEmits<{close:[];layout:[];part:[id:string];planned:[]}>()
const stage=ref(props.direct?2:1),recommended='/mnt/'+props.drive.id+(/\d$/.test(props.drive.id)?'p1':'1'),path=ref(recommended),typed=ref(''),ack=ref(false),error=ref('')
const issue=computed(()=>resetDiskIssue(props.drive)),pathIssue=computed(()=>mountPathIssue(path.value,props.drive.parts)),mounted=computed(()=>props.drive.parts.filter(p=>p.mount&&!p.protected))
function submit(){if(issue.value||pathIssue.value||!ack.value||typed.value!==props.drive.id)return;if(queueResetDisk(props.drive,path.value))emit('planned');else error.value='当前状态已变化，请重新核对。'}
</script>
<style scoped>
[data-disk-adjust] .adjust-target{display:grid;gap:7px;margin:16px 0}[data-disk-adjust] .adjust-target input{box-sizing:border-box;width:100%;padding:9px;color:inherit;background:var(--sw-panel,var(--c-panel,#fff));border:1px solid var(--sw-line,var(--c-line,#dce2ea));border-radius:5px}[data-disk-adjust] .sw-check{display:flex;align-items:flex-start;gap:8px;font-size:12px;line-height:1.7;margin:12px 0}[data-disk-adjust] .sw-check input{flex:none;margin-top:4px}[data-disk-adjust] footer{display:flex;justify-content:flex-end;gap:8px;margin-top:20px}.adjust-choice{padding:16px 0;border-top:1px solid var(--sw-line,var(--c-line,#dce2ea))}.adjust-choice p{font-size:12px;color:var(--sw-muted,var(--c-muted,#64748b));line-height:1.7}.adjust-choice strong{font-size:14px}[data-disk-adjust] ul{padding-left:20px;font-size:12px;line-height:1.8;overflow-wrap:anywhere}
</style>
