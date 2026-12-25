<!-- DESIGN ONLY: object → capacity → location → maintenance. Memory state only. -->
<template>
 <section class="spr-resource-overview sd-resource" :data-resource-id="part.id" :data-resource-kind="part.kind">
  <div class="sd-status"><span class="spr-state" :class="{warning:!disk.connected||workbench.readState!=='fresh'||part.kind!=='files'&&disk.identityReliable===false}">{{status}}</span><span v-if="part.kind!=='free'" class="sd-fs">{{part.fs}}</span></div>

  <section class="sd-capacity" aria-label="空间信息">
   <template v-if="part.kind==='files'">
    <h3>空间使用</h3>
    <template v-if="usage">
     <progress :value="usage.used" :max="usage.total" :aria-label="'已使用 '+capacity(usage.used)+'，文件系统总计 '+capacity(usage.total)" />
     <p class="sd-usage">已使用 <strong>{{capacity(usage.used)}}</strong> / 总计 {{capacity(usage.total)}}</p>
     <p v-if="available!==undefined" class="sd-hint">可用 {{capacity(available)}}</p>
    </template>
    <template v-else><p class="sd-total">{{capacity(part.filesystemSize??part.size)}}</p><p class="sd-hint">{{!disk.connected?'上次记录，当前用量未核实':workbench.readState!=='fresh'?'当前用量尚未核实':part.mount?'用量待读取':'挂载后查看用量'}}</p></template>
    <p v-if="part.filesystemSize!==undefined&&part.filesystemSize!==part.size" class="sd-hint">{{part.id===disk.id?'设备容量':'分区容量'}} {{capacity(part.size)}} · 上方为文件系统容量</p>
   </template>
   <template v-else><h3>{{part.kind==='free'?'可用空间':part.id===disk.id?'设备容量':'分区容量'}}</h3><p class="sd-total">{{capacity(part.size)}}{{part.kind==='free'?' 可用':''}}</p><p v-if="part.kind==='free'" class="sd-hint">范围 {{capacity(part.start)}} – {{capacity(part.start+part.size)}}</p></template>
  </section>

  <dl class="spr-facts sd-facts">
   <template v-if="part.kind==='files'"><dt>挂载目录</dt><dd><div v-if="part.mount" class="sd-directory"><code tabindex="0" aria-label="挂载目录，可选择复制">{{part.mount}}</code><button class="sd-copy" aria-label="复制挂载目录" @click="copyPath">复制</button></div><span v-else>尚未挂载</span></dd><template v-if="ordinaryFilesystem&&!part.owner"><dt>开机自动挂载</dt><dd>{{mountConfiguration}}<span v-if="differentMountPath" class="sd-config-path">配置目录：<code>{{part.mountConfig!.path}}</code></span></dd></template></template>
   <template v-else-if="part.mount"><dt>挂载目录</dt><dd>{{part.mount}}</dd></template>
   <template v-if="part.owner"><dt>管理归属</dt><dd>{{part.owner}}</dd></template>
  </dl>
  <p v-if="message" class="sd-hint sd-feedback" role="status">{{message}}</p>
  <p v-if="!disk.connected" class="spr-warning">设备未连接，保留上次信息，暂停修改。</p>
  <p v-if="primary?.issue" class="spr-warning" id="sd-action-reason">{{primary.issue}}</p>
  <p v-if="part.kind==='free'" class="spr-context">仅使用这段未分配空间，同盘其他分区与文件保留。</p>
  <p v-else-if="part.kind==='system'||part.protected" class="spr-context">系统正在使用的范围受保护，不能格式化或删除。</p>
  <p v-else-if="part.kind==='apps'||part.kind==='hosts'" class="spr-context">由{{part.owner||'所属模块'}}管理，请从关联存储池查看其中的卷。</p>
  <p v-else-if="part.kind==='raw'" class="spr-context">外来或未核实的结构保留供查看，不能当作空闲空间使用。</p>

  <details v-if="part.kind==='files'&&!part.protected" class="sd-disclosure spr-inline-more">
   <summary>维护操作</summary>
   <div class="sd-actions">
    <template v-if="part.mount"><button :disabled="!!mountIssue" @click="$emit('action','mount')">卸载</button><p v-if="mountIssue" class="sd-hint">{{mountIssue}}</p><button v-if="part.sharingUI!==false" @click="$emit('action','sharing')">设置文件共享 ›</button></template>
    <button v-if="part.filesUI===false||part.sharingUI===false" @click="$emit('action','install')">从 iStore 安装组件 ›</button>
    <button @click="$emit('action','settings')">系统挂载设置 ›</button><button @click="$emit('action','support')">名称与提醒 ›</button>
   </div>
   <div v-if="part.id!==disk.id&&!part.owner" class="sd-actions sd-destructive">
    <button :disabled="!!editBlock||!!formatIssue" @click="$emit('action','format')">格式化</button><p v-if="editBlock||formatIssue" class="sd-hint">{{editBlock||formatIssue}}</p>
    <button :disabled="!!editBlock" @click="$emit('action','setup')">重新规划用途</button><p v-if="editBlock" class="sd-hint">{{editBlock}}</p>
    <button class="spr-danger" :disabled="!!editBlock" @click="$emit('action','delete')">删除分区</button><p v-if="editBlock" class="sd-hint">{{editBlock}}</p>
   </div>
  </details>
  <details class="sd-disclosure spr-technical"><summary>技术信息</summary><dl><dt>{{part.kind==='free'?'所在设备':'设备路径'}}</dt><dd>/dev/{{part.kind==='free'?disk.id:part.id}}</dd><template v-if="part.partitionName"><dt>GPT 分区名称</dt><dd>{{part.partitionName}}</dd></template><dt>范围</dt><dd>起点 {{part.start}} GiB · {{part.size}} GiB</dd><dt>所在硬盘序列号</dt><dd>{{disk.serial||'未提供硬件序列号'}}</dd><template v-if="ordinaryFilesystem"><dt>文件系统来源</dt><dd>{{part.filesystemProof==='verified'?'唯一 UUID、节点与设备实例已核实（演示）':part.filesystemProof==='duplicate'?'重复 UUID，暂停挂卸载':part.filesystemProof==='unknown'||disk.identityReliable===false?'尚未核实':'示例来源已核实'}}</dd></template></dl><p v-if="part.kind==='files'" class="spr-context">普通文件分区不提供 LVM 恢复点；当前目录备份消费受管理卷 / 主机的只读恢复点视图。此文件区可用作合格的备份仓库或独立恢复目标。</p><p v-if="disk.loop" class="spr-context">Loop 是文件映射的块设备，不提供物理硬盘 S.M.A.R.T. 检测。</p></details>
 </section>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import {fileUsage} from './storageDiskIdentityPrototype'
import {freePartitionIssue} from './storageFreePartitionPrototype'
import {existingMountIssue} from './storageExistingMountPrototype'
import {reason,workbench,type Drive,type Part} from './storageWorkbenchPrototype'
import {requireFeatures} from './storageCapabilitiesPrototype'
import {reviewCapacity as capacity} from './storagePoolsReviewPrototype'
const props=defineProps<{disk:Drive;part:Part}>()
defineEmits<{action:[kind:string]}>()
const message=ref('')
// Last-known usage is not live usage; never derive available from total minus used.
const usage=computed(()=>props.disk.connected&&workbench.readState==='fresh'?fileUsage(props.disk,props.part):undefined)
const available=computed(()=>{const n=usage.value?.available;return n!==undefined&&Number.isFinite(n)&&n>=0&&n<=usage.value!.total?n:undefined})
const ordinaryFilesystem=computed(()=>['ext4','btrfs','exfat','ntfs'].includes(props.part.fs.toLowerCase()))
const status=computed(()=>!props.disk.connected?'设备未连接':workbench.readState!=='fresh'?'状态待核实':props.part.kind==='files'?props.part.protected?'系统保护':props.part.readOnly?'只读文件系统':!ordinaryFilesystem.value?'文件系统受限':props.part.mount?'已挂载':'尚未挂载':props.disk.identityReliable===false?'身份待核实':({system:'系统保护',free:'未分配',apps:'应用存储',hosts:'LightHost 管理',raid:'RAID 成员',raw:'结构待核实'} as Record<string,string>)[props.part.kind])
const editBlock=computed(()=>reason({...props.part,mount:''})),blocked=computed(()=>reason(props.part)),mountIssue=computed(()=>existingMountIssue(props.disk,props.part)),formatIssue=computed(()=>requireFeatures(['ext4'])),writeIssue=computed(()=>freePartitionIssue(props.disk,props.part,['partition'])||blocked.value||requireFeatures(['partition']))
const mountConfiguration=computed(()=>props.part.mountConfigState==='conflict'?'存在冲突，请核对配置':props.part.mountConfigState==='unknown'?'尚未核实':props.part.mountConfig?props.part.mountConfig.enabled?'已配置':'未启用':'未配置')
const differentMountPath=computed(()=>!!props.part.mountConfig&&(!props.part.mount||props.part.mountConfig.path!==props.part.mount))
const fileIssue=computed(()=>!props.disk.connected?'设备未连接，保留上次信息。':workbench.readState!=='fresh'?'挂载状态尚未核实，暂停文件入口。':props.part.protected?'系统使用范围受保护。':props.part.mount?props.part.filesUI===false?'文件管理组件未安装，请从维护操作安装。':'':mountIssue.value)
// The shell owns the fixed action bar; all eligibility rules remain next to this resource.
const primary=computed(()=>{
 if(props.part.protected||props.part.kind==='system'||props.part.kind==='raw')return undefined
 if(props.part.kind==='files')return {label:props.part.mount?'打开文件':'挂载并保留文件',kind:props.part.mount?'files':'mount',issue:fileIssue.value}
 if(props.part.kind==='free')return {label:'创建分区',kind:'createFile',issue:writeIssue.value}
 if(props.part.kind==='apps'||props.part.kind==='hosts')return {label:'查看关联存储池',kind:'pool',issue:''}
 if(props.part.kind==='raid')return {label:'查看所属 RAID',kind:'raid',issue:''}
 return undefined
})
async function copyPath(){try{await navigator.clipboard.writeText(props.part.mount);message.value='目录已复制。'}catch{message.value='请选中目录文字后复制。'}}
defineExpose({primary})
</script>
<style scoped>
.sd-resource{--sd-muted:#657185;font-size:14px;color:var(--sw-text)}
:global(body[theme=dark] .sd-resource){--sd-muted:#a8b3c5}
.sd-status{display:flex;align-items:center;flex-wrap:wrap;gap:10px}.sd-resource .spr-state{font-size:12px;color:var(--sd-muted)}.sd-resource .spr-state.warning{color:var(--sw-warn-text)}.sd-fs{font-size:12px;color:var(--sd-muted)}
.sd-resource .sd-capacity{margin:24px 0}.sd-capacity h3{font-size:14px;margin:0 0 12px;font-weight:600}.sd-capacity progress{display:block;width:100%;height:6px;border:0;border-radius:4px;appearance:none;overflow:hidden;background:var(--sw-soft)}.sd-capacity progress::-webkit-progress-bar{background:var(--sw-soft)}.sd-capacity progress::-webkit-progress-value{background:#7280d5;border-radius:4px}.sd-capacity progress::-moz-progress-bar{background:#7280d5;border-radius:4px}.sd-resource .sd-usage{margin:10px 0 0;font-size:14px}.sd-usage strong{font-weight:600}.sd-resource .sd-total{font-size:22px;font-weight:600;margin:0}.sd-resource .sd-hint{font-size:12px;color:var(--sd-muted);line-height:1.7;margin:8px 0 0;overflow-wrap:anywhere}
.sd-resource .sd-facts{grid-template-columns:100px minmax(0,1fr);align-items:start;gap:12px 14px;margin:24px 0;font-size:14px}.sd-facts:empty{display:none}.sd-facts dt{color:var(--sd-muted);padding-top:10px}.sd-facts dd{min-height:44px;display:flex;justify-content:center;flex-direction:column}.sd-directory{display:flex;align-items:center;gap:8px;min-width:0}.sd-directory code{flex:1;min-width:0;overflow-wrap:anywhere;font-size:13px;user-select:text}.sd-resource button.sd-copy{font-size:12px;min-width:44px;min-height:44px;padding:6px;border:0;background:none;color:var(--sw-accent)}.sd-config-path{display:block;margin-top:6px;font-size:12px;overflow-wrap:anywhere}.sd-feedback{padding-bottom:8px}.sd-resource .spr-context{color:var(--sd-muted)}
.sd-resource .sd-disclosure{margin:0!important;border-top:1px solid var(--sw-line);color:var(--sw-text);font-size:14px}.sd-disclosure>summary{min-height:52px;padding:14px 0;line-height:24px}.sd-actions{padding:0 0 12px}.sd-actions>button{display:block;width:100%;min-height:44px;text-align:left;border:0;background:none;border-radius:5px;font-size:14px}.sd-actions>button:hover:not(:disabled){background:var(--sw-soft)}.sd-resource .sd-actions>.sd-hint{margin:0 13px 10px}.sd-destructive{border-top:1px solid var(--sw-line);padding-top:12px}.sd-resource .sd-actions>.spr-danger{color:#b63e49}:global(body[theme=dark] .sd-resource .sd-actions>.spr-danger){color:#ff9ca5}.sd-resource .spr-technical dl{font-size:12px;grid-template-columns:100px minmax(0,1fr)}.sd-resource .spr-technical dt{color:var(--sd-muted)}
</style>
