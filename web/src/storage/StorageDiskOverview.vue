<template>
 <section class="storage-disk-overview storage-disk-action-overview" data-storage-disk-overview>
  <span class="storage-disk-device">{{resource.kind==='md'?'RAID 逻辑设备':resource.protected?'系统盘':'硬盘'}} · {{resource.currentPath}}</span>
  <div class="storage-disk-title-row"><h2>{{deviceName(resource).toUpperCase()}} <span>· {{capacityLabel(resource.capacity.blockBytes)}}</span></h2><span class="storage-status" :class="{warning:!fresh||!!mdLayoutIssue(resource)||gptBlocked}">{{!fresh?'信息待核实':mdLayoutIssue(resource)?'阵列需核对':gptBlocked?'分区表需核对':'运行正常'}}</span></div>
  <div v-if="gptBlocked" class="storage-disk-note" data-gpt-health role="status"><strong>{{repairable?'分区表需要整理':'分区表状态尚未核实'}}</strong><p>{{repairable?'现有分区继续保留；备份 GPT 位于旧位置。先检查修复方案，再使用预计空闲空间。':'当前分区表存在冲突或读取失败，暂停分区与格式化。请查看技术信息和任务记录。'}}</p><small v-if="resource.details?.gptHealthReason">技术原因：{{resource.details.gptHealthReason}}</small><div><button class="storage-text-action" :disabled="!canManage||diagnosticLoading" @click="downloadDiagnostics">{{diagnosticLoading?'正在读取…':'下载分区表诊断快照'}}</button><button v-if="gptState==='unknown'" class="storage-text-action" @click="$emit('action','refresh')">重新检测</button></div><small v-if="diagnosticError" role="alert">{{diagnosticError}}</small></div>
  <p v-if="memberArray" class="storage-disk-note">🔒 此硬盘属于 {{deviceName(memberArray).toUpperCase()}}。成员分区不能单独格式化或重新规划。</p>
  <p v-if="resource.kind==='md'" class="storage-disk-note">成员硬盘 → {{deviceName(resource).toUpperCase()}} 阵列 → 分区 → 文件系统或存储池 → 卷。要创建卷，请在分区规划中选择“应用存储”。</p>
  <p v-if="resource.kind==='md'&&wholeFilesystem" class="storage-disk-note">现有文件系统直接位于整块阵列，没有分区。可继续使用；改为标准分区前须先释放占用，并会清除原文件。</p>
  <p v-if="resource.protected" class="storage-disk-note">系统、引导及根目录受保护；{{planTarget?'未分配空间可单独创建分区。':hasUnusableRange?'剩余未分配空间当前无法创建分区，保留原状。':'其他范围可单独查看。'}}</p>
  <p class="storage-disk-layout-summary" data-storage-disk-summary>{{layoutSummary}}</p>
  <button v-if="!memberArray&&(!resource.protected||planTarget||repairable)" class="storage-whole-task-card" :disabled="!!primary.issue" :aria-describedby="primary.issue?'storage-disk-primary-reason':undefined" @click="repairable?$emit('action','gpt-repair'):planTarget&&!empty?$emit('action','use-free',planTarget):$emit('action','adjust')"><span><strong>{{primary.label}}</strong><small>{{primaryDescription}}</small></span><i aria-hidden="true">›</i></button>
  <p v-if="primary.issue&&!memberArray&&(!resource.protected||planTarget||repairable)" id="storage-disk-primary-reason" class="storage-disk-note" role="status">{{primary.issue}}</p>
  <button v-if="!memberArray&&!empty&&planTarget&&!gptBlocked" class="storage-section-link storage-whole-replan" :disabled="!!entryIssue" @click="$emit('action','adjust')"><span><strong>重新规划整块设备</strong><small>逐个卸载文件系统，再全局安排保留、删除与新建</small></span><i aria-hidden="true">›</i></button>
  <button v-if="resource.kind==='md'||memberArray" class="storage-section-link" @click="$emit('action','raid')"><span><strong>查看 RAID 阵列与成员</strong></span><i aria-hidden="true">›</i></button>
  <button v-else class="storage-section-link" @click="$emit('action','maintenance')"><span><strong>硬盘健康与检测</strong></span><i aria-hidden="true">›</i></button>
  <details class="storage-disk-technical"><summary>技术信息</summary><dl><dt>设备路径</dt><dd>{{resource.currentPath}}</dd><template v-if="resource.kind==='md'"><dt>阵列级别</dt><dd>{{resource.details?.mdLevel||'未核实'}}</dd><dt>成员数量</dt><dd>{{resource.parents.length}}</dd></template><template v-else><dt>型号</dt><dd>{{resource.model||'未提供'}}</dd><dt>序列号</dt><dd>{{resource.identity.serial||'未提供'}}</dd><dt>连接类型</dt><dd>{{resource.transport||'未提供'}}</dd></template><dt>分区表</dt><dd>{{tableName}}</dd></dl><template v-if="resource.kind==='disk'&&['dos','mbr','msdos'].includes(resource.partitionTable||'')"><button :disabled="!!entryIssue||resource.protected||!!resource.filesystem||resource.owner==='foreign'||resource.owner==='incus'" @click="$emit('action','rebuild-gpt')">重新规划为 GPT ›</button><p>删除全部原分区和原文件，重新规划为 GPT；不提供保留数据转换。最终核对前不写入。</p></template></details>
 </section>
</template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import {capacityLabel,type StorageResource} from './types'
import {deviceName,diskRegions,filesystemFor,wholeUnallocated} from './diskLayout'
import {mdLayoutIssue} from './diskLayout'
import {raidMemberOwners} from './projection'
import {quickFileBudget} from './quickFile'
import {inspectGPTDiagnostics} from './gptRepairClient'
const props=defineProps<{resource:StorageResource;resources:StorageResource[];fresh:boolean;canManage:boolean;blocked:boolean}>()
const diagnosticLoading=ref(false),diagnosticError=ref('')
async function downloadDiagnostics(){if(diagnosticLoading.value)return;diagnosticLoading.value=true;diagnosticError.value='';try{const data=await inspectGPTDiagnostics(props.resource.id),blob=new Blob([JSON.stringify({schema:'quickstart-gpt-diagnostics-v1',capturedAt:new Date().toISOString(),...data},null,2)],{type:'application/json'}),url=URL.createObjectURL(blob),anchor=document.createElement('a');anchor.href=url;anchor.download='quickstart-gpt-'+deviceName(props.resource).toLowerCase()+'-diagnostics.json';document.body.append(anchor);anchor.click();anchor.remove();setTimeout(()=>URL.revokeObjectURL(url),1000)}catch(e){diagnosticError.value=e instanceof Error?e.message:'诊断快照下载失败'}finally{diagnosticLoading.value=false}}
defineEmits<{action:[name:string,target?:StorageResource]}>()
const memberArray=computed(()=>raidMemberOwners(props.resources).get(props.resource.id))
const regions=computed(()=>diskRegions(props.resource,props.resources)),empty=computed(()=>wholeUnallocated(props.resource,props.resources))
const partitions=computed(()=>regions.value.filter(r=>r.kind==='partition'))
const planTargets=computed(()=>regions.value.filter(r=>r.kind==='unallocated-range'&&quickFileBudget(props.resource,r,props.resources)).sort((a,b)=>BigInt(a.capacity.blockBytes||'0')===BigInt(b.capacity.blockBytes||'0')?0:BigInt(a.capacity.blockBytes||'0')>BigInt(b.capacity.blockBytes||'0')?-1:1))
const planTarget=computed(()=>planTargets.value[0])
const hasUnusableRange=computed(()=>regions.value.some(r=>r.kind==='unallocated-range')&&!planTarget.value)
const wholeFilesystem=computed(()=>regions.value.length===1&&regions.value[0].id===props.resource.id&&!!filesystemFor(props.resource,props.resources))
const mountedCount=computed(()=>wholeFilesystem.value?(filesystemFor(props.resource,props.resources)?.mounts.length?1:0):partitions.value.filter(r=>filesystemFor(r,props.resources)?.mounts.length||r.mounts.length).length)
const freeBytes=computed(()=>regions.value.filter(r=>r.kind==='unallocated-range').reduce((sum,r)=>sum+BigInt(r.capacity.blockBytes||'0'),0n))
const gptState=computed(()=>props.resource.details?.gptHealth||''),gptBlocked=computed(()=>props.resource.partitionTable==='gpt'&&!!gptState.value&&gptState.value!=='healthy'),repairable=computed(()=>gptState.value==='repairable-relocation')
const freeSummary=computed(()=>freeBytes.value?` · ${capacityLabel(String(freeBytes.value))} ${gptBlocked.value?'预计空闲，待核验':'未分配'}`:'')
const layoutSummary=computed(()=>wholeFilesystem.value?`整盘文件系统 · ${mountedCount.value?'已挂载':'未挂载'}${freeSummary.value}`:`${partitions.value.length} 个分区 · ${mountedCount.value} 个已挂载${freeSummary.value}`)
const tableName=computed(()=>props.resource.partitionTable==='gpt'?'GPT':['dos','mbr','msdos'].includes(props.resource.partitionTable||'')?'MBR':props.resource.partitionTable||'未创建')
const scopedIssue=computed(()=>!props.fresh?'当前状态尚未核实，请重新读取。':!props.canManage?'当前没有存储修改权限。':props.blocked?'请先核对原任务，再继续规划。':memberArray.value?'RAID 成员硬盘不能单独规划。':mdLayoutIssue(props.resource)|| (props.resource.readOnly?'设备为只读，不能规划分区。':''))
const entryIssue=computed(()=>scopedIssue.value||(props.resource.protected?'系统盘受保护，不能重新规划整块硬盘。':''))
const targetIssue=computed(()=>{const op=planTarget.value?.operations.find(item=>item.name==='create-range');return op&&!op.allowed?op.reasons.map(reason=>reason.message).filter(Boolean).join('；')||'所选空间当前不能创建分区。':''})
const primary=computed(()=>({label:repairable.value?'检查修复方案':empty.value?'初始化并创建分区':planTarget.value?'使用未分配空间':wholeFilesystem.value?'重新设置为标准分区':props.resource.kind==='md'?'重新规划整块阵列':'重新规划整块硬盘',issue:repairable.value?scopedIssue.value:gptBlocked.value?'请先核对分区表状态。':(planTarget.value?scopedIssue.value:entryIssue.value)||targetIssue.value}))
const primaryDescription=computed(()=>repairable.value?'保留全部现有分区与文件，先整理 GPT 元数据':empty.value?'设置分区数量，或按普通、应用和 LightHost 用途规划':planTarget.value?`保留全部现有分区，仅在 ${capacityLabel(planTarget.value.capacity.blockBytes)} 空间安排一个或多个新分区`:wholeFilesystem.value?'先卸载整盘文件系统，再决定保留、删除和新建哪些分区':'逐个卸载文件系统，再决定保留、删除和新建哪些分区')
defineExpose({primary:computed(()=>undefined)})
</script>
