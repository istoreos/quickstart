<!-- DESIGN ONLY: reuse the pre-storage DiskInfo grouping and actual DiskItem renderer.
     Existing production files stay untouched. Old light flows stay on home; advanced edits target A. -->
<template>
 <Card title="磁盘信息" :home-menu="menu">
  <template #icon><DiskIcon class="legacy-icon" color="currentColor" /></template>
  <template #settings><WidgetPrimaryAction class="btn_settings" icon="folder" data-home-files-entry @click="openFiles()"><template #icon><FolderIcon color="currentColor" /></template>文件管理</WidgetPrimaryAction></template>
  <div class="legacy-home" data-home-legacy-disks @click.capture="captureLegacyLink">
   <section v-for="group in groups" :key="group.id" class="legacy-group" :data-legacy-group="group.id">
    <h3><span class="legacy-group-icon" :class="group.id"><component :is="group.id==='root'?DiskIcon:group.id==='raid'?MemoryIcon:FinanceIcon" :color="group.id==='root'?'#2b6cfc':group.id==='raid'?'#0bab47':'#9810f9'" /></span>{{group.label}}</h3>
    <div v-for="row in group.rows" :key="row.drive.id" class="legacy-row" :data-home-physical-disk="row.drive.id">
     <DiskItem v-if="row.native" :disk="row.disk" :smart-warning="true" />
     <template v-else><div class="legacy-name" :title="row.name">{{row.name}}</div><div class="legacy-state"><span>{{row.state}}</span></div></template>
     <button type="button" class="legacy-open" :aria-label="'查看硬盘 '+row.drive.id" title="分区信息" aria-haspopup="dialog" @click="openQuick(row.drive)"><DiskInfoIcon /></button>

    </div>
   </section>
   <footer v-if="ordered.length>3" class="legacy-footer"><span>{{ordered.length}} 块硬盘</span><button :aria-expanded="limit>3" @click="limit=limit>3?3:ordered.length">{{limit>3?'收起':'展开其余 '+(ordered.length-3)+' 块'}} <span aria-hidden="true">⌄</span></button></footer>
   <p v-if="!ordered.length" class="legacy-empty">尚未发现硬盘</p>

  </div>
 </Card>
 <StorageHomeDiskDialogPrototype v-if="quickDisk" :key="quickDisk.id+quickView+quickPart" :drive="quickDisk" :initial-view="quickView" :initial-part="quickPart" @close="quickDisk=null" @advanced="goAdvanced" @files="openFiles" />
 <aside v-if="route.query.presentation!=='1'" class="legacy-review"><strong>原版首页＋轻量分区弹窗 · 设计评审</strong><label>样本 <select aria-label="首页硬盘识别场景" :value="scene" @change="changeScene"><option v-for="s in identityScenes" :key="s.id" :value="s.id">{{s.name}}</option></select></label><router-link :to="{path:'/',query:{...route.query,'home-storage':'compact'}}">对照上一轮紧凑摘要</router-link><span>使用现有 DiskItem 展示组件；数据为内存示例。</span></aside>
</template>
<script setup lang="ts">
import {computed,onUnmounted,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import Card from '../pages/index/components/Card.vue'
import DiskItem from '../pages/index/components/DiskItem.vue'
import DiskIcon from '../components/svg/disk1.vue'
import FolderIcon from '../components/svg/folder.vue'
import FinanceIcon from '../components/svg/finance.vue'
import MemoryIcon from '../components/svg/memory.vue'
import DiskInfoIcon from '../components/svg/diskinfo.vue'
import WidgetPrimaryAction from '../home/WidgetPrimaryAction.vue'
import StorageHomeDiskDialogPrototype from './StorageHomeDiskDialogPrototype.vue'
import {workbench,compareDeviceNames,raidDrive,type Drive} from './storageWorkbenchPrototype'
import {identityScenes,seedDiskIdentity} from './storageDiskIdentityPrototype'
import {legacyRow} from './storageLegacyHomePrototype'
import {registerHomeDiskActions} from './nativeActionBridge'
import appUtils from '../utils/app'
const route=useRoute(),router=useRouter(),limit=ref(3),quickDisk=ref<Drive|null>(null),quickView=ref<'summary'|'mount'|'format'>('summary'),quickPart=ref('')
const scene=computed(()=>String(route.query['identity-scene']||'a'))
watch(scene,s=>{seedDiskIdentity(s);limit.value=3},{immediate:true})
const ordered=computed(()=>[...workbench.drives].filter(d=>!d.loop).sort(compareDeviceNames))
function storageURL(disk?:string,part?:string,tab='disks'){const q=new URLSearchParams({tab,review:'pools','identity-scene':scene.value});if(disk)q.set('disk',disk);if(part)q.set('part',part);if(route.query.presentation==='1')q.set('presentation','1');if(route.query.theme)q.set('theme',String(route.query.theme));return '/storage?'+q}
const menu=computed(()=>[{label:'RAID管理',action:()=>router.push(storageURL(undefined,undefined,'raid'))},{label:'S.M.A.R.T.',action:()=>router.push('/smart')},{label:'磁盘管理',action:()=>router.push(storageURL())},{label:'挂载点',action:()=>window.dispatchEvent(new CustomEvent('quickstart-business-destination',{detail:{href:'/cgi-bin/luci/admin/system/mounts',preserveLegacy:true}}))}])
const groups=computed(()=>{const rows=ordered.value.slice(0,limit.value).map(legacyRow),data=rows.filter(r=>!r.isRoot);return [{id:'root',label:'系统根目录',rows:rows.filter(r=>r.isRoot)},{id:'data',label:'已挂载磁盘',rows:data},{id:'raid',label:'RAID设备',rows:workbench.raids.map(r=>legacyRow(raidDrive(r)))}].filter(g=>g.rows.length)})
function openQuick(d:Drive,view:'summary'|'mount'|'format'='summary',part?:string){quickView.value=view;quickPart.value=part||'';quickDisk.value=d}
function goAdvanced(part?:string){const d=quickDisk.value;if(!d)return;quickDisk.value=null;void router.push(storageURL(d.id,part,d.id.startsWith('md')?'raid':'disks'))}
function openFiles(path?:string){quickDisk.value=null;const suffix=path?'?path='+encodeURIComponent(path.startsWith('/mnt/')?'/'+path.slice(5):'/root'+path):'';void appUtils.installAndGo('luci-app-linkease','易有云','/cgi-bin/luci/admin/services/linkease/file/'+suffix,'app-meta-linkease')}
function captureLegacyLink(event:MouseEvent){const anchor=(event.target as Element).closest('a[href]');if(!anchor?.getAttribute('href')?.includes('/nas/smart'))return;event.preventDefault();event.stopPropagation();const id=anchor.closest('[data-home-physical-disk]')?.getAttribute('data-home-physical-disk');void router.push({path:'/smart',query:{device:id?'/dev/'+id:undefined}})}
const unregister=registerHomeDiskActions((kind,props)=>{const id=props.disk.__legacyHomeId,d=ordered.value.find(d=>d.id===id)||workbench.raids.map(raidDrive).find(d=>d.id===id);if(d)openQuick(d,kind==='action-disk-mount'?'mount':kind==='action-disk-format'?'format':'summary',props.mount?.name);return {Close:()=>{quickDisk.value=null}}})
onUnmounted(unregister)
function changeScene(e:Event){void router.replace({query:{...route.query,'identity-scene':(e.target as HTMLSelectElement).value}})}
</script>
<style scoped>
.legacy-home{color:var(--c-text,var(--tit-color,#334155));font-size:12px;padding:0 4px;line-height:1.5}
.legacy-icon{width:21px;height:21px;color:var(--c-muted,var(--tit-color,#45556c))}
.legacy-group+ .legacy-group{border-top:1px solid var(--c-line,var(--border-color,#e4e8ef));padding-top:8px;margin-top:8px}
.legacy-group h3{display:flex;align-items:center;gap:10px;font-size:14px;font-weight:600;margin:0 0 8px;min-height:24px}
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
@media(max-width:600px){.legacy-group h3{font-size:13px}.legacy-row :deep(.disk-item_name),.legacy-name{font-size:13px}.legacy-open{width:44px;height:44px;top:-12px;right:-5px}.legacy-row :deep(li.disk-item .disk-item_name),.legacy-name{padding-right:40px;white-space:normal;overflow-wrap:anywhere;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}.legacy-row :deep(.value-data>div:last-child){font-size:12px}.legacy-footer button{min-height:44px}.legacy-group+ .legacy-group{padding-top:8px;margin-top:8px}}
</style>
