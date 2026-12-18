<!-- DESIGN ONLY. Optional uses of an existing filesystem, never volume types or alerts. -->
<template>
 <section v-if="sourceIssue||observations.length||volumeUsage.docker==='not-configured'" class="spr-volume-uses" data-volume-uses>
  <p class="spr-context">挂载后即可保存文件；Docker 迁移可稍后按需设置。</p>
  <p v-if="sourceIssue" class="spr-context" role="status">{{sourceIssue}}</p>
  <template v-else>
   <p class="spr-context">当前目录：<code>{{volume.mountPreview!.path}}</code> · 设计示例</p>
   <p v-for="text in observations" :key="text" class="spr-context" role="status">{{text}}</p>
   <article v-if="volumeUsage.docker==='not-configured'" class="spr-use-suggestion" data-use-suggestion="docker"><div><strong>Docker 尚未迁移</strong><p>可将 Docker 数据迁移到此卷的文件系统中。</p></div><button disabled>迁移 Docker</button><small>通用卷的 Docker 接入待后端支持；迁移需独立核对停机、复制与切换。</small></article>

  </template>
 </section>
</template>
<script setup lang="ts">
import {computed} from 'vue'
import type {ReviewVolume} from './storagePoolsReviewPrototype'
import {volumeUsage,usageStatus} from './storageVolumeUsagePrototype'
import {managementIssue,requireFeatures} from './storageCapabilitiesPrototype'
const props=defineProps<{volume:ReviewVolume;issue?:string}>()
const sourceIssue=computed(()=>props.issue||managementIssue.value||requireFeatures(['mount'])||(!props.volume.mountPreview?'先完成文件系统创建与挂载，再按需设置后续用途。':!props.volume.mountPreview.verified?'目录与文件系统身份尚未核实，不推荐应用接入。':props.volume.mountPreview.readOnly?'文件系统为只读，暂不推荐迁移或创建沙箱。':''))
const observations=computed(()=>[usageStatus('Docker',volumeUsage.docker)].filter(Boolean))
</script>
