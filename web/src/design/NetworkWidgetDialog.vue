<template><ProductionDialog :title="title" :medium="medium" :wide="wide" @close="$emit('close')"><slot/></ProductionDialog></template>
<script setup lang="ts">
import ProductionDialog from '../home/NetworkWidgetDialog.vue'
defineProps<{title:string;medium?:boolean;wide?:boolean}>()
defineEmits<{(event:'close'):void}>()
</script>
