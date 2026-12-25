<template>
 <NetworkWidgetDialog :title="formatTarget?formatHeading:mountResource?'手动挂载':'分区信息 - '+deviceName(disk)+'【'+capacityLabel(disk.capacity.blockBytes)+'】'+(disk.protected?'（系统盘）':'')" @close="$emit('close')">
  <div ref="content" class="home-quick-body" data-home-disk-dialog>
   <StorageFilePartition v-if="formatTarget" :disk="disk" :target="formatTarget" :resources="resources" :capabilities="capabilities" :fresh="fresh" :can-manage="canManage" :blocked="blocked" :usage-revision="usageRevision" :refresh="refresh" @close="closeFormat" @heading="formatHeading=$event" @layout="showPartitions" @files="$emit('files',$event)" @task="$emit('task',$event)" />
   <StorageMountFlow v-else-if="mountResource" :resource="mountResource" :filesystem="filesystemFor(mountResource,resources)" operation="mount" :fresh="fresh&&disk.readState==='fresh'&&mountResource.readState==='fresh'" :can-manage="canManage" :blocked="blocked" @cancel="closeMount" @task="$emit('task',$event)" @settled="$emit('settled')" />
   <template v-else>
    <p class="home-quick-identity">{{disk.model||'型号未提供'}}<span v-if="disk.transport"> · {{disk.transport}}</span></p>
    <p v-if="!fresh||disk.readState!=='fresh'" class="home-quick-note" role="status">存储信息待核实，保留上次记录并暂停修改。</p>
    <div class="home-quick-head"><span>分区 / 挂载点</span><span>分区容量</span></div>
    <article v-for="p in parts" :key="p.id" tabindex="-1" class="home-quick-part" :data-quick-part="p.id">
     <div class="home-quick-part-heading"><strong>{{p.kind==='unallocated-range'?'未分区':deviceName(p)}}{{p.protected?'（系统保护）':managed(p)?'（'+managed(p)+'管理）':!mounts(p).length&&p.kind!=='unallocated-range'?'（未挂载）':''}}</strong><span>{{capacityLabel(p.capacity.blockBytes)}}</span></div>
     <template v-if="p.kind!=='unallocated-range'">
      <div class="home-quick-facts"><template v-if="mounts(p).length"><span v-if="p.filesystem==='swap'">已挂载为交换区</span><button v-else v-for="path in summaryMounts(p)" :key="path" class="home-quick-link" :disabled="!fresh||disk.readState!=='fresh'||p.readState!=='fresh'" @click="$emit('files',path)">{{path}}</button></template><span v-else>{{p.protected?'系统保护':managed(p)?'由 '+managed(p)+' 管理':'尚未挂载'}}</span><span>文件系统：{{(filesystemFor(p,resources)?.filesystem||p.filesystem)?.toUpperCase()||'未读取'}}</span><span v-if="mounts(p).length">可读写状态：{{p.readOnly?'只读':'读写'}}</span></div>
      <p v-if="p.readOnly&&!p.protected" class="home-quick-note">此分区为只读状态，可能无法写入数据</p>
      <p v-if="!p.protected&&!managed(p)&&['ntfs','vfat','exfat'].includes(p.filesystem||'')" class="home-quick-note">此文件系统不支持 Docker 等应用数据，建议格式化成 EXT4 文件系统</p>
      <p v-if="['ext4','btrfs','exfat','ntfs'].includes(p.filesystem||'')&&!p.protected&&!managed(p)" class="home-quick-muted">开机自动挂载：{{mountConfiguration(p)}}</p>
      <template v-if="knownUsage(p)"><progress class="home-quick-usage" :value="usagePercent(p,resources)||0" max="100" :aria-label="deviceName(p)+' 文件系统使用率'"></progress><p class="home-quick-used"><span>已使用：{{capacityLabel(filesystemFor(p,resources)?.capacity.usedBytes)}} / {{capacityLabel(filesystemFor(p,resources)?.capacity.filesystemBytes)}}</span><span>可用：{{capacityLabel(filesystemFor(p,resources)?.capacity.availableBytes)}}</span></p></template>
      <p v-else-if="!p.protected&&mounts(p).length&&p.filesystem==='ext4'" class="home-quick-muted">{{fresh?'用量待读取':'当前用量尚未核实'}}</p>
     </template>
     <div v-if="!p.protected&&!managed(p)" class="home-quick-actions">
      <template v-if="p.kind==='unallocated-range'"><button :disabled="!!quickIssue(p)" data-home-action="format" @click="startFormat(p)">格式化并挂载</button><small v-if="quickIssue(p)">{{quickIssue(p)}}</small></template>
      <template v-else-if="p.kind==='partition'&&['ext4','btrfs','exfat','ntfs'].includes(p.filesystem||'')"><button v-if="!mounts(p).length&&!p.readOnly" :disabled="!!mountIssue(p)" data-home-action="mount" @click="startMount(p)">手动挂载</button><small v-if="!mounts(p).length&&!p.readOnly&&mountIssue(p)">{{mountIssue(p)}}</small><button v-if="p.readOnly||p.filesystem!=='ext4'" :disabled="!!formatIssue(p)" data-home-action="format" @click="startFormat(p)">格式化分区</button><small v-if="(p.readOnly||p.filesystem!=='ext4')&&formatIssue(p)">{{formatIssue(p)}}</small></template>
      <template v-else-if="p.kind==='partition'&&(p.readOnly||['vfat','swap'].includes(p.filesystem||''))"><button :disabled="!!formatIssue(p)" data-home-action="format" @click="startFormat(p)">格式化分区</button><small v-if="formatIssue(p)">{{formatIssue(p)}}</small></template>
     </div>
     <div v-else-if="poolTarget(p)" class="home-quick-actions"><button class="home-pool-link" data-home-action="pool" @click="$emit('pool',poolTarget(p)!)">查看存储池与卷</button></div>
    </article>
    <footer><button class="home-quick-link" @click="$emit('advanced')">前往磁盘管理 ›</button><button @click="$emit('close')">关闭</button></footer>
   </template>
  </div>
 </NetworkWidgetDialog>
</template>
<script setup lang="ts">
import{computed,nextTick,ref}from'vue'
import{capacityLabel,type StorageResource,type StorageSnapshot}from'./types'
import{deviceName,diskRegions,filesystemFor,homeRegionVisible,regionUse,usagePercent}from'./diskLayout'
import{mountOperationIssue}from'./mountQualification'
import NetworkWidgetDialog from'../home/NetworkWidgetDialog.vue'
import StorageMountFlow from'./StorageMountFlow.vue'
import StorageFilePartition from'./StorageFilePartition.vue'
import{quickFileIssue}from'./quickFile'
import{restoreStorageOrigin,type StorageCloseDisposition}from'./storageClose'
import{homePoolDestination,type HomePoolDestination}from'./homePoolNavigation'
const props=defineProps<{disk:StorageResource;resources:StorageResource[];capabilities:StorageSnapshot['capabilities'];canManage:boolean;fresh:boolean;blocked:boolean;initialMount?:string;initialFormat?:string;usageRevision?:string;refresh:()=>Promise<unknown>}>()
const emit=defineEmits<{close:[disposition?:StorageCloseDisposition];advanced:[];pool:[target:HomePoolDestination];files:[path:string];task:[id:string];settled:[]}>()
const content=ref<HTMLElement>();let returnScroll=0
function rememberSummary(){returnScroll=content.value?.closest('.network-dialog-body')?.scrollTop||0}
async function restoreSummary(id:string,action:'mount'|'format'){await nextTick();const body=content.value?.closest('.network-dialog-body');if(body)body.scrollTop=returnScroll;const row=content.value?.querySelector<HTMLElement>('[data-quick-part="'+CSS.escape(id)+'"]'),button=row?.querySelector<HTMLButtonElement>('[data-home-action="'+action+'"]');(button&&!button.disabled?button:row||content.value?.closest<HTMLElement>('[role=dialog]'))?.focus({preventScroll:true})}
async function startMount(r:StorageResource){rememberSummary();mountId.value=r.id;await nextTick();const body=content.value?.closest('.network-dialog-body');if(body)body.scrollTop=0;content.value?.closest<HTMLElement>('[role=dialog]')?.focus({preventScroll:true})}
function closeMount(){const id=mountId.value;mountId.value='';void restoreSummary(id,'mount')}
const formatTarget=ref<StorageResource|undefined>(props.resources.find(r=>r.id===props.initialFormat)),formatHeading=ref('格式化并挂载')
function startFormat(r:StorageResource){rememberSummary();formatTarget.value=r;formatHeading.value=r.kind==='unallocated-range'?'格式化并挂载':'格式化分区'}
function closeFormat(disposition:StorageCloseDisposition='restore-origin'){if(!restoreStorageOrigin(disposition)||props.initialFormat)emit('close',disposition);else{const id=formatTarget.value?.id||'';formatTarget.value=undefined;void restoreSummary(id,'format')}}
async function showPartitions(id:string){formatTarget.value=undefined;await nextTick();const row=content.value?.querySelector<HTMLElement>('[data-quick-part="'+CSS.escape(id)+'"]');row?.scrollIntoView({block:'nearest'});row?.focus({preventScroll:true})}
const quickIssue=(r:StorageResource)=>quickFileIssue(props.disk,r,props.resources,{fresh:props.fresh,canManage:props.canManage,blocked:props.blocked})
const mountId=ref(props.initialMount||''),parts=computed(()=>diskRegions(props.disk,props.resources).filter(r=>homeRegionVisible(r,props.resources))),mountResource=computed(()=>props.resources.find(r=>r.id===mountId.value))
const mounts=(r:StorageResource)=>filesystemFor(r,props.resources)?.mounts||r.mounts
const summaryMounts=(r:StorageResource)=>mounts(r).slice().sort((a,b)=>a.length-b.length||a.localeCompare(b)).slice(0,1)
const managed=(r:StorageResource)=>r.owner==='incus'||regionUse(r,props.resources)==='hosts'?'LightHost / Incus':regionUse(r,props.resources)==='apps'?'应用存储':regionUse(r,props.resources)==='raid'?'RAID':''
const poolTarget=(r:StorageResource)=>homePoolDestination(r,props.resources)
const mountIssue=(r:StorageResource)=>mountOperationIssue(r,filesystemFor(r,props.resources),'mount',{fresh:props.fresh&&props.disk.readState==='fresh',canManage:props.canManage,blocked:props.blocked})
const formatIssue=quickIssue
const knownUsage=(r:StorageResource)=>!r.protected&&props.fresh&&props.disk.readState==='fresh'&&filesystemFor(r,props.resources)?.readState==='fresh'&&mounts(r).length&&usagePercent(r,props.resources)!==null
function mountConfiguration(r:StorageResource){const d=filesystemFor(r,props.resources)?.details;if(!d?.configuredMount||d.fstabState==='ambiguous'||!['true','false'].includes(d.automaticMount||''))return '尚未核实';return (d.automaticMount==='true'?'已配置':'未启用')+' · '+d.configuredMount}
</script>
<style src="../pages/storage/storage.css"></style>
<style scoped>
.home-quick-body{font:13px/1.6 system-ui,sans-serif;color:var(--c-text,var(--tit-color,#334155))}.home-quick-identity{font-size:12px;color:var(--c-muted,#64748b);margin:0 0 12px;overflow-wrap:anywhere}.home-quick-head,.home-quick-part-heading{display:flex;justify-content:space-between;gap:10px}.home-quick-head{font-weight:600;color:var(--c-muted,#64748b);padding-bottom:8px}.home-quick-part{padding:12px 0;border-top:1px solid var(--c-line,#dfe5ee)}.home-quick-part strong{font-size:13px;min-width:0;overflow-wrap:anywhere}.home-quick-part-heading>span{white-space:nowrap;flex:none}.home-quick-facts{display:flex;flex-wrap:wrap;gap:4px 14px;align-items:center;font-size:11px;margin-top:6px;color:var(--c-muted,#64748b)}.home-quick-muted{font-size:11px;color:var(--c-muted,#64748b);margin:6px 0;overflow-wrap:anywhere}.home-quick-note{font-size:12px;padding:8px 10px;background:var(--c-soft,#8881);border-radius:5px;overflow-wrap:anywhere}.home-quick-actions{display:flex;gap:4px 10px;flex-wrap:wrap;align-items:center;margin-top:8px}.home-quick-actions:empty{display:none}.home-quick-actions small{width:100%;font-size:11px;color:var(--c-muted,#64748b)}.home-quick-body button{font:inherit;color:var(--c-text,#334155);background:var(--c-panel,#fff);border:1px solid var(--c-line,#dfe5ee);padding:7px 10px;border-radius:5px;cursor:pointer}.home-quick-body button:disabled{opacity:.55;cursor:not-allowed}.home-quick-body .home-quick-link{padding:2px 0;border:0;background:none;color:var(--c-accent,#625be8);font-size:11px}.home-quick-body>footer{display:flex;gap:8px;justify-content:flex-end;margin-top:16px}.home-quick-usage{display:block;appearance:none;width:100%;height:6px;border:0;border-radius:4px;background:var(--c-soft,#e4e8ef);overflow:hidden;margin:8px 0 6px}.home-quick-usage::-webkit-progress-bar{background:var(--c-soft,#e4e8ef)}.home-quick-usage::-webkit-progress-value{background:#22c55e;border-radius:4px}.home-quick-usage::-moz-progress-bar{background:#22c55e;border-radius:4px}.home-quick-used{display:flex;justify-content:space-between;gap:4px 12px;flex-wrap:wrap;font-size:11px;color:var(--c-muted,#64748b);margin:6px 0}.home-quick-used>span{white-space:nowrap}@media(max-width:600px){.home-quick-body button{min-height:44px}.home-quick-facts{gap:4px 10px}.home-quick-part{padding:10px 0}}
.home-quick-body>footer{justify-content:space-between;padding:0}.home-quick-body>footer .home-quick-link{padding:7px 10px;border:1px solid var(--c-line,#dfe5ee);background:var(--c-panel,#fff);color:var(--c-text,#334155);font-size:13px}
</style>
