<template>
  <section>
    <div v-if="mountedPath&&!initialOperation" class="storage-file-access"><a v-if="filesReady&&fresh" class="storage-primary-link" :href="fileURL" target="_blank" rel="noopener">打开文件 ›</a><p v-else>{{ !fresh?'挂载状态尚未核实，暂不打开文件入口。':'文件管理组件未就绪，可复制路径或从 iStore 安装。' }}</p><details><summary>文件位置与共享</summary><label class="storage-field">可复制路径<input :value="mountedPath" readonly @focus="($event.target as HTMLInputElement).select()"></label><a v-if="sharingReady" href="/cgi-bin/luci/admin/services/samba4" target="_blank" rel="noopener">设置文件共享 ›</a><a v-if="!filesReady||!sharingReady" href="/cgi-bin/luci/admin/store/software" target="_blank" rel="noopener">从 iStore 安装组件 ›</a></details></div>
    <template v-if="!initialOperation"><h3 v-if="primaryOperations.length||mountedPath">{{ $gettext('可用操作') }}</h3><p v-if="!fresh" class="storage-notice">{{ $gettext('此对象当前事实尚未核实，请重新检测后操作。') }}</p><p v-if="!canManage" class="storage-muted">当前账号仅可查看，修改操作需存储管理权限。</p><p v-if="blocked" class="storage-notice">{{ $gettext('上次提交结果仍待确认，请先查询原任务。') }}</p>
    <div v-for="operation in primaryOperations" :key="operation.name" class="storage-operation">
      <button :disabled="blocked || !canManage || !fresh || !operation.allowed || !kindFor(operation.name)" @click="choose(operation.name)">{{ $gettext(labelFor(operation.name)) }}</button>
      <p v-if="!operation.allowed">{{ operation.reasons.map(r=>reasonText(r.message)).join('；') || $gettext('此操作尚未接入') }}</p>
    </div>
    <details v-if="secondaryOperations.length"><summary>维护与更多操作</summary>
    <div v-for="operation in secondaryOperations" :key="operation.name" class="storage-operation">
      <button :disabled="blocked || !canManage || !fresh || !operation.allowed || !kindFor(operation.name)" @click="choose(operation.name)">{{ $gettext(labelFor(operation.name)) }}</button>
      <p v-if="!operation.allowed">{{ operation.reasons.map(r=>reasonText(r.message)).join('；') || $gettext('此操作尚未接入') }}</p>
    </div>
    </details>
    </template><form v-if="kind" @submit.prevent="stage">
      <h3>{{ $gettext(labelFor(selected)) }}</h3>
      <p class="storage-notice">{{ $gettext(kind==='mount-existing-ext4'?'保留原文件和UUID，不格式化、不重新分区。':kind==='unmount'?'仅本次卸载；原开机挂载设置保留。':'此处只加入内存计划；具体清空范围在统一核对时确认一次，尚不写盘。') }}</p>
      <label v-if="needsMount" class="storage-field">{{ $gettext('挂载目录') }}<input v-model.trim="mountPoint" required pattern="/mnt/.+" aria-label="挂载目录" /></label>
      <p v-if="needsMount" class="storage-muted">{{ $gettext('目录须位于 /mnt 下；不能覆盖文件、符号链接或其他挂载。') }}</p>
      <button type="submit" :disabled="blocked||!canManage||!fresh||!resource.operations.some(o=>o.name===selected&&o.allowed)">{{ $gettext('加入待执行') }}</button> <button type="button" @click="kind=null;$emit('cancel')">{{ $gettext('返回修改') }}</button>
    </form><p v-else-if="initialOperation" class="storage-muted">{{resource.operations.find(o=>o.name===initialOperation)?.reasons.map(r=>reasonText(r.message)).join('；')||'此操作当前不可用，请返回概况核对状态。'}}</p>

  </section>
</template>
<script setup lang="ts">
import {reasonText} from './presentation'
import {computed,ref,watch} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import type {StorageResource} from './types'
import type {Ext4Draft,Ext4Kind} from './ext4Client'
const props=defineProps<{resource:StorageResource;filesystem?:StorageResource;filesReady:boolean;sharingReady:boolean;fresh:boolean;blocked?:boolean;canManage:boolean;initialOperation?:string}>()
const emit=defineEmits<{stage:[draft:Ext4Draft,name:string,path:string];cancel:[]}>()
const {$gettext}=useGettext(),kind=ref<Ext4Kind|null>(null),selected=ref(''),mountPoint=ref('')
const kinds:Record<string,Ext4Kind>={mount:'mount-existing-ext4',unmount:'unmount',format:'format-ext4',prepare:'prepare-ext4-disk','create-range':'create-ext4-in-range',delete:'delete-unused-partition'}
const labels:Record<string,string>={mount:'挂载并保留文件',unmount:'卸载',format:'格式化为 EXT4',prepare:'准备普通文件存储','create-range':'使用此未分配空间',delete:'删除未使用分区',grow:'扩容','create-volume':'创建应用卷'}
const kindFor=(name:string)=>kinds[name]
const labelFor=(name:string)=>labels[name]||name
const needsMount=computed(()=>kind.value!=='unmount'&&kind.value!=='delete-unused-partition')
const mountedPath=computed(()=>props.filesystem?.mounts[0]||props.resource.mounts[0]||'')
const allOperations=computed(()=>props.resource.operations.filter(o=>!o.name.includes('-system-')&&o.name!=='prepare-purpose-layout'))
const primaryName=computed(()=>{if(props.resource.protected||props.resource.owner==='incus'||props.resource.filesystem==='linux_raid_member')return '';if(props.filesystem?.filesystem==='ext4'||props.resource.filesystem==='ext4')return mountedPath.value?'':'mount';if(props.resource.kind==='unallocated-range')return 'create-range';return !props.resource.filesystem&&props.resource.kind==='disk'?'prepare':''})
const primaryOperations=computed(()=>allOperations.value.filter(o=>o.name===primaryName.value))
const secondaryOperations=computed(()=>allOperations.value.filter(o=>o.name!==primaryName.value))
const fileURL=computed(()=>'/cgi-bin/luci/admin/services/linkease/file/?path='+encodeURIComponent(mountedPath.value.startsWith('/mnt/')?'/'+mountedPath.value.slice(5):'/root'+mountedPath.value))
function choose(name:string){if(props.blocked||!props.canManage||!props.fresh||!props.resource.operations.some(o=>o.name===name&&o.allowed))return;selected.value=name;kind.value=kindFor(name);const leaf=props.resource.currentPath.split('/').at(-1)?.replace(/[^A-Za-z0-9_-]/g,'-')||'files';mountPoint.value=mountedPath.value||props.filesystem?.details?.configuredMount||'/mnt/'+leaf}
watch(()=>props.initialOperation,value=>{if(value)choose(value)},{immediate:true})
function stage(){if(!kind.value||props.blocked||!props.canManage||!props.fresh||!props.resource.operations.some(o=>o.name===selected.value&&o.allowed))return;emit('stage',{kind:kind.value,resourceId:props.resource.id,...(needsMount.value?{mountPoint:mountPoint.value}:{})},props.resource.name,props.resource.currentPath);kind.value=null}
</script>
