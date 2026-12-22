<template>
  <section class="fs-flow" data-filesystem-flow>
    <button class="fs-back" type="button" @click="back">‹ 返回分区详情</button>
    <small>QUICKSTART / STORAGE / 文件系统</small>
    <h2>{{ title }}</h2>
    <p class="fs-muted">{{ disk.id.toUpperCase() }} · {{ disk.model }} · {{ part.id }} · {{ part.size }} GiB</p>
    <div class="fs-current"><span>当前状态</span><strong>{{ part.fs || '未格式化' }}</strong><span>{{ part.mount || '未挂载' }}</span></div>

    <template v-if="stage==='choose'">
      <p class="fs-muted">在所选分区上操作；同盘其他分区、分区表和文件保持原状。</p>
      <button v-if="part.fs&&!part.mount" class="fs-choice" :disabled="!!mountIssue" @click="choose('mount')"><span><strong>挂载现有 {{ part.fs }} 文件系统</strong><small>保留现有文件与 UUID，选择 /mnt 下的目录</small></span><b>›</b></button>
      <button v-if="part.mount" class="fs-choice" @click="choose('unmount')"><span><strong>卸载 {{ part.fs }} 文件系统</strong><small>停止使用 {{ part.mount }}；文件、分区和开机挂载记录保留</small></span><b>›</b></button>
      <button v-if="!part.fs" class="fs-choice" @click="choose('format')"><span><strong>格式化并挂载</strong><small>选择 EXT4、Btrfs、exFAT 或 NTFS</small></span><b>›</b></button>
      <button v-if="part.fs&&!part.mount" class="fs-choice" @click="emit('reformat')"><span><strong>重新格式化此分区</strong><small>先检查原文件与挂载，再到统一方案核对目标格式</small></span><b>›</b></button>
      <button v-if="part.fs?.toLowerCase()==='btrfs'&&!part.mount" class="fs-choice fs-danger" @click="choose('clear')"><span><strong>清除 Btrfs 文件系统</strong><small>保留 {{ part.id }} 分区；该分区内的文件将无法通过原文件系统访问</small></span><b>›</b></button>
      <button v-if="!part.mount" class="fs-choice fs-danger" @click="emit('delete')"><span><strong>删除此分区</strong><small>进入分区调整方案；本分区的原文件将不可直接访问，其他分区保留</small></span><b>›</b></button>
      <p v-if="mountIssue&&part.fs&&!part.mount" class="fs-hint">{{ mountIssue }} 已有文件仍可查看，待能力恢复后再挂载。</p>
      <p v-if="part.mount" class="fs-hint">此分区正在使用。卸载后才可重新格式化或删除分区。</p>
    </template>

    <template v-else-if="stage==='configure'">
      <div v-if="action==='format'" class="fs-field"><label for="fs-format">文件系统</label><select id="fs-format" v-model="format"><option value="ext4">EXT4（推荐）· 本机长期存储</option><option value="btrfs" :disabled="part.size<120/1024||!!requireFeatures(['btrfs'])">Btrfs · Linux 基础支持</option><option value="exfat" :disabled="!!requireFeatures(['exfat'])">exFAT · 跨设备交换文件</option><option value="ntfs" :disabled="!!requireFeatures(['ntfs'])">NTFS · Windows 兼容</option></select><p>{{ formatNote }}</p><p v-if="requireFeatures(['exfat'])">exFAT 创建暂不可用：{{requireFeatures(['exfat'])}}；已有 exFAT 仍可单独挂载。</p></div>
      <div v-if="action==='mount'||action==='format'" class="fs-field"><label for="fs-path">挂载位置</label><input id="fs-path" v-model="mountPath" autocomplete="off" /><p>仅使用 /mnt 下的目录；开机挂载在应用前核对。</p><p v-if="pathIssue" class="fs-error">{{ pathIssue }}</p></div>
      <p v-if="action==='unmount'" class="fs-hint">卸载只停止当前目录的访问；原文件、分区和开机挂载设置仍保留，之后可重新挂载。</p>
      <p v-if="action==='clear'" class="fs-warning">清除的是 {{ part.id }} 上的 Btrfs 文件系统签名。分区仍保留，容量不变；原文件将无法通过该文件系统访问。</p>
      <div class="fs-actions"><button @click="stage='choose'">取消，返回操作</button><button class="fs-primary" :disabled="!!pathIssue||!!actionIssue" @click="stage='review'">核对方案</button></div>
    </template>

    <template v-else-if="stage==='review'">
      <h3>最后核对</h3><dl><dt>目标硬盘</dt><dd>{{ disk.id.toUpperCase() }} · {{ disk.model }} · 序列号 {{ disk.serial }}</dd><dt>目标分区</dt><dd>{{ part.id }} · {{ part.size }} GiB</dd><dt>本次操作</dt><dd>{{ operationDescription }}</dd><dt>其他分区</dt><dd>全部保留</dd><dt>目标分区</dt><dd>{{ action==='clear'?'分区仍保留；原文件将无法直接访问，此操作不擦除全部数据':action==='format'?'创建新文件系统；所选分区中的原数据被替换':'保留现有文件、UUID 与分区' }}</dd></dl>
      <p v-if="action==='clear'||action==='format'" class="fs-warning">这一步会修改所选分区。执行前还会重新检查身份、挂载和工具能力；状态变化则停止。</p>
      <label class="fs-ack"><input v-model="ack" type="checkbox" />我已核对目标分区和影响范围</label>
      <div class="fs-actions"><button @click="stage='configure';ack=false">返回修改</button><button @click="cancel">取消方案</button><button class="fs-primary" :disabled="!ack" @click="apply">{{ action==='clear'?'清除文件系统，保留分区':'应用方案' }}</button></div>
    </template>

    <template v-else><div class="fs-result" :class="result"><strong>{{ result==='success'?'✓':result==='failed'?'×':'!' }}</strong><h3>{{ resultTitle }}</h3><p>{{ resultDescription }}</p><div class="fs-actions"><button @click="back">返回分区详情</button><button v-if="result==='success'&&!part.fs" class="fs-primary" @click="choose('format')">继续格式化此分区</button><button v-if="result==='success'&&part.fs&&!part.mount" class="fs-primary" @click="choose('mount')">重新挂载</button></div></div></template>
  </section>
</template>

<script setup lang="ts">
import {computed,ref} from 'vue'
import {requireFeatures} from './storageCapabilitiesPrototype'
type Action='mount'|'unmount'|'format'|'clear'
const props=defineProps<{disk:{id:string;model:string;serial:string};part:{id:string;size:number;fs?:string;mount?:string}}>()
const emit=defineEmits<{back:[];changed:[value:{fs?:string;mount?:string}];delete:[];reformat:[]}>()
const stage=ref<'choose'|'configure'|'review'|'result'>('choose'),action=ref<Action>('mount'),format=ref<'ext4'|'btrfs'|'exfat'|'ntfs'>('ext4'),mountPath=ref(props.part.mount||`/mnt/${props.part.id}`),ack=ref(false),result=ref<'success'|'failed'|'unknown'>('success')
const title=computed(()=>stage.value==='result'?resultTitle.value:stage.value==='choose'?'管理文件系统':action.value==='clear'?'清除 Btrfs 文件系统':action.value==='format'?'格式化并挂载':action.value==='unmount'?'卸载文件系统':'挂载现有文件系统')
const formatNote=computed(()=>({ext4:'推荐用于 QuickStart 本机长期存储。',btrfs:'提供基础格式化与挂载，不在此增加快照等高级管理。',exfat:'适合跨设备交换文件；创建与挂载能力分别核对。',ntfs:'适合与 Windows 交换文件；挂载前核对 NTFS3 能力。'})[format.value])
const mountIssue=computed(()=>requireFeatures(['mount']))
const actionIssue=computed(()=>action.value==='format'?requireFeatures([format.value,'mount']):action.value==='mount'?mountIssue.value:'')
const pathIssue=computed(()=>action.value!=='mount'&&action.value!=='format'?'':/^\/mnt\/[A-Za-z0-9._/-]+$/.test(mountPath.value)&&!mountPath.value.includes('..')&&!mountPath.value.includes('//')?'':'挂载目录须位于 /mnt 下，且不能包含 .. 或重复斜线。')
const operationDescription=computed(()=>action.value==='clear'?`清除 ${props.part.fs} 签名，保留 ${props.part.id} 分区`:action.value==='format'?`将 ${props.part.id} 格式化为 ${format.value==='exfat'?'exFAT':format.value.toUpperCase()}，挂载到 ${mountPath.value}`:action.value==='unmount'?`卸载 ${props.part.mount}，保留 ${props.part.fs} 文件、UUID 与开机挂载设置`:`将现有 ${props.part.fs} 挂载到 ${mountPath.value}`)
const resultTitle=computed(()=>result.value==='success'?action.value==='clear'?'文件系统已清除，分区仍在':action.value==='format'?'格式化与挂载已完成':action.value==='unmount'?'卸载已完成':'挂载已完成':result.value==='failed'?'操作未完成':'结果待核实')
const resultDescription=computed(()=>result.value==='success'?action.value==='clear'?`${props.part.id} 仍为独立分区，当前未格式化。可继续选择文件系统。`:action.value==='unmount'?`${props.part.id} 已卸载，原文件和开机挂载设置保留。`:`${props.part.id} 已挂载到 ${mountPath.value}。`:result.value==='failed'?'目标或依赖状态发生变化。请重新读取状态后再规划。':'执行结果尚未确认，请查看任务记录并重新读取设备。')
function choose(next:Action){action.value=next;ack.value=false;stage.value='configure'}
function cancel(){ack.value=false;stage.value='choose'}
function back(){emit('back')}
function apply(){if(!ack.value||pathIssue.value||actionIssue.value)return;result.value='success';emit('changed',action.value==='clear'?{fs:undefined,mount:undefined}:action.value==='unmount'?{fs:props.part.fs,mount:undefined}:action.value==='format'?{fs:format.value==='exfat'?'exFAT':format.value.toUpperCase(),mount:mountPath.value}:{fs:props.part.fs,mount:mountPath.value});stage.value='result'}
</script>

<style scoped>
.fs-flow{flex:1;overflow:auto;padding:24px;color:#263650;font:13px/1.6 Arial,"Microsoft YaHei",sans-serif}.fs-flow *{box-sizing:border-box}.fs-back{margin:0 0 18px;padding:0;border:0;background:none;color:#5362de;cursor:pointer}.fs-flow>small{display:block;color:#78849a;letter-spacing:.08em}.fs-flow h2{margin:4px 0 0;font-size:21px}.fs-muted,.fs-field p{color:#748097}.fs-current{display:flex;align-items:center;gap:10px;margin:20px 0;padding:12px;border:1px solid #dce2eb;border-radius:8px;background:#f6f8fb}.fs-current span{color:#748097}.fs-current strong{color:#263650}.fs-choice{width:100%;display:flex;align-items:center;justify-content:space-between;gap:12px;margin:9px 0;padding:15px 13px;border:1px solid #dce2eb;border-radius:8px;background:#fff;color:#263650;text-align:left;cursor:pointer}.fs-choice>span{display:grid;gap:3px}.fs-choice small{color:#748097}.fs-choice b{color:#5362de;font-size:18px}.fs-danger strong{color:#a83737}.fs-hint,.fs-warning{padding:12px;border-radius:7px;background:#fff4e5;color:#925a13}.fs-field{display:grid;gap:6px;margin:20px 0}.fs-field label{font-weight:600}.fs-field select,.fs-field input{width:100%;min-height:42px;padding:9px;border:1px solid #cfd6e2;border-radius:7px;background:#fff;color:#263650;font:inherit}.fs-field p{margin:0}.fs-error{color:#af3636!important}.fs-flow dl{display:grid;grid-template-columns:95px 1fr;gap:9px;padding:14px;border-radius:8px;background:#f6f8fb}.fs-flow dt{color:#748097}.fs-flow dd{margin:0;overflow-wrap:anywhere}.fs-ack{display:flex;gap:9px;align-items:start;margin:17px 0}.fs-actions{display:flex;flex-wrap:wrap;justify-content:flex-end;gap:8px;margin-top:22px}.fs-actions button{min-height:40px;padding:8px 13px;border:1px solid #dce2eb;border-radius:7px;background:#fff;color:#263650;cursor:pointer}.fs-actions .fs-primary{border-color:#5a68dc;background:#5a68dc;color:#fff}.fs-actions button:disabled{opacity:.5;cursor:not-allowed}.fs-result{text-align:center;padding:28px 0}.fs-result>strong{display:grid;place-items:center;width:48px;height:48px;margin:auto;border-radius:50%;background:#def5e8;color:#18854e;font-size:25px}.fs-result p{color:#748097}
</style>
