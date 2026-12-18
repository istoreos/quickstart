<template>
  <section v-if="arrayPath&&candidatePath" class="raid-replacement" data-raid-replacement :aria-busy="loading" aria-live="polite">
    <p v-if="loading" class="raid-replacement-loading" role="status"><span class="raid-replacement-spinner" aria-hidden="true"></span>正在识别这块硬盘…</p>
    <p v-else-if="error" role="status">暂不能核对这块硬盘：{{ error }}</p>
    <template v-else-if="result">
      <div class="raid-replacement-summary" :class="{'raid-replacement-erase':result.branch==='new-member'}">
        <strong>{{ result.branch==='existing-member'?'原阵列成员 · 保留分区':'新硬盘 · 清空整盘' }}</strong>
        <p>{{ result.branch==='existing-member'?'将核对成员身份后重新加入；不会清空这块旧盘。':'将清空所选硬盘，建立成员分区后加入阵列。' }}</p>
      </div>
      <p v-for="reason in result.reasons" :key="reason" class="storage-notice">{{ reason }}</p>
      <p v-if="result.branch==='existing-member'&&result.warnings?.length" class="storage-muted">旧盘内容可能落后；重新加入后需等待阵列同步。</p>
      <details v-if="result.branch==='new-member'" class="raid-replacement-layout"><summary>查看成员分区布局</summary><p>新盘前 32 MiB 的旧内容会被清除，成员分区从 16 MiB 开始；这不会保留旧数据，也不是安全擦除。</p></details>
      <p v-if="result.eligible" class="storage-muted">资格已初步核对；执行前还会再次确认硬盘身份和容量。</p>
      <details class="raid-replacement-layout"><summary>技术信息</summary><p>身份：{{result.identity}} · 逻辑扇区：{{result.logicalSectorBytes||'未知'}} 字节</p><p>可用 / 所需：{{result.availableSectors512||'未知'}} / {{result.requiredSectors512||'未知'}}（512 字节扇区）</p><p v-for="warning in result.warnings||[]" :key="warning">{{warning}}</p></details>
    </template>
  </section>
</template>
<script setup lang="ts">
import {onBeforeUnmount,ref,watch} from 'vue'
import {useStorageQuery} from './useStorageQuery'
interface RaidReplacementFinding {candidatePath:string;branch:'existing-member'|'new-member';eligible:boolean;reasons:string[];warnings?:string[]}
interface Result extends RaidReplacementFinding {identity:string;logicalSectorBytes:string;physicalSectorBytes:string;availableSectors512:string;requiredSectors512:string}
const props=defineProps<{arrayPath:string;candidatePath:string}>(),emit=defineEmits<{finding:[value:RaidReplacementFinding|undefined,reason:string]}>(),query=useStorageQuery(),result=ref<Result>(),error=ref(''),loading=ref(false)
let aborter:AbortController|undefined,version=0,disposed=false
watch(()=>[props.arrayPath,props.candidatePath],async()=>{
  const current=++version;aborter?.abort();result.value=undefined;error.value=''
  if(!props.arrayPath||!props.candidatePath){emit('finding',undefined,'');return}
  loading.value=true;emit('finding',undefined,'正在识别所选硬盘')
  aborter=new AbortController()
  try{
    const resources=query.state.snapshot?.resources||[]
    const array=resources.find(r=>r.kind==='md'&&r.currentPath===props.arrayPath),candidate=resources.find(r=>r.kind==='disk'&&r.currentPath===props.candidatePath)
    if(!array||!candidate)throw new Error('设备身份尚未核实')
    const response=await fetch('/cgi-bin/luci/istore/storage/v1/raid/replacement/?array='+encodeURIComponent(array.id)+'&candidate='+encodeURIComponent(candidate.id),{credentials:'same-origin',signal:aborter.signal})
    const body=await response.json(),value=body.result
    if(!response.ok||body.success!==0)throw new Error(body.error||'读取失败')
    if((value?.branch!=='existing-member'&&value?.branch!=='new-member')||typeof value.eligible!=='boolean'||!Array.isArray(value.reasons)||value.reasons.some((r:unknown)=>typeof r!=='string'))throw new Error('资格响应不完整')
    if(!disposed&&current===version){
      result.value=value
      const finding:RaidReplacementFinding={candidatePath:props.candidatePath,branch:value.branch,eligible:value.eligible,reasons:value.reasons,warnings:value.warnings}
      emit('finding',finding,value.eligible?'':value.reasons.join('；')||'当前候选不合格')
    }
  }catch(e){if(!disposed&&current===version&&!(e instanceof Error&&e.name==='AbortError')){error.value=String(e);emit('finding',undefined,'换盘资格尚未核实：'+String(e))}}
  finally{if(!disposed&&current===version)loading.value=false}
},{immediate:true})
onBeforeUnmount(()=>{disposed=true;aborter?.abort()})
</script>
<style scoped>
.raid-replacement{margin:14px 0;overflow-wrap:anywhere}.raid-replacement-summary{padding:13px 15px;border-radius:8px;background:var(--storage-surface-soft,#f2f5fa);border:1px solid var(--storage-line,#dce2eb)}.raid-replacement-summary.raid-replacement-erase{background:#fff4f1;border-color:#f3c9bd;color:#84352b}.raid-replacement-summary strong{font-size:13px}.raid-replacement-summary p{margin:4px 0 0;font-size:12px}.raid-replacement-layout{margin-top:10px;color:var(--storage-muted,#66748b);font-size:11px}.raid-replacement-layout summary{cursor:pointer;color:var(--storage-primary,#5362de)}.raid-replacement-layout p{margin:5px 0}:global(body[theme=dark]) .raid-replacement-summary.raid-replacement-erase{background:#422d35;border-color:#704352;color:#ffd6d0}
.raid-replacement-loading{display:flex;align-items:center;gap:9px;padding:12px 14px;border:1px solid var(--storage-line,#dce2eb);border-radius:8px;background:var(--storage-surface-soft,#f7f9fc);font-size:12px}.raid-replacement-spinner{width:16px;height:16px;flex:none;border:2px solid var(--storage-primary,#5362de);border-right-color:transparent;border-radius:50%;animation:raid-replacement-spin .8s linear infinite}@keyframes raid-replacement-spin{to{transform:rotate(360deg)}}@media(prefers-reduced-motion:reduce){.raid-replacement-spinner{animation-duration:2s}}
</style>
