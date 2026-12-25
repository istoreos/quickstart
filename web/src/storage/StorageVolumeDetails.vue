<template>
 <section class="storage-volume-detail" data-storage-volume-detail>
  <div class="storage-volume-identity"><small>{{poolLabel}} · {{resource.name}}</small><h2>{{title}}</h2></div>
  <span class="storage-volume-state" :class="{warning:resource.readState!=='fresh'||['growing','reformatting'].includes(resource.details?.systemVolumeState||'')}">{{volumeState(resource)}}</span>
  <dl class="storage-volume-facts"><dt>容量上限</dt><dd>{{capacityLabel(resource.capacity.blockBytes)}}</dd><dt>文件系统</dt><dd>{{filesystem?.filesystem?.toUpperCase()|| (resource.details?.systemVolumeState==='unformatted'?'未格式化':'尚未核实')}}</dd><dt>挂载目录</dt><dd><code>{{volumeMountLocation(resource,resources)}}</code></dd><template v-if="consumer"><dt>使用方</dt><dd>{{consumer}}<small v-if="consumerPath">{{consumerPath}}</small></dd></template></dl>
  <p v-if="resource.details?.systemVolumeReason&&['preparing','growing','reformatting','needs-attention'].includes(resource.details?.systemVolumeState||'')" class="storage-volume-notice" role="status">{{resource.details.systemVolumeReason}}</p>
  <template v-if="resource.owner==='incus'"><a v-if="!hostIssue" class="storage-volume-primary" href="/cgi-bin/luci/admin/services/lighthost">在 LightHost 中管理</a><button v-else disabled class="storage-volume-primary" :title="hostIssue">在 LightHost 中管理</button><p v-if="hostIssue" class="storage-muted">{{hostIssue}}</p></template>
  <template v-else-if="primary==='open-files'"><a v-if="filesReady&&fileURL" class="storage-volume-primary" :href="fileURL" target="_blank" rel="noopener">打开文件</a><button v-else disabled class="storage-volume-primary">打开文件</button><p v-if="!filesReady||!fileURL" class="storage-muted">文件入口或挂载状态尚未核实。</p></template>
  <template v-else-if="primary!=='view'"><button class="storage-volume-primary" :disabled="!!primaryIssue&&primary!=='manage-sandbox'" @click="emit('action',primary==='manage-sandbox'?'sandbox':primary)">{{volumePrimaryLabel(primary)}}</button><p v-if="primaryIssue&&primary!=='manage-sandbox'" class="storage-muted" role="status">{{primaryIssue}}</p></template>
  <p v-if="verifiedSystem&&resource.details?.systemVolumePurpose==='generic'" class="storage-volume-context">{{filesystem?.mounts.length?'打开目录即可保存文件，不需要先绑定应用。':filesystem?.filesystem==='ext4'?'挂载时保留已有文件和 UUID，不重新格式化。':'先准备存储空间，再按需选择使用方。'}}</p>
  <button v-if="verifiedSystem&&resource.details?.systemVolumePurpose==='generic'&&resource.details?.systemVolumeState==='unformatted'&&!sandbox" class="storage-volume-link" @click="emit('action','sandbox')"><span><strong>用于系统沙箱</strong><small>由沙箱模块核对启动来源和原有系统</small></span><b>›</b></button>
  <button v-if="showHandoff" class="storage-volume-link" @click="emit('action','handoff')"><span><strong>{{resource.details?.systemVolumePurpose==='generic'?'后续使用':'应用接入条件'}}</strong><small>{{resource.details?.systemVolumePurpose==='docker'?'查看 Docker 存储接入与迁移':resource.details?.systemVolumePurpose==='lighthost-management'?'查看 LightHost 存储交接':'可选 · Docker 等应用接入'}}</small></span><b>›</b></button>
  <button v-if="(verifiedSystem&&filesystem?.filesystem==='ext4')||resource.owner==='incus'" class="storage-volume-link" @click="emit('action',sandbox?'sandbox':'recovery')"><span><strong>恢复点与备份</strong><small>{{resource.owner==='incus'?'由 LightHost 管理恢复点与备份':sandbox?'已关联系统沙箱 · 查看恢复点与维护':pointCount===null?'查看备份与恢复记录':pointCount?pointCount+' 个恢复点 · 查看备份与恢复记录':'尚无恢复点 · 查看可用的保护方式'}}</small></span><b>›</b></button>
  <details v-if="verifiedSystem" class="storage-volume-more"><summary>维护与更多</summary><div><button :disabled="!!growIssue" @click="emit('action',grow)"><span><strong>{{resource.details?.systemVolumeState==='growing'?'完成扩容':'扩容'}}</strong><small>{{growIssue||'增加卷的容量上限，并核对文件系统扩展。'}}</small></span><b>{{growIssue?'暂不可用':'›'}}</b></button><div v-if="resource.details?.systemVolumePurpose==='generic'&&filesystem?.mounts.length" class="storage-maintenance-row"><button :disabled="!!unmountIssue" @click="emit('action','unmount-system-volume')"><span><strong>卸载文件系统</strong><small>{{unmountIssue||'保留卷、文件和 UUID。'}}</small></span><b v-if="!unmountIssue">›</b></button><button v-if="unmountIssue&&dangerStep?.action==='release-owner-volume'" class="storage-danger-next" :aria-label="'前往'+dangerStep.label+'，以便卸载文件系统'" @click="emit('action',dangerStep.action)">需先释放 ›</button><span v-else-if="unmountIssue" class="storage-danger-blocked">暂不可用</span></div><button v-if="resource.details?.systemVolumePurpose==='generic'&&(filesystem?.details?.configuredMount||resource.details?.configuredMount)" :disabled="!!releaseIssue" @click="emit('action','release-system-volume-mount')"><span><strong>解除开机挂载配置</strong><small>{{releaseIssue||'只移除当前卷的 UUID 挂载配置；保留卷和文件。'}}</small></span><b>{{releaseIssue?'需先核对':'›'}}</b></button><button v-if="resource.details?.systemVolumeState==='reformatting'" :disabled="!!finishReformatIssue" @click="emit('action','finish-reformat-system-volume')"><span><strong>核实重新格式化结果</strong><small>{{finishReformatIssue||'只登记上次已完成的 EXT4；不会再次格式化。'}}</small></span><b>{{finishReformatIssue?'待核实':'›'}}</b></button><details class="storage-volume-danger"><summary><span><strong>危险操作</strong><small>{{resource.details?.systemVolumePurpose==='generic'?'重新格式化或删除卷':'删除卷'}}</small></span></summary>
    <div v-if="resource.details?.systemVolumePurpose==='generic'&&filesystem?.filesystem==='ext4'" class="storage-danger-row">
     <button class="storage-danger-main" :disabled="!!reformatIssue" @click="emit('action','reformat-system-volume')"><span><strong>重新格式化</strong><small>{{reformatIssue||'永久清空卷内文件，创建新的 EXT4 与 UUID。'}}</small></span><b v-if="!reformatIssue">›</b></button>
     <button v-if="reformatIssue&&dangerStep" class="storage-danger-next" :aria-label="'前往'+dangerStep.label+'，以便重新格式化'" @click="emit('action',dangerStep.action)">需先释放 ›</button>
     <span v-else-if="reformatIssue" class="storage-danger-blocked">暂不可用</span>
    </div>
    <div class="storage-danger-row">
     <button class="storage-danger-main" :disabled="!!deleteIssue" @click="emit('action','delete-system-volume')"><span><strong>删除卷</strong><small>{{deleteIssue||'永久删除此卷及其中全部文件。'}}</small></span><b v-if="!deleteIssue">›</b></button>
     <button v-if="deleteIssue&&dangerStep" class="storage-danger-next" :aria-label="'前往'+dangerStep.label+'，以便删除卷'" @click="emit('action',dangerStep.action)">需先释放 ›</button>
     <span v-else-if="deleteIssue" class="storage-danger-blocked">暂不可用</span>
    </div>
   </details></div></details>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {filesystemFor} from './diskLayout'
import {poolForResource} from './projection'
import {poolEntries,poolName,poolSource,volumeConsumer,volumeState,volumeMountLocation,volumePrimaryAction,volumePrimaryLabel,volumeFileURL,sandboxVolume,growAction,operationIssue} from './poolView'
import {useVolumePointCount} from './useVolumePointCount'
const props=defineProps<{resource:StorageResource;resources:StorageResource[];title:string;canManage:boolean;blocked:boolean;filesReady:boolean;hostIssue?:string}>()
const emit=defineEmits<{action:[name:string]}>()
const filesystem=computed(()=>filesystemFor(props.resource,props.resources))
const verifiedSystem=computed(()=>props.resource.owner==='system'&&props.resource.details?.systemOwnershipState==='verified')
const poolLabel=computed(()=>{const pool=poolForResource(props.resource,props.resources),entry=poolEntries(props.resources).find(e=>e.resource.id===pool?.id);return entry?poolName(entry)+' · '+poolSource(entry,props.resources):'存储池待核实'})
const consumer=computed(()=>volumeConsumer(props.resource,props.resources))
const showHandoff=computed(()=>verifiedSystem.value&&!sandbox.value&&(['docker','lighthost-management'].includes(props.resource.details?.systemVolumePurpose||'')||props.resource.details?.systemVolumePurpose==='generic'&&!!filesystem.value?.mounts.length&&!consumer.value.includes('Docker')))
const consumerPath=computed(()=>[...props.resource.consumers,...(filesystem.value?.consumers||[])].find(c=>c.id.startsWith('app:')&&c.destination)?.destination||'')
const sandbox=computed(()=>sandboxVolume(props.resource,props.resources))
const primary=computed(()=>volumePrimaryAction(props.resource,props.resources))
const fileURL=computed(()=>volumeFileURL(props.resource,props.resources))
const issue=(name:string)=>operationIssue(props.resource,name,props.canManage,props.blocked)
const primaryIssue=computed(()=>issue(primary.value))
const grow=computed(()=>growAction(props.resource))
const growIssue=computed(()=>issue(grow.value))
const unmountIssue=computed(()=>issue('unmount-system-volume'))
const releaseIssue=computed(()=>issue('release-system-volume-mount'))
const deleteIssue=computed(()=>issue('delete-system-volume'))
const reformatIssue=computed(()=>issue('reformat-system-volume'))
const finishReformatIssue=computed(()=>issue('finish-reformat-system-volume'))
const dangerStep=computed(()=>{
 if(!verifiedSystem.value||!props.canManage||props.blocked)return null
 if(consumer.value){
  const label=consumer.value.includes('Docker')?'Docker 存储迁移':consumer.value.includes('LightHost')?'LightHost 存储设置':consumer.value.includes('系统沙箱')?'系统沙箱管理':'所属应用'
  return {label,action:'release-owner-volume'}
 }
 if(props.resource.details?.systemVolumePurpose!=='generic')return null
 if(filesystem.value?.mounts.length&&!unmountIssue.value)return {label:'卸载文件系统',action:'unmount-system-volume'}
 if((filesystem.value?.details?.configuredMount||props.resource.details?.configuredMount)&&!releaseIssue.value)return {label:'解除开机挂载配置',action:'release-system-volume-mount'}
 return null
})

const pointCount=useVolumePointCount(()=>props.resource,()=>props.resources)
</script>
<style scoped>
.storage-volume-detail{color:var(--storage-text);font-size:13px}.storage-volume-identity small{display:block;color:var(--storage-muted);font-size:11px}.storage-volume-identity h2{font-size:22px;line-height:1.35;margin:6px 0 13px}.storage-volume-state{display:inline-flex;background:#f1f4f8;color:#617187;border-radius:4px;padding:5px 9px;font-size:11px}.storage-volume-state.warning{background:#fff2de;color:#97621a}.storage-volume-facts{display:grid;grid-template-columns:100px minmax(0,1fr);gap:0 12px;margin:20px 0 28px}.storage-volume-facts dt,.storage-volume-facts dd{padding:9px 0;margin:0;line-height:1.5}.storage-volume-facts dt{color:var(--storage-muted)}.storage-volume-facts dd small{display:block;color:var(--storage-muted);font-size:11px;margin-top:3px}.storage-volume-facts code{overflow-wrap:anywhere;background:none;padding:0;color:inherit}.storage-volume-primary{display:flex;align-items:center;justify-content:center;width:100%;min-height:44px;border:0;border-radius:6px;background:var(--storage-accent);color:#fff!important;font-weight:600;text-decoration:none}.storage-volume-primary:disabled{opacity:.5}.storage-volume-context,.storage-volume-notice{font-size:12px;line-height:1.65;color:var(--storage-muted);margin:12px 0 18px}.storage-volume-notice{color:#97621a}.storage-volume-link{display:flex;justify-content:space-between;align-items:center;width:100%;min-height:58px;text-align:left;border:0;border-bottom:1px solid var(--storage-line);background:none;padding:11px 0;color:var(--storage-text)}.storage-volume-link span,.storage-volume-more button span{display:grid;gap:4px}.storage-volume-link strong,.storage-volume-more strong{font-size:13px}.storage-volume-link small,.storage-volume-more small{font-size:11px;color:var(--storage-muted);line-height:1.5}.storage-volume-link b,.storage-volume-more b{font-size:17px;font-weight:400;color:var(--storage-muted)}.storage-volume-more{border-bottom:1px solid var(--storage-line)}.storage-volume-more>summary{list-style:none;cursor:pointer;padding:17px 0;font-weight:600}.storage-volume-more>summary::-webkit-details-marker{display:none}.storage-volume-more>summary:after{content:'⌄';float:right;color:var(--storage-muted)}.storage-volume-more[open]>summary:after{content:'⌃'}.storage-volume-more button{display:flex;align-items:center;justify-content:space-between;gap:10px;width:100%;min-height:59px;padding:9px 0;text-align:left;border:0;border-top:1px solid var(--storage-line);background:none;color:var(--storage-text)}.storage-volume-more button:disabled{opacity:.55}.storage-volume-danger{border-top:1px solid var(--storage-line)}.storage-volume-danger>summary{padding:15px 0;cursor:pointer;color:#ac4751}.storage-volume-danger>summary small{margin-left:8px}.storage-volume-danger button{color:#ac4751}
/* Keep the real volume actions aligned with the storage design drawer. */
.storage-volume-more button{border-top:0;border-radius:5px;min-height:54px;padding:7px 2px}
.storage-volume-more button:hover:not(:disabled){background:var(--storage-soft,#f5f7fa)}
.storage-volume-more button:disabled{opacity:1;cursor:not-allowed}
.storage-volume-more button:disabled strong{color:var(--storage-muted)}
.storage-volume-more button:disabled b{padding:3px 7px;border-radius:4px;background:var(--storage-soft,#f1f4f8);color:var(--storage-muted);font-size:10px;white-space:nowrap}
.storage-volume-danger>summary{display:flex;align-items:center;justify-content:space-between;min-height:48px;padding:7px 2px}
.storage-volume-danger>summary>span{display:grid;gap:2px}
.storage-volume-danger>summary strong{font-size:13px;font-weight:500}
.storage-volume-danger>summary small{margin:0;color:var(--storage-muted);font-size:10px}
.storage-volume-danger>summary::after{content:'›';font-size:18px}
.storage-volume-danger[open]>summary::after{transform:rotate(90deg)}
.storage-danger-row,.storage-maintenance-row{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:center;gap:8px}
.storage-volume-more .storage-danger-row .storage-danger-main,.storage-volume-more .storage-maintenance-row>button:first-child{min-width:0}
.storage-danger-main span{min-width:0}
.storage-danger-main small{overflow-wrap:anywhere}
.storage-volume-more .storage-danger-row .storage-danger-next,.storage-volume-more .storage-maintenance-row .storage-danger-next{width:auto;min-height:32px;padding:5px 9px;border:1px solid var(--storage-line);border-radius:5px;color:var(--storage-accent);font-size:11px;font-weight:600;white-space:nowrap}
.storage-danger-next:hover{background:var(--storage-soft,#f5f7fa)}
.storage-danger-blocked{padding:4px 7px;border-radius:4px;background:var(--storage-soft,#f1f4f8);color:var(--storage-muted);font-size:10px;white-space:nowrap}
.storage-volume-more>summary{min-height:55px;font-weight:400}
.storage-volume-more>summary:after{content:'›';font-size:18px;line-height:1;transform:rotate(0);transition:transform .15s ease}
.storage-volume-more[open]>summary:after{content:'›';transform:rotate(90deg)}
</style>
