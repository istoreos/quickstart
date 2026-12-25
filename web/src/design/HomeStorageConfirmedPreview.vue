<!-- DESIGN ONLY: accepted homepage boundary — safe light actions here, planning in /storage. -->
<template>
  <Card title="磁盘信息" :home-menu="menu">
    <template #icon><DiskIcon class="home-storage-title-icon" color="currentColor"/></template>
    <template #settings><WidgetPrimaryAction icon="folder" class="btn_settings" data-home-files-entry @click="openFiles"><template #icon><FolderIcon color="currentColor"/></template>文件管理</WidgetPrimaryAction></template>

    <div class="confirmed-home-storage" data-confirmed-home-storage @click.capture="captureDiskAction">
      <section v-for="group in groups" :key="group.id" class="confirmed-disk-group" :data-storage-group="group.id">
        <h3><span class="confirmed-group-icon" :class="group.id"><component :is="group.icon"/></span>{{group.label}}</h3>
        <div v-for="disk in group.disks" :key="disk.name" class="confirmed-disk-row" :class="{'confirmed-format-row':hasInlineFormat(disk)}" :data-home-disk="disk.name">
          <DiskItem :disk="disk" :smart-warning="true"/>
          <button class="confirmed-open" type="button" :aria-label="'查看硬盘 '+disk.name" title="查看分区与安全状态" @click="openDisk(disk)"><DiskInfoIcon/></button>
          <p v-if="rowState(disk)" class="disk-state" :class="{warning:diskReadIssue(disk)||hasPending(disk.name)}">{{rowState(disk)}}</p>
        </div>
      </section>
      <footer v-if="allDisks.length>3" class="confirmed-storage-footer"><span>{{allDisks.length}} 块硬盘</span><button :aria-expanded="expanded" @click="expanded=!expanded">{{expanded?'收起':'展开其余 '+(allDisks.length-3)+' 块'}} <span aria-hidden="true">⌄</span></button></footer>
      <p v-if="!allDisks.length" class="confirmed-storage-empty">尚未发现硬盘</p>
    </div>
  </Card>

  <NetworkWidgetDialog v-if="selected" :title="dialogTitle" @close="closeDialog">
    <div class="home-storage-dialog" data-home-storage-dialog :data-flow="flow">
      <div v-if="pending" class="safety-banner pending" role="status" data-pending-conflict>
        <strong>已有待执行操作</strong><span>{{pending}}。首页不会追加新的写入操作，请继续处理或撤销计划。</span>
        <div v-if="!pendingCancelConfirm" class="pending-banner-actions"><button class="primary" type="button" @click="openPendingTask">继续处理</button><button type="button" @click="pendingCancelConfirm=true">撤销计划</button></div>
        <div v-else class="pending-cancel-confirm" data-pending-cancel-confirm><span>撤销后不会修改磁盘，可以重新规划。</span><button type="button" @click="pendingCancelConfirm=false">保留计划</button><button type="button" class="danger" @click="cancelPendingTask">确认撤销</button></div>
      </div>
      <div v-else-if="diskIssue" class="safety-banner" role="status" data-disk-read-issue><strong>当前信息不可靠</strong><span>{{diskIssue}}</span></div>

      <template v-if="flow==='info'">
        <p class="disk-model">{{selected.venderModel||'磁盘型号待核实'}}</p>
        <div class="partition-heading"><strong>分区 / 挂载点</strong><strong>分区容量</strong></div>
        <article v-for="part in visibleParts(selected)" :key="part.name||part.path" class="partition-entry" :data-quick-part="part.name||part.path">
          <header><strong>{{isUnallocated(part)?'未分区':part.name||part.path}} <span v-if="part.isSystemRoot||part.protected">（系统保护）</span><span v-else-if="part.owner">（{{part.owner}} 管理）</span><span v-else-if="!part.mountPoint&&!isUnallocated(part)">（未挂载）</span></strong><b>{{part.total||selected.total||selected.size||'待读取'}}</b></header>
          <p v-if="!isUnallocated(part)"><code v-if="part.mountPoint">{{part.mountPoint}}</code><span v-else-if="part.owner">由 {{part.owner}} 管理</span><span v-else>尚未挂载</span>　文件系统：{{String(part.filesystem||'未识别').toUpperCase()}}<template v-if="part.mountPoint">　可读写状态：{{part.isReadOnly?'只读':'读写'}}</template></p>
          <p v-if="part.isReadOnly&&!part.protected&&!part.isSystemRoot" class="compatibility-note">此分区为只读状态，可能无法写入数据</p>
          <p v-if="part.mountPoint&&filesystem(part)==='ext4'&&!part.protected&&!part.isSystemRoot">开机自动挂载：{{part.autoMount===false?'未启用':'已配置'}} · {{part.mountPoint}}</p>
          <div v-if="part.mountPoint&&part.usage!==undefined&&!part.protected&&!part.isSystemRoot" class="partition-meter"><i :style="{width:part.usage+'%'}"></i></div>
          <small v-if="part.mountPoint&&part.usage!==undefined&&!part.protected&&!part.isSystemRoot" class="partition-used"><span>已使用：{{part.used||selected.used||'待读取'}} / {{part.total||selected.total||selected.size||'待读取'}}</span><span>可用：{{part.available||'待读取'}}</span></small>
          <p v-if="!part.owner&&!part.protected&&!part.isSystemRoot&&['ntfs','vfat','exfat'].includes(filesystem(part))" class="compatibility-note" data-filesystem-warning>此文件系统不支持Docker等应用数据，建议格式化成EXT4文件系统</p>
          <div class="partition-actions">
            <button v-if="isLvmMember(part)" class="secondary-action lvm-pool-action" @click="openPool(part)">查看存储池与卷</button>
            <button v-if="!part.mountPoint&&!partitionRestriction(selected,part,hasPending(selected.name))" class="secondary-action" @click="beginMount(part)">手动挂载</button>
            <button v-if="isUnallocated(part)&&!part.protected&&!pending" class="secondary-action" @click="beginFormat(part)">格式化并挂载</button>
          </div>
        </article>
        <article v-if="!visibleParts(selected).length" class="partition-entry free-space" data-unallocated-space>
          <header><strong>未分配</strong><b>{{selected.size||'容量待读取'}}</b></header>
          <p>这块硬盘尚未创建文件分区。首页只提供单个普通 EXT4 文件分区的快捷方案。</p>
          <p v-if="diskIssue||pending" class="restriction-note">{{pending?'已有待执行操作，不能继续。':diskIssue}}</p>
          <button v-else class="secondary-action" @click="beginFormat">创建普通文件分区</button>
        </article>
        <div class="dialog-footer split"><button class="text-action" @click="pending?openPendingTask():openAdvanced()">{{pending?'继续处理待执行任务':'前往磁盘管理 ›'}}</button><button @click="closeDialog">关闭</button></div>
      </template>

      <form v-else-if="flow==='mount'" class="mount-config" data-mount-config @submit.prevent="reviewMount">
        <div class="mount-intro"><h3>安全挂载已有文件系统</h3><p class="flow-device">{{selected.name.toUpperCase()}} · {{mountPart?.name}} · {{String(mountPart?.filesystem||'').toUpperCase()}}</p><p class="flow-note">保留现有分区、文件与 UUID，不格式化。</p></div>
        <fieldset class="mount-location"><legend>挂载位置</legend><div class="mount-options"><label class="choice-row"><input v-model="mountMode" type="radio" value="auto"/> 自动生成（推荐）</label><label class="choice-row"><input v-model="mountMode" type="radio" value="manual"/> 手动设置</label></div><code v-if="mountMode==='auto'" class="recommended-path">{{recommendedPath}}</code><label v-if="mountMode==='manual'">挂载点<input v-model.trim="manualPath" aria-label="挂载点" placeholder="/mnt/my-files" autofocus/></label><p class="mount-help">目录须位于 /mnt 下；不能覆盖已有数据、符号链接或其他挂载。</p></fieldset>
        <label class="mount-boot"><input v-model="autoMount" type="checkbox"/><span><strong>开机自动挂载</strong><small>推荐开启，设备接入后自动恢复此挂载位置。</small></span></label>
        <p v-if="filesystemWarning(mountPart||undefined)" class="compatibility-note">{{filesystemWarning(mountPart||undefined)}}</p>
        <p v-if="pathProblem" class="restriction-note" role="alert" data-path-issue>{{pathProblem}}</p>
        <div class="dialog-footer"><button type="button" @click="flow='info'">返回</button><button class="primary" type="submit" :disabled="!!pathProblem">核对挂载</button></div>
      </form>

      <template v-else-if="flow==='mount-review'">
        <h3>核对挂载</h3><dl class="review-facts"><dt>来源</dt><dd>{{selected.name.toUpperCase()}} / {{mountPart?.name}}</dd><dt>文件系统</dt><dd>{{String(mountPart?.filesystem||'').toUpperCase()}}</dd><dt>挂载位置</dt><dd><code>{{targetPath}}</code></dd><dt>开机自动挂载</dt><dd>{{autoMount?'启用':'不启用，仅本次挂载'}}</dd><dt>数据处理</dt><dd>保留已有文件，不格式化</dd></dl>
        <label class="ack-row"><input v-model="acknowledged" type="checkbox"/> 我已核对来源与挂载位置。</label>
        <div class="dialog-footer"><button @click="flow='mount'">返回修改</button><button class="primary" :disabled="!acknowledged" @click="execute('mount')">确认挂载</button></div>
      </template>

      <form v-else-if="flow==='format'" class="file-partition" data-file-partition data-format-config @submit.prevent="reviewFormat">
        <p class="fp-target" data-fixed-free-target><strong>{{selected.name.toUpperCase()}}</strong> · 剩余空间 {{capacityLabel}}</p>
        <StorageCapacityControlPrototype :model-value="formatCapacity" :capacity="formatExtent" :alignment="formatAlignment" @change="changeFormatCapacity"/>
        <div class="fp-filesystem"><span>文件系统</span><strong>EXT4</strong><small>用于保存和共享文件</small></div>
        <fieldset><legend>挂载位置</legend><div class="fp-options"><label><input v-model="mountMode" type="radio" value="auto"/>自动生成（推荐）</label><label><input v-model="mountMode" type="radio" value="manual"/>手动设置</label></div><p v-if="mountMode==='auto'" class="fp-path">预计 {{formatRecommendedPath}}</p><label v-else class="fp-manual"><span class="fp-muted">使用 /mnt 下的目录</span><input v-model.trim="manualPath" placeholder="/mnt/my-files" aria-label="挂载点"/></label><p v-if="pathProblem" class="fp-message" role="status">{{pathProblem}}</p></fieldset>
        <label class="fp-boot"><input v-model="autoMount" type="checkbox"/>开机自动挂载</label>
        <p class="fp-preserved">{{preservedMessage}}</p>
        <footer><button type="button" @click="flow='info'">取消</button><button type="submit" class="fp-primary" :disabled="!!pathProblem||formatCapacity<.015625">核对方案</button></footer>
      </form>

      <template v-else-if="flow==='format-review'">
        <section class="file-partition" data-file-partition-review><p class="fp-target"><strong>{{selected.name.toUpperCase()}}</strong> · 仅使用所选未分配空间</p><ol class="fp-steps"><li>创建普通分区</li><li>格式化为 EXT4</li><li>挂载并使用</li></ol><dl><dt>本次容量</dt><dd>{{formatSize}}</dd><dt>完成后剩余</dt><dd>{{remainingLabel}}</dd><dt>挂载位置</dt><dd>{{targetPath}}</dd><dt>开机自动挂载</dt><dd>{{autoMount?'启用':'不启用，仅本次挂载'}}</dd></dl><p class="fp-preserved">{{preservedMessage}}</p><p class="fp-muted">仅使用所选未分配空间；执行失败不自动回滚。</p><footer><button @click="flow='format'">返回修改</button><button class="fp-primary" @click="execute('format')">创建并挂载</button></footer></section>
      </template>

      <template v-else-if="flow==='running'"><div class="flow-result running" role="status"><span>…</span><h3>正在提交操作</h3><p>关闭窗口不会假定任务成功；完成后将以实际结果更新。</p></div></template>

      <template v-else-if="flow==='result'&&lastOperation==='format'&&resultKind==='success'">
        <section class="file-partition" data-file-partition-result><dl><dt>分区</dt><dd>{{formatPartitionName}} · {{formatSize}}</dd><dt>文件系统</dt><dd>EXT4</dd><dt>挂载位置</dt><dd>{{targetPath}}</dd><dt>开机自动挂载</dt><dd>{{autoMount?'已配置':'未启用，仅本次挂载'}}</dd><dt>剩余未分配</dt><dd>{{remainingLabel}}</dd></dl><p class="fp-preserved">{{preservedMessage}}</p><p class="fp-muted">{{autoMount?'已保存开机挂载配置。':'本次已挂载，未启用开机自动挂载。'}}内存演示，未操作真实硬盘。</p><footer><button @click="openAdvanced(formatPartitionName)">查看分区</button><button class="fp-primary" @click="showDestination(targetPath)">打开文件</button><button v-if="resumeSharing" class="fp-primary" data-continue-sharing @click="continueSharing">继续创建局域网共享</button><button @click="closeDialog">完成</button></footer></section>
      </template>

      <template v-else>
        <div class="flow-result" :class="resultKind" :data-operation-result="resultKind"><span>{{resultKind==='success'?'✓':resultKind==='failed'?'!':'?'}}</span><h3>{{resultTitle}}</h3><p>{{resultDetail}}</p></div>
        <div class="dialog-footer result-actions"><button v-if="resultKind==='success'" @click="showDestination(targetPath)">打开文件</button><button @click="openJobs">查看任务记录</button><button v-if="resultKind==='failed'" @click="retryFlow">重新核对</button><button v-if="resultKind==='success'&&resumeSharing" class="primary" data-continue-sharing @click="continueSharing">继续创建局域网共享</button><button v-else class="primary" @click="closeDialog">完成</button></div>
      </template>
    </div>
  </NetworkWidgetDialog>
</template>

<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import Card from '../pages/index/components/Card.vue'
import DiskItem from '../pages/index/components/DiskItem.vue'
import DiskIcon from '../components/svg/disk1.vue'
import FolderIcon from '../components/svg/folder.vue'
import FinanceIcon from '../components/svg/finance.vue'
import MemoryIcon from '../components/svg/memory.vue'
import DiskInfoIcon from '../components/svg/diskinfo.vue'
import WidgetPrimaryAction from '../home/WidgetPrimaryAction.vue'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import StorageCapacityControlPrototype from './StorageCapacityControlPrototype.vue'
import {useHomeSnapshot} from '../home/widgetContext'
import {diskReadIssue,filesystem,filesystemWarning,isUnallocated,mountPathIssue,partitionRestriction} from './homeStorageSafety'
import {clearPending,hasPending,markFormatted,markMounted,mergePreviewDisk,pendingSummary,recordStorageJob} from './homeStorageSession'

type Flow='info'|'mount'|'mount-review'|'format'|'format-review'|'running'|'result'
const route=useRoute(),router=useRouter(),disks=ref<any[]>([]),raids=ref<any[]>([]),expanded=ref(false),selected=ref<any|null>(null)
const flow=ref<Flow>('info'),mountPart=ref<any|null>(null),formatPart=ref<any|null>(null),formatCreatedName=ref(''),mountMode=ref<'auto'|'manual'>('auto'),manualPath=ref(''),formatCapacity=ref(0),formatAlignment=ref(4),autoMount=ref(true),acknowledged=ref(false)
const resultKind=ref<'success'|'failed'|'unknown'>('success'),resultTitle=ref(''),resultDetail=ref(''),lastOperation=ref<'mount'|'format'>('mount'),pendingCancelConfirm=ref(false)
const resumeSharing=ref(false)
useHomeSnapshot('disks',value=>disks.value=value.disks||[]);useHomeSnapshot('raid',value=>raids.value=value.disks||[])
const allDisks=computed(()=>[...disks.value,...raids.value].map(mergePreviewDisk)),shown=computed(()=>allDisks.value.slice(0,expanded.value?allDisks.value.length:3))
const isRaid=(disk:any)=>String(disk.name).startsWith('md'),isMounted=(disk:any)=>(disk.childrens||[]).some((part:any)=>part.mountPoint)
const groups=computed(()=>[{id:'root',label:'系统根目录',icon:DiskIcon,disks:shown.value.filter(d=>d.isSystemRoot)},{id:'data',label:'已挂载磁盘',icon:FinanceIcon,disks:shown.value.filter(d=>!d.isSystemRoot&&!isRaid(d))},{id:'raid',label:'RAID设备',icon:MemoryIcon,disks:shown.value.filter(isRaid)}].filter(group=>group.disks.length))
const pending=computed(()=>selected.value?pendingSummary(selected.value.name):''),diskIssue=computed(()=>diskReadIssue(selected.value||undefined))
const dialogTitle=computed(()=>flow.value==='info'?`分区信息 - ${selected.value?.name||''}【${selected.value?.size||'容量待读取'}】${selected.value?.isSystemRoot?'（系统盘）':''}`:flow.value==='format'?'格式化并挂载':flow.value==='format-review'?'核对方案':flow.value==='result'&&lastOperation.value==='format'&&resultKind.value==='success'?'普通文件分区已就绪':flow.value==='mount'?'手动挂载':flow.value==='mount-review'?'核对挂载':'操作结果')
const recommendedPath=computed(()=>`/mnt/${mountPart.value?.name||selected.value?.name||'disk'}-files`),formatPartitionName=computed(()=>formatCreatedName.value||nextPartitionName(selected.value)),formatRecommendedPath=computed(()=>`/mnt/${formatPartitionName.value}`)
const targetPath=computed(()=>mountMode.value==='auto'?(flow.value==='format'||flow.value==='format-review'||lastOperation.value==='format'?formatRecommendedPath.value:recommendedPath.value):manualPath.value)
const pathProblem=computed(()=>mountPathIssue(targetPath.value)),formatExtent=computed(()=>capacityGiB(formatPart.value?.total||formatPart.value?.size||selected.value?.size)),capacityLabel=computed(()=>identityCapacity(formatExtent.value)),formatSize=computed(()=>identityCapacity(formatCapacity.value)),remainingLabel=computed(()=>identityCapacity(Math.max(0,formatExtent.value-formatCapacity.value))),preservedMessage=computed(()=>selected.value?.isSystemRoot||(selected.value?.childrens||[]).some((part:any)=>part.isSystemRoot||part.protected)?'系统分区与其他分区保留。':'同盘其他分区与文件保留。')
const menu=computed(()=>[{label:'RAID管理',action:()=>router.push({path:'/storage',query:{tab:'raid'}})},{label:'S.M.A.R.T.',action:()=>router.push('/smart')},{label:'磁盘管理',action:()=>router.push('/storage')},{label:'挂载点',action:()=>showOriginal('/cgi-bin/luci/admin/system/mounts')}])
function rowState(disk:any){if(hasPending(disk.name))return '已有待执行操作';if(diskReadIssue(disk))return disk.connected===false?'未连接':'状态待核实';if((disk.childrens||[]).some((part:any)=>part.isReadOnly))return '包含只读分区';return ''}
function visibleParts(disk:any){return (disk?.childrens||[]).filter((part:any)=>{const bytes=previewCapacityBytes(part.total||part.size);if(bytes===null||bytes>=16*1024*1024)return true;if(isUnallocated(part))return false;return !!(part.protected||part.isSystemRoot||part.owner||part.mountPoint||part.filesystem)})}
function previewCapacityBytes(value:any){const match=String(value||'').trim().match(/^([0-9.]+)\s*(KiB|MiB|GiB|TiB)$/i);if(!match)return null;const amount=Number(match[1]),power=({kib:1,mib:2,gib:3,tib:4} as Record<string,number>)[match[2].toLowerCase()];return Number.isFinite(amount)?amount*1024**power:null}
function hasInlineFormat(disk:any){const parts=disk.childrens||[];return !disk.isSystemRoot&&(!parts.length||parts.length===1&&['No FileSystem','unallocated'].includes(String(parts[0]?.filesystem)))}
function isLvmMember(part:any){return filesystem(part)==='lvm2_member'}
function openPool(part:any){const pool=String(part?.owner||'').toLowerCase()==='lighthost'?'lh':'apps';closeDialog();void router.push({path:'/storage',query:{tab:'pools',pool,source:part?.name}})}
function captureDiskAction(event:MouseEvent){const target=event.target as Element;if(target.closest('.confirmed-open'))return;const action=target.closest('.disk_infoicon,.disk-item button');if(!action)return;const name=target.closest<HTMLElement>('[data-home-disk]')?.dataset.homeDisk,disk=allDisks.value.find(item=>item.name===name);if(disk){event.preventDefault();event.stopPropagation();openDisk(disk)}}
function openDisk(disk:any,sharingHandoff=false){selected.value=mergePreviewDisk(disk);flow.value='info';mountPart.value=null;formatPart.value=null;formatCreatedName.value='';acknowledged.value=false;resumeSharing.value=sharingHandoff;pendingCancelConfirm.value=false}
function closeDialog(){selected.value=null;flow.value='info';acknowledged.value=false;resumeSharing.value=false;pendingCancelConfirm.value=false}
function beginMount(part:any){if(partitionRestriction(selected.value,part,hasPending(selected.value.name)))return;mountPart.value=part;mountMode.value='auto';manualPath.value='';autoMount.value=true;acknowledged.value=false;flow.value='mount'}
function reviewMount(){if(!pathProblem.value){acknowledged.value=false;flow.value='mount-review'}}
function beginFormat(part?:any){if(diskIssue.value||pending.value)return;formatPart.value=part||{name:`${selected.value.name}-free`,total:selected.value.size,filesystem:'unallocated'};formatCreatedName.value=nextPartitionName(selected.value);formatAlignment.value=4;formatCapacity.value=alignedCapacity(formatExtent.value,formatExtent.value,formatAlignment.value);mountMode.value='auto';manualPath.value='';autoMount.value=true;acknowledged.value=false;flow.value='format'}
function changeFormatCapacity(value:{size:number;alignment:number}){formatCapacity.value=value.size;formatAlignment.value=value.alignment}
function reviewFormat(){if(!pathProblem.value){acknowledged.value=false;flow.value='format-review'}}
function execute(operation:'mount'|'format'){if((operation==='mount'&&!acknowledged.value)||pathProblem.value)return;lastOperation.value=operation;flow.value='running';window.setTimeout(()=>finishOperation(operation),350)}
function finishOperation(operation:'mount'|'format'){
  const scenario=String(route.query.scenario||'normal'),name=selected.value.name,verb=operation==='mount'?'挂载':'创建普通文件分区'
  if(scenario==='disk-write-error'){resultKind.value='failed';resultTitle.value=verb+'未完成';resultDetail.value='设备拒绝了写入请求，原有分区和文件未改变。';recordStorageJob(name,verb,'failed',resultDetail.value)}
  else if(scenario==='disk-result-unknown'){resultKind.value='unknown';resultTitle.value='提交结果未知';resultDetail.value='未能确认设备是否接受任务；首页不会显示成功，也不会自动重试。请查看任务记录。';recordStorageJob(name,verb,'unknown',resultDetail.value)}
  else{resultKind.value='success';resultTitle.value=operation==='mount'?'挂载成功':'普通文件分区已就绪';resultDetail.value=`${operation==='mount'?mountPart.value?.name:formatPartitionName.value} 已挂载到 ${targetPath.value}。${autoMount.value?'已启用开机自动挂载。':'仅本次挂载。'}`;if(operation==='mount')markMounted(selected.value,mountPart.value,targetPath.value,autoMount.value);else markFormatted(selected.value,formatPart.value,formatPartitionName.value,targetPath.value,formatSize.value,remainingLabel.value,autoMount.value);recordStorageJob(name,verb,'success',resultDetail.value);selected.value=mergePreviewDisk(selected.value)}
  flow.value='result'
}
function retryFlow(){acknowledged.value=false;flow.value=lastOperation.value==='mount'?'mount':'format'}
function openAdvanced(part?:string,operation?:string){const name=selected.value?.name,resume=resumeSharing.value?'sharing':undefined;closeDialog();void router.push({path:'/storage',query:{tab:String(name||'').startsWith('md')?'raid':'disks',disk:name,part,resume,operation}})}
function openPendingTask(){const name=selected.value?.name,resume=resumeSharing.value?'sharing':undefined;closeDialog();void router.push({path:'/storage',query:{tab:'jobs',disk:name,resume}})}
function cancelPendingTask(){const name=selected.value?.name;if(!name)return;clearPending(name);pendingCancelConfirm.value=false}
function openJobs(){const name=selected.value?.name;closeDialog();void router.push({path:'/storage',query:{tab:'jobs',disk:name}})}
function showOriginal(href:string){window.dispatchEvent(new CustomEvent('quickstart-business-destination',{detail:{href,preserveLegacy:true}}))}
function showDestination(path:string){showOriginal('/cgi-bin/luci/admin/services/linkease/file/?path='+encodeURIComponent(path))}
function openFiles(){showOriginal('/cgi-bin/luci/admin/services/linkease/file/')}
function openFromSharing(event:Event){
  const detail=(event as CustomEvent).detail||{},disk=allDisks.value.find(item=>String(item.name)===String(detail.diskName))
  if(!disk)return
  openDisk(disk,true)
  const part=(selected.value?.childrens||[]).find((item:any)=>String(item.name||item.path)===String(detail.partName))
  if(detail.action==='mount'&&part)beginMount(part)
  else if(detail.action==='format')beginFormat(part||(selected.value?.childrens||[]).find(isUnallocated))
}
function continueSharing(){const path=targetPath.value;closeDialog();window.dispatchEvent(new CustomEvent('quickstart-resume-sharing-wizard',{detail:{path}}))}
onMounted(()=>window.addEventListener('quickstart-open-storage-wizard',openFromSharing))
onUnmounted(()=>window.removeEventListener('quickstart-open-storage-wizard',openFromSharing))
function capacityGiB(value:any){const text=String(value||'').replace(/,/g,'').trim(),amount=parseFloat(text);if(!Number.isFinite(amount))return 0;if(/TiB/i.test(text))return amount*1024;if(/MiB/i.test(text))return amount/1024;if(/KiB/i.test(text))return amount/1024/1024;return amount}
function identityCapacity(value:number){if(!value)return '0 MiB';if(value<1)return `${Math.round(value*1024)} MiB`;return `${Number(value.toFixed(value>=10?2:3))} GiB`}
function alignedCapacity(value:number,maximum:number,grain:number){const step=grain/1024;return Math.max(0,Math.min(maximum,Math.floor((value+1e-10)/step)*step))}
function nextPartitionName(disk:any){const base=String(disk?.name||'disk'),numbers=(disk?.childrens||[]).map((part:any)=>String(part.name||'').match(/(\d+)$/)?.[1]).filter(Boolean).map(Number);return `${base}${Math.max(0,...numbers)+1}`}
</script>

<style scoped>
.home-storage-title-icon{width:21px;height:21px;color:var(--c-muted,var(--tit-color,#45556c))}.confirmed-home-storage{padding:0 4px;color:var(--c-text,var(--tit-color,#334155));font:12px/1.5 Arial,"Microsoft YaHei",sans-serif}.confirmed-disk-group+.confirmed-disk-group{margin-top:8px;padding-top:8px;border-top:1px solid var(--c-line,var(--border-color,#e4e8ef))}.confirmed-disk-group h3{display:flex;align-items:center;gap:10px;min-height:24px;margin:0 0 8px;color:inherit;font-size:14px}.confirmed-group-icon{display:grid;width:24px;height:24px;place-items:center;border-radius:5px;background:#dbeafe;color:#2b6cfc}.confirmed-group-icon.data{background:#f3e8ff;color:#9810f9}.confirmed-group-icon.other{background:#f1f5f9;color:#64748b}.confirmed-group-icon.raid{background:#dbfce7;color:#0bab47}.confirmed-group-icon :deep(svg){width:15px;height:15px}.confirmed-disk-row{position:relative;min-width:0;margin-top:8px;padding-bottom:4px}.confirmed-disk-row :deep(li.disk-item){width:100%;margin:0;list-style:none;color:inherit}.confirmed-disk-row :deep(.disk-item_name){min-height:24px;padding-right:42px;font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.confirmed-format-row :deep(li.disk-item.load>.disk_value){display:none}.confirmed-disk-row :deep(.progress-bar){height:6px!important;background:var(--c-soft,#e4e8ef)!important}.confirmed-disk-row :deep(.progress-bar-wrapper){margin-top:4px}.confirmed-disk-row :deep(.value-data>div:last-child){margin-top:6px!important;gap:6px 12px;flex-wrap:wrap;font-size:12px}.confirmed-disk-row :deep(.disk_infoicon){display:none!important}.confirmed-disk-row :deep(.disk_icon){padding-right:34px}.confirmed-open{position:absolute;right:0;top:-5px;display:grid;width:34px;height:34px;place-items:center;border:0;border-radius:50%;background:none;color:inherit;cursor:pointer}.confirmed-open :deep(svg){width:19px;height:19px}.confirmed-open:hover{background:var(--c-soft,#8881)}.disk-state{margin:5px 0 0;color:var(--c-muted);font-size:10px}.disk-state.warning{color:#a15d12}.confirmed-storage-footer{display:flex;align-items:center;justify-content:space-between;margin-top:10px;border-top:1px solid var(--c-line);color:var(--c-muted);font-size:10px}.confirmed-storage-footer button{min-height:38px;border:0;background:none;color:var(--c-accent,#625be8);font:inherit}.confirmed-storage-empty{color:var(--c-muted)}
.home-storage-dialog{color:var(--c-text,#334155);font:13px/1.6 system-ui}.disk-model{margin:0 0 12px;color:var(--c-muted);font-size:12px}.safety-banner{display:grid;gap:4px;margin-bottom:14px;padding:11px 12px;border:1px solid #e3a453;border-radius:8px;background:#fff8e9;color:#865311}.safety-banner.pending{border-color:#8e95ec;background:#f1f2ff;color:#4853b3}.pending-banner-actions,.pending-cancel-confirm{display:flex;align-items:center;justify-content:flex-end;gap:8px;margin-top:7px}.pending-banner-actions button,.pending-cancel-confirm button{min-height:34px;padding:5px 10px;border:1px solid #8991e5;border-radius:6px;background:#fff;color:#4853b3;font:inherit;cursor:pointer}.pending-banner-actions .primary{border-color:#5967dc;background:#5967dc;color:#fff}.pending-cancel-confirm>span{flex:1;font-size:11px}.pending-cancel-confirm .danger{border-color:#d65b5b;color:#b83232}.partition-heading,.partition-entry header{display:flex;justify-content:space-between;gap:12px}.partition-heading{padding-bottom:8px;border-bottom:1px solid var(--c-line);color:var(--c-muted);font-size:12px}.partition-entry{padding:12px 0;border-bottom:1px solid var(--c-line)}.partition-entry header strong{font-size:13px}.partition-entry header b{font-weight:400}.partition-entry p{margin:5px 0;color:var(--c-muted);font-size:11px}.partition-entry code{color:var(--c-accent)}.partition-entry small{display:block;margin-top:6px;color:var(--c-muted)}.partition-meter{height:6px;margin-top:8px;overflow:hidden;border-radius:4px;background:var(--c-soft)}.partition-meter i{display:block;height:100%;border-radius:inherit;background:#22c55e}.partition-actions{display:flex;align-items:center;gap:4px 10px;flex-wrap:wrap}.text-action{margin-top:8px;padding:2px 0;border:0;background:none;color:var(--c-accent,#5368df);font:11px/1.6 system-ui;cursor:pointer}.secondary-action{margin-top:8px;padding:7px 10px;border:1px solid var(--c-line);border-radius:5px;background:var(--c-panel);color:inherit;font:13px/1.6 system-ui}.compatibility-note{padding:7px 9px;border-radius:6px;background:#f4f1ff;color:#6651a7!important}.restriction-note{padding:7px 9px;border-radius:6px;background:#fff4e5;color:#995a13!important}.dialog-footer{display:flex;justify-content:flex-end;gap:9px;margin-top:16px}.dialog-footer.split{justify-content:space-between}.dialog-footer.split>span{display:flex;gap:8px}.dialog-footer button{min-height:38px;padding:7px 10px;border:1px solid var(--c-line);border-radius:5px;background:var(--c-panel);color:inherit;cursor:pointer;font:13px/1.6 system-ui}.dialog-footer .primary{border-color:#6270e7;background:#6270e7;color:#fff}.dialog-footer button:disabled{opacity:.5;cursor:not-allowed}.home-storage-dialog form label{display:grid;gap:7px;margin:15px 0}.home-storage-dialog input{min-height:38px;padding:7px 10px;border:1px solid var(--c-line);border-radius:6px;background:var(--c-panel);color:inherit}.home-storage-dialog input[type=range]{padding:0}.home-storage-dialog fieldset{margin:16px 0;padding:12px;border:1px solid var(--c-line);border-radius:8px}.home-storage-dialog .choice-row,.home-storage-dialog .ack-row{display:flex;align-items:center;gap:8px}.choice-row input,.ack-row input{min-height:auto;width:auto}.mount-intro{display:grid;gap:4px;margin-bottom:18px}.mount-intro h3,.mount-intro p{margin:0}.mount-location{border-radius:10px!important;padding:14px 16px 15px!important;margin:0!important}.mount-location legend{padding:0 6px;margin-left:-6px;font-weight:600}.mount-options{display:flex;flex-wrap:wrap;gap:8px 24px}.mount-options .choice-row{margin:0}.recommended-path{display:block;margin:10px 0 0;padding:9px 11px;border-radius:7px;background:var(--c-soft,#8881);color:inherit;font-weight:600;overflow-wrap:anywhere}.mount-help{margin:9px 0 0;color:var(--c-muted);font-size:12px}.home-storage-dialog .mount-boot{display:flex;align-items:flex-start;grid-template-columns:none;gap:10px;margin:14px 0 0;padding:12px 14px;border:1px solid var(--c-line);border-radius:10px;background:var(--c-soft,#8881)}.mount-boot input{width:auto;min-height:auto;margin-top:3px;padding:0;accent-color:var(--c-accent,#625be8)}.mount-boot span{display:grid;gap:2px}.mount-boot small{color:var(--c-muted);font-size:11px;line-height:1.5}.flow-device{font-weight:600}.flow-note{color:var(--c-muted);font-size:11px}.format-warning{padding:12px;border-radius:6px;background:var(--c-soft);line-height:1.7}.review-facts{display:grid;grid-template-columns:90px 1fr;gap:9px;margin:16px 0}.review-facts dt{color:var(--c-muted)}.review-facts dd{margin:0}.flow-result{text-align:center;padding:15px}.flow-result>span{display:grid;width:42px;height:42px;margin:auto;place-items:center;border-radius:50%;background:#dcfce7;color:#159552;font-size:22px}.flow-result.failed>span{background:#fee2e2;color:#bd3131}.flow-result.unknown>span{background:#fff3d6;color:#a6660f}.flow-result.running>span{background:#eef0ff;color:#5d68da}.flow-result h3{margin:12px 0 4px}.flow-result p{color:var(--c-muted)}
.file-partition{font:13px/1.65 system-ui;color:var(--c-text,#263143)}.file-partition p{margin:0 0 12px}.fp-target{font-size:14px}.fp-boot{display:flex!important;align-items:center;gap:8px;min-height:40px;margin:8px 0 12px!important}.fp-boot input{width:auto;min-height:auto;accent-color:var(--c-accent,#625be8)}.file-partition fieldset{border:0!important;padding:0!important;margin:18px 0!important}.file-partition legend{font-weight:600;margin-bottom:8px;padding:0}.fp-options{display:flex;flex-wrap:wrap;gap:8px 20px}.fp-options label{display:flex!important;align-items:center;gap:6px;cursor:pointer;margin:0!important}.fp-options input{width:auto;min-height:auto;margin:0;accent-color:var(--c-accent,#625be8)}.file-partition input:not([type=radio]):not([type=checkbox]){box-sizing:border-box;border:1px solid var(--c-line,#dfe5ee);background:var(--c-panel,#fff);color:inherit;border-radius:6px;padding:9px;font:inherit;min-width:0}.fp-filesystem{display:flex;align-items:center;gap:16px;padding:12px 0;border-block:1px solid var(--c-line,#dfe5ee)}.fp-filesystem small{color:var(--c-muted,#64748b)}.file-partition .fp-muted{font-size:12px;color:var(--c-muted,#64748b);margin-top:8px}.file-partition .fp-path{margin-top:10px;font-family:ui-monospace,monospace;overflow-wrap:anywhere}.fp-manual{display:grid;gap:6px;margin-top:10px!important}.file-partition .fp-preserved{padding:10px 12px;border-radius:6px;background:var(--c-soft,#f3f6fa);font-size:12px}.file-partition .fp-message{font-size:12px;margin-top:8px;color:var(--c-text,#263143)}.file-partition button{font:inherit;color:inherit;border:1px solid var(--c-line,#dfe5ee);background:var(--c-panel,#fff);border-radius:6px;padding:8px 12px;cursor:pointer}.file-partition button:disabled{opacity:.5;cursor:not-allowed}.file-partition .fp-primary{background:var(--c-accent,#625be8);color:#fff;border-color:var(--c-accent,#625be8)}.file-partition footer{display:flex;justify-content:flex-end;gap:8px;margin-top:20px;flex-wrap:wrap}.file-partition dl{display:grid;grid-template-columns:100px minmax(0,1fr);gap:12px;margin:20px 0}.file-partition dt{color:var(--c-muted,#64748b)}.file-partition dd{margin:0;overflow-wrap:anywhere}.fp-steps{display:flex;flex-wrap:wrap;gap:8px 24px;padding-left:18px;font-size:12px}
.partition-entry .partition-used{display:flex;justify-content:space-between;gap:6px 12px;flex-wrap:wrap}
.lvm-pool-action{border-color:#cbd1f7;background:#f5f6ff;color:#4f5bd2}
@media(max-width:600px){.confirmed-disk-group h3{font-size:13px}.confirmed-disk-row :deep(.disk-item_name){padding-right:48px;white-space:normal}.confirmed-open{width:44px;height:44px;top:-10px}.dialog-footer{flex-wrap:wrap}.dialog-footer.split button:first-child{margin-right:auto}.result-actions button{flex:1 0 42%}.review-facts{grid-template-columns:76px 1fr}.mount-location{padding:12px!important}.mount-options{display:grid}}
</style>
