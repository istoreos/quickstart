<template>
 <section class="storage-volume-technical" data-storage-volume-technical>
  <div class="storage-volume-technical-identity"><small>{{poolLabel}} · {{resource.name}}</small><h3>{{title}}</h3></div>
  <h3>技术资料</h3><h4>池与卷状态</h4>
  <p class="storage-volume-technical-state">{{filesystem?.readState==='fresh'&&filesystem.filesystem==='ext4'?'EXT4 已核实，'+(filesystem.mounts.length?'已挂载':'尚未挂载'):resource.details?.systemVolumeState==='unformatted'&&resource.readState==='fresh'?'卷未格式化，原状态已核实':'文件系统或来源尚未核实'}}</p>
  <dl class="storage-volume-technical-facts"><dt>卷用途 / 接入状态</dt><dd>{{volumePurpose(resource)}} / {{volumeState(resource)}}</dd><dt>归属核对</dt><dd>{{resource.details?.systemOwnershipState==='verified'?'UUID、来源及系统登记已核实':'尚未核实，不能修改外来结构'}}</dd><dt>块容量</dt><dd>{{knownCapacity(resource.capacity.blockBytes)}}</dd><dt>逻辑预留 / 文件容量</dt><dd>{{knownCapacity(resource.details?.systemVolumeReservationBytes)}} / {{knownCapacity(filesystem?.capacity.filesystemBytes)}}</dd><dt>池数据 / 元数据实际占用</dt><dd>{{percentage(pool?.capacity.dataUsedPercent)}} / {{percentage(pool?.capacity.metadataUsedPercent)}} · {{pool?.details?.thinStatusState==='fresh'?'本次内核采样':'尚未核实'}}</dd><dt>内核状态 / 满池策略</dt><dd>{{pool?.details?.thinMode||'未知'}} / {{pool?.details?.thinFullPolicy||'未知'}}</dd><dt>元数据容量 / VG 空闲</dt><dd>{{knownCapacity(pool?.details?.lv_metadata_size)}} / {{knownCapacity(vg?.capacity.vgFreeBytes)}}</dd><dt>采样来源 / 时间</dt><dd>{{pool?.details?.thinStatusSource||'未知'}} / {{localTime(pool?.details?.thinStatusSampledAt)}}</dd><dt>discard 状态</dt><dd>{{pool?.details?.discards||'映射回收未核实'}} / {{pool?.details?.thinDiscard||'底层传递未核实'}} · 删除文件后以实际池采样为准，恢复点仍可能持有数据。</dd></dl>
  <details class="storage-volume-technical-internals"><summary>内部组件与原始指标</summary><dl><dt>所属存储池</dt><dd>{{poolLabel}}</dd><dt>内部卷标识</dt><dd>{{resource.id}}</dd><dt>VG / 来源</dt><dd>{{vg?.name||'尚未核实'}} / {{source}}</dd><dt>稳定身份</dt><dd>{{resource.identity.reliable?resource.identity.key:'尚未核实'}}</dd><dt>卷 UUID</dt><dd>{{resource.identity.uuid||'尚未取得'}}</dd><dt>文件系统 UUID</dt><dd>{{filesystem?.identity.uuid||'尚未取得'}}</dd><dt>文件占用</dt><dd>{{capacityLabel(volumeUsed(resource,resources))}}</dd><dt>文件系统容量</dt><dd>{{capacityLabel(filesystem?.capacity.filesystemBytes)}}</dd><dt>实际范围</dt><dd>{{resource.extent?resource.extent.startSector+' + '+resource.extent.lengthSectors+' 扇区':'逻辑容量或实际范围尚未核实'}}</dd><dt>开机挂载</dt><dd>{{resource.details?.configuredMount||filesystem?.details?.configuredMount||'未配置'}}</dd></dl></details>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {filesystemFor} from './diskLayout'
import {poolForResource} from './projection'
import {percentage,localTime} from './presentation'
import {poolEntries,poolName,poolSource,volumePurpose,volumeState,volumeUsed} from './poolView'
const props=defineProps<{resource:StorageResource;resources:StorageResource[];title:string}>()
const filesystem=computed(()=>filesystemFor(props.resource,props.resources))
const pool=computed(()=>poolForResource(props.resource,props.resources))
const entry=computed(()=>poolEntries(props.resources).find(e=>e.resource.id===pool.value?.id))
const vg=computed(()=>props.resources.find(r=>r.kind==='vg'&&r.identity.uuid===props.resource.details?.vgUUID))
const poolLabel=computed(()=>entry.value?poolName(entry.value):'存储池待核实')
const source=computed(()=>entry.value?poolSource(entry.value,props.resources):'尚未核实')
const knownCapacity=(value:string|null|undefined)=>value==null?'尚未核实':capacityLabel(value)
</script>
<style scoped>
.storage-volume-technical{color:var(--storage-text);font-size:12px}
.storage-volume-technical-identity{margin:0 0 22px;padding-bottom:17px;border-bottom:1px solid var(--storage-line)}
.storage-volume-technical-identity small{display:block;color:var(--storage-muted);font-size:11px;line-height:1.6;overflow-wrap:anywhere}
.storage-volume-technical-identity h3{font-size:18px;line-height:1.35;margin:3px 0 0}
.storage-volume-technical>h3{font-size:16px;margin:0 0 18px}.storage-volume-technical>h4{font-size:12px;margin:0 0 12px}
.storage-volume-technical-state{padding:14px 16px;border:1px solid color-mix(in srgb,var(--storage-accent) 35%,var(--storage-line));border-radius:8px;background:var(--storage-soft);line-height:1.6;margin:0}
.storage-volume-technical .storage-volume-technical-facts,.storage-volume-technical .storage-volume-technical-internals dl{display:grid;grid-template-columns:136px minmax(0,1fr);gap:14px 12px;margin:20px 0;font-size:12px;line-height:1.6}
.storage-volume-technical-facts dt,.storage-volume-technical-facts dd,.storage-volume-technical-internals dt,.storage-volume-technical-internals dd{margin:0;padding:0;border:0;overflow-wrap:anywhere}
.storage-volume-technical-facts dt,.storage-volume-technical-internals dt{color:var(--storage-muted)}
.storage-volume-technical-internals{margin-top:20px;padding-top:14px;border-top:1px solid var(--storage-line)}
.storage-volume-technical-internals summary{cursor:pointer;font-size:12px;font-weight:400}
@media(max-width:600px){.storage-volume-technical .storage-volume-technical-facts,.storage-volume-technical .storage-volume-technical-internals dl{grid-template-columns:128px minmax(0,1fr)}}
</style>
