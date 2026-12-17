<!-- DESIGN ONLY: explicit handoff, never opens a router or installs software. -->
<template><StorageBusinessToolsPrototype v-if="kind==='host'" ref="hostSettings" kind="host" owner-settings :preferred="target.split(':').slice(1).join(':')" @task="$emit('task',$event)" @destination="$emit('destination',$event)" @navigate="$emit('navigate',$event)" /><section v-else class="sb-review" data-storage-destination><span class="sb-tag">{{labels[kind]||'所属模块'}}</span><h3>{{part?.name||'当前存储'}}</h3><p>从这里交给{{labels[kind]||'所属模块'}}处理，返回后重新核对当前状态。</p><dl class="sb-facts"><dt>当前对象</dt><dd>{{part?.id||target.split(':').slice(1).join(':')||'全局设置'}}</dd><dt>当前目录</dt><dd>{{part?.mount||part?.mountConfig?.path||'尚未挂载'}}</dd><dt>目标入口</dt><dd>{{destinations[kind]||'/services/lighthost'}}</dd></dl><p v-if="kind==='mounts'" class="sb-warning">{{part?.mountConfigState==='conflict'?'当前配置冲突；先在系统挂载设置核对重复来源及目录。':part?.mountConfigState==='unknown'?'开机配置尚未取得，不能据此覆盖。':'开机策略在原系统挂载设置中管理。本次卸载不会停用已有开机配置。'}}</p><p v-if="kind==='install'" class="sb-muted">安装文件管理 / 共享组件不会格式化硬盘，也不会自动建立共享。</p><p v-if="kind==='install-runtime'" class="sb-muted">配套运行时由 iStore / LightHost 安装模块准备；保留已选目录，返回后重新检查，不因打开安装入口就视为已安装。</p><p class="sb-muted">此页展示设计交接和返回关系，未打开真实服务、安装软件或修改挂载配置。</p><button @click="message='已返回设计交接；当前配置未被更改。请重新读取后再判断操作资格。'">返回后重新检查（演示）</button><p v-if="message" role="status">{{message}}</p></section></template>
<script setup lang="ts">
import {computed,ref} from 'vue'
import StorageBusinessToolsPrototype from './StorageBusinessToolsPrototype.vue'
import {findPart} from './storageWorkbenchPrototype'
const hostSettings=ref<{back:()=>boolean}>()
defineEmits<{task:[id:string];destination:[target:string];navigate:[tab:string]}>()
defineExpose({back:()=>hostSettings.value?.back()||false})
const props=defineProps<{target:string}>(),kind=computed(()=>props.target.split(':')[0]),part=computed(()=>findPart(props.target.split(':').slice(1).join(':'))?.part),message=ref('')
const labels:Record<string,string>={mounts:'系统挂载设置',sharing:'文件共享设置',install:'iStore 组件安装','install-runtime':'LightHost 配套运行时安装',host:'LightHost 管理'},destinations:Record<string,string>={mounts:'/cgi-bin/luci/admin/system/mounts',sharing:'/cgi-bin/luci/admin/services/samba4',install:'/cgi-bin/luci/admin/istore/store','install-runtime':'/cgi-bin/luci/admin/istore/store'}
</script>
<style src="./storageBusinessReviewPrototype.css"></style>
