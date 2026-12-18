<!-- DESIGN ONLY. Old light partition popup and simple forms; advanced edits hand off to A. -->
<template>
 <StorageFilePartitionPrototype v-if="quickFree" :drive="drive" :part="quickFree" :use-all="true" :quick-only="true" @close="closeFree" @layout="showPartitions" @files="openFiles" />
 <component v-else :is="embedded?'div':NetworkWidgetDialog" :title="title" @close="close">
  <div class="legacy-quick" data-home-disk-dialog :aria-busy="busy">
   <template v-if="view==='summary'">
    <p class="lq-disk-identity">{{diskHardware(drive).model}}<span v-if="knownConnection"> · {{knownConnection}}</span></p>
    <div class="lq-head"><span>分区 / 挂载点</span><span>分区容量</span></div>
    <article v-for="p in drive.parts" :key="p.id" class="lq-part" :data-quick-part="p.id">
     <header><strong>{{p.kind==='free'?'未分区':p.id}}{{p.protected?'（系统分区）':p.owner?'（'+p.owner+' 管理）':!p.mount&&p.kind!=='free'?'（未挂载）':''}}</strong><span>{{identityCapacity(p.size)}}</span></header>
     <template v-if="p.kind!=='free'"><div class="lq-facts"><button v-if="p.mount&&p.fs.toLowerCase()!=='swap'" class="lq-link" @click="openFiles(p.mount)">{{p.mount}}</button><span v-else-if="p.mount">已挂载为交换区</span><span v-else>{{p.protected||p.kind==='system'?'系统保护':p.owner?'由 '+p.owner+' 管理':p.fs.toLowerCase()==='swap'?'不支持挂载':'尚未挂载'}}</span><span>文件系统：{{p.fs.toUpperCase()}}</span><span v-if="p.mount">可读写状态：{{p.readOnly?'只读':'读写'}}</span></div><p v-if="p.readOnly" class="lq-note">此分区为只读状态，可能无法写入数据</p><p v-if="['ntfs','vfat','exfat'].includes(p.fs.toLowerCase())" class="lq-note">此文件系统不支持Docker等应用数据，建议格式化成EXT4文件系统</p><p v-if="p.kind==='files'&&p.fs.toLowerCase()==='ext4'" class="lq-muted">开机自动挂载：{{p.mountConfig?(p.mountConfig.enabled?'已配置':'未启用')+' · '+p.mountConfig.path:'未配置'}}</p><template v-if="fileUsage(drive,p)"><progress class="lq-usage" :value="p.used" :max="fileUsage(drive,p)!.total" :aria-label="p.id+' 文件系统使用率'"></progress><p class="lq-used"><span>已使用：{{legacyUsed(p.used)}} / {{identityCapacity(fileUsage(drive,p)!.total)}}</span><span>可用：{{p.available===undefined?'待读取':identityCapacity(p.available)}}</span></p></template><p v-else-if="p.mount&&p.fs.toLowerCase()==='ext4'" class="lq-muted">用量待读取</p></template>
     <div class="lq-actions"><template v-if="p.kind==='free'"><button :disabled="!!quickIssue(drive,p,'format')" @click="start('format',p)">格式化并挂载</button><small v-if="quickIssue(drive,p,'format')">{{quickIssue(drive,p,'format')}}</small></template><template v-else-if="p.kind==='files'&&!p.protected&&!p.owner"><button v-if="!p.mount&&p.fs.toLowerCase()!=='swap'" :disabled="!!quickIssue(drive,p,'mount')" @click="start('mount',p)">手动挂载</button><button v-if="shouldFormat(p)" :disabled="!!quickIssue(drive,p,'format')" @click="start('format',p)">格式化分区</button><small v-if="(shouldFormat(p)||!p.mount&&p.fs.toLowerCase()!=='swap')&&quickIssue(drive,p,shouldFormat(p)?'format':'mount')">{{quickIssue(drive,p,shouldFormat(p)?'format':'mount')}}</small></template></div>
    </article>
    <footer><button class="lq-link" @click="advanced()">前往磁盘管理 ›</button><button @click="close">关闭</button></footer>
   </template>
   <form v-else-if="view==='mount'||view==='format'" @submit.prevent="submit">
    <p>{{drive.id}}【{{diskCapacity(drive)}}】（{{diskHardware(drive).model}}）</p>
    <p class="lq-target" data-fixed-target>{{selected?.id}} · {{identityCapacity(selected?.size||0)}} · {{selected?.fs.toUpperCase()}}</p>
    <p v-if="view==='mount'" class="lq-note" data-preserve-files>已识别 {{selected?.fs.toUpperCase()}} 文件系统。本次仅挂载，保留已有文件，不格式化。</p>
    <label v-if="view==='format'">格式化选项<select v-model="formatOption" :disabled="busy"><option value="">请选择选项</option><option value="format">格式化</option><option v-if="selected?.kind==='files'" value="default">不格式化,使用原文件系统</option></select></label>
    <p v-if="view==='format'&&formatOption==='format'" class="lq-note">格式化为EXT4文件系统</p>
    <p v-if="formatOption==='default'&&selected?.mount" class="lq-muted">当前已挂载到 {{selected.mount}}，本次不改变目录。更换目录需先卸载。</p><fieldset v-else :disabled="busy" style="border:0;padding:0;margin:0"><legend>挂载位置</legend><label class="lq-radio"><input v-model="mountMode" type="radio" value="auto" />自动生成（推荐）</label><p v-if="mountMode==='auto'" class="lq-recommended" data-recommended-mount>{{recommended||automatic.reason}}</p><label class="lq-radio"><input v-model="mountMode" type="radio" value="manual" />手动设置</label><label v-if="mountMode==='manual'">挂载点<input v-model.trim="mountPath" aria-label="挂载点" placeholder="/mnt/my-files" /></label><p class="lq-muted">目录推荐位于 /mnt 下。EXT4 挂载后按 UUID 保存开机挂载配置。</p></fieldset>
    <p v-if="issue||pathIssue" class="lq-note" role="status">{{issue||pathIssue}}</p><p v-if="error" class="lq-note" role="alert">{{error}}</p>
    <footer><button v-if="!embedded&&(!initialView||initialView==='summary')" type="button" :disabled="busy" @click="view='summary'">返回</button><button :disabled="busy||!!issue||!!pathIssue||view==='format'&&!formatOption" type="submit">{{view==='mount'?(embedded?'核对挂载':'确定'):'下一步'}}</button></footer>
   </form>
   <template v-else-if="view==='mount-review'"><h3>核对挂载</h3><dl><dt>文件系统</dt><dd>{{selected?.id}} · EXT4 · {{identityCapacity(selected?.size||0)}}</dd><dt>挂载位置</dt><dd>{{mountPath}}</dd></dl><p>保留现有分区、文件及 UUID；按该目录保存开机挂载配置。</p><p v-if="issue||pathIssue||error" role="alert">{{issue||pathIssue||error}}</p><label class="lq-radio"><input v-model="ack" type="checkbox" />我已核对来源和挂载位置，保留已有文件。</label><footer><button :disabled="busy||!ack||!!issue||!!pathIssue" @click="execute('mount')">确认挂载</button></footer></template>
   <template v-else-if="view==='unmount'"><p>仅本次卸载 {{selected?.id}}，文件和原开机挂载配置保留。若要调整开机策略，请使用原“挂载点”设置。</p><p v-if="unmountIssue||error" role="alert">{{unmountIssue||error}}</p><label v-if="embedded" class="lq-radio"><input v-model="ack" type="checkbox" />我确认中断此目录访问，仅本次卸载。</label><footer><button v-if="!embedded" @click="close">返回</button><button :disabled="busy||!!unmountIssue||embedded&&!ack" @click="unmount">仅本次卸载</button></footer></template>
   <template v-else-if="view==='confirm'"><p class="lq-note">{{confirmMessage}}</p><p>{{confirmQuestion}}</p><p v-if="issue" class="lq-note">{{issue}}</p><p v-if="error" class="lq-note" role="alert">{{error}}</p><footer><button :disabled="busy" @click="view='format'">返回</button><button :disabled="busy||!!issue||!!pathIssue" @click="execute('format')">{{busy?'处理中...':'确定'}}</button></footer></template>
   <template v-else><h3>{{resultTitle}}</h3><p>{{resultDetail}}</p><p class="lq-muted">内存演示，未操作真实硬盘。</p><footer><button v-if="resultMount" @click="openFiles(resultMount)">打开文件</button><button @click="view='summary'">返回分区列表</button><button @click="close">完成</button></footer></template>
  </div>
 </component>
</template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useRoute} from 'vue-router'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import StorageFilePartitionPrototype from './StorageFilePartitionPrototype.vue'
import {existingMountIssue,applyExistingMount} from './storageExistingMountPrototype'
import {nextPartition,mountPathIssue,type Drive,type Part} from './storageWorkbenchPrototype'
import {previewMountName,type MountNameResult} from './storageMountNamePrototype'
import {diskCapacity,diskHardware,identityCapacity,fileUsage} from './storageDiskIdentityPrototype'
import {legacyRoot,legacyUsed,quickIssue,quickApply,type QuickOperation} from './storageLegacyHomePrototype'
const props=defineProps<{drive:Drive;initialView?:'summary'|'mount'|'format'|'unmount';initialPart?:string;embedded?:boolean}>()
const emit=defineEmits<{close:[];advanced:[part?:string];files:[path:string]}>()
const view=ref<'summary'|'mount'|'format'|'unmount'|'confirm'|'mount-review'|'result'>(props.initialView||'summary'),partId=ref(props.initialPart||props.drive.parts[0]?.id||''),formatOption=ref('format'),mountPath=ref(''),busy=ref(false),error=ref(''),resultTitle=ref(''),resultDetail=ref(''),resultMount=ref('')
const route=useRoute(),mountMode=ref('auto'),ack=ref(false),automatic=ref<MountNameResult>({state:'checking',path:'',reason:'正在生成挂载目录…'})
watch(mountMode,value=>{if(value==='auto')mountPath.value=recommended.value})
const selected=computed(()=>props.drive.parts.find(p=>p.id===partId.value))
// Pin the clicked extent through the result; applying replaces it in the inventory.
const quickFree=ref<Part|undefined>(props.initialView==='format'&&selected.value?.kind==='free'?selected.value:undefined)
function showPartitions(){quickFree.value=undefined;view.value='summary'}
function closeFree(){if(!props.initialView||props.initialView==='summary')showPartitions();else emit('close')}
const recommended=computed(()=>automatic.value.path),namingIssue=computed(()=>mountMode.value==='auto'&&automatic.value.state!=='ready'?automatic.value.reason:'')
let namingVersion=0
watch([partId,()=>props.drive.serial],async()=>{const current=++namingVersion;automatic.value={state:'checking',path:'',reason:'正在生成挂载目录…'};mountPath.value='';error.value='';const p=selected.value;if(!p)return;const result=p.mountConfig?.path?{state:'ready' as const,path:p.mountConfig.path,reason:''}:await previewMountName(props.drive,p.kind==='free'?nextPartition(props.drive):p.id,String(route.query['mount-name']||'ready'));if(current===namingVersion){automatic.value=result;if(mountMode.value==='auto')mountPath.value=result.path}},{immediate:true})
const pathIssue=computed(()=>view.value==='format'&&formatOption.value==='default'&&selected.value?.mount?'':namingIssue.value||mountPathIssue(mountPath.value,selected.value))
const unmountIssue=computed(()=>!selected.value?'来源尚未核实':existingMountIssue(props.drive,selected.value)||(!selected.value.mount?'目标已经卸载。':''))
const knownConnection=computed(()=>{const c=diskHardware(props.drive).connection;return /未提供|未知/.test(c)?'':c})
const title=computed(()=>view.value==='summary'?'分区信息 - '+props.drive.id+'【'+diskCapacity(props.drive)+'】'+(legacyRoot(props.drive)?'（系统盘）':''):view.value==='mount'?'手动挂载':view.value==='unmount'?'卸载分区':'硬盘配置')
const confirmMessage=computed(()=>selected.value?.kind==='free'?'警告：将在 '+driveLabel.value+' 的 '+identityCapacity(selected.value.size)+' 未分配空间内创建普通分区并格式化为 EXT4；同盘其他分区、文件和分区表保留。':'警告：格式化会清空 '+selected.value?.id+' 分区数据，请你谨慎操作')
const driveLabel=computed(()=>props.drive.id.toUpperCase()+' · '+diskHardware(props.drive).model)
const confirmQuestion=computed(()=>selected.value?.kind==='free'?'是否确定分区、格式化并挂载?':'是否确定格式化 '+selected.value?.id+' 并挂载?')
const operation=computed<QuickOperation>(()=>view.value==='mount'||view.value==='mount-review'||formatOption.value==='default'?'mount':'format')
const issue=computed(()=>view.value==='format'&&formatOption.value==='default'&&selected.value?.mount?'':quickIssue(props.drive,selected.value,operation.value))
const shouldFormat=(p:Part)=>Boolean(p.readOnly||['ntfs','vfat','exfat','swap','no filesystem'].includes(p.fs.toLowerCase()))
function start(action:'mount'|'format',p:Part){partId.value=p.id;mountMode.value='auto';mountPath.value=recommended.value;error.value='';formatOption.value='format';view.value=action;if(action==='format'&&p.kind==='free')quickFree.value=p}
function close(){if(!busy.value)emit('close')}
defineExpose({back(){if(busy.value)return;if(view.value==='mount-review'){view.value='mount';return}close()}})
function advanced(part?:string){if(!busy.value)emit('advanced',part)}
function openFiles(path:string){emit('files',path)}
async function submit(){error.value='';if(issue.value)return;if(view.value==='format'&&formatOption.value==='default'&&selected.value?.mount){resultTitle.value='完成';resultDetail.value='不格式化,使用原文件系统：'+selected.value.mount;view.value='result';return}if(operation.value==='format')view.value='confirm';else if(props.embedded){ack.value=false;view.value='mount-review'}else await execute('mount')}
async function execute(action:QuickOperation){if(!selected.value||busy.value||pathIssue.value)return;const original=selected.value;busy.value=true;try{error.value=await quickApply(props.drive,original,action,mountPath.value);if(error.value)return;const actual=props.drive.parts.find(p=>p.kind==='files'&&p.mount===mountPath.value);if(!actual?.mount){error.value='未读到实际挂载结果，请查看任务记录。';return}resultMount.value=actual.mount;resultTitle.value=action==='mount'?'挂载成功':'格式化成功';resultDetail.value=actual.id+' 已挂载到 '+actual.mount+(actual.mountConfig?'；已保存开机挂载配置（内存演示）。':'');view.value='result'}finally{busy.value=false}}
async function unmount(){const p=selected.value;if(!p||busy.value||unmountIssue.value)return;busy.value=true;try{error.value=await applyExistingMount(props.drive,p,'unmount');if(error.value)return;resultTitle.value='卸载完成';resultDetail.value=p.id+' 当前未挂载，文件和开机挂载配置保留。';view.value='result'}finally{busy.value=false}}
</script>
<style scoped>
.legacy-quick{font:13px/1.6 system-ui;color:var(--c-text,var(--tit-color,#334155))}.lq-head,.lq-part>header{display:flex;justify-content:space-between;gap:10px}.lq-head{font-weight:600;color:var(--c-muted);padding-bottom:8px}.lq-part{padding:12px 0;border-top:1px solid var(--c-line,#dce2ea)}.lq-part strong{font-size:13px}.lq-facts{display:flex;flex-wrap:wrap;gap:4px 14px;font-size:11px;margin-top:6px;color:var(--c-muted)}.lq-note{font-size:12px;color:var(--c-text);padding:8px 10px;background:var(--c-soft,#8881);border-radius:5px;overflow-wrap:anywhere}.lq-muted{font-size:11px;color:var(--c-muted);margin:6px 0}.lq-actions{display:flex;gap:4px 10px;flex-wrap:wrap;align-items:center;margin-top:8px}.lq-actions:empty{display:none}.lq-actions small{width:100%;color:var(--c-muted);font-size:11px}.legacy-quick button{font:inherit;color:var(--c-text);background:var(--c-panel,#fff);border:1px solid var(--c-line,#dce2ea);padding:7px 10px;border-radius:5px;cursor:pointer}.legacy-quick button:disabled{opacity:.55;cursor:not-allowed}.legacy-quick .lq-link{padding:2px 0;border:0;background:none;color:var(--c-accent,#625be8);font-size:11px}.legacy-quick .lq-radio{display:flex;align-items:center;gap:8px}.legacy-quick input[type=radio],.legacy-quick input[type=checkbox]{width:auto;flex:none}.legacy-quick footer{display:flex;gap:8px;justify-content:flex-end;margin-top:16px}.legacy-quick label{display:grid;gap:6px;margin-top:14px}.legacy-quick input,.legacy-quick select{box-sizing:border-box;width:100%;padding:8px;border-radius:5px;font:inherit;color:inherit;background:var(--c-panel,#fff);border:1px solid var(--c-line,#dce2ea)}@media(max-width:600px){.legacy-quick button,.legacy-quick .lq-link{min-height:44px}.lq-facts{gap:4px 10px}.lq-part{padding:10px 0}}
.lq-recommended{overflow-wrap:anywhere;margin:4px 0 0 28px}.lq-disk-identity{font-size:12px;line-height:1.5;color:var(--c-muted);margin:0 0 12px;overflow-wrap:anywhere}.lq-head>span:last-child,.lq-part>header>span{flex-shrink:0;white-space:nowrap}.lq-part>header>strong{min-width:0;overflow-wrap:anywhere}.lq-usage{display:block;appearance:none;width:100%;height:6px;border:0;border-radius:4px;background:var(--c-soft,#e4e8ef);overflow:hidden;margin:8px 0 6px}.lq-usage::-webkit-progress-bar{background:var(--c-soft,#e4e8ef)}.lq-usage::-webkit-progress-value{background:#22c55e;border-radius:4px}.lq-usage::-moz-progress-bar{background:#22c55e;border-radius:4px}.lq-used{display:flex;justify-content:space-between;gap:4px 12px;flex-wrap:wrap;font-size:11px;color:var(--c-muted);margin:6px 0}.lq-used>span{white-space:nowrap}
</style>
