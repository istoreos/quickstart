<!-- DESIGN ONLY: current read-only replay / object-first / usage-first on /storage?review=. -->
<template>
 <template v-if="!review"><aside v-if="!presentation" class="storage-review-tools"><strong>A 多盘布局 · 本轮评审</strong><router-link :to="{path:'/storage',query:{review:'pools',tab:'pools',variant:'A',theme:route.query.theme}}">A · 池与卷精简提案</router-link><router-link :to="{path:'/storage',query:{...route.query,review:'implementation'}}">A · 实机库存呈现</router-link><router-link :to="{path:'/storage',query:{...route.query,review:'original',variant:'A',scene:'many'}}">查看 38 个 Loop 场景</router-link><details><summary>历史对照</summary><router-link :to="{path:'/storage',query:{...route.query,review:'current'}}">当前实现回放</router-link> · <router-link :to="{path:'/storage',query:{...route.query,review:'focus'}}">D 资源聚焦</router-link> · <router-link :to="{path:'/storage',query:{...route.query,review:'overview'}}">E 用途优先</router-link></details></aside><StorageWorkbenchPrototype /></template>
 <div v-else class="storage-review-host">
  <aside v-if="!presentation" class="storage-review-tools">
   <div><strong>硬盘交互重评</strong><span>只读回放与内存提案 · 不操作真实设备</span></div>
   <label v-if="!['current','implementation','pools'].includes(review)">场景 <select aria-label="交互重评场景" :value="route.query.sample||'normal'" @change="sample"><option value="normal">日常多盘</option><option value="many">大量测试设备</option><option value="degraded">RAID 降级</option><option value="thin-full">应用空间紧张</option><option value="read-error">读取失败</option><option value="identity-unknown">身份未知</option><option value="no-disks">没有硬盘</option></select></label>
   <label v-if="!['current','implementation'].includes(review)">能力 <select aria-label="交互重评能力" :value="capabilities.profile" @change="capability"><option v-for="p in capabilityProfiles" :key="p.id" :value="p.id">{{p.label}}</option></select></label>
   <label v-if="review==='pools'">全局状态<select aria-label="全局存储场景" :value="route.query.scene||'normal'" @change="globalScene"><option v-for="s in globalScenes" :key="s.id" :value="s.id">{{s.name}}</option></select></label><label v-if="review==='pools'">详情与调整<select aria-label="详情与调整场景" :value="route.query['detail-case']||''" @change="detailCase"><option value="">A 多盘布局</option><option v-for="sample in detailReviewCases" :key="sample.id" :value="sample.id">{{sample.label}}</option></select></label>
   <label v-if="review==='pools'">演示场景 <select aria-label="池与卷评审场景" :value="route.query['pool-scene']||'normal'" @change="poolScene"><option v-for="scene in poolReviewScenes" :key="scene.id" :value="scene.id">{{scene.label}}</option></select></label><label v-if="review==='pools'">操作后续<select aria-label="业务后续场景" :value="route.query['business-case']||''" @change="businessCase"><option value="">正常</option><option v-for="s in businessCases" :value="s.id" :key="s.id">{{s.label}}</option></select></label><details v-if="review==='pools'"><summary>业务对照入口</summary><router-link v-for="item in [{id:'recovery',name:'恢复点与备份'},{id:'docker',name:'Docker 迁移'},{id:'host',name:'LightHost 交接'},{id:'loops',name:'Loop 管理'}]" :key="item.id" :to="{path:'/storage',query:{...route.query,business:item.id,source:undefined}}">{{item.name}} · </router-link></details><ThemeSelector/><router-link :to="{path:'/storage',query:{presentation:route.query.presentation,variant:'A',review:'original',scene:'normal',tab:route.query.tab||'pools',theme:route.query.theme}}">原 A 版</router-link>
  </aside>
  <p v-if="!presentation&&['current','implementation'].includes(review)" class="storage-review-replay">A · 实机库存只读呈现：当前工作区组件，使用 95d93c3 公共库存快照（255 个对象、84 条任务）。不是旧组件截图，不接受写入。</p>
  <p v-if="!presentation&&review==='pools'" class="storage-review-replay">A · 业务同步评审：已同步恢复点、目录备份、应用交接与 Loop 的实际业务边界。使用示例数据与内存操作，不连接真实设备。</p>
  <StorageWorkbenchPrototype v-if="review==='pools'" refinement />
  <CurrentStoragePage v-else-if="['current','implementation'].includes(review)" />
  <StorageInteractionPrototype v-else :layout="review==='overview'?'overview':'focus'" />
  <nav v-if="!presentation" class="storage-review-switcher" aria-label="存储交互重评方案">
   <button aria-label="上一个重评方案" @click="cycle(-1)">←</button>
   <select aria-label="重评方案" :value="review" @change="choose(($event.target as HTMLSelectElement).value)"><option v-for="v in variants" :key="v.id" :value="v.id">{{v.name}}</option></select>
   <button aria-label="下一个重评方案" @click="cycle(1)">→</button>
  </nav>
 </div>
</template>
<script setup lang="ts">
import {detailReviewCases} from './storageDetailReviewPrototype'
import {computed,onMounted,onUnmounted} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import StorageWorkbenchPrototype from './StorageWorkbenchPrototype.vue'
import {poolReviewScenes,seedPoolReview} from './storagePoolsReviewPrototype'
import StorageInteractionPrototype from './StorageInteractionPrototype.vue'
import CurrentStoragePage from '../pages/storage/index.vue'
import ThemeSelector from '../home/ThemeSelector.vue'
import {capabilities,capabilityProfiles,setCapabilityProfile} from './storageCapabilitiesPrototype'
const route=useRoute(),router=useRouter(),presentation=computed(()=>route.query.presentation==='1')
const variants=[{id:'pools',name:'A · 当前业务交互设计'},{id:'implementation',name:'A · 实机库存呈现'},{id:'current',name:'现状 · 只读回放'},{id:'focus',name:'D · 资源聚焦'},{id:'overview',name:'E · 用途优先'}]
const review=computed(()=>variants.some(v=>v.id===route.query.review)?String(route.query.review):route.query.review==='original'?'':'pools')
function choose(value:string){void router.replace({query:{...route.query,review:value,view:undefined,resource:undefined,task:undefined}})}
function cycle(step:number){choose(variants[(variants.findIndex(v=>v.id===review.value)+step+variants.length)%variants.length].id)}
function poolScene(e:Event){const value=(e.target as HTMLSelectElement).value;seedPoolReview(value,true);void router.replace({query:{...route.query,'pool-scene':value,scene:undefined,'detail-case':undefined,'identity-scene':undefined,pool:undefined,part:undefined}})}
const globalScenes=[{id:'normal',name:'A 多盘布局'},{id:'no-disks',name:'没有硬盘'},{id:'loading',name:'首次加载'},{id:'refreshing',name:'后台静默更新'},{id:'hotplug',name:'拔盘 · 保留记录'},{id:'read-error',name:'读取失败'},{id:'many',name:'38 个 Loop'},{id:'raid',name:'已有 RAID'},{id:'degraded',name:'阵列降级'},{id:'raid-resyncing',name:'阵列同步中'},{id:'raid-missing',name:'待识别阵列'},{id:'resume-task',name:'任务续看'},{id:'partial-grow',name:'部分扩容'},{id:'foreign',name:'外来结构'}]
const businessCases=[{id:'host-setup',label:'LightHost 首次选择位置'},{id:'host-no-directory',label:'LightHost 无合格目录'},{id:'docker-interrupted',label:'Docker 迁移中断'},{id:'docker-invalid',label:'Docker 登记失效'},{id:'host-interrupted',label:'LightHost 交接中断'},{id:'host-invalid',label:'LightHost 登记失效'},{id:'loop-reference',label:'镜像仍有开机引用'},{id:'backup-running',label:'目录备份执行中'},{id:'offline-records',label:'离线恢复点记录'},{id:'maintenance-unknown',label:'维护结果未知'}]
function businessCase(e:Event){const value=(e.target as HTMLSelectElement).value;void router.replace({query:{...route.query,'business-case':value||undefined,scene:undefined,'identity-scene':undefined,'detail-case':undefined,'pool-scene':undefined,part:undefined,source:undefined,business:value.startsWith('host')?'host':value.startsWith('docker')?'docker':value.startsWith('loop')?'loops':value==='maintenance-unknown'?undefined:'recovery',tab:value==='maintenance-unknown'?'jobs':route.query.tab}})}
function globalScene(e:Event){void router.replace({query:{...route.query,scene:(e.target as HTMLSelectElement).value,'detail-case':undefined,'identity-scene':undefined,'pool-scene':undefined,part:undefined,business:undefined,'business-case':undefined,source:undefined}})}
function detailCase(e:Event){const value=(e.target as HTMLSelectElement).value;void router.replace({query:{...route.query,scene:undefined,'detail-case':value||undefined,'identity-scene':undefined,'pool-scene':undefined,'business-case':undefined,business:undefined,part:undefined,disk:undefined,adjust:undefined}})}
function sample(e:Event){void router.replace({query:{...route.query,sample:(e.target as HTMLSelectElement).value}})}
function capability(e:Event){const value=(e.target as HTMLSelectElement).value;setCapabilityProfile(value);void router.replace({query:{...route.query,capability:value}})}
function key(e:KeyboardEvent){if(!review.value||presentation.value||Array.from(document.querySelectorAll('[role=dialog]')).some(el=>el.getAttribute('aria-hidden')!=='true'&&getComputedStyle(el).visibility!=='hidden'&&el.getClientRects().length>0)||(e.target as HTMLElement)?.closest('input,textarea,select,summary,[contenteditable]')||e.altKey||e.metaKey||e.ctrlKey)return;if(e.key==='ArrowLeft'||e.key==='ArrowRight'){e.preventDefault();cycle(e.key==='ArrowRight'?1:-1)}}
onMounted(()=>document.addEventListener('keydown',key));onUnmounted(()=>document.removeEventListener('keydown',key))
</script>
<style scoped>
.storage-review-tools{display:flex;align-items:center;flex-wrap:wrap;gap:14px;padding:12px 18px;background:var(--qs-card-soft);border:1px dashed var(--qs-card-line);border-radius:10px;margin-bottom:24px;font-size:12px;color:var(--qs-card-text)}.storage-review-tools>div{display:grid;gap:4px;margin-right:auto}.storage-review-tools span{color:var(--qs-card-muted)}.storage-review-tools select{max-width:170px;padding:5px;background:var(--qs-card-panel);color:inherit}.storage-review-tools a{color:var(--qs-card-accent)}.storage-review-replay{padding:12px 18px;background:var(--qs-card-soft);border-radius:8px;color:var(--qs-card-muted);font-size:12px}.storage-review-switcher{position:fixed;z-index:1300;bottom:16px;left:calc(50% + var(--design-system-reserve,0px)/2);transform:translateX(-50%);display:flex;align-items:center;gap:8px;border:1px solid #ffffff30;padding:6px;border-radius:30px;background:#25243d;color:#fff;box-shadow:0 8px 25px #0003}.storage-review-switcher button{width:36px;height:36px;border:0;border-radius:50%;background:#ffffff18;color:inherit;cursor:pointer}.storage-review-switcher select{background:transparent;color:#fff;border:0;font-size:13px;max-width:210px}.storage-review-switcher option{color:#222;background:#fff}@media(max-width:600px){.storage-review-tools{margin:10px 0 20px;padding:10px;gap:10px}.storage-review-tools>div{width:100%}.storage-review-switcher{max-width:calc(100% - 20px)}.storage-review-switcher select{max-width:185px}}
</style>
