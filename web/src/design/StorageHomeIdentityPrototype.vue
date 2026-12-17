<!-- DESIGN ONLY. Identity-first homepage proposal; old approved file stays intact. -->
<template>
 <StorageHomeSummaryPrototype v-if="route.query['home-storage']==='baseline'" />
 <Card v-else title="硬盘与存储" :home-menu="[{label:'硬盘与分区',href:storageURL()},{label:'S.M.A.R.T.',href:'/smart'}]">
  <template #icon><span class="shi-icon" aria-hidden="true">▤</span></template>
  <template #settings><WidgetPrimaryAction class="btn_settings" icon="disk" data-home-storage-entry @click="router.push(storageURL())">管理硬盘</WidgetPrimaryAction></template>
  <section class="shi" data-home-disk-identity>
   <article v-for="d in shown" :key="d.id" class="shi-disk" :data-home-physical-disk="d.id">
    <router-link class="shi-identity" :to="storageURL(d.id)" :aria-label="'查看 '+d.id.toUpperCase()+' '+diskCapacity(d)+' '+diskHardware(d).model">
     <span class="shi-symbol" aria-hidden="true">▤</span>
     <span class="shi-heading"><strong>{{d.id.toUpperCase()}} <b>{{diskCapacity(d)}}</b></strong><span class="shi-model-line"><span class="shi-model" :title="diskHardware(d).model">{{diskHardware(d).model}}</span><small v-if="needsSerial(d)" class="shi-serial">尾号 {{diskHardware(d).serial!.slice(-4)}}</small></span></span>
    </router-link>
    <router-link v-if="primarySpace(d)" class="shi-files" :to="storageURL(d.id,primarySpace(d)!.id)" :aria-label="d.id.toUpperCase()+' '+primarySpace(d)!.name+' 空间详情'">
     <span class="shi-space-title"><span>{{primarySpace(d)!.protected?'系统根目录':primarySpace(d)!.name}}</span><small v-if="!d.connected" class="shi-offline">未连接 · 上次用量</small><small v-else-if="diskFileSpaces(d).length>1">另有 {{diskFileSpaces(d).length-1}} 处</small></span>
     <template v-if="fileUsage(d,primarySpace(d)!)"><span class="shi-progress" role="progressbar" :aria-label="d.id.toUpperCase()+' '+primarySpace(d)!.name+'文件使用率'" :aria-valuenow="fileUsage(d,primarySpace(d)!)!.percent" aria-valuemin="0" aria-valuemax="100"><i :style="{width:fileUsage(d,primarySpace(d)!)!.percent+'%'}"></i></span><span class="shi-space-values"><span>已用 {{identityCapacity(fileUsage(d,primarySpace(d)!)!.used)}} / {{identityCapacity(fileUsage(d,primarySpace(d)!)!.total)}}</span><span>可用 {{fileUsage(d,primarySpace(d)!)!.available===undefined?'未读取':identityCapacity(fileUsage(d,primarySpace(d)!)!.available!)}}</span></span></template>
     <span v-else class="shi-unknown">{{primarySpace(d)!.mount?'用量待读取':'尚未挂载'}}</span>
    </router-link>
    <router-link v-else class="shi-no-files" :to="storageURL(d.id)"><span>{{diskUse(d)}}</span><small>查看硬盘 ›</small></router-link>
   </article>
   <footer class="shi-footer"><span>{{ordered.length}} 块硬盘</span><button v-if="limit<ordered.length" :aria-expanded="false" @click="limit=ordered.length">展开其余 {{ordered.length-limit}} 块 ⌄</button><button v-else-if="ordered.length>3" :aria-expanded="true" @click="limit=3">收起 ⌃</button><router-link v-if="careAlerts.length" class="shi-attention" :to="storageURL()">需要关注 {{careAlerts.length}} 项 ›</router-link></footer>
   <p v-if="!ordered.length" class="shi-unknown">尚未发现硬盘，请进入管理页检查连接。</p>
  </section>
 </Card>
 <aside v-if="route.query.presentation!=='1'" class="shi-review"><strong>首页硬盘识别 · 设计评审</strong><label>样本<select aria-label="首页硬盘识别场景" :value="scene" @change="changeScene"><option v-for="s in identityScenes" :key="s.id" :value="s.id">{{s.name}}</option></select></label><router-link :to="{path:'/',query:{...route.query,'home-storage':route.query['home-storage']==='baseline'?undefined:'baseline'}}">{{route.query['home-storage']==='baseline'?'查看本次提案':'对照上一版摘要'}}</router-link><span>示例数据；进度条表示文件使用量，不是分区布局。</span></aside>
</template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import Card from '../pages/index/components/Card.vue'
import WidgetPrimaryAction from '../home/WidgetPrimaryAction.vue'
import StorageHomeSummaryPrototype from './StorageHomeSummaryPrototype.vue'
import {workbench,compareDeviceNames,type Drive} from './storageWorkbenchPrototype'
import {careAlerts} from './storageCarePrototype'
import {identityScenes,seedDiskIdentity,diskHardware,diskCapacity,identityCapacity,diskFileSpaces,fileUsage} from './storageDiskIdentityPrototype'
const route=useRoute(),router=useRouter(),scene=computed(()=>String(route.query['identity-scene']||'a')),limit=ref(3)
watch(scene,s=>{seedDiskIdentity(s,true);limit.value=3},{immediate:true})
const ordered=computed(()=>[...workbench.drives].sort(compareDeviceNames)),shown=computed(()=>ordered.value.slice(0,limit.value))
// Homepage is a bounded summary. Full hardware metadata and every partition stay in the workbench.
const primarySpace=(d:Drive)=>diskFileSpaces(d)[0]
const needsSerial=(d:Drive)=>Boolean(diskHardware(d).serial)&&ordered.value.some(other=>other.id!==d.id&&diskHardware(other).model===diskHardware(d).model)
function storageURL(id?:string,part?:string){const q=new URLSearchParams({tab:'disks','identity-scene':scene.value});if(id)q.set('disk',id);if(part)q.set('part',part);if(route.query.presentation==='1')q.set('presentation','1');if(route.query.theme)q.set('theme',String(route.query.theme));return '/storage?'+q}
function changeScene(e:Event){void router.replace({query:{...route.query,'identity-scene':(e.target as HTMLSelectElement).value}})}
function diskUse(d:Drive){return !d.connected?'未连接':d.parts.every(p=>p.kind==='free')?'未分配 '+diskCapacity(d):d.parts.some(p=>p.kind==='hosts')?'LightHost 主机存储':d.parts.some(p=>p.kind==='apps')?'应用存储':d.parts.some(p=>p.kind==='system')?'系统存储':'已有存储布局'}
</script>
<style scoped>
.shi{container-type:inline-size;color:var(--c-text,var(--tit-color,#334155));font-size:12px;line-height:1.5;padding:0 4px}
.shi-icon{font-size:23px;color:var(--c-muted,var(--tit-color,#45556c))}
.shi-disk{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.15fr);gap:18px;align-items:center;min-height:78px;padding:10px 0;box-sizing:border-box;border-bottom:1px solid var(--c-line,var(--border-color,#e4e8ef))}
.shi-identity{display:flex;align-items:center;gap:9px;min-width:0;color:inherit;text-decoration:none;min-height:44px}
.shi-symbol{display:grid;place-items:center;flex:none;width:28px;height:30px;background:var(--c-soft,#8881);color:var(--c-accent,#625be8);border-radius:6px;font-size:19px}
.shi-heading{min-width:0;flex:1}
.shi-heading strong{display:flex;flex-wrap:wrap;gap:2px 8px;align-items:baseline;font-size:14px;line-height:1.5}
.shi-heading b{font-weight:500;font-size:12px}
.shi-model-line{display:flex;align-items:center;gap:6px;min-width:0;margin-top:2px;color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.shi-model{font-size:11px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.shi-serial{flex:none;font-size:10px}
.shi-files{display:block;min-width:0;text-decoration:none;color:inherit;padding:3px 0}
.shi-space-title,.shi-space-values{display:flex;justify-content:space-between;gap:2px 8px;flex-wrap:wrap;font-size:10px}
.shi-space-title>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:100%}
.shi-space-title small{font:inherit;color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.shi-space-title .shi-offline{color:var(--c-text,var(--tit-color,#334155))}
.shi-space-values{color:var(--c-muted,var(--item-label_key-span-color,#738095))}
.shi-space-values>span{white-space:nowrap}
.shi-progress{display:block;height:5px;border-radius:3px;overflow:hidden;background:var(--c-soft,#8882);margin:5px 0}
.shi-progress i{display:block;height:100%;border-radius:3px;background:#28bd75}
.shi-unknown{display:block;color:var(--c-muted,var(--item-label_key-span-color,#738095));font-size:11px;margin-top:3px}
.shi-no-files{display:flex;gap:4px 10px;flex-wrap:wrap;align-items:center;justify-content:space-between;text-decoration:none;color:var(--c-muted,var(--item-label_key-span-color,#738095));font-size:11px;min-height:44px}
.shi-no-files small{font-size:10px;color:var(--c-accent,#625be8)}
.shi-footer{display:flex;gap:4px 12px;flex-wrap:wrap;align-items:center;justify-content:space-between;font-size:10px;color:var(--c-muted,var(--item-label_key-span-color,#738095));min-height:38px}
.shi-footer button{font:inherit;border:0;background:none;color:var(--c-accent,#625be8);padding:10px 2px;cursor:pointer;min-height:38px}
.shi-attention{color:var(--c-accent,#625be8);padding:10px 0}
.shi a:focus-visible,.shi button:focus-visible{outline:2px solid var(--c-accent,#625be8);outline-offset:2px;border-radius:4px}
.shi-review{border:1px dashed var(--c-line,var(--border-color,#e4e8ef));border-radius:8px;padding:10px 14px;display:flex;gap:8px 16px;flex-wrap:wrap;align-items:center;font-size:11px;margin-top:12px;color:var(--c-text,var(--tit-color,#334155))}
.shi-review label{display:flex;gap:8px;align-items:center}.shi-review select{color:inherit;background:var(--c-panel,var(--card-bg-color,#fff));max-width:230px}.shi-review span{color:var(--c-muted,var(--item-label_key-span-color,#738095))}
@container(max-width:440px){.shi-disk{grid-template-columns:minmax(0,1fr);gap:3px;padding:10px 0}.shi-files,.shi-no-files{margin-left:37px}.shi-no-files{min-height:22px}.shi-space-values{font-size:11px}.shi-model{font-size:12px}.shi-heading strong{font-size:14px}.shi-serial{font-size:11px}.shi-footer{font-size:11px}}
</style>
