// DESIGN ONLY. A disk-scoped draft and ordered MEMORY executor, never a production protocol.
import {computed,reactive} from 'vue'
import {workbench,nextId,nextPartition,rememberMount,mountPathIssue,type Drive,type Part,type Job} from './storageWorkbenchPrototype'
import {requireFeatures,planFeatures,type Feature} from './storageCapabilitiesPrototype'
import {diskHardware} from './storageDiskIdentityPrototype'
import {freePartitionIssue} from './storageFreePartitionPrototype'
import {alignedExtent,alignedValue,allocationName,allocationPurposes,type AllocationPurpose} from './storageAllocationPrototype'
import type {ReviewPool} from './storagePoolsReviewPrototype'
import type {StoragePlan} from './storagePurposePrototype'
export type EditorIntent='layout'|'useFree'|'createFile'|'format'|'delete'|'setup'|'gpt'
export type DraftPart=Part&{pending?:'create'|'format';released?:boolean}
export type FileFormat='ext4'|'btrfs'|'exfat'|'ntfs'
export const fileFormatLabel=(filesystem:FileFormat|undefined)=>({ext4:'EXT4',btrfs:'Btrfs',exfat:'exFAT',ntfs:'NTFS'})[filesystem||'ext4']
export type EditOperation={id:number;kind:'delete'|'gpt'|'format'|'create';source?:string;start:number;size:number;mount?:string;partKind?:'files'|'hosts'|'apps'|'raw';managementSize?:number;features:Feature[];purpose?:AllocationPurpose;alignmentMiB?:number;partitionName?:string;filesystem?:FileFormat;ext4Journal?:boolean;customized?:boolean}
export type EditStep={title:string;kind:string;target:string;state:'等待'|'执行中'|'完成'|'失败'|'未执行';detail:string}
const btrfsMinimumGiB=120/1024
const clone=<T>(value:T):T=>JSON.parse(JSON.stringify(value))
const delay=()=>new Promise(resolve=>setTimeout(resolve,220))
export const protectedPart=(p:Part)=>!!p.protected||p.kind==='system'||['/','/boot','/overlay','/rom'].includes(p.mount)
function merge(parts:DraftPart[]){const result:DraftPart[]=[];for(const p of [...parts].sort((a,b)=>a.start-b.start)){const last=result.at(-1);if(last?.kind==='free'&&p.kind==='free'&&Math.abs(last.start+last.size-p.start)<1e-8){last.size+=p.size;last.released=!!(last.released||p.released)}else result.push({...p})}return result}
function free(start:number,size:number,released=false):DraftPart{return {id:'range-'+start,start,size,name:released?'应用后释放':'未分配空间',kind:'free',fs:'—',used:0,mount:'',released}}
// GPT PARTLABEL only. Never used as an EXT4 label, mount directory or VG identifier.
export function partitionNameIssue(name:string){
 if(name.trim().length>36)return '分区名称过长，请缩短；部分特殊字符占两个长度单位。'
 if(/[\u0000-\u001f\u007f]/u.test(name))return '分区名称不能包含换行或控制字符。'
 if([...name].some(c=>c.length===1&&c.charCodeAt(0)>=0xd800&&c.charCodeAt(0)<=0xdfff))return '分区名称包含无效字符，请重新输入。'
 return ''
}
// Same object-level restrictions in selection and the actual preparation guard.
export function scopePartIssue(p:Part){
 if(p.readOnly)return p.id+' 为只读文件系统，先核对只读原因，不能开始分区调整。'
 if(protectedPart(p))return p.id+' 为系统保护范围，不能调整。'
 if(p.owner||['hosts','apps','raid','raw'].includes(p.kind))return p.id+'：'+(p.owner||p.fs)+' 管理或结构未核实，请先从所属模块释放。'
 if(p.fs.toLowerCase()==='swap')return p.id+' 是交换区，先在所属模块停用。'
 if(p.consumers?.length)return p.id+' 仍由 '+p.consumers.join('、')+' 使用，请先释放。'
 return ''
}
export const partitionTableName=(d:Drive)=>d.layoutProof==='damaged'?'损坏 · 保留上次记录':d.layoutProof==='hybrid'?'混合分区表 · 仅查看':d.layoutProof==='mbr-extended'?'MBR · 含扩展/逻辑分区':d.partitionTable==='gpt'?'GPT':d.partitionTable==='mbr'?'MBR':d.partitionTable==='none'?'无分区表':'尚未核实'
// DESIGN ONLY: conservative 4 MiB head/tail reservation, not real sector geometry.
export const gptPlanningExtent=(d:Drive)=>alignedExtent(4/1024,Math.max(0,d.size-8/1024),4)
export function hasDiskStorageRegistration(d:Drive){return workbench.pools.some(pool=>pool.source===d.id||d.parts.some(p=>p.id===pool.source))||workbench.raids.some(raid=>raid.id===d.id||raid.members.includes(d.id)||raid.members.some(id=>d.parts.some(p=>p.id===id)))}
export function gptRebuildIssue(d:Drive){
 if(!workbench.drives.includes(d)||!d.connected)return '设备未连接，保留记录，不能重建分区表。'
 if(workbench.readState!=='fresh')return '布局读取未完成或失败，不能按空盘处理。'
 if(d.identityReliable===false||!d.serial||diskHardware(d).capacityKnown===false||!Number.isFinite(d.size)||d.size<=0)return '硬盘身份或容量尚未核实，不能重建分区表。'
 if(diskHardware(d).error)return diskHardware(d).error!
 if(d.loop)return 'Loop 请从文件虚拟磁盘入口管理。'
 if(d.parts.some(protectedPart))return '系统、引导及根目录受保护，不能整盘重建分区表。'
 if(d.parts.some(p=>p.id===d.id&&p.kind!=='free'))return '这是整盘文件系统或存储结构，并非空盘；本轮不支持转换。'
 if(d.layoutProof==='damaged')return '分区表读取损坏，以下为保留记录；请先恢复或核实，不能重建。'
 if(d.layoutProof==='hybrid')return '发现混合分区表，本轮仅查看，不能重建。'
 if(d.layoutProof==='mbr-extended')return '包含扩展或逻辑分区，本轮仅查看；待完整支持后再提供重建。'
 if(d.partitionTable==='gpt')return '当前已是 GPT，直接使用现有分区规划。'
 if(d.partitionTable==='none'&&d.layoutProof!=='empty')return '尚未核实为空盘：需要确认无分区、整盘文件系统及存储签名。'
 if(d.partitionTable==='mbr'&&d.layoutProof!=='mbr-primary')return 'MBR 扩展/逻辑分区、混合或未核实结构暂仅查看，不能重建。'
 if(!['mbr','none'].includes(d.partitionTable||''))return '分区表未知或损坏，保留查看，不能按空盘初始化。'
 if(!d.parts.length||new Set(d.parts.map(p=>p.id)).size!==d.parts.length)return '布局记录不完整或重复，请重新读取。'
 const parts=[...d.parts].sort((a,b)=>a.start-b.start)
 for(let i=0;i<parts.length;i++){
  const p=parts[i]
  if(!Number.isFinite(p.start)||!Number.isFinite(p.size)||p.start<0||p.size<=0||p.start+p.size>d.size+1e-8||i>0&&parts[i-1].start+parts[i-1].size>p.start+1e-8)return '布局越界或重叠，不能重建。'
  const issue=scopePartIssue(p);if(issue)return issue
  if(p.kind==='free'&&(p.fs!=='—'||p.mount)||d.partitionTable==='none'&&p.kind!=='free')return '发现已有文件系统或存储签名，不能按空盘初始化。'
  if(p.kind!=='free'&&(!new RegExp('^'+d.id+'(?:p)?[1-4]$').test(p.id)||!['ext4','vfat','ntfs','exfat'].includes(p.fs.toLowerCase())))return '分区编号或文件系统未完整识别，本轮仅支持普通 MBR 主分区。'
 }
 if(hasDiskStorageRegistration(d))return '仍有关联存储池或 RAID 登记，请先由所属模块释放，卸载并不等于释放。'
 if(workbench.changes.length)return '请先处理已有待执行计划。'
 if(gptPlanningExtent(d).size<16/1024)return '保留 GPT 首尾空间后容量不足，不能新建分区。'
 return requireFeatures(['partition'])
}
export function createDiskEditor(drive:Drive,sample:()=>string=()=> 'ready',options:{rangeId?:string;rebuildGPT?:boolean}={}){
 const system=drive.parts.some(protectedPart),originalSerial=drive.serial,originalCapacity=drive.size
 const initial=drive.parts.find(p=>p.id===options.rangeId),limited=system||!!options.rangeId
 const state=reactive({scopeId:initial?.id||(options.rangeId||system?'':'disk'),start:initial?.start||0,end:initial?initial.start+initial.size:drive.size,ticket:'',preparing:false,applying:false,finished:false,acceptanceUnknown:false,pendingJob:0,error:'',note:'',unmounted:[] as string[],ops:[] as EditOperation[],steps:[] as EditStep[],audit:[] as {kind:string;target:string}[]})
 const history=reactive<EditOperation[][]>([]);let gesture:EditOperation[]|undefined
 const canUndo=computed(()=>history.length>0)
 const remember=()=>{if(!gesture)history.push(clone(state.ops))}
 function beginGesture(){if(!gesture)gesture=clone(state.ops)}
 function endGesture(){if(gesture&&JSON.stringify(gesture)!==JSON.stringify(state.ops))history.push(gesture);gesture=undefined}
 const scope=computed(()=>state.scopeId?drive.parts.filter(p=>p.start>=state.start-1e-8&&p.start+p.size<=state.end+1e-8):[])
 const fingerprint=()=>JSON.stringify([drive.serial,drive.size,drive.connected,drive.identityReliable,drive.partitionTable,drive.layoutProof,drive.parts,(options.rebuildGPT||!options.rangeId)?[workbench.pools.map(p=>[p.id,p.source]),workbench.raids.map(r=>[r.id,r.members])]:null])
 const baseIssue=computed(()=>options.rangeId&&!initial?'所选范围已不存在，请返回重新选择。':!workbench.drives.includes(drive)||!drive.connected?'设备未连接，保留记录，暂停调整。':drive.identityReliable===false||!drive.serial?'硬盘身份尚未核实，暂停调整。':drive.serial!==originalSerial||drive.size!==originalCapacity?'硬盘身份或整盘容量已变化，请退出并重新读取后规划。':diskHardware(drive).error|| (workbench.readState!=='fresh'?'布局读取失败，不能按空盘处理。':'')||(options.rebuildGPT?(options.rangeId?'重建 GPT 只能针对整块硬盘。':gptRebuildIssue(drive)):(drive.partitionTable!=='gpt'?'当前仅支持已核实的 GPT；MBR 或未知分区表保留查看。':''))||(drive.loop?'Loop 请从文件虚拟磁盘入口管理。':'')||(workbench.changes.length?'请先处理已有待执行计划。':'')||requireFeatures(['partition']))
 const wholeFilesystem=computed(()=>drive.parts.find(p=>p.kind==='files'&&p.id===drive.id))
 const occupancyIssue=computed(()=>{if(state.scopeId==='disk'&&drive.parts.every(p=>p.kind==='free')&&hasDiskStorageRegistration(drive))return '仍有关联存储池或 RAID 登记，不能按空盘开始规划。';if(baseIssue.value)return baseIssue.value;if(!state.scopeId)return '请选择允许调整的普通范围，系统分区不能调整。';if(!scope.value.length)return '范围已变化，请重新核对。';for(const p of scope.value){const issue=p.kind==='free'?(options.rebuildGPT?'':freePartitionIssue(drive,p,['partition'])):scopePartIssue(p);if(issue)return issue}const scene=sample();return scene==='busy'?'共享或应用仍在读写，无法开始调整。':scene==='other-mount'?'发现其他挂载位置或命名空间仍在使用，无法开始调整。':scene==='unknown'?'占用状态尚未确认，不能开始调整。':scene==='error'?'占用检测失败，请重新检查。':''})
 const mounted=computed(()=>scope.value.filter(p=>!!p.mount))
 const ready=computed(()=>!state.acceptanceUnknown&&!!state.ticket&&state.ticket===fingerprint()&&!occupancyIssue.value&&!mounted.value.length&&!state.preparing&&!state.applying&&!state.finished)
 const stale=computed(()=>!!state.ticket&&state.ticket!==fingerprint()&&!state.finished&&!state.applying)
 const prepareIssue=computed(()=>occupancyIssue.value||(stale.value&&state.ops.length?'布局或挂载状态已变化，请先放弃旧方案，再重新检查。':''))
 const editIssue=computed(()=>state.acceptanceUnknown?'原请求受理状态尚未核实，先查询原任务，不能重复应用。':occupancyIssue.value||(stale.value?'布局、身份或挂载状态已变化，准备检查已失效。':!ready.value?'先完成卸载与占用检查，才能调整分区。':''))
 const preview=computed<DraftPart[]>(()=>{let parts:DraftPart[]=clone(drive.parts);for(const op of state.ops){if(op.kind==='delete'){const i=parts.findIndex(p=>p.id===op.source);if(i>=0)parts.splice(i,1,free(op.start,op.size,true));parts=merge(parts)}else if(op.kind==='gpt'){parts=[free(op.start,op.size,true)]}else if(op.kind==='format'){const p=parts.find(p=>p.id===op.source);if(p){p.fs=fileFormatLabel(op.filesystem);p.pending='format';p.mount=op.mount||'';p.used=0}}else{const i=parts.findIndex(p=>p.kind==='free'&&p.start<=op.start+1e-8&&p.start+p.size>=op.start+op.size-1e-8);if(i<0)continue;const range=parts[i],id=nextPartition({...drive,parts});const p:DraftPart={id,partitionName:op.partitionName?.trim()||undefined,start:op.start,size:op.size,name:op.purpose?allocationName(op.purpose):op.partKind==='hosts'?'主机存储':op.partKind==='apps'?'应用存储':'普通文件分区',kind:op.partKind||'files',fs:op.partKind==='raw'?'未格式化':op.partKind==='files'?fileFormatLabel(op.filesystem):'LVM2_member',used:0,mount:op.mount||'',pending:'create'};parts.splice(i,1,...(op.start>range.start?[free(range.start,op.start-range.start,range.released)]:[]),p,...(range.start+range.size>op.start+op.size+1e-8?[free(op.start+op.size,range.start+range.size-op.start-op.size,range.released)]:[]))}}return parts})
 const destructive=computed(()=>state.ops.some(op=>op.kind==='delete'||op.kind==='format'||op.kind==='gpt'&&drive.partitionTable==='mbr'&&drive.parts.some(p=>p.kind!=='free')))
 function selectScope(id:string){if(state.ops.length||state.preparing||state.applying)return false;const p=drive.parts.find(p=>p.id===id);if(limited&&(!p||protectedPart(p)||!!initial&&p.id!==initial.id))return false;state.scopeId=limited?id:'disk';state.start=limited?p!.start:0;state.end=limited?p!.start+p!.size:drive.size;state.ticket='';state.error='';return true}
 async function prepare(confirmed=false){if(state.preparing||state.applying||prepareIssue.value)return false;if(mounted.value.length&&!confirmed)return false;state.preparing=true;workbench.busy=true;state.error='';const before=fingerprint();try{await delay();if(occupancyIssue.value||before!==fingerprint()){state.error=occupancyIssue.value||'状态变化，请重新检查。';return false}for(const p of [...mounted.value]){const entry:Job={id:nextId(),title:'调整前卸载',target:p.id,status:'执行中',detail:'保留原文件和开机挂载配置。'};workbench.jobs.unshift(entry);await delay();if(occupancyIssue.value||sample()==='unmount-failed'||workbench.failNext){entry.status='失败';entry.detail=occupancyIssue.value||'卸载失败，未开放分区调整。';state.error=entry.detail;workbench.failNext=false;return false}p.mount='';entry.status='完成';state.audit.push({kind:'unmount',target:p.id});state.unmounted.push(p.id)}await delay();if(occupancyIssue.value||mounted.value.length){state.error=occupancyIssue.value||'仍有文件系统挂载，不能开始调整。';return false}state.ticket=fingerprint();state.note=state.unmounted.length?'已完成卸载，原分区、文件和开机挂载配置保留。':'已核实所选范围未挂载且无占用。';return true}finally{state.preparing=false;workbench.busy=false}}
 function addDelete(p:Part){if(state.ops.some(op=>op.kind==='gpt')||editIssue.value||!scope.value.includes(p)||protectedPart(p)||p.kind!=='files'||state.ops.some(op=>op.source===p.id))return false;remember();state.ops.push({id:nextId(),kind:'delete',source:p.id,start:p.start,size:p.size,features:['partition']});return true}
 const pendingGPT=computed(()=>state.ops.some(op=>op.kind==='gpt'))
 const gptStageIssue=computed(()=>editIssue.value||(pendingGPT.value?'方案中已安排重建 GPT。':'')||(drive.parts.some(p=>p.kind!=='free'&&!state.ops.some(op=>op.kind==='delete'&&op.source===p.id))?'先逐项安排删除全部原分区，再规划 GPT。':''))
 function stageGPT(){if(!options.rebuildGPT||gptStageIssue.value)return false;const extent=gptPlanningExtent(drive);remember();state.ops.push({id:nextId(),kind:'gpt',start:extent.start,size:extent.size,features:['partition']});return true}
 function pathIssue(path:string,except?:Part){return mountPathIssue(path,drive.parts.filter(p=>p===except||state.ops.some(op=>op.kind==='delete'&&op.source===p.id)))|| (state.ops.some(op=>op.mount&&(path===op.mount||path.startsWith(op.mount+'/')||op.mount.startsWith(path+'/')))?'目录与方案中的其他分区重叠。':'')}
 function addFormat(p:Part,path:string,filesystem:FileFormat='ext4',ext4Journal=true){const features:Feature[]=path?[filesystem,'mount']:[filesystem];if(options.rebuildGPT||editIssue.value||requireFeatures(features)||filesystem==='btrfs'&&p.size<btrfsMinimumGiB||!scope.value.includes(p)||protectedPart(p)||p.kind!=='files'||state.ops.some(op=>op.source===p.id)||path&&pathIssue(path,p))return false;remember();state.ops.push({id:nextId(),kind:'format',source:p.id,start:p.start,size:p.size,mount:path,filesystem,ext4Journal:filesystem==='ext4'?ext4Journal:undefined,features});return true}
 function addCreate(range:DraftPart,size:number,path='',kind:AllocationPurpose='files',managementSize=0,grain=4){
  const extent=alignedExtent(range.start,range.size,grain),features=allocationPurposes.find(p=>p.id===kind)!.features
  if(editIssue.value||(kind==='hosts'||kind==='host-reserve')&&state.ops.some(op=>op.kind==='create'&&(op.purpose==='hosts'||op.purpose==='host-reserve'))||options.rebuildGPT&&!state.ops.some(op=>op.kind==='gpt')||range.kind!=='free'||!Number.isFinite(size)||size<(kind==='host-reserve'?.25:16/1024)||size>extent.size+1e-8||!alignedValue(size,grain)||extent.start<state.start-1e-8||extent.start+size>state.end+1e-8)return false
  if(!preview.value.some(p=>p.kind==='free'&&p.start<=range.start+1e-8&&p.start+p.size>=range.start+range.size-1e-8)||requireFeatures(features)||managementSize>size-Math.min(4,size*.08))return false
  remember();state.ops.push({id:nextId(),kind:'create',start:extent.start,size,partKind:kind==='recovery'?'apps':kind==='host-reserve'?'raw':kind,purpose:kind,partitionName:kind==='host-reserve'?'LightHost reserved':undefined,alignmentMiB:grain,managementSize,features:[...features],filesystem:kind==='files'?'ext4':undefined,ext4Journal:kind==='files'?true:undefined});return true
 }
 function draftCapacity(id:number){const op=state.ops.find(op=>op.id===id);if(!op)return 0;const next=preview.value.find(p=>Math.abs(p.start-op.start-op.size)<1e-8);return op.size+(next?.kind==='free'?next.size:next?.pending==='create'?Math.max(0,next.size-16/1024):0)}
 function updateCreate(id:number,size:number,grain=4,purpose?:AllocationPurpose){
  if(editIssue.value)return false;const op=state.ops.find(op=>op.id===id&&op.kind==='create');if(!op)return false
  const kind=purpose||op.purpose||'files',features=kind==='files'?['partition',op.filesystem||'ext4',...(op.mount?['mount'] as Feature[]:[])] as Feature[]:allocationPurposes.find(p=>p.id===kind)!.features,maximum=draftCapacity(id),extent=alignedExtent(op.start,maximum,grain)
  if((kind==='hosts'||kind==='host-reserve')&&state.ops.some(other=>other!==op&&other.kind==='create'&&(other.purpose==='hosts'||other.purpose==='host-reserve'))||requireFeatures(features)||size<(kind==='host-reserve'?.25:16/1024)||size>extent.size+1e-8||!alignedValue(size,grain))return false
  const next=state.ops.find(n=>n.kind==='create'&&Math.abs(n.start-op.start-op.size)<1e-8)
  if(next){const end=next.start+next.size,newStart=extent.start+size;if(end-newStart<16/1024||!alignedValue(newStart,next.alignmentMiB||4)||!alignedValue(end-newStart,next.alignmentMiB||4))return false;remember();next.start=newStart;next.size=end-newStart}else remember()
  op.start=extent.start;op.size=size;op.alignmentMiB=grain;op.purpose=kind;op.partKind=kind==='recovery'?'apps':kind==='host-reserve'?'raw':kind;op.partitionName=kind==='host-reserve'?'LightHost reserved':op.partitionName==='LightHost reserved'?undefined:op.partitionName;op.features=kind==='files'?['partition',op.filesystem||'ext4',...(op.mount?['mount'] as Feature[]:[])]:[...features];op.customized=true;return true
 }
 function updatePartitionName(id:number,value:string){
  if(editIssue.value)return false
  const op=state.ops.find(op=>op.id===id&&op.kind==='create');if(!op||op.purpose==='host-reserve'||(op.partitionName||'')===value)return false
  remember();op.partitionName=value;op.customized=true;return true
 }
 function updateCreateOptions(id:number,value:{filesystem?:FileFormat;ext4Journal?:boolean;mount?:string}){
  if(editIssue.value)return false
  const op=state.ops.find(op=>op.id===id&&op.kind==='create'&&op.purpose==='files');if(!op)return false
  const filesystem=value.filesystem||op.filesystem||'ext4',mount=value.mount===undefined?op.mount:value.mount
  if(mount&&pathIssue(mount)||filesystem==='btrfs'&&op.size<btrfsMinimumGiB||requireFeatures([filesystem]))return false
  remember();op.filesystem=filesystem;op.ext4Journal=filesystem==='ext4'?(value.ext4Journal??op.ext4Journal??true):undefined;op.mount=mount;op.features=['partition',filesystem,...(mount?['mount'] as Feature[]:[])];op.customized=true;return true
 }
 // Explicitly split one chosen new draft. Retain its identity, purpose and name;
 // newly added siblings have no inherited name. Other drafts remain untouched.
 function splitCreate(id:number,count:number,purpose:AllocationPurpose){
  const op=state.ops.find(op=>op.id===id&&op.kind==='create');if(!op||!Number.isInteger(count)||count<2||op.mount||op.managementSize)return false
  const original=clone(op),index=state.ops.indexOf(op),retained=new Set(state.ops.filter(p=>p!==op).map(p=>p.id)),grain=op.alignmentMiB||4,units=Math.floor(op.size*1024/grain),each=Math.floor(units/count)
  if(each*grain<16)return false
  if(!replaceCreates(op.start,op.start+op.size,Array.from({length:count},(_,i)=>({purpose:i===0?original.purpose||'files':purpose,grain,size:(i===count-1?units-each*i:each)*grain/1024}))))return false
  const added=state.ops.filter(p=>!retained.has(p.id)),first=added[0]
  first.id=original.id;first.partitionName=original.partitionName;first.customized=true
  state.ops=state.ops.filter(p=>!added.includes(p));state.ops.splice(index,0,...added);return true
 }
 // Replace only new drafts inside one continuous range, atomically and as one undo step.
 const planningRanges=computed(()=>{if(options.rebuildGPT){const gpt=state.ops.find(op=>op.kind==='gpt');return gpt?[free(gpt.start,gpt.size,true)]:[]}let parts:DraftPart[]=clone(drive.parts);for(const op of state.ops.filter(op=>op.kind==='delete'))parts=parts.map(p=>p.id===op.source?free(p.start,p.size,true):p);return merge(parts).filter(p=>p.kind==='free'&&p.start>=state.start-1e-8&&p.start+p.size<=state.end+1e-8)})
 function replaceCreates(start:number,end:number,entries:{size:number;purpose:AllocationPurpose;grain:number}[]){
  if(editIssue.value||!planningRanges.value.some(p=>start>=p.start-1e-8&&end<=p.start+p.size+1e-8)||state.ops.some(op=>op.kind==='create'&&op.start<end&&op.start+op.size>start&&(op.start<start-1e-8||op.start+op.size>end+1e-8)))return false
  const before=clone(state.ops);beginGesture();state.ops=state.ops.filter(op=>op.kind!=='create'||op.start<start-1e-8||op.start+op.size>end+1e-8)
  let cursor=start
  for(const entry of entries){const range=preview.value.find(p=>p.kind==='free'&&p.start<=cursor+1e-8&&p.start+p.size>cursor+1e-8);if(!range||!addCreate({...range,start:cursor,size:Math.min(end,range.start+range.size)-cursor},entry.size,'',entry.purpose,0,entry.grain)){state.ops=before;endGesture();return false}cursor=alignedExtent(cursor,end-cursor,entry.grain).start+entry.size}
  endGesture();return true
 }
 function addAdvanced(range:DraftPart,plan:StoragePlan){if(editIssue.value||requireFeatures(planFeatures(plan)))return false;const snapshot=clone(state.ops);let start=range.start;const entries:[AllocationPurpose,number,string,number][]=[['files',plan.files||0,plan.fileMount||'',0],['hosts',plan.hosts,'',0],['apps',plan.apps,'',plan.management==='application'?plan.managementSize:0],['files',plan.management==='separate'?plan.managementSize:0,plan.fileMount?plan.fileMount+'-management':'/mnt/'+drive.id+'-management',0]];for(const [kind,size,path,management]of entries){if(!size)continue;const part=preview.value.find(p=>p.kind==='free'&&p.start===start);if(!part||!addCreate(part,size,path,kind!,management)){state.ops=snapshot;return false}start+=size}return state.ops.length>snapshot.length}
 function undo(index?:number){if(state.applying||state.acceptanceUnknown)return;endGesture();if(index===undefined){const previous=history.pop();if(previous)state.ops=previous;return}const removed=state.ops[index];if(!removed)return;remember();if(removed.kind==='delete')state.ops=state.ops.filter((op,i)=>i!==index&&!(options.rebuildGPT&&(op.kind==='gpt'||op.kind==='create'))&&!(op.kind==='create'&&op.start<removed.start+removed.size&&op.start+op.size>removed.start));else if(removed.kind==='gpt')state.ops=state.ops.filter(op=>op.kind!=='gpt'&&op.kind!=='create');else state.ops.splice(index,1)}
 // Removing a draft repacks only affected continuous ranges. Preserve sizes,
 // purposes and draft identities; existing partitions never enter this list.
 function removeCreates(ids:number[]){
  if(editIssue.value)return false
  const removed=state.ops.filter(op=>op.kind==='create'&&ids.includes(op.id));if(!removed.length)return false
  const remaining=clone(state.ops.filter(op=>!removed.some(old=>old.id===op.id)))
  const affected=planningRanges.value.filter(range=>removed.some(op=>op.start>=range.start-1e-8&&op.start+op.size<=range.start+range.size+1e-8))
  if(removed.some(op=>!affected.some(range=>op.start>=range.start-1e-8&&op.start+op.size<=range.start+range.size+1e-8)))return false
  for(const range of affected){
   const drafts=remaining.filter(op=>op.kind==='create'&&op.start>=range.start-1e-8&&op.start+op.size<=range.start+range.size+1e-8).sort((a,b)=>a.start-b.start)
   let cursor=range.start
   for(const op of drafts){
    const extent=alignedExtent(cursor,range.start+range.size-cursor,op.alignmentMiB||4)
    if(op.size>extent.size+1e-8)return false
    op.start=extent.start;cursor=op.start+op.size
   }
  }
  remember();state.ops=remaining;return true
 }
 function discard(){if(!state.applying){state.ops=[];state.error='';history.length=0;gesture=undefined}}
 function applyIssue(){return editIssue.value||(options.rebuildGPT&&drive.parts.some(p=>p.kind!=='free'&&!state.ops.some(op=>op.kind==='delete'&&op.source===p.id))?'重建 GPT 必须显式安排删除全部原分区。':'')||(options.rebuildGPT&&!pendingGPT.value?'先安排 GPT 重建，再核对完整方案。':'')||(!state.ops.length?'还没有修改。':'')||state.ops.map(op=>op.filesystem==='btrfs'&&op.size<btrfsMinimumGiB?'Btrfs 分区至少需要 120 MiB，请调整容量。':requireFeatures(op.features)||partitionNameIssue(op.partitionName||'')).find(Boolean)||''}
 function querySubmission(){if(!state.acceptanceUnknown)return;if(sample()!=='request-not-accepted'){state.error='原请求受理状态仍未核实，继续保留方案；不会重新提交。';return}const job=workbench.jobs.find(j=>j.id===state.pendingJob);if(job){job.status='未执行';job.detail='只读查询确认原请求未受理（演示），没有执行布局修改。'}state.acceptanceUnknown=false;state.pendingJob=0;state.error='';state.note='原请求已确认未受理；请返回方案重新核对。'}
 async function apply(confirmed=false){if(!confirmed||applyIssue())return false;if(sample()==='acceptance-unknown'){const job:Job={id:nextId(),title:'硬盘调整 · 受理待核实',target:drive.id,status:'等待',detail:'未收到受理结果；不能推断失败，也不能重复提交。'};workbench.jobs.unshift(job);state.pendingJob=job.id;state.acceptanceUnknown=true;return false;}const expected=clone(preview.value),ops=clone(state.ops),ticket=state.ticket,serial=drive.serial,capacity=drive.size;state.applying=true;workbench.busy=true;state.steps=[];state.error='';const rebuilding=ops.find(op=>op.kind==='gpt');const deleted=ops.filter(op=>op.kind==='delete');const addStep=(kind:string,target:string,title:string,run:()=>void)=>({step:{kind,target,title,state:'等待' as EditStep['state'],detail:''},run});const tasks:{step:EditStep;run:()=>void}[]=[];
 for(const op of deleted)tasks.push(addStep('delete',op.source!,'删除 '+op.source,()=>{const p=drive.parts.find(p=>p.id===op.source);if(!p||protectedPart(p)||p.mount||p.owner)throw Error('原分区状态已变化。');drive.parts=merge(drive.parts.map(p=>p.id===op.source?free(p.start,p.size):p))}));
 if(rebuilding)tasks.push(addStep('gpt',drive.id,'重建 GPT 分区表',()=>{if(drive.parts.some(p=>p.kind!=='free'||p.mount||p.owner||p.consumers?.length))throw Error('仍有原分区或占用，未重建 GPT。');drive.partitionTable='gpt';drive.layoutProof=undefined;drive.parts=[free(rebuilding.start,rebuilding.size)]}));
 for(const op of ops.filter(op=>op.kind!=='delete'&&op.kind!=='gpt')){const predicted=expected.find(p=>p.start===op.start&&p.pending);if(!predicted)continue;if(op.kind==='create')tasks.push(addStep('create',predicted.id,'创建 '+predicted.id+(predicted.partitionName?' · '+predicted.partitionName:''),()=>{const range=drive.parts.find(p=>p.kind==='free'&&p.start<=op.start&&p.start+p.size>=op.start+op.size);if(!range||nextPartition(drive)!==predicted.id)throw Error('实际释放范围或预计分区编号变化，请重新规划。');const p:Part={id:predicted.id,name:predicted.name,partitionName:predicted.partitionName,start:op.start,size:op.size,kind:'raw',fs:'未格式化',used:0,mount:''};drive.parts=drive.parts.flatMap(old=>old!==range?[old]:[...(op.start>range.start?[free(range.start,op.start-range.start)]:[]),p,...(range.start+range.size>op.start+op.size?[free(op.start+op.size,range.start+range.size-op.start-op.size)]:[])])}));
 if(op.purpose!=='host-reserve')tasks.push(addStep('format',predicted.id,op.partKind&&op.partKind!=='files'?'准备 '+predicted.name+' · '+predicted.id:'格式化 '+fileFormatLabel(op.filesystem)+' · '+predicted.id,()=>{const p=drive.parts.find(p=>p.id===predicted.id);if(!p||p.mount||protectedPart(p))throw Error('目标不能格式化。');p.kind=op.partKind||'files';p.fs=p.kind==='files'?fileFormatLabel(op.filesystem):'LVM2_member';p.used=0;p.available=undefined;p.readOnly=false;p.mountConfig=undefined;p.owner=p.kind==='hosts'?'LightHost':p.kind==='apps'?'系统':undefined;if(p.kind==='hosts'||p.kind==='apps'){const reserve=Math.min(4,p.size*.08),pool:ReviewPool={budgetKnown:true,verified:true,id:'editor-pool-'+nextId(),name:p.kind==='apps'?'应用存储':p.name,source:p.id,owner:p.kind==='hosts'?'LightHost':'系统',vg:(p.kind==='hosts'?'LightHost':'SystemApps')+'VG'+nextId(),size:p.size-reserve,reserve,used:0,metadata:0,volumes:[]};if(op.purpose==='recovery'){pool.name='应用存储';pool.volumes.push({id:'editor-files-'+nextId(),name:'文件存储',kind:'文件卷（LVM）',size:pool.size,used:0,attached:false,snapshots:0,prototypeOnly:true,filesystem:{format:'none',trusted:true,steps:[{name:'创建卷',state:'完成'}]}})}if(op.managementSize)pool.volumes.push({id:'editor-management-'+nextId(),name:'LightHost 管理数据',kind:'LightHost 管理卷',size:op.managementSize,used:0,attached:false,snapshots:0});workbench.pools.push(pool)}}));
 if(op.mount)tasks.push(addStep('mount',predicted.id,'挂载 '+predicted.id+' → '+op.mount,()=>{const p=drive.parts.find(p=>p.id===predicted.id);if(!p||!['ext4','btrfs','exfat','ntfs'].includes(p.fs.toLowerCase()))throw Error('文件系统未准备好。');const issue=mountPathIssue(op.mount!,p);if(issue)throw Error(issue);rememberMount(p,op.mount!)}));}
 // Keep every filesystem unmounted through all partition-table and format changes.
 tasks.sort((a,b)=>['unmount','delete','gpt','create','format','mount'].indexOf(a.step.kind)-['unmount','delete','gpt','create','format','mount'].indexOf(b.step.kind));
 state.steps=tasks.map(t=>t.step);const job:Job={id:nextId(),title:'应用硬盘调整方案',target:drive.id,status:'执行中',detail:''};workbench.jobs.unshift(job);let stopped=false,expectedCurrent=ticket;try{await delay();if(ticket!==fingerprint()||occupancyIssue.value||mounted.value.length)throw Error('最终检查失败：状态已变化，未写入分区变更。');for(let i=0;i<tasks.length;i++){const item=tasks[i],step=state.steps[i];if(stopped){step.state='未执行';continue}step.state='执行中';await delay();const issue=requireFeatures(ops.flatMap(op=>op.features));if(issue||sample()===step.kind+'-failed'||workbench.failNext){step.state='失败';step.detail=issue||step.title+'失败，后续操作已停止。';workbench.failNext=false;state.error=step.detail;stopped=true;continue}try{if(expectedCurrent!==fingerprint())throw Error('执行中布局、分区表或依赖已变化，后续操作停止。');if(!workbench.drives.includes(drive)||drive.serial!==serial||drive.size!==capacity||!drive.connected||drive.identityReliable===false||workbench.readState!=='fresh'||scope.value.some(p=>p.consumers?.length)||(!['unmount','mount'].includes(step.kind)&&mounted.value.length))throw Error('执行中设备或占用状态变化。');item.run();expectedCurrent=fingerprint();state.audit.push({kind:step.kind,target:step.target});step.state='完成'}catch(e){step.state='失败';step.detail=String(e);state.error=step.detail;stopped=true}}if(!stopped){const actual=drive.parts;if(rebuilding&&drive.partitionTable!=='gpt'||expected.some(p=>!actual.some(a=>a.start===p.start&&Math.abs(a.size-p.size)<1e-8&&a.kind===p.kind&&a.fs===p.fs&&a.mount===p.mount&&a.partitionName===p.partitionName)))throw Error('读回结果与方案不一致，请检查实际布局。')}job.status=stopped?'失败':'完成';job.detail=stopped?state.error:'分区布局、文件系统与挂载结果已读回核对。'}catch(e){state.error=String(e);job.status='失败';job.detail=state.error;for(const step of state.steps)if(step.state==='等待')step.state='未执行';stopped=true}finally{state.finished=true;state.applying=false;workbench.busy=false;state.ops=[]}return !stopped}
 return {state,system,pendingGPT,gptStageIssue,stageGPT,wholeFilesystem,scope,mounted,baseIssue,occupancyIssue,prepareIssue,ready,stale,editIssue,preview,destructive,selectScope,prepare,addDelete,addFormat,addCreate,draftCapacity,updateCreate,updateCreateOptions,updatePartitionName,splitCreate,canUndo,planningRanges,replaceCreates,removeCreates,beginGesture,endGesture,addAdvanced,pathIssue,undo,discard,applyIssue,querySubmission,apply}
}
