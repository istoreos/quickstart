<template>
    <div id="page">
        <h2 name="content">S.M.A.R.T.</h2>
        <div class="cbi-map-descr">
            <p>
                {{ $gettext("S.M.A.R.T.，全称为“Self-Monitoring Analysis and Reporting Technology”，即“自我监测、分析及报告技术”，") }}
            </p>
            <p>
                {{ $gettext("是一种自动的硬盘状态检测与预警系统和规范。通过在硬盘硬件内的检测指令对硬盘的硬件如磁头、盘片、马达、") }}
            </p>
            <p>
                {{ $gettext("电路的运行情况进行监控、记录并与厂商所设定的预设安全值进行比较，若监控情况将要或已超出预设安全值的安全范围，") }}
            </p>
            <p>
                {{ $gettext("就可以通过主机的监控硬件或软件向用户发出预警；检测不能修复文件内容，也不能替代备份。") }}
            </p>
        </div>
        <section><label>查看维护设备 <select v-model="selectedMaintenance"><option v-for="disk in storageDisks" :key="disk.id" :value="disk.id">{{ disk.name }} · {{ disk.currentPath }}</option></select></label><StorageMaintenance v-if="maintenanceResource" :key="maintenanceResource.id" :resource="maintenanceResource" :can-manage="!!storageQuery.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready')" :tools-ready="!!storageQuery.state.snapshot?.capabilities.some(c=>c.feature==='smart'&&c.state==='ready')" /></section>
        <p v-if="!canConfigure">配置操作不可用：需要管理权限及 SMART 温度监测服务。设备历史仍可在上方查看。</p>
        <fieldset :disabled="!canConfigure" :inert="!canConfigure" :style="{opacity:canConfigure?1:.5}" style="border:0;padding:0;min-width:0">
        <ul class="tabs">
            <router-link :to="item.to" custom v-slot="{ route, href, navigate, isActive, isExactActive }"
                v-for="item in menus" :key="item.to">
                <li :class="{
                    'active cbi-tab': isActive && isExactActive,
                }">
                    <a :href="href" @click="navigate">{{ item.name }}</a>
                </li>
            </router-link>
        </ul>
        <router-view v-slot="{ Component, route }" name="default" v-if="ok">
            <Suspense>
                <template #default>
                    <component :is="Component" :key="route.path" :config="config" :saveData="saveData" />
                </template>
            </Suspense>
        </router-view>
        </fieldset>
    </div>
</template>
<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import {useRoute} from 'vue-router'
import {useStorageQuery} from '../../storage/useStorageQuery'
import StorageMaintenance from '../../storage/StorageMaintenance.vue'
const storageQuery=useStorageQuery(), maintenanceRoute=useRoute(), selectedMaintenance=ref('')
const storageDisks=computed(()=>storageQuery.state.snapshot?.resources.filter(r=>r.kind==='disk')||[])
const canConfigure=computed(()=>!!storageQuery.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready')&&!!storageQuery.state.snapshot?.capabilities.some(c=>c.feature==='smart-monitor'&&c.state==='ready'))
const maintenanceResource=computed(()=>storageDisks.value.find(r=>r.id===selectedMaintenance.value))
watch(storageDisks,disks=>{if(!selectedMaintenance.value)selectedMaintenance.value=disks.find(r=>r.currentPath===maintenanceRoute.query.device)?.id||disks[0]?.id||''},{immediate:true})
import { useGettext,formatNumber } from '/@/plugins/i18n'
const { $gettext,$ngettext } = useGettext()

import Toast from '/@/components/toast';
import request from '/@/request';
const menus = [
    {
        to: "/smart",
        name: $gettext("常规设置"),
    },
    {
        to: "/smart/task",
        name: $gettext("计划任务"),
    },
    {
        to: "/smart/log",
        name: $gettext("查看日志"),
    },
]
const ok = ref(false);
const config = reactive<PropsSmartConfig>({
    global: {
        enable: false,
        powermode: "never",
        tmpDiff: 5,
        tmpMax: 50
    },
    devices: [],
    tasks: []
})
const setConfig = (data: ResponseSmartConfig) => {
    const { global, devices, tasks } = data
    if (global) {
        config.global.enable = global.enable || false
        config.global.powermode = global.powermode || "standby"
        config.global.tmpDiff = global.tmpDiff ?? 5
        config.global.tmpMax = global.tmpMax ?? 50
    }
    config.devices = devices || []
    config.tasks = tasks || []
}
const getData = async () => {
    try {
        const res = await request.Smart.Config.GET()
        if (!res.data || res.data.error || !res.data.result?.global) throw new Error(res.data?.error || "SMART配置响应为空")
        setConfig(res.data.result)
    } catch (error) {
        Toast.Error(`${error}`)
    } finally {
        ok.value = true
    }
}
getData();
const saveData = async (data: RequestSmartConfig) => {
    const load = Toast.Loading($gettext("保存中..."))
    try {
        const res = await request.Smart.Config.POST(data)
        if (!res.data || !res.data.result?.global || (res.data.success!==undefined && res.data.success!==0)) throw new Error(res.data?.error || "SMART保存未确认成功")
        if (res.data) {
            const { success, error, result } = res.data
            if (error) {
                throw error
            }
            if ((success || 0) == 0) {
                Toast.Success($gettext("保存成功"))
                if (result) {
                    setConfig(result)
                }
            }

        }
    } catch (error) {
        Toast.Error(`${error}`)
        throw error
    } finally {
        load.Close()
    }
}
</script>
<style lang="scss" scoped>
#page {
    .cbi-map-descr {
        margin-bottom: 1rem;
    }

    :deep(.cbi-section) {
        padding: 1rem;
    }

    :deep(span.cbi-page-actions.control-group) {
        width: 100%;
        display: block;
    }
}
</style>