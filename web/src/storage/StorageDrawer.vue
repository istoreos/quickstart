<template>
 <Teleport to="body"><div v-if="open" class="storage-workbench storage-shade storage-global-shade" @click.self="$emit('close')">
  <aside ref="panel" class="storage-drawer" role="dialog" aria-modal="true" :aria-label="title" tabindex="-1" :inert="inactive">
   <header><h2>{{ title }}</h2><button :aria-label="'关闭'+title" @click="$emit('close')">×</button></header>
   <div class="storage-drawer-body"><slot /></div><footer><button @click="$emit('close')">关闭并返回</button></footer>
  </aside>
 </div></Teleport>
</template>
<script setup lang="ts">
import {nextTick,onMounted,onBeforeUnmount,ref,watch} from 'vue'
const props=defineProps<{open:boolean;title:string;inactive?:boolean}>(),emit=defineEmits<{close:[];modal:[open:boolean]}>(),panel=ref<HTMLElement>()
let previous:HTMLElement|undefined,overflow=''
watch(()=>props.open,async(open,old)=>{emit('modal',open);if(open){previous=document.activeElement as HTMLElement;overflow=document.body.style.overflow;document.body.style.overflow='hidden';await nextTick();panel.value?.focus()}else if(old){document.body.style.overflow=overflow;await nextTick();previous?.focus()}},{immediate:true})
function onKey(e:KeyboardEvent){if(!props.open||props.inactive||e.defaultPrevented)return;if(e.key==='Escape'){e.preventDefault();e.stopPropagation();emit('close')}else if(e.key==='Tab'){const items=Array.from(panel.value!.querySelectorAll<HTMLElement>('button:not(:disabled),a[href],input:not(:disabled),select:not(:disabled),textarea:not(:disabled),[tabindex="0"]')).filter(e=>e.getClientRects().length),first=items[0],last=items.at(-1);if(e.shiftKey&&(document.activeElement===first||document.activeElement===panel.value)){e.preventDefault();last?.focus()}else if(!e.shiftKey&&(document.activeElement===last||!panel.value?.contains(document.activeElement)||!first)){e.preventDefault();first?.focus()}}}
onMounted(()=>document.addEventListener('keydown',onKey))
onBeforeUnmount(()=>{document.removeEventListener('keydown',onKey);if(props.open){document.body.style.overflow=overflow;previous?.focus()}emit('modal',false)})
</script>
