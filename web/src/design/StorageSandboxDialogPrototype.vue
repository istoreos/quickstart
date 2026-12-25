<!-- DESIGN ONLY. Home keeps a centered, lightweight modal with the same sandbox flow. -->
<template>
 <NetworkWidgetDialog title="沙箱模式" @close="$emit('close')">
  <div class="sw ssb-modal"><div class="ssb-modal-body"><StorageSandboxPrototype ref="flow" @pools="pools" @released="$emit('close')" /></div><footer class="ssb-footer"><span>交互原型 · 仅内存演示</span><button @click="back">{{flow?.actionLabel==='开启沙箱'?'取消':'返回'}}</button><button v-if="flow?.actionLabel" class="primary" :disabled="flow.actionDisabled" @click="flow.submit()">{{flow.actionLabel}}</button></footer></div>
 </NetworkWidgetDialog>
</template>
<script setup lang="ts">
import {ref} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import StorageSandboxPrototype from './StorageSandboxPrototype.vue'
import {seedPoolReview} from './storagePoolsReviewPrototype'
import type {ReviewPool,ReviewVolume} from './storagePoolsReviewPrototype'
import {sandbox,sandboxCandidates} from './storageSandboxPrototype'
import {workbench} from './storageWorkbenchPrototype'
const props=defineProps<{ensureCandidate?:boolean}>(),emit=defineEmits<{close:[]}>(),route=useRoute(),router=useRouter(),flow=ref<InstanceType<typeof StorageSandboxPrototype>>()
if(route.query['sandbox-demo']==='1'&&!workbench.pools.some(p=>p.volumes.some(v=>v.id==='sandbox-space')))seedPoolReview(typeof route.query['pool-scene']==='string'&&(route.query['pool-scene'].startsWith('sandbox-restore-')||route.query['pool-scene'].startsWith('sandbox-commit-')||route.query['pool-scene']==='sandbox-reset-mount-config'||route.query['pool-scene']==='sandbox-running')?route.query['pool-scene']:'sandbox-ready',true)
if(props.ensureCandidate&&!sandbox.volume&&!sandboxCandidates().length){const pool=workbench.pools.find(item=>item.owner==='系统') as ReviewPool|undefined;if(pool){const volume:ReviewVolume={id:'sandbox-space',name:'我的沙箱',kind:'文件卷（LVM）',size:4,used:0,fileKnown:false,attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:'none',trusted:true,steps:[]}};pool.volumes.push(volume)}}
function back(){if(flow.value?.back())return;emit('close')}
function pools(){emit('close');void router.push({path:'/storage',query:{...route.query,'sandbox-demo':undefined,review:'pools',tab:'pools'}})}
</script>
<style src="./storageWorkbenchPrototype.css"></style>
<style>
.network-dialog:has(.ssb-modal)>.network-dialog-body{padding:0!important}.sw.ssb-modal{padding:0;margin:0;max-width:none;max-height:calc(100dvh - 170px);display:flex;flex-direction:column;min-height:0}.ssb-modal-body{overflow:auto;overscroll-behavior:contain;min-height:0;padding:22px 24px;flex:1}.ssb-modal>.ssb-footer{padding:15px 24px;border-top:1px solid var(--sw-line);flex-shrink:0}.ssb-modal>.ssb-footer>span{color:var(--sw-muted);font-size:11px}.ssb-modal .ssb{outline:0}@media(max-width:450px){.ssb-modal-body{padding:18px}.ssb-modal>.ssb-footer{padding:14px 18px}}
</style>
