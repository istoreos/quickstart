<template>
 <NetworkWidgetDialog title="沙箱模式" @close="$emit('close')">
  <div class="storage-sandbox-modal">
   <div class="ssb-modal-body">
    <template v-if="legacyOrdinary&&canManage"><p class="storage-sandbox-legacy-note">当前使用普通 EXT4 沙箱，不提供 LVM 恢复点。下列操作沿用原有沙箱业务。</p><div class="storage-sandbox-legacy"><SandboxEnvironment :Close="close" /></div></template>
    <StorageSandboxFlow v-else ref="flow" :resources="resources" :can-manage="canManage" :blocked="!!readPending().key" @released="close" @status="observed" @pools="pools" @task="task" />
   </div>
   <footer v-if="!legacyOrdinary||!canManage" class="ssb-footer"><button @click="back">{{flow?.actionLabel==='开启沙箱'?'取消':'返回'}}</button><button v-if="flow?.actionLabel" class="primary" :disabled="flow.actionDisabled" @click="flow.submit()">{{flow.actionLabel}}</button></footer>
  </div>
 </NetworkWidgetDialog>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import {useRouter} from 'vue-router'
import NetworkWidgetDialog from '../home/NetworkWidgetDialog.vue'
import SandboxEnvironment from '../components/action-sandboxenvironment/index.vue'
import StorageSandboxFlow from './StorageSandboxFlow.vue'
import {useStorageQuery} from './useStorageQuery'
import {readPending} from './ext4Pending'
import {readSandboxPending} from './sandboxPending'
import type {SandboxStatus} from './sandboxClient'
const emit=defineEmits<{close:[]}>(),router=useRouter(),flow=ref<InstanceType<typeof StorageSandboxFlow>>(),query=useStorageQuery(),legacyOrdinary=ref(false)
const resources=computed(()=>query.state.snapshot?.resources||[]),canManage=computed(()=>query.state.readState==='fresh'&&!!query.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready'))
function observed(status:SandboxStatus){legacyOrdinary.value=status.readState==='fresh'&&status.current?.kind==='ordinary-ext4'&&!status.association&&!readSandboxPending()}
function close(){emit('close')}
function back(){if(flow.value?.back())return;close()}
function pools(){close();void router.push({path:'/storage',query:{tab:'pools'}})}
function task(id:string){close();void router.push({path:'/storage',query:{tab:'jobs',task:id}})}
</script>
<style>
.network-dialog:has(.storage-sandbox-modal)>.network-dialog-body{padding:0}.storage-sandbox-modal{--storage-panel:var(--c-panel,#fff);--storage-soft:var(--c-soft,#f3f6fa);--storage-text:var(--c-text,#263143);--storage-muted:var(--c-muted,#6d788b);--storage-line:var(--c-line,#dfe5ee);--storage-accent:var(--c-accent,#5768d8);color:var(--storage-text);max-height:calc(100dvh - 170px);display:flex;flex-direction:column;min-height:0}.ssb-modal-body{padding:22px 24px;overflow:auto;overscroll-behavior:contain;min-height:0;flex:1}.storage-sandbox-modal>.ssb-footer{padding:15px 24px;border-top:1px solid var(--storage-line);flex-shrink:0}.storage-sandbox-modal>.ssb-footer>button{font:inherit;border:1px solid var(--storage-line);color:inherit;background:var(--storage-panel);border-radius:7px;padding:8px 14px}.storage-sandbox-modal button:disabled{opacity:.5;cursor:not-allowed}.storage-sandbox-legacy-note{font-size:12px;line-height:1.8;color:var(--storage-muted)}@media(max-width:450px){.ssb-modal-body{padding:18px}.storage-sandbox-modal>.ssb-footer{padding:14px 18px}}
/* Embedded legacy content must not bring its full-screen shell into this dialog.
   Its scoped rules and native LuCI buttons otherwise outrank the dialog adapter. */
.storage-sandbox-modal .storage-sandbox-legacy #actioner{position:static!important;display:block!important;width:100%!important;height:auto!important;overflow:visible!important}
.storage-sandbox-modal .storage-sandbox-legacy .bg,.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns_header{display:none!important}
.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns{width:100%!important;background:transparent!important;color:inherit}
.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns_body{padding:0!important;min-height:0!important}
.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns_footer{padding:14px 0 0!important;font-size:14px!important;gap:8px;justify-content:flex-end}
.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns_footer button{font:inherit;min-height:44px!important;margin:0!important;flex:1;min-width:88px}
@media(max-width:450px){.storage-sandbox-modal .storage-sandbox-legacy .actioner-dns_footer button{flex-basis:calc(50% - 4px)}}
</style>
