<!-- DESIGN ONLY. User-selected legacy-first home; previous proposals remain available for review. -->
<template><StorageHomeIdentityPrototype v-if="['compact','baseline'].includes(String(route.query['home-storage']))"/><StorageLegacyHomePrototype v-else/></template>
<script setup lang="ts">
import {useRoute} from 'vue-router'
import StorageLegacyHomePrototype from './StorageLegacyHomePrototype.vue'
import StorageHomeIdentityPrototype from './StorageHomeIdentityPrototype.vue'
const route=useRoute()
</script>
