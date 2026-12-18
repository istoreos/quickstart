<template>
  <section v-if="['vg','thin-pool','lv'].includes(resource.kind)" data-storage-pool-details>
    <h3>{{ $gettext('池与卷状态') }}</h3>
    <p v-if="resource.details?.systemVolumeReason" class="storage-notice">{{ resource.details.systemVolumeReason }}</p>
    <p v-if="resource.owner==='incus'"><a href="/cgi-bin/luci/admin/services/lighthost" target="_blank" rel="noopener">{{ $gettext('在 LightHost 管理') }} ›</a> · {{ $gettext('由 Incus 管理自己的卷。') }}</p>
    <dl>
      <template v-if="resource.kind==='lv'"><dt>{{ $gettext('卷用途 / 接入状态') }}</dt><dd>{{ purpose }} / {{ state }}</dd></template>
      <dt>{{ $gettext('归属核对') }}</dt><dd>{{ resource.details?.systemOwnershipState==='verified'?$gettext('UUID、来源及系统登记已核实'):$gettext('尚未核实，不能修改外来结构') }}</dd>
      <dt>块容量</dt><dd>{{capacityLabel(resource.capacity.blockBytes)}}</dd><template v-if="resource.kind==='lv'"><dt>逻辑预留 / 文件容量</dt><dd>{{capacityLabel(resource.details?.systemVolumeReservationBytes)}} / {{capacityLabel(filesystem?.capacity.filesystemBytes)}}</dd></template>
      <template v-if="pool"><dt>{{ $gettext('池数据 / 元数据实际占用') }}</dt><dd>{{ percentage(pool.capacity.dataUsedPercent) }} / {{ percentage(pool.capacity.metadataUsedPercent) }} · {{ pool.details?.thinStatusState==='fresh'?$gettext('本次内核采样'):$gettext('尚未核实，历史值不能用于分配') }}</dd>
        <dt>{{ $gettext('内核状态 / 满池策略') }}</dt><dd>{{ pool.details?.thinMode||$gettext('未知') }} / {{ pool.details?.thinFullPolicy||$gettext('未知') }}</dd>
        <dt>{{ $gettext('元数据容量 / VG 空闲') }}</dt><dd>{{ capacityLabel(pool.details?.lv_metadata_size) }} / {{ capacityLabel(vg?.capacity.vgFreeBytes) }}</dd>
        <dt>{{ $gettext('采样来源 / 时间') }}</dt><dd>{{ pool.details?.thinStatusSource||$gettext('未知') }} / {{ localTime(pool.details?.thinStatusSampledAt) }}</dd>
        <dt>{{ $gettext('discard 状态') }}</dt><dd>{{ pool.details?.discards||$gettext('映射回收未核实') }} / {{ pool.details?.thinDiscard||$gettext('底层传递未核实') }} · {{ $gettext('删除文件后以实际池采样为准，恢复点仍可能持有数据。') }}</dd>
      </template>
    </dl>
    <details v-if="resource.owner==='system'" :open="needsGuide" class="storage-notice" data-storage-pool-recovery>
      <summary>{{ $gettext('空间与迁移指引') }}</summary>
      <p>{{ $gettext('当前布局暂不支持在线扩大存储池、扩展池元数据或调整回收策略。扩大卷上限不会增加池的实际空间；异常或容量未知时暂停新增分配。') }}</p>
      <ol>
        <li>{{ $gettext('先打开下方的卷，核对用途、挂载位置和使用者。若是未接入卷，也要确认没有需要保留的文件，才能使用该卷的删除操作释放空间。') }}</li>
        <li>{{ $gettext('有应用数据时，先在应用管理中停止写入，将数据备份到另一块独立存储，并验证可以恢复。Docker 数据目录与外部绑定目录分别备份；LightHost 管理文件与主机磁盘分别核对。原池内的恢复点不能替代独立备份。') }}</li>
        <li>{{ $gettext('再选择另一块存储，准备新池和新卷，由应用完成迁移与接入。核对文件及应用运行结果，确认数据完整后再决定是否重新准备原存储；不要先清空原池。') }}</li>
      </ol>
      <p>{{ $gettext('恢复点与备份请切换到资源详情的对应分类；发现未知卷时暂停通用修改，不能一键清理。所属模块尚不可用时，按上述备份迁移路径处理。') }}</p>
      <div v-for="volume in relatedVolumes" :key="volume.id"><button @click="$emit('select',volume)">{{ $gettext('查看卷与使用者') }} · {{ volume.name }}</button></div>
      <p v-if="!relatedVolumes.length">{{ $gettext('尚未返回可管理的已登记卷；先重新检测来源和归属，不能把未知记录当作空池清理。') }}</p>
      <p><router-link to="/">{{ $gettext('回首页查看应用管理入口') }} ›</router-link></p>
      <button @click="$emit('newStorage')">{{ $gettext('选择另一块存储规划新用途') }}</button>
    </details>
    <details><summary>{{ $gettext('内部组件与原始指标') }}</summary><p v-for="r in internals" :key="r.id">{{ r.name }} · {{ capacityLabel(r.capacity.blockBytes) }} · {{ r.details?.lv_role }}</p><dl><template v-for="(value,key) in resource.details" :key="key"><dt>{{ key }}</dt><dd>{{ value }}</dd></template></dl></details>
  </section>
</template>
<script setup lang="ts">
import {percentage,localTime} from './presentation'
import {computed} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import {capacityLabel,type StorageResource} from './types'
import {poolForResource} from './projection'
const props=defineProps<{resource:StorageResource;resources:StorageResource[];filesystem?:StorageResource}>(),{$gettext}=useGettext()
defineEmits<{select:[resource:StorageResource];newStorage:[]}>()
const vg=computed(()=>props.resource.kind==='vg'?props.resource:props.resources.find(r=>r.kind==='vg'&&r.identity.uuid===props.resource.details?.vgUUID))
const pool=computed(()=>poolForResource(props.resource,props.resources))
const relatedVolumes=computed(()=>props.resources.filter(r=>r.kind==='lv'&&!!r.details?.systemVolumeID&&(pool.value?poolForResource(r,props.resources)?.id===pool.value.id:r.details?.vgUUID===vg.value?.identity.uuid)))
const needsGuide=computed(()=>props.resource.readState!=='fresh'||[props.resource,pool.value,vg.value].some(r=>r?.operations.some(op=>op.reasons.some(reason=>/THIN_|LVM_VG_RESERVE_LOW|LVM_FOREIGN_OR_SNAPSHOT/.test(reason.message)))))
const internals=computed(()=>props.resources.filter(r=>r.kind==='lv'&&r.details?.vgUUID===vg.value?.identity.uuid&&/(^|,)(data|metadata|spare)(,|$)/.test(r.details?.lv_role||'')))
const purpose=computed(()=>$gettext(({docker:'Docker 数据卷','lighthost-management':'LightHost 管理卷'} as Record<string,string>)[props.resource.details?.systemVolumePurpose||'']||'尚未登记用途'))
const state=computed(()=>$gettext(({unattached:'未接入',preparing:'初始化未完成',growing:'扩容未完成','application-referenced':'发现应用引用，运行就绪待核实','needs-attention':'需要处理',unknown:'尚未核实'} as Record<string,string>)[props.resource.details?.systemVolumeState||'']||'以实际来源为准'))

</script>
