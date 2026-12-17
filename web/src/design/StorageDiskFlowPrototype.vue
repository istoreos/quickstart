<!-- DESIGN ONLY: one advanced disk interaction shell; home keeps centered popups. Memory operations only. -->
<template>
 <Teleport to="body"><div v-show="!suspended" :inert="suspended" class="sw up-flow-shade" @click.self="exit">
  <aside ref="root" class="up-flow sw-inspector" :class="{planning:view==='plan'}" role="dialog" aria-modal="true" aria-labelledby="sw-detail-title" tabindex="-1" data-disk-flow @keydown="key">
   <header><div><small>{{view==='part'?'所在硬盘：'+disk.id.toUpperCase()+' · '+disk.model:disk.id.toUpperCase()+' · '+identityCapacity(disk.size)+' · '+disk.model}}</small><h2 id="sw-detail-title">{{title}}</h2></div><button :aria-label="confirmingRemoval?'取消移除':confirmingExit?'取消退出':'关闭硬盘操作'" :disabled="workbench.busy||(view==='plan'&&manager?.locked)" :title="view==='plan'&&manager?.locked?'请等待当前检查或任务结果':confirmingRemoval?'取消移除':confirmingExit?'取消退出':'关闭硬盘操作'" @click="exit">×</button></header>
   <StorageDiskManagerPrototype v-if="plan" v-show="view==='plan'" ref="manager" :key="plan.key" :drive="disk" :initial-part="plan.part" :intent="plan.intent" :quick-empty="plan.quickEmpty" embedded :suspended="view!=='plan'" :return-label="planBackLabel" @close="leavePlan" @part="showPart" @mount="mountFromResult" @mount-many="mountMany" @pool="openPool" />
   <div v-show="view!=='plan'" ref="body" class="up-flow-body">
    <StorageDiskScopePrototype v-if="scopeVisited" v-show="view==='scope'" ref="scopeView" :disk="disk" :selected="scopePart" @select="scopePart=$event" @whole="startPlan('', 'layout')" @gpt="startPlan('', 'gpt')" />
    <StorageDestinationPrototype v-if="view==='destination'" :target="destinationTarget" />
    <p v-if="view==='pool'&&!pool" class="spr-context">未找到关联存储池，保留当前分区信息；请在所属模块核对。</p>
    <StorageDiskOverviewPrototype ref="overview" v-if="view==='disk'" :disk="disk" @part="showPart" @adjust="chooseSpace" @gpt="startPlan('', 'gpt')" @health="external('health',disk.id)" @raid="external('raid',disk.id)" />
    <StorageResourceOverviewPrototype v-if="part" v-show="view==='part'" :key="part.id" ref="resource" :disk="disk" :part="part" @action="action" />
    <p v-if="view==='mount'&&mountQueue.length>1" class="spr-context">批量挂载 · {{mountIndex+1}} / {{mountQueue.length}} · 逐项核对，不改变分区与文件。</p><StorageExistingMountPrototype v-if="view==='mount'&&part" ref="mountFlow" :key="part.id+operation" :disk="disk" :part="part" :operation="operation" @close="returnFromMount" @complete="mountDone=true" @settings="external('settings',part!.id)" />
    <section v-if="view==='pool'&&pool" class="spr-resource-overview"><span class="spr-eyebrow">{{pool.owner}}管理 · {{pool.source}}</span><h2>{{pool.name}}</h2><p class="spr-context">{{identityCapacity(pool.size)}} 可用预算 · {{pool.volumes.length}} 个卷</p><article v-for="v in pool.volumes" :key="v.id"><h3>{{v.name}}</h3><p class="spr-context">{{identityCapacity(v.size)}} · {{v.prototypeOnly?'设计示例，真实后端待接入':'由所属模块管理'}}</p></article><p v-if="pool.owner==='LightHost'" class="spr-context">专用存储池由 LightHost / Incus 管理，不在这里创建或修改其卷。</p><button @click="external('pool',pool!.source)">进入存储池与卷 ›</button></section>
    <div v-if="view==='mount'&&mountQueue.length>1" class="up-mount-next"><button v-if="!mountDone" :disabled="workbench.busy" @click="nextMount">跳过此项</button><button v-else @click="nextMount">{{mountIndex<mountQueue.length-1?'继续挂载下一项':'返回规划结果'}}</button></div>
   </div>
   <footer v-if="view!=='plan'"><button :disabled="workbench.busy" @click="back">{{detailBackLabel}}</button><button v-if="view==='disk'&&overview?.primary" class="primary sd-primary" :disabled="workbench.busy||!!overview.primary.issue" :aria-describedby="overview.primary.issue?'sdo-primary-reason':undefined" @click="diskPrimary">{{overview.primary.label}}</button><button v-if="view==='scope'&&scopeView?.primary" class="primary sd-primary" :disabled="workbench.busy||!!scopeView.primary.issue" :aria-describedby="scopeView.primary.issue?'dss-reason':undefined" @click="continueScope">{{scopeView.primary.label}}</button><button v-if="view==='part'&&resource?.primary" class="primary sd-primary" :disabled="workbench.busy||!!resource.primary.issue" :aria-describedby="resource.primary.issue?'sd-action-reason':undefined" @click="action(resource.primary.kind)">{{resource.primary.label}}</button></footer>
  </aside>
 </div></Teleport>
</template>
<script setup lang="ts">
import './storageWorkbenchPrototype.css'
import './storagePoolsRefinementPrototype.css'
import {computed,nextTick,onMounted,onUnmounted,reactive,ref,watch} from 'vue'
import {lockStoragePageScroll} from './storageScrollLockPrototype'
import {care} from './storageCarePrototype'
import {workbench,type Drive} from './storageWorkbenchPrototype'
import {identityCapacity} from './storageDiskIdentityPrototype'
import {emptyDiskPrimary} from './storageDiskEntryPrototype'
import type {EditorIntent} from './storageDiskEditorPrototype'
import StorageDiskManagerPrototype from './StorageDiskManagerPrototype.vue'
import StorageDiskScopePrototype from './StorageDiskScopePrototype.vue'
import StorageDestinationPrototype from './StorageDestinationPrototype.vue'
import StorageDiskOverviewPrototype from './StorageDiskOverviewPrototype.vue'
import StorageResourceOverviewPrototype from './StorageResourceOverviewPrototype.vue'
import StorageExistingMountPrototype from './StorageExistingMountPrototype.vue'
const props=defineProps<{disk:Drive;initialPart?:string;initialView?:'summary'|'mount'|'format';initialIntent?:EditorIntent;suspended?:boolean}>(),emit=defineEmits<{close:[];action:[kind:string,id:string];selection:[target:{disk:string;part?:string}]}>()
type View='disk'|'scope'|'part'|'plan'|'mount'|'pool'|'destination'
const view=ref<View>(props.initialView==='mount'?'mount':props.initialPart?'part':'disk'),partId=ref(props.initialPart||props.disk.parts.find(p=>p.kind==='files')?.id||props.disk.parts[0]?.id||''),operation=ref<'mount'|'unmount'>('mount'),poolId=ref(''),returnToPlan=ref(false),mountReturn=ref<View>('part'),plan=ref<{key:number;part:string;intent:EditorIntent;quickEmpty?:boolean}>(),planReturn=ref<View>('part'),root=ref<HTMLElement>(),body=ref<HTMLElement>(),manager=ref<InstanceType<typeof StorageDiskManagerPrototype>>(),mountFlow=ref<InstanceType<typeof StorageExistingMountPrototype>>()
const scopeView=ref<InstanceType<typeof StorageDiskScopePrototype>>(),scopeVisited=ref(false),scopePart=ref(''),destinationTarget=ref('')
const overview=ref<InstanceType<typeof StorageDiskOverviewPrototype>>()
const resource=ref<InstanceType<typeof StorageResourceOverviewPrototype>>()
const part=computed(()=>props.disk.parts.find(p=>p.id===partId.value)),pool=computed(()=>workbench.pools.find(p=>p.id===poolId.value)),title=computed(()=>({disk:'硬盘概览',scope:'调整分区',destination:'LightHost 管理入口',part:part.value?.kind==='free'?'未分配空间':part.value?part.value.id+' · '+(care.aliases[part.value.id]||part.value.partitionName||part.value.name):'资源已变化',plan:plan.value?.intent==='gpt'?'规划 GPT 分区':'规划分区',mount:operation.value==='mount'?'挂载文件系统':'卸载文件系统',pool:'关联存储池'}[view.value]))
// Detail navigation reports its current resource without reopening the shell.
const currentSelection=computed(()=>{
 const id=view.value==='disk'?'':view.value==='scope'?scopePart.value:view.value==='plan'?plan.value?.part||'':partId.value
 return {disk:props.disk.id,part:props.disk.parts.some(p=>p.id===id)?id:undefined}
})
watch(currentSelection,target=>emit('selection',target),{immediate:true})
const confirmingRemoval=computed(()=>view.value==='plan'&&!!manager.value?.removalOpen)
const confirmingExit=computed(()=>view.value==='plan'&&!!manager.value?.exitOpen)
const planBackLabel=computed(()=>planReturn.value==='scope'?'返回空间选择':planReturn.value==='disk'?'返回硬盘概览':props.disk.parts.find(p=>p.id===plan.value?.part)?.kind==='free'?'返回未分配空间':plan.value?.part===props.disk.id?'返回文件系统信息':'返回分区信息')
const mountQueue=ref<string[]>([]),mountIndex=ref(0),mountDone=ref(false)
const frames=reactive<{view:View;part:string;scroll:number;focus:HTMLElement|null}[]>([])
const detailBackLabel=computed(()=>view.value==='disk'||view.value==='mount'?'返回':returnToPlan.value&&plan.value?'返回规划结果':frames.at(-1)?.view==='scope'?'返回空间选择':'返回硬盘概览')
function push(){frames.push({view:view.value,part:partId.value,scroll:body.value?.scrollTop||0,focus:document.activeElement as HTMLElement})}
async function restore(){const f=frames.pop();if(!f){view.value='disk';return}view.value=f.view;partId.value=f.part;if(f.view==='part'&&!props.disk.parts.some(p=>p.id===f.part)){view.value='disk';partId.value=''};await nextTick();if(body.value)body.value.scrollTop=f.scroll;if(f.focus?.isConnected&&f.focus.getClientRects().length)f.focus.focus({preventScroll:true});else if(f.view==='scope')body.value?.querySelector<HTMLElement>('[data-scope-part="'+CSS.escape(scopePart.value)+'"]')?.focus({preventScroll:true});else if(f.view==='disk')(root.value?.querySelector<HTMLElement>(':scope > footer .sd-primary')||root.value)?.focus({preventScroll:true});else root.value?.focus({preventScroll:true})}
function showPart(id:string){if(view.value==='plan'){returnToPlan.value=true;view.value='part';partId.value=id}else{push();view.value='part';partId.value=id}void nextTick(()=>{if(body.value)body.value.scrollTop=0})}
function diskPrimary(){const action=overview.value?.primary;if(!action||action.issue||workbench.busy)return;if(action.kind==='manage')chooseSpace();else startPlan('',action.kind==='gpt'?'gpt':'setup',action.kind==='gpt')}
function chooseSpace(){const quick=emptyDiskPrimary(props.disk);if(quick){if(!quick.issue&&!workbench.busy)startPlan('',quick.kind==='gpt'?'gpt':'setup',quick.kind==='gpt');return}push();scopeVisited.value=true;if(!props.disk.parts.some(p=>p.id===scopePart.value))scopePart.value=props.disk.parts.find(p=>p.kind==='free')?.id||props.disk.parts.find(p=>p.kind==='files'&&!p.protected)?.id||props.disk.parts[0]?.id||'';view.value='scope';void nextTick(()=>{if(body.value)body.value.scrollTop=0})}
function continueScope(){const selected=props.disk.parts.find(p=>p.id===scopePart.value),action=scopeView.value?.primary;if(!selected||!action||action.issue||workbench.busy)return;if(action.kind==='gpt'){startPlan('', 'gpt');return}if(action.kind==='plan'){startPlan(selected.id,selected.kind==='free'?'setup':'layout');return}if(action.kind==='raid'){external('raid',selected.id);return}push();partId.value=selected.id;if(action.kind==='host'){destinationTarget.value='host:'+selected.id;view.value='destination'}else{poolId.value=workbench.pools.find(p=>p.source===selected.id)?.id||'';view.value='pool'}void nextTick(()=>{if(body.value)body.value.scrollTop=0})}
function startPlan(id:string,intent:EditorIntent,quickEmpty=false){planReturn.value=view.value;push();plan.value={key:Date.now(),part:id,intent,quickEmpty};view.value='plan'}
function leavePlan(){plan.value=undefined;returnToPlan.value=false;void restore()}
function openMount(){if(!part.value)return;mountQueue.value=[];mountDone.value=false;push();mountReturn.value=view.value;operation.value=part.value.mount?'unmount':'mount';view.value='mount'}
function mountFromResult(id:string){mountQueue.value=[id];mountIndex.value=0;mountDone.value=false;partId.value=id;mountReturn.value='plan';operation.value='mount';view.value='mount'}
function mountMany(ids:string[]){if(!ids.length)return;mountFromResult(ids[0]);mountQueue.value=ids}
function nextMount(){if(workbench.busy)return;if(mountIndex.value<mountQueue.value.length-1){mountIndex.value++;partId.value=mountQueue.value[mountIndex.value];mountDone.value=false}else returnFromMount()}
function returnFromMount(){view.value=mountReturn.value;if(view.value!=='plan')void restore()}
function openPool(id:string){poolId.value=id;returnToPlan.value=true;view.value='pool'}
function action(kind:string){if(!part.value)return;if(['useFree','createFile'].includes(kind))startPlan(part.value.id,'setup');else if(['format','delete','setup'].includes(kind))startPlan(part.value.id,kind as EditorIntent);else if(kind==='adjust')startPlan(part.value.id,'layout');else if(kind==='mount')openMount();else if(kind==='pool'){push();poolId.value=workbench.pools.find(p=>p.source===part.value!.id)?.id||'';view.value='pool'}else external(kind,part.value.id)}
function external(kind:string,id:string){emit('action',kind,id)}
function back(){if(workbench.busy)return;if(view.value==='mount'){mountFlow.value?.back();return}if(view.value==='plan'){manager.value?.back();return}if(returnToPlan.value&&plan.value){view.value='plan';returnToPlan.value=false;return}if(view.value==='disk'){emit('close');return}void restore()}
function exit(){if(workbench.busy)return;if(plan.value){if(confirmingRemoval.value){void manager.value?.cancelRemoval();return}if(confirmingExit.value){void manager.value?.cancelExit();return}view.value='plan';void nextTick(()=>manager.value?.requestClose());return}emit('close')}
function key(e:KeyboardEvent){if(e.defaultPrevented)return;if(e.key==='Escape'){e.preventDefault();e.stopPropagation();back()}if(e.key!=='Tab')return;const nodes=Array.from(root.value?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),summary,a[href]')||[]).filter(e=>e.getClientRects().length&&!e.closest('[inert]')),first=nodes[0],last=nodes.at(-1);if(e.shiftKey&&(document.activeElement===first||document.activeElement===root.value)){e.preventDefault();last?.focus()}else if(!e.shiftKey&&(document.activeElement===last||document.activeElement===root.value)){e.preventDefault();first?.focus()}}
let opener:HTMLElement|null=null,releaseScroll:(()=>void)|undefined
onMounted(async()=>{opener=document.activeElement as HTMLElement;releaseScroll=lockStoragePageScroll();await nextTick();root.value?.focus();if(props.initialIntent==='layout'&&!props.initialPart)chooseSpace();else if(props.initialIntent||props.initialView==='format')startPlan(props.initialPart||'',props.initialIntent||(part.value?.kind==='free'?'setup':'format'))})
onUnmounted(()=>{releaseScroll?.();if(opener?.isConnected)opener.focus({preventScroll:true})})
</script>
<style scoped>
.sw.up-flow-shade{position:fixed;inset:0;z-index:4100;max-width:none;margin:0;padding:0;background:#07121e66;display:flex;justify-content:flex-end}.sw .up-flow{display:flex;flex-direction:column;width:480px;max-width:100%;height:100dvh;min-height:0;background:var(--sw-panel);box-shadow:-15px 0 60px #0002;outline:none}.sw .up-flow.planning{width:660px}.up-flow>header{padding:18px 24px;border-bottom:1px solid var(--sw-line);display:flex;align-items:center;gap:12px;justify-content:space-between}.up-flow>header>div{min-width:0}.up-flow>header small{display:block;font-size:12px;color:#657185;overflow-wrap:anywhere}.up-flow>header h2{font-size:19px;margin:5px 0 0}.up-flow>header>button{border:0;font-size:24px;padding:0;min-width:44px;min-height:44px;flex-shrink:0}.up-mount-next{margin-top:24px}.up-mount-next button{width:100%}.up-flow-body{overflow:auto;overscroll-behavior:contain;flex:1;min-height:0;padding:24px}.up-flow>footer{padding:12px 24px calc(12px + env(safe-area-inset-bottom));border-top:1px solid var(--sw-line);display:flex;align-items:center;justify-content:space-between;gap:12px;flex-shrink:0}.up-flow>footer>button{min-height:44px;font-size:14px}.up-flow>footer>.sd-primary{background:#515dcb;color:#fff;border-color:#515dcb}:global(body[theme=dark] .up-flow>footer>.sd-primary){background:#9baaff;color:#18213a;border-color:#9baaff}:global(body[theme=dark] .up-flow>header small){color:#a8b3c5}@media(max-width:600px){.sw .up-flow,.sw .up-flow.planning{width:100%}.up-flow>header{padding:16px 20px}.up-flow-body{padding:20px}.up-flow>footer{padding-left:20px;padding-right:20px;gap:8px}.up-flow>footer>button{padding:8px 10px}.up-flow button{min-height:44px}}
</style>
