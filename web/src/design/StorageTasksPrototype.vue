<!-- DESIGN ONLY: bounded memory task list, existing task facts retained. -->
<template><section data-storage-tasks><header class="sw-section-title"><div><h2>任务记录</h2><p>查看执行阶段、结果和下一步，日志按需展开。</p></div></header><div class="sc-task-filter"><label>状态<select v-model="filter" aria-label="任务状态"><option value="all">全部</option><option value="active">进行中</option><option value="attention">失败 / 待核对</option><option value="done">已完成</option></select></label><label>查找对象或操作<input v-model="search" type="search" aria-label="查找对象或操作" placeholder="名称、目录或操作"></label></div><p v-if="care.queryInterrupted" class="sw-note warning">任务查询中断，保留上次记录；不判定执行失败。</p><p v-if="!shown.length" class="sw-note">{{all.length?'没有符合条件的任务。':'还没有执行任务。'}}</p><article v-for="task in shown.slice(0,limit)" :key="task.id" class="sw-job"><span>{{task.state}}</span><div><strong>{{task.title}} · {{task.target}}</strong><p>{{task.started}}</p></div><button @click="$emit('open',String(task.id))">查看任务详情</button></article><button v-if="shown.length>limit" @click="limit+=10">显示更早任务</button></section></template>
<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {care,jobAsTask} from './storageCarePrototype'
import {workbench} from './storageWorkbenchPrototype'
defineEmits<{open:[id:string]}>()
const filter=ref('all'),search=ref(''),limit=ref(10),all=computed(()=>[...care.tasks,...workbench.jobs.map(jobAsTask)].sort((a,b)=>Number(['执行中','等待'].includes(b.state))-Number(['执行中','等待'].includes(a.state))||b.id-a.id))
const shown=computed(()=>all.value.filter(t=>(filter.value==='all'||filter.value==='active'&&['执行中','等待'].includes(t.state)||filter.value==='attention'&&['失败','部分完成','结果待核实','查询中断'].includes(t.state)||filter.value==='done'&&t.state==='完成')&&(!search.value||[t.title,t.target,t.next,...t.stages.map(s=>s.detail)].join(' ').toLowerCase().includes(search.value.toLowerCase()))))
watch([filter,search],()=>limit.value=10)
</script>
