<template>
 <Card :title="$gettext('磁盘信息')" :home-menu="menu"><template #icon><DiskIcon class="legacy-icon" color="currentColor" /></template><template #settings><WidgetPrimaryAction class="btn_settings" icon="folder" data-home-files-entry @click="openFiles"><template #icon><FolderIcon color="currentColor" /></template>{{ $gettext('文件管理') }}</WidgetPrimaryAction></template>
  <div class="legacy-home" data-home-legacy-disks @click.capture="captureSmart"><p v-if="!snapshot" role="status">{{query.state.error||'正在读取存储信息…'}}</p><p v-else-if="snapshot.readState!=='fresh'" role="status">存储信息待核实，保留上次记录并暂停修改。</p>
   <section v-for="group in groups" :key="group.id" class="legacy-group" :data-legacy-group="group.id"><div class="legacy-group-heading" role="heading" aria-level="3"><span class="legacy-group-icon" :class="group.id"><component :is="group.id==='root'?DiskIcon:group.id==='raid'?MemoryIcon:FinanceIcon" :color="group.id==='root'?'#2b6cfc':group.id==='raid'?'#0bab47':'#9810f9'" /></span>{{ $gettext(group.label) }}</div><div v-for="row in group.rows" :key="row.resource.id" class="legacy-row" :data-home-physical-disk="deviceName(row.resource)"><DiskItem v-if="row.native" :disk="row.model" :smart-warning="true" :storage-actions="actions(row.resource)" :inline-format-action="false"/><template v-else><div class="legacy-name" :title="row.name">{{row.name}}</div><div class="legacy-state"><span>{{row.state}}</span></div></template><button type="button" class="legacy-open" :aria-label="'查看硬盘 '+deviceName(row.resource)" title="分区信息" aria-haspopup="dialog" @click="openQuick(row.resource)"><DiskInfoIcon /></button></div></section>
   <footer v-if="ordered.length>3" class="legacy-footer"><span>{{ordered.length}} 块硬盘</span><button :aria-expanded="limit>3" @click="limit=limit>3?3:ordered.length">{{limit>3?'收起':'展开其余 '+(ordered.length-3)+' 块'}} <span aria-hidden="true">⌄</span></button></footer><p v-if="snapshot&&!ordered.length" class="legacy-empty">尚未发现硬盘</p>
  </div>
 </Card>
 <StorageHomeDiskDialog v-if="quickDisk" :key="quickDisk.id" :disk="quickDisk" :resources="resources" :capabilities="snapshot?.capabilities||[]" :can-manage="canManage" :fresh="snapshot?.readState==='fresh'" :blocked="!!pendingKey" :initial-mount="initialMount" :initial-format="initialFormat" :usage-revision="snapshot?.usageRevision" :refresh="()=>query.refresh(true)" @close="closeQuick" @advanced="advanced" @pool="openPool" @files="openPath" @task="showTask" @settled="query.refresh(true)" />
</template>
<script setup lang="ts">
import{computed,ref}from'vue'
import{useRouter}from'vue-router'
import{useGettext}from'/@/plugins/i18n'
import Card from'../pages/index/components/Card.vue'
import DiskItem from'../pages/index/components/DiskItem.vue'
import DiskIcon from'../components/svg/disk1.vue'
import FolderIcon from'../components/svg/folder.vue'
import FinanceIcon from'../components/svg/finance.vue'
import MemoryIcon from'../components/svg/memory.vue'
import DiskInfoIcon from'../components/svg/diskinfo.vue'
import WidgetPrimaryAction from'../home/WidgetPrimaryAction.vue'
import StorageHomeDiskDialog from'./StorageHomeDiskDialog.vue'
import{legacyHomeDisk}from'./legacyHomeDisk'
import{useStorageQuery}from'./useStorageQuery'
import{useHomeProjection}from'../home/widgetContext'
import{projectStorage}from'./projection'
import{deviceName,diskRegions,wholeUnallocated}from'./diskLayout'
import{readPending}from'./ext4Pending'
import type{StorageResource}from'./types'
import appUtils from'../utils/app'
import type{HomePoolDestination}from'./homePoolNavigation'
const {$gettext}=useGettext(),router=useRouter(),query=useStorageQuery(!useHomeProjection(),60000),limit=ref(3),quickId=ref(''),retained=ref<StorageResource>(),initialMount=ref(''),initialFormat=ref(''),pendingKey=ref('')
const snapshot=computed(()=>query.state.snapshot),resources=computed(()=>snapshot.value?.resources||[]),projection=computed(()=>projectStorage(snapshot.value)),ordered=computed(()=>projection.value.physicalDisks),canManage=computed(()=>snapshot.value?.readState==='fresh'&&!!snapshot.value?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready'))
const quickDisk=computed(()=>resources.value.find(r=>r.id===quickId.value)||(quickId.value&&retained.value?{...retained.value,readState:'stale' as const}:undefined))
const groups=computed(()=>{const rows=ordered.value.slice(0,limit.value).map(d=>legacyHomeDisk(d,resources.value));return[{id:'root',label:'系统根目录',rows:rows.filter(r=>r.resource.protected)},{id:'data',label:'已挂载磁盘',rows:rows.filter(r=>!r.resource.protected)},{id:'raid',label:'RAID设备',rows:projection.value.arrays.map(d=>legacyHomeDisk(d,resources.value))}].filter(g=>g.rows.length)})
const menu=computed(()=>[{label:$gettext('RAID管理'),action:()=>router.push('/storage?tab=raid')},{label:'S.M.A.R.T.',action:()=>router.push('/smart')},{label:$gettext('磁盘管理'),action:()=>router.push('/storage?tab=disks')},{label:$gettext('挂载点'),href:'/cgi-bin/luci/admin/system/mounts'}])
function openQuick(disk:StorageResource,mount=false){if(disk.kind==='md'&&mount){void router.push('/storage?tab=raid');return}retained.value=disk;quickId.value=disk.id;initialFormat.value='';pendingKey.value=readPending().key;initialMount.value=mount?diskRegions(disk,resources.value).find(p=>p.filesystem==='ext4'&&!p.mounts.length&&!p.protected)?.id||'':''}
function closeQuick(){quickId.value='';retained.value=undefined;initialMount.value='';initialFormat.value=''}
function actions(disk:StorageResource){return{info:()=>openQuick(disk),mount:()=>openQuick(disk,true),format:()=>{const target=diskRegions(disk,resources.value).find(p=>p.kind==='unallocated-range')||(wholeUnallocated(disk,resources.value)?disk:undefined);openQuick(disk);if(target)initialFormat.value=target.id}}}
function advanced(){const d=quickDisk.value;if(!d)return;closeQuick();void router.push({path:'/storage',query:{tab:d.kind==='md'?'raid':'disks',disk:d.kind==='disk'?d.id:undefined}})}
function openPool(target:HomePoolDestination){closeQuick();void router.push({path:'/storage',query:{tab:'pools',...(target.poolId?{pool:target.poolId}:{}),source:target.source}})}
function openPath(path:string){closeQuick();void appUtils.installAndGo('luci-app-linkease','易有云','/cgi-bin/luci/admin/services/linkease/file/?path='+encodeURIComponent(path.startsWith('/mnt/')?'/'+path.slice(5):'/root'+path),'app-meta-linkease')}
function showTask(id:string){closeQuick();void router.push({path:'/storage',query:{tab:'jobs',task:id}})}
function openFiles(){void appUtils.installAndGo('luci-app-linkease','易有云','/cgi-bin/luci/admin/services/linkease/file/','app-meta-linkease')}
function captureSmart(e:MouseEvent){const a=(e.target as Element).closest('a[href]');if(a?.getAttribute('href')?.includes('/nas/smart')){e.preventDefault();e.stopPropagation();const name=a.closest('[data-home-physical-disk]')?.getAttribute('data-home-physical-disk');void router.push({path:'/smart',query:{device:name?'/dev/'+name:undefined}})}}
</script>
<style scoped>

.legacy-home{color:var(--c-text,var(--tit-color,#334155));font-size:12px;padding:0 4px;line-height:1.5}
.legacy-icon{width:21px;height:21px;color:var(--c-muted,var(--tit-color,#45556c))}
.legacy-group+ .legacy-group{border-top:1px solid var(--c-line,var(--border-color,#e4e8ef));padding-top:8px;margin-top:8px}
/* LuCI applies card padding/background to h3. Keep this local heading
   independent of theme heading selectors, with its accessible level retained. */
.legacy-group-heading{display:flex;align-items:center;gap:10px;font-size:14px;font-weight:600;margin:0 0 8px;min-height:24px}
.legacy-group-icon{display:grid;place-items:center;width:24px;height:24px;border-radius:5px;background:#9254de12;color:#9333ea}
.legacy-group-icon.raid{background:#0bab4712}.legacy-group-icon.root{background:#2b6cfc12;color:#2b6cfc}.legacy-group-icon svg{width:15px;height:15px}
.legacy-row{position:relative;padding:0 0 4px;margin-top:8px;min-width:0}
.legacy-row :deep(li.disk-item){list-style:none;margin:0;width:100%;color:inherit}
.legacy-row :deep(li.disk-item .disk-item_name),.legacy-name{max-width:100%;box-sizing:border-box;padding:0 36px 0 0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-height:24px;font-size:13px}
.legacy-row :deep(li.disk-item .disk-item_name>span){color:var(--c-muted,var(--item-label_key-span-color,#738095))!important}
.legacy-name{color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.legacy-row :deep(li.disk-item .disk_icon .disk_infoicon:last-child){display:none}
.legacy-row :deep(li.disk-item .disk_icon:has(.disk_infoicon:only-child)){display:none}
.legacy-row :deep(.disk-item-tooltip){font-size:11px}
.legacy-row :deep(.disk-item_value){cursor:default}
.legacy-row :deep(.progress-bar-wrapper){margin-top:4px}
.legacy-row :deep(.progress-bar){height:6px!important;background:var(--c-soft,#e4e8ef)!important;box-shadow:none}
.legacy-row :deep(.progress-fill){padding:0;transition:none!important}
.legacy-row :deep(.value-data>div:last-child){margin-top:6px!important;font-size:12px;white-space:normal;gap:6px 12px;flex-wrap:wrap}
.legacy-row :deep(.value-data>div:last-child>span){white-space:nowrap}
.legacy-open{border:0;background:none;cursor:pointer;position:absolute;right:0;top:-7px;display:grid;place-items:center;width:32px;height:32px;color:var(--c-text,var(--tit-color,#334155));text-decoration:none;font-size:13px;letter-spacing:1px;border-radius:50%}
.legacy-open svg{width:19px;height:19px}.legacy-open:hover{background:var(--c-soft,#8881)}
.legacy-state{display:flex;justify-content:space-between;gap:5px 12px;flex-wrap:wrap;align-items:center;min-height:26px;font-size:11px;color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.legacy-serial{display:block;font-size:10px;color:var(--c-muted,var(--item-label_key-span-color,#738095));margin-top:3px}
.legacy-footer{display:flex;justify-content:space-between;align-items:center;border-top:1px solid var(--c-line,var(--border-color,#e4e8ef));margin-top:10px;font-size:10px;color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.legacy-footer button{font:inherit;background:none;border:0;padding:10px 0;min-height:38px;color:var(--c-accent,#625be8);cursor:pointer}
.legacy-home a:focus-visible,.legacy-home button:focus-visible{outline:2px solid var(--c-accent,#625be8);outline-offset:2px}
.legacy-empty,.legacy-file-notice{font-size:11px;color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.legacy-review{border:1px dashed var(--c-line,var(--border-color,#e4e8ef));border-radius:8px;padding:10px;display:flex;gap:8px 14px;flex-wrap:wrap;align-items:center;font-size:11px;margin-top:12px;color:var(--c-text,var(--tit-color,#334155))}
.legacy-review select{color:inherit;background:var(--c-panel,var(--card-bg-color,#fff));max-width:230px}
@media(max-width:600px){.legacy-group-heading{font-size:13px}.legacy-row :deep(.disk-item_name),.legacy-name{font-size:13px}.legacy-open{width:44px;height:44px;top:-12px;right:-5px}.legacy-row :deep(li.disk-item .disk-item_name),.legacy-name{padding-right:40px;white-space:normal;overflow-wrap:anywhere;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}.legacy-row :deep(.value-data>div:last-child){font-size:12px}.legacy-footer button{min-height:44px}.legacy-group+ .legacy-group{padding-top:8px;margin-top:8px}}

</style>
