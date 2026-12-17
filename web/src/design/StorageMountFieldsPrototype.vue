<!-- DESIGN ONLY: shared, deliberately short mount settings. -->
<template>
 <div class="mount-fields">
  <label>挂载点<input :value="modelValue" @input="$emit('update:modelValue',($event.target as HTMLInputElement).value.trim())" aria-label="挂载点" /></label>
  <p><button type="button" :disabled="!recommended" @click="$emit('update:modelValue',recommended)">使用推荐目录</button> <span>{{recommended}}</span></p>
  <small>目录位于 /mnt 下。EXT4 挂载后按 UUID 保存开机挂载配置。</small>
  <p v-if="issue" role="status">{{issue}}</p>
 </div>
</template>
<script setup lang="ts">
defineProps<{modelValue:string;recommended:string;issue?:string}>()
defineEmits<{'update:modelValue':[path:string]}>()
</script>
<style scoped>
.mount-fields{font-size:12px;line-height:1.6}.mount-fields label{display:grid;gap:6px;margin-top:14px}.mount-fields input{box-sizing:border-box;width:100%;padding:9px;border:1px solid var(--sw-line,var(--c-line,#dce2ea));border-radius:5px;background:var(--sw-panel,var(--c-panel,#fff));color:inherit;font:inherit}.mount-fields p{margin:5px 0;overflow-wrap:anywhere}.mount-fields button{border:0;background:none;color:var(--sw-accent,var(--c-accent,#625be8));padding:4px 0;font:inherit;cursor:pointer}.mount-fields small,.mount-fields span{color:var(--sw-muted,var(--c-muted,#64748b))}@media(max-width:600px){.mount-fields button{min-height:44px}}
</style>
