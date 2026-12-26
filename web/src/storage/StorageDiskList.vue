<template>
 <div class="storage-disk-maps" data-storage-disk-list>
  <article v-for="disk in disks" :key="disk.id" class="storage-disk" :class="{'whole-selected':selectedId===disk.id,'contains-selection':selectedId!==disk.id&&diskRegions(disk,resources).some(regionSelected)}" :data-storage-device-path="disk.currentPath">
   <button class="storage-disk-heading" :aria-pressed="selectedId===disk.id" @click="$emit('select',disk,$event)">
    <span class="storage-drive-icon" aria-hidden="true">{{disk.kind==='md'?'▥':'▤'}}</span>
    <strong>{{deviceName(disk).toUpperCase()}}</strong>
    <b class="storage-identity-capacity">{{capacityLabel(disk.capacity.blockBytes)}}</b>
    <span class="storage-identity-model">{{disk.kind==='md'?`RAID ${disk.details?.mdLevel||'阵列'} 逻辑设备`:disk.model||'型号未提供'}}</span>
    <small v-if="disk.kind==='md'">{{disk.parents.length}} 块成员 · {{disk.currentPath}}</small>
    <small v-else-if="memberOwners?.has(disk.id)">🔒 RAID 成员 · {{deviceName(memberOwners.get(disk.id)!).toUpperCase()}}</small>
    <template v-else><small>{{disk.transport||'连接类型未提供'}}</small><small class="storage-identity-serial">{{disk.identity.serial?'序列号尾号 '+disk.identity.serial.slice(-8):disk.identity.wwn?'WWN 尾号 '+disk.identity.wwn.slice(-8):'序列号未提供'}}</small></template>
    <small :class="disk.readState==='fresh'&&!mdLayoutIssue(disk)&&!gptBlocked(disk)?'storage-online':'storage-warn'">{{disk.readState!=='fresh'?'● 信息待核实':mdLayoutIssue(disk)?'● 阵列需核对':gptBlocked(disk)?'● 分区表需核对':'● 已识别'}}</small>
    <span v-if="selectedId===disk.id" class="storage-selection-badge">{{disk.kind==='md'?'阵列已选中':'整盘已选中'}}</span><span v-else class="storage-disk-overview-link">查看{{disk.kind==='md'?'阵列':'硬盘'}} ›</span>
   </button>
   <div class="storage-map-body"><div class="storage-partition-map">
    <button v-for="part in diskRegions(disk,resources)" :key="part.id" :data-storage-region-id="part.id" :aria-pressed="wholeUnallocated(disk,resources)?selectedId===disk.id:regionSelected(part)" :class="['storage-region',regionUse(part,resources),{selected:!wholeUnallocated(disk,resources)&&regionSelected(part),small:Number(part.capacity.blockBytes||0)/Number(disk.capacity.blockBytes||1)<.025}]" :style="{flexGrow:Math.max(0,Number(part.capacity.blockBytes||0))}" :aria-label="deviceName(disk)+' '+deviceName(part)+' '+regionLabel(part,resources)+' '+capacityLabel(part.capacity.blockBytes)" :title="part.currentPath+' · '+regionLabel(part,resources)+' · '+capacityLabel(part.capacity.blockBytes)" @click="$emit('select',regionTarget(disk,part),$event)">
     <span v-if="part.kind!=='unallocated-range'" class="storage-part-id">{{deviceName(part)}}</span><strong><span v-if="part.protected||memberOwners?.has(disk.id)" aria-label="锁定">🔒 </span>{{part.kind==='unallocated-range'&&gptBlocked(disk)?'预计空闲，待核验':regionLabel(part,resources)}}</strong><span>{{capacityLabel(part.capacity.blockBytes)}}</span><small v-if="part.kind!=='unallocated-range'">{{part.filesystem?.toUpperCase()||filesystemFor(part,resources)?.filesystem?.toUpperCase()||ownerLabel(part.owner)}}</small><i v-if="regionUse(part,resources)==='files'&&usagePercent(part,resources)!==null" class="storage-region-used"><i :style="{width:usagePercent(part,resources)+'%'}"></i></i><span v-if="!wholeUnallocated(disk,resources)&&regionSelected(part)" class="storage-part-selection">✓ 已选中</span>
    </button>
   </div><footer><span>{{memberOwners?.has(disk.id)?'RAID 成员 · 禁止单独修改':disk.kind==='md'?`${disk.parents.length} 块成员 · ${disk.currentPath}`:resourceAlias(disk,resources)?'用途别名：'+resourceAlias(disk,resources):'系统盘优先，其余按设备名排序'}}</span><span>{{memberOwners?.has(disk.id)?'仅可查看成员；请在阵列设备规划分区':disk.kind==='md'&&mdLayoutIssue(disk)?'阵列未就绪，暂停修改':disk.protected?'系统范围受保护；仅按可用操作处理其他范围':'点选分区或未分配空间查看操作'}}</span></footer></div>
  </article>
  <p v-if="disks.length" class="storage-map-note">极小区域已放大，实际大小以数值为准；未分配空间与文件系统内的可用容量分别计算。</p>
 </div>
</template>
<script setup lang="ts">
import {capacityLabel,ownerLabel,type StorageResource} from './types'
import {resourceAlias} from './attentionClient'
import {deviceName,diskRegions,regionUse,regionLabel,filesystemFor,usagePercent,wholeUnallocated,mdLayoutIssue} from './diskLayout'
const props=defineProps<{disks:StorageResource[];resources:StorageResource[];selectedId?:string;memberOwners?:Map<string,StorageResource>}>()
defineEmits<{select:[r:StorageResource,event:Event]}>()
function regionSelected(part:StorageResource){return props.selectedId===part.id||filesystemFor(part,props.resources)?.id===props.selectedId}
function regionTarget(disk:StorageResource,part:StorageResource){if(wholeUnallocated(disk,props.resources))return disk;return part.id===disk.id?filesystemFor(part,props.resources)||part:part}
function gptBlocked(disk:StorageResource){return disk.partitionTable==='gpt'&&!!disk.details?.gptHealth&&disk.details.gptHealth!=='healthy'}
</script>
