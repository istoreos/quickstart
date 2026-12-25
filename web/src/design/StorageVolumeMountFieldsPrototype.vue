<!-- DESIGN ONLY. Mount policy is independent of filesystem formatting and app use. -->
<template>
 <section class="spr-mount-fields" aria-label="挂载设置">
  <fieldset><legend>挂载位置</legend><label><input type="radio" :name="group" :checked="mode==='auto'" @change="$emit('update:mode','auto')">自动生成 <small>推荐</small></label><label><input type="radio" :name="group" :checked="mode==='manual'" @change="$emit('update:mode','manual')">手动设置</label></fieldset>
  <label v-if="mode==='manual'" class="spr-field">挂载目录<input :value="path" aria-label="挂载目录" placeholder="/mnt/my-data" :aria-invalid="!!issue" @input="$emit('update:path',($event.target as HTMLInputElement).value)"></label>
  <p v-else class="spr-path-preview">预计目录 <code>{{recommended||'等待核对可用目录'}}</code></p>
  <label class="spr-boot-choice"><input type="checkbox" :checked="boot" @change="$emit('update:boot',($event.target as HTMLInputElement).checked)">开机自动挂载</label>
  <p v-if="issue" class="spr-warning" role="alert">{{issue}}</p>
  <p class="spr-context spr-demo-directory">目录为设计示例；实际接入后由后端核对身份、目录和冲突。</p>
 </section>
</template>
<script setup lang="ts">
defineProps<{mode:'auto'|'manual';path:string;recommended:string;boot:boolean;issue?:string;group:string}>()
defineEmits<{'update:mode':[value:'auto'|'manual'];'update:path':[value:string];'update:boot':[value:boolean]}>()
</script>
