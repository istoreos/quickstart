<template>
 <section class="storage-capacity-control" data-capacity-control>
  <div class="sc-heading"><strong>容量 <b>{{capacityLabel(modelValue)}}</b></strong><div><button type="button" :disabled="disabled||maximum<minimum" @click="set(maximum/2n)">一半</button><button type="button" :disabled="disabled||maximum<minimum" @click="set(maximum)">使用全部</button></div></div>
  <input class="sc-slider" type="range" aria-label="分区容量" :aria-valuetext="capacityLabel(modelValue)" min="16" :max="Number(maximum/mib)" step="4" :value="Number(BigInt(modelValue||0)/mib)" :disabled="disabled||maximum<minimum" @input="set(BigInt(($event.target as HTMLInputElement).value)*mib)">
  <p>本次 {{capacityLabel(modelValue)}} · 此范围剩余 {{capacityLabel(String(available-BigInt(modelValue||0)))}}</p>
  <p v-if="reserved>0n">{{capacityLabel(String(reserved))}} 用于 GPT 边界及 4 MiB 对齐，不计入可分配容量。</p>
  <details><summary>高级设置</summary><div class="sc-fields"><label>对齐粒度<select aria-label="对齐粒度"><option>4 MiB</option></select></label><label>精确容量（GiB）<input v-model="precise" inputmode="decimal" aria-label="精确分区容量" :aria-invalid="!!error" :disabled="disabled" @input="changePrecise"></label></div><p>起点自动对齐至 {{capacityLabel(String(start*sector))}}；仅安排新建范围，保留分区不移动。</p></details>
  <p v-if="error||maximum<minimum" role="status">{{error||'对齐后空间不足16 MiB，无法新建。'}}</p>
 </section>
</template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {capacityLabel} from './types'
import {parseAlignedCapacity} from './capacity'
import {mib,type EditorRange} from './diskEditorDraft'
const props=defineProps<{modelValue:string;range:EditorRange;sector:bigint;capacityBytes?:string|null;disabled?:boolean}>(),emit=defineEmits<{'update:modelValue':[value:string];invalid:[error:string]}>()
const minimum=16n*mib,grain=4n*mib,start=computed(()=>props.range.start),maximum=computed(()=>(props.range.end-props.range.start+1n)*props.sector),available=computed(()=>BigInt(props.capacityBytes||String(maximum.value))),reserved=computed(()=>available.value>maximum.value?available.value-maximum.value:0n),precise=ref(''),error=ref('')
watch(()=>props.modelValue,value=>{precise.value=String(Number(value||0)/1073741824);error.value='';emit('invalid','')},{immediate:true})
function set(value:bigint){if(props.disabled||maximum.value<minimum)return;error.value='';emit('invalid','');const bytes=value/grain*grain;emit('update:modelValue',String(bytes<minimum?minimum:bytes>maximum.value?maximum.value:bytes))}
function changePrecise(){try{const bytes=parseAlignedCapacity(precise.value,'GiB');if(BigInt(bytes)>maximum.value)throw Error('容量不能超过所选范围。');error.value='';emit('invalid','');emit('update:modelValue',bytes)}catch(e){error.value=e instanceof Error?e.message:'请核对容量。';emit('invalid',error.value)}}
</script>
<style scoped>
.storage-capacity-control{font:13px/1.6 system-ui;color:var(--c-text,var(--storage-text,#263143));min-width:0;margin:18px 0}.sc-heading{display:flex;justify-content:space-between;gap:10px;align-items:center;flex-wrap:wrap}.sc-heading strong{font-size:12px}.sc-heading b{font-size:17px;margin-left:8px;font-weight:600}.sc-heading>div{display:flex;gap:12px}.sc-heading button{border:0;background:none;padding:5px 0;color:var(--c-accent,var(--storage-accent,#625be8));font:inherit;cursor:pointer;min-height:32px}.sc-slider{display:block;width:100%;height:36px;accent-color:var(--c-accent,var(--storage-accent,#625be8));padding:0;border:0;background:none;cursor:ew-resize;touch-action:pan-y;box-sizing:border-box}.storage-capacity-control p{font-size:11px;color:var(--c-muted,var(--storage-muted,#64748b));margin:8px 0;overflow-wrap:anywhere}.storage-capacity-control details{margin-top:12px;font-size:12px;color:var(--c-muted,var(--storage-muted,#64748b))}.storage-capacity-control summary{cursor:pointer;padding:5px 0}.sc-fields{display:flex;gap:10px;flex-wrap:wrap;margin-top:10px}.sc-fields label{display:grid;gap:5px;flex:1;min-width:130px}.sc-fields input,.sc-fields select{box-sizing:border-box;width:100%;min-width:0;padding:8px;border:1px solid var(--c-line,var(--storage-line,#dfe5ee));border-radius:6px;background:var(--c-panel,var(--storage-panel,#fff));color:inherit;font:inherit}.storage-capacity-control :focus-visible{outline:2px solid var(--c-accent,var(--storage-accent,#625be8));outline-offset:2px}@media(max-width:600px){.sc-heading>div button,.storage-capacity-control summary,.sc-slider{min-height:44px}.sc-fields input,.sc-fields select{font-size:16px}}
</style>
