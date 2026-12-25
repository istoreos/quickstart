<template>
  <main class="storage-workbench" :inert="modal">
    <nav class="storage-breadcrumb"><router-link :to="{path:'/storage',query:{tab:'raid'}}">{{ $gettext('硬盘与存储') }}</router-link><span>›</span><span>RAID</span></nav>
    <StorageRaidWorkspace @modal="modal=$event" />
  </main>
</template>
<script setup lang="ts">
import {ref} from 'vue'
import {useGettext} from '/@/plugins/i18n'
import StorageRaidWorkspace from '../../../storage/StorageRaidWorkspace.vue'
const {$gettext}=useGettext(),modal=ref(false)
</script>
<style src="../../storage/storage.css"></style>
