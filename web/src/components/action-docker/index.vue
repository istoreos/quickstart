<template><ActionComponent :Close="Close" :type="1" :title="$gettext('Docker 存储迁移')"><div class="action"><button class="action-close" type="button" :aria-label="$gettext('关闭')" @click="Close?.()"><CloseSvg /></button><StorageDockerHandoff classic :on-close="()=>Close?.()" /></div></ActionComponent></template>
<script setup lang="ts">
import {useGettext} from '/@/plugins/i18n'
import ActionComponent from '/@/components/action/modal.vue'
import CloseSvg from '/@/components/svg/close.vue'
import StorageDockerHandoff from '../../storage/StorageDockerHandoff.vue'
const {$gettext}=useGettext()
defineProps<{rootPath:string;Close?:Function}>()
</script>
<style scoped>
.action{
  position:relative;
  z-index:1000;
  width:min(860px,calc(100vw - 32px));
  max-height:calc(100dvh - 32px);
  overflow:auto;
  padding:16px clamp(20px,6vw,87px);
  border-radius:6px;
  background:var(--qs-card-panel,#fff);
  color:var(--qs-card-text,#334155);
  box-shadow:0 20px 60px #10182833;
}
.action-close{position:absolute;top:12px;right:12px;display:grid;place-items:center;width:32px;height:32px;padding:7px;border:0;border-radius:6px;background:transparent;cursor:pointer}
.action-close:hover{background:#f1f5f9}
.action-close:focus-visible{outline:2px solid var(--qs-accent,#3567e9);outline-offset:2px}
.action-close :deep(svg){width:18px;height:18px}
.action-close :deep(path){fill:var(--qs-card-muted,#64748b)}
@media(max-width:768px){.action{padding:20px}}
</style>
