<!-- DESIGN ONLY: review the GPT relocation journey without writing to a device. -->
<template>
 <section class="gpt-preview" data-gpt-repair-preview aria-label="整理 GPT 分区表">
  <p class="identity"><strong>{{disk.id.toUpperCase()}}</strong> · {{disk.model}} · {{disk.size}} GiB<br>序列号尾号 {{disk.serial.slice(-4)}}</p>
  <template v-if="stage==='review'">
   <div class="notice"><strong>分区表需要整理</strong><p>备份 GPT 仍位于旧盘尾。现有分区和文件保持原位置；整理后才重新核实可用空间。</p></div>
   <dl><dt>当前备份位置</dt><dd>旧盘尾 · 设计示例</dd><dt>调整后备份位置</dt><dd>当前盘尾 · 设计示例</dd><dt>预计新增可规划空间</dt><dd>{{freeSize}} GiB，修复前不可使用</dd><dt>盘尾历史记录</dt><dd>检测到另一份分区表；确认后覆盖</dd></dl>
   <div class="notice"><strong>这些分区将保持不变</strong><ul><li v-for="part in preserved" :key="part.id">{{part.id.toUpperCase()}} · {{part.size}} GiB · {{part.label}} · {{part.mount||'未挂载'}}</li></ul></div>
   <p>系统盘仍不能整盘重建。整理成功后，分区和格式化需要另行规划与确认。</p>
   <button type="button" @click="download">下载修复前分区表备份（示例）</button>
   <label class="check"><input v-model="ack" type="checkbox">我已核对保留分区，并确认覆盖盘尾历史分区表记录</label>
   <label class="type">输入 {{disk.id.toUpperCase()}} 确认这块硬盘<input v-model.trim="typed" :aria-label="'输入 '+disk.id.toUpperCase()+' 确认硬盘'" autocomplete="off"></label>
   <footer><button type="button" @click="$emit('back')">返回硬盘概览</button><button class="primary" type="button" :disabled="!ack||typed!==disk.id.toUpperCase()" @click="run">确认整理分区表（演示）</button></footer>
  </template>
  <template v-else-if="stage==='running'"><div class="notice"><strong>正在整理 GPT 分区表</strong><p>等待读回核验；期间不能开始分区或格式化。关闭页面不代表任务取消。</p><ol><li>备份原分区表 · 已完成</li><li>更新 GPT 元数据 · {{result==='unknown'?'结果待核实':'已完成'}}</li><li>读回分区与内核布局 · 待核验</li></ol></div></template>
  <template v-else-if="stage==='success'"><div class="notice success"><strong>分区表已整理并核验</strong><p>主备 GPT 已一致；原分区和文件保持不变。现在可以继续规划重新核实的未分配空间。</p></div><footer><button type="button" @click="$emit('back')">返回硬盘概览</button><button type="button" @click="$emit('task')">查看任务记录</button><button class="primary" type="button" @click="$emit('continue')">继续使用未分配空间</button></footer></template>
  <template v-else><div class="notice"><strong>{{stage==='unavailable'?'当前不能安全修复':stage==='unknown'?'写入结果待核对':'修复未全部完成'}}</strong><p>{{stage==='unavailable'?'分区表证据尚未核实，暂停分区与格式化。':'分区表或内核布局尚未核实。暂停分区和格式化，保留原任务与修复前备份。'}}</p><p v-if="recheckMessage" role="status">{{recheckMessage}}</p></div><footer><button type="button" @click="$emit('back')">返回硬盘概览</button><button v-if="stage==='unavailable'" type="button" @click="downloadDiagnostics">下载分区表诊断快照（示例）</button><button v-else type="button" @click="$emit('task')">查看原任务</button><button type="button" @click="recheck">重新检测（演示）</button></footer></template>
  <small>仅演示产品交互与示例数据，不向设备提交磁盘操作。</small>
 </section>
</template>
<script setup lang="ts">
import {computed,onUnmounted,ref} from 'vue'
type Part={id:string;label:string;size:number;kind:string;mount?:string}
const props=defineProps<{disk:{id:string;model:string;serial:string;size:number;parts:Part[]};result?:'success'|'failed'|'unknown';diagnosticOnly?:boolean}>()
const emit=defineEmits<{back:[];continue:[];verified:[];settled:[state:'success'|'failed'|'unknown'];task:[]}>()
const stage=ref<'review'|'running'|'success'|'failed'|'unknown'|'unavailable'>(props.diagnosticOnly?'unavailable':'review'),typed=ref(''),ack=ref(false),recheckMessage=ref('')
const preserved=computed(()=>props.disk.parts.filter(part=>part.kind!=='free'))
const freeSize=computed(()=>props.disk.parts.filter(part=>part.kind==='free').reduce((sum,part)=>sum+part.size,0))
let timer:ReturnType<typeof setTimeout>|undefined
function run(){if(!ack.value||typed.value!==props.disk.id.toUpperCase())return;stage.value='running';timer=setTimeout(()=>{stage.value=props.result||'success';if(stage.value==='success')emit('verified');emit('settled',stage.value)},650)}
function recheck(){recheckMessage.value=stage.value==='unavailable'?'示例证据仍不足，不能把未知状态当作可修复。':'原任务及实际布局仍待核对，不能自动重发。'}
function downloadDiagnostics(){const payload={schema:'quickstart-gpt-diagnostics-v1',designOnly:true,disk:props.disk.id,state:'unknown',partitions:preserved.value};const url=URL.createObjectURL(new Blob([JSON.stringify(payload,null,2)],{type:'application/json'}));const link=document.createElement('a');link.href=url;link.download='quickstart-gpt-'+props.disk.id+'-diagnostics-demo.json';document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000)}
function download(){const backup={schema:'quickstart-gpt-before-v1',designOnly:true,disk:props.disk.id,serial:props.disk.serial,partitions:preserved.value.map(part=>({id:part.id,sizeGiB:part.size,label:part.label}))};const url=URL.createObjectURL(new Blob([JSON.stringify(backup,null,2)],{type:'application/json'}));const link=document.createElement('a');link.href=url;link.download='quickstart-gpt-'+props.disk.id+'-before-demo.json';document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000)}
onUnmounted(()=>clearTimeout(timer))
</script>
<style scoped>
.gpt-preview{padding:24px;color:#263650;font:13px/1.6 system-ui}.gpt-preview .identity{margin-top:0}.gpt-preview .notice{margin:14px 0;padding:15px;border:1px solid #dba85e;border-radius:8px;background:#fffaf2}.gpt-preview .success{border-color:#54ae80;background:#f2fbf5}.gpt-preview .notice p{margin:5px 0}.gpt-preview ul,.gpt-preview ol{padding-left:20px}.gpt-preview li{margin:6px 0}.gpt-preview dl{display:grid;grid-template-columns:minmax(120px,42%) 1fr;gap:8px;margin:18px 0}.gpt-preview dt{color:#6d788b}.gpt-preview dd{margin:0}.gpt-preview .check{display:flex;align-items:flex-start;gap:8px;margin:16px 0}.gpt-preview .type{display:grid;gap:6px}.gpt-preview input:not([type=checkbox]){box-sizing:border-box;width:100%;min-height:44px;padding:9px;border:1px solid #cbd4e1;border-radius:6px}.gpt-preview footer{display:flex;justify-content:flex-end;gap:9px;flex-wrap:wrap;margin:20px 0}.gpt-preview button{min-height:44px;padding:9px 13px;border:1px solid #cbd4e1;border-radius:6px;background:#fff;color:inherit}.gpt-preview button.primary{background:#5362de;border-color:#5362de;color:#fff}.gpt-preview button:disabled{opacity:.5}.gpt-preview>small{color:#718099}@media(max-width:600px){.gpt-preview{padding:17px}.gpt-preview dl{grid-template-columns:1fr;gap:3px}.gpt-preview dd{margin-bottom:6px}.gpt-preview input:not([type=checkbox]){font-size:16px}}
</style>
