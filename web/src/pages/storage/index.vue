<template>
  <main class="storage-workbench" data-storage-workbench>
    <div :inert="dialogOpen || raidModal || auxModal || !!editorDisk">
      <nav class="storage-breadcrumb"><router-link to="/">{{ $gettext('首页') }}</router-link><span>›</span><span>{{ $gettext('硬盘与存储') }}</span></nav>
      <header class="storage-heading storage-page-heading"><div><span class="storage-eyebrow">QUICKSTART / STORAGE</span><h1>{{ $gettext('硬盘与存储') }}</h1><p class="storage-muted">{{ $gettext("看清每块硬盘上的空间，保留现有文件，再按需创建分区、存储池或阵列。") }}</p></div></header>
      <div class="storage-workspace-surface"><div class="storage-workspace-bar"><p v-if="advancedView" class="storage-advanced-back"><button @click="goAdvanced('')">{{ $gettext("‹ 返回硬盘与存储") }}</button></p><nav v-else class="storage-tabs" :aria-label="$gettext('存储工作区')"><button v-for="item in tabs" :key="item.id" :aria-label="$gettext(item.full)" :aria-current="tab===item.id?'page':undefined" :class="{active:tab===item.id}" @click="changeTab(item.id)"><span class="storage-tab-full">{{ $gettext(item.full) }}</span><span class="storage-tab-short">{{ $gettext(item.short) }}</span></button></nav>
       <div class="storage-bar-tools"><StorageAttention ref="attention" summary :resources="resources" :can-manage="canManage" @modal="auxModal=$event" /><details ref="moreMenu" class="storage-page-more" @keydown.esc.stop.prevent="closeMore"><summary aria-label="更多存储管理">{{ $gettext("更多") }} <span aria-hidden="true">⌄</span></summary><div class="storage-more-menu"><small class="storage-updated">{{ snapshot?'更新于 '+localTime(snapshot.sampledAt):'正在读取存储信息…' }}</small><button @click="openAlerts">{{ $gettext("存储提醒") }}</button><button @click="goAdvanced('loops')">{{ $gettext("文件虚拟磁盘（Loop）") }}</button><button @click="openCapabilities">{{ $gettext("能力与诊断") }}</button><button @click="openDocker($event)">{{ $gettext("Docker 存储接入与迁移") }}</button><button @click="openSandbox($event)">系统沙箱</button><button @click="openHost($event)">{{ $gettext("LightHost 存储交接") }}</button><button @click="closeMore();openAllRecovery()">{{ $gettext("恢复点与备份（含离线记录）") }}</button><button data-storage-refresh :disabled="query.state.loading||query.state.refreshing" :aria-busy="query.state.loading||query.state.refreshing" @click="refreshWorkspace">{{ $gettext("刷新存储信息") }}</button></div></details></div>
      </div>
      <div v-if="!snapshot||query.state.readState!=='fresh'" class="storage-inventory-status"><p class="storage-status-message" role="status">{{ !snapshot&&query.state.loading?'正在读取存储信息…':query.state.error || $gettext('库存尚未核实，保留上次信息并暂停修改。') }}</p></div>
      <p v-if="planningError" class="storage-notice" role="alert">{{ planningError }}</p>
      <StoragePendingSubmission v-if="pendingKey&&!submissionInFlight" :key="pendingKey" :submission-key="pendingKey" @found="onSubmitted" @cancelled="clearPending" />
      <aside v-if="drafts.length&&!reviewOpen" class="storage-notice storage-plan-banner"><strong>{{ $gettext('待执行') }}：{{ drafts.length }}</strong><span>{{ $gettext(pendingKey?'上次提交结果待核实，请先查询原任务':'内存规划尚未写入磁盘') }}</span><button @click="openReview($event)">{{ $gettext('检查并应用') }}</button><button :disabled="!!pendingKey" @click="drafts=[]">{{ $gettext('撤销整份计划') }}</button></aside>
      <StorageLoopManager v-if="advancedView==='loops'" :resources="resources" :can-manage="canManage" @select="openResource" @task="showTask" @settled="query.refresh(true)" @modal="auxModal=$event"/><StorageInventory v-else-if="advancedView==='inventory'" :resources="resources" @select="openResource"/><section v-else-if="tab==='disks'">
        <header class="storage-section-title"><div><div class="storage-resource-heading"><h2>{{ $gettext("硬盘与分区") }}</h2><span class="storage-resource-count">{{snapshot?visibleDevices.length:'—'}} 个存储设备<template v-if="files.length"> · <button class="storage-file-count" @click="locateFiles">{{files.length}} {{ $gettext("处文件存储 ›") }}</button></template></span></div><p class="storage-muted">硬盘和 RAID 阵列在此规划分区；阵列成员管理在 <button class="storage-text-action" @click="changeTab('raid')">RAID 阵列 ›</button> <router-link to="/smart">{{ $gettext("硬盘健康（S.M.A.R.T.） ›") }}</router-link></p></div><div class="storage-legend"><span v-for="use in regionUses" :key="use.kind"><i :class="use.kind"></i>{{use.label}}</span></div></header>
        <div class="storage-device-filters"><label class="storage-loop-toggle"><input v-model="includeLoops" type="checkbox">{{ $gettext("包含 Loop 设备") }} <span>（{{internalDisks.length}}）</span></label><label class="storage-loop-toggle"><input v-model="includeRaidMembers" type="checkbox">包含 RAID 成员硬盘 <span>（{{memberDisks.length}}）</span></label></div>
        <p v-if="query.state.loading&&!snapshot">{{ $gettext("正在获取硬盘信息…") }}</p><p v-if="snapshot?.readState==='fresh'&&!physicalDisks.length" class="storage-empty">{{ $gettext("尚未发现非 Loop 硬盘。") }}</p>
        <StorageDiskList :disks="visibleDevices" :resources="resources" :member-owners="memberOwners" :selected-id="highlightedId" @select="openResource"/>
        <section v-if="includeLoops" class="storage-loop-inventory"><button v-for="disk in internalDisks.slice(0,loopLimit)" :key="disk.id" class="storage-loop-summary" :data-storage-region-id="disk.id" @click="openResource(disk,$event)"><span><strong>{{deviceName(disk).toUpperCase()}}</strong><small>{{disk.currentPath}}</small></span><span>{{regionLabel(disk,resources)}}</span><span>{{capacityLabel(disk.capacity.blockBytes)}} ›</span></button><div class="storage-row-heading"><small>{{ Math.min(loopLimit,internalDisks.length) }} / {{internalDisks.length}} {{ $gettext("个 Loop 块设备") }}</small><button v-if="internalDisks.length>loopLimit" @click="loopLimit+=10">{{ $gettext("显示更多 Loop") }}</button></div><p v-if="!internalDisks.length">{{ $gettext("没有发现 Loop 块设备。") }}</p></section>
      </section>
      <StoragePools v-else-if="tab==='pools'" :host-issue="hostOwnerIssue" :resources="resources" :sources="snapshot?.sources||[]" :selected-id="highlightedId" :files-ready="!!snapshot?.capabilities.some(c=>c.feature==='files-ui'&&c.state==='ready')" :can-manage="canManage" :blocked="!!pendingKey" @create="openPoolCreate" @operation="openVolumeOperation" @select="openResource" @recovery="openRecovery" @host="openHost" @docker="openDocker" @all-recovery="openAllRecovery" @source="openPoolSource" @panel="openPoolPanel" @disks="changeTab('disks')" />
      <StorageRaidWorkspace ref="workspaceRef" v-else-if="tab==='raid'" @modal="raidModal=$event" @settled="query.refresh(true)" />
      <StorageTaskRecords ref="workspaceRef" v-else :resources="resources" @settled="query.refresh(true)" :can-manage="canManage" />
      <details v-if="failedSources.length" class="storage-notice"><summary>{{ $gettext('部分来源尚未读取') }}</summary><p v-for="source in failedSources" :key="source.id">{{ source.id }}：{{ source.lastError }}</p></details></div>
    </div>
    <Teleport to="body">
    <div v-if="dialogOpen" :inert="raidModal||auxModal" class="storage-workbench storage-shade" :class="{'storage-volume-detail-shade':volumeDetailOverview||volumeRecoveryPage||volumeTechnicalPage}" @click.self="detailClose">
       <aside ref="dialog" class="storage-drawer" :class="{'storage-disk-flow':diskDetail,'storage-volume-detail-drawer':volumeDetailOverview,'storage-volume-recovery-drawer':volumeRecoveryPage,'storage-volume-technical-drawer':volumeTechnicalPage,'storage-pool-capacity-drawer':detailTab==='capacity'&&['vg','thin-pool'].includes(selected?.kind||''),'storage-pool-technical-drawer':detailTab==='technical'&&['vg','thin-pool'].includes(selected?.kind||'')}" role="dialog" aria-modal="true" aria-labelledby="storage-detail-title" tabindex="-1" data-storage-detail>
        <header :class="{'storage-overview-header':isResourceOverview&&selected?.kind!=='lv'&&!diskDetail}"><div><button v-if="volumeSubpage" class="storage-volume-header-back" aria-label="返回卷详情" @click="volumeSubpageBack">‹</button><button v-if="detailTab==='technical'&&['vg','thin-pool'].includes(selected?.kind||'')" class="storage-volume-header-back" :aria-label="poolTechnicalFromCapacity?'返回容量与空间':'返回存储池'" @click="poolTechnicalBack">‹</button><h2 id="storage-detail-title">{{detailHeading}}</h2></div><button :aria-label="$gettext('关闭存储详情')" @click="detailClose">×</button></header>
        <div ref="detailBody" class="storage-drawer-body"><template v-if="volumeOperation&&selected"><StorageVolumeOperation v-show="!reviewOpen" :resources="resources" :resource="selected" :action="volumeOperation" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" @stage="stageDraft" @cancel="volumeOperation==='create-system-volume'?closeResource():backToOverview()" /><StoragePlanReview v-if="reviewOpen" :drafts="drafts" :pending-key="pendingKey" :inventory-revision="reviewRevision" :inventory-ready="canManage" auto-check back-label="返回修改" @pending="onPending" @submission-settled="submissionInFlight=false" @rejected="onRejected" @remove="removeDraft" @task="showTask" @submitted="onSubmitted" @back="backToVolumeCreate" /></template><StorageVolumeResult v-else-if="volumeResult" :task-id="volumeResult.id" :summary="volumeResult.summary" :name="volumeResult.name" :volume-id="volumeResult.volumeId" :source-id="volumeResult.sourceId" :action="volumeResult.action" :resources="resources" :fresh="query.state.readState==='fresh'" :can-manage="canManage" :files-ready="!!snapshot?.capabilities.some(c=>c.feature==='files-ui'&&c.state==='ready')" @settled="volumeSettled" @select="selectVolumeResult" @operation="operateVolumeResult" @task="showTask" @close="closeResource" @disks="changeTab('disks')"/><StorageSandboxFlow v-else-if="sandboxOpen" ref="sandboxFlow" @released="closeResource" :resources="resources" :preferred="sandboxPreferred" :can-manage="canManage" :blocked="!!pendingKey" @task="showTask" @pools="closeResource();changeTab('pools')" /><StorageHostHandoff v-else-if="hostOpen" :preferred-resource-id="hostPreferred" :can-manage="canManage" :blocked="!!pendingKey" @prepare-management="prepareHostManagement" /><StorageDockerHandoff v-else-if="dockerOpen" ref="dockerFlow" :preferred-resource-id="dockerPreferred" /><StoragePlanReview v-else-if="reviewOpen" :drafts="drafts" :pending-key="pendingKey" :inventory-revision="reviewRevision" :inventory-ready="canManage" @pending="onPending" @submission-settled="submissionInFlight=false" @rejected="onRejected" @remove="removeDraft" @task="showTask" @submitted="onSubmitted" @back="closeResource" /><StorageFilePartition v-else-if="quickFileTarget&&quickFileDisk" :disk="quickFileDisk" :target="quickFileTarget" :resources="resources" :capabilities="snapshot?.capabilities||[]" :fresh="query.state.readState==='fresh'&&quickFileTarget.readState==='fresh'" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" :usage-revision="snapshot?.usageRevision" :refresh="()=>query.refresh(true)" @close="closeQuickFile" @heading="quickFileHeading=$event" @layout="quickFileLayout" @files="openQuickFilePath" @task="showTask" /><StorageGPTRepair v-else-if="detailTab==='gpt-repair'&&selected?.kind==='disk'" :disk="selected" :resources="resources" :blocked="!!pendingKey" :refresh="()=>query.refresh(true)" @back="backToOverview" @continue="continueAfterGPTRepair" @task="showTask" /><template v-else-if="selected">
         <p v-if="selected.readState!=='fresh'" class="storage-notice">{{selectedMissing?'此资源已离线或身份发生变化，保留上次详情，不能继续修改。':'此对象的部分来源尚未核实，保留上次信息并暂停修改。'}}</p>
         <div v-if="detailTab!=='overview'&&detailTab!=='gpt-repair'&&!volumeSubpage&&!(['capacity','technical'].includes(detailTab)&&['vg','thin-pool'].includes(selected.kind))" class="storage-detail-back"><button class="storage-text-action" @click="backToOverview">{{ $gettext("‹ 返回概况") }}</button><h3 v-if="!(selected.kind==='lv'&&detailTab==='technical')">{{detailPanelTitle}}</h3></div>
         <StorageDiskOverview v-if="detailTab==='overview'&&['disk','md'].includes(selected.kind)" ref="diskOverview" :resource="selected" :resources="resources" :fresh="query.state.readState==='fresh'&&selected.readState==='fresh'" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" @action="overviewAction" /><StorageVolumeDetails v-else-if="detailTab==='overview'&&selected.kind==='lv'" :resource="selected" :resources="resources" :title="title(selected)" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" :files-ready="!!snapshot?.capabilities.some(c=>c.feature==='files-ui'&&c.state==='ready')" :host-issue="hostOwnerIssue" @action="overviewAction" /><StorageResourceOverview v-else-if="detailTab==='overview'" ref="resourceOverview" :footer-primary="!diskDetail" :host-issue="hostOwnerIssue" :resource="selected" :resources="resources" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" :fresh="query.state.readState==='fresh'&&selected.readState==='fresh'" :files-ready="!!snapshot?.capabilities.some(c=>c.feature==='files-ui'&&c.state==='ready')" :sharing-ready="!!snapshot?.capabilities.some(c=>c.feature==='sharing-ui'&&c.state==='ready')" @action="overviewAction" @select="selectRelated" />
         <StoragePurposePlanner v-else-if="detailTab==='purpose'" :key="selected.id" :resource="selected" :filesystem="filesystemFor(selected)" :fresh="canManage&&selected.readState==='fresh'&&!selectedMissing" :blocked="!!pendingKey" :capabilities="snapshot?.capabilities||[]" @stage="stageDraft($event,selected!.name,selected!.currentPath)" @close="backToOverview" />
         <StorageMountFlow v-else-if="detailTab==='file-operation'" :key="selected.id+fileOperation" :resource="filesystemBlock(selected,resources)" :filesystem="filesystemFor(selected)" :operation="fileOperation==='unmount'?'unmount':'mount'" :can-manage="canManage&&!selectedMissing" :fresh="query.state.readState==='fresh'&&selected.readState==='fresh'" :blocked="!!pendingKey" @cancel="backToOverview" @task="showTask" @settled="query.refresh(true)" />
         <StorageVolumeRecoveryOverview v-else-if="detailTab==='recovery'&&selected.kind==='lv'" :resource="selected" :resources="resources" :title="title(selected)" @manage="detailTab='recovery-manage'" />
         <StorageRecovery v-else-if="detailTab==='recovery'||detailTab==='recovery-manage'" :key="'recovery'+selected.id" :resource="selected" :resources="resources" :volume-mode="selected.kind==='lv'" :volume-title="title(selected)" :can-manage="canManage&&!selectedMissing" @modal="raidModal=$event" @settled="query.refresh(true)" />
         <StoragePoolCapacityOverview v-else-if="detailTab==='capacity'&&['vg','thin-pool'].includes(selected.kind)" :resource="selected" :resources="resources" :can-manage="canManage&&!selectedMissing" :blocked="!!pendingKey" @create="openVolumeOperation(selected!,'create-system-volume',$event)" @technical="poolTechnicalFromCapacity=true;detailTab='technical'" />
         <template v-else-if="detailTab==='maintenance'"><p v-if="selected.details?.blockType==='loop'" class="storage-muted">{{ $gettext("文件虚拟磁盘不提供物理 S.M.A.R.T. 自检；请检查来源硬盘。") }}</p><StorageMaintenance v-if="['disk','md'].includes(selected.kind)&&selected.details?.blockType!=='loop'" :key="'maintenance'+selected.id" :resource="selected" :can-manage="canManage&&!selectedMissing" :tools-ready="!!snapshot?.capabilities.some(c=>c.feature===(selected?.kind==='md'?'raid':'smart')&&c.state==='ready')" /><section v-if="selected.kind==='lv'&&selected.owner==='system'" class="storage-volume-maintenance"><h3>维护卷</h3><div v-for="op in volumeMaintenance(selected)" :key="op"><button :disabled="!!operationIssue(selected,op,canManage&&!selectedMissing,!!pendingKey)" :class="{'storage-danger':op==='delete-system-volume'}" @click="volumeOperation=op">{{layoutLabels[op]}}</button><p v-if="operationIssue(selected,op,canManage&&!selectedMissing,!!pendingKey)" class="storage-muted">{{operationIssue(selected,op,canManage&&!selectedMissing,!!pendingKey)}}</p></div><a v-if="selected.details?.configuredMount||filesystemFor(selected)?.details?.configuredMount" href="/cgi-bin/luci/admin/system/mounts" target="_blank" rel="noopener">系统挂载设置 ›</a></section><StorageAttention :key="'attention'+selected.id" :resource="selected" :resources="resources" :can-manage="canManage&&!selectedMissing" /><router-link v-if="selected.kind==='disk'&&selected.details?.blockType!=='loop'&&!selectedMissing" :to="{path:'/smart',query:{device:selected.currentPath}}">{{ $gettext("S.M.A.R.T. 健康、计划与结果 ›") }}</router-link></template>
         <template v-else-if="detailTab==='handoff'&&selected.details?.systemVolumePurpose==='generic'"><h3>使用此卷</h3><p>挂载后即可保存文件，不需要先选择应用用途。</p><p v-if="!filesystemFor(selected)?.mounts.length" class="storage-muted">先完成文件系统和挂载，再核对后续使用方。</p><p v-if="volumeConsumer(selected,resources).includes('Docker')" class="storage-muted">Docker 已引用此文件系统；实际目录与运行就绪由 Docker 核实。</p><button :disabled="!!genericDockerIssue(selected)" @click="openDocker($event,volumeConsumer(selected,resources).includes('Docker')?'':filesystemFor(selected)?.id||'')">{{volumeConsumer(selected,resources).includes('Docker')?'查看 Docker 存储':'迁移 Docker'}}</button><p class="storage-muted">{{genericDockerIssue(selected)||'迁移需独立核对停机、复制、校验与切换；原目录保留。'}}</p><template v-if="selected.details?.systemVolumeState==='unformatted'"><button @click="openSandbox($event,selected.id)">系统沙箱 · 设置 ›</button><p class="storage-muted">由沙箱模块核对启动来源与现有系统，不通过普通文件挂载创建根沙箱。</p></template></template><template v-else-if="detailTab==='handoff'"><span class="storage-status">{{volumeState(selected)}}</span><h3>{{volumePurpose(selected)}}{{ $gettext("接入") }}</h3><p>{{ $gettext("先核对当前应用存储，再由对应应用执行迁移和切换。") }}</p><ol><li>{{ $gettext("核对目标卷、文件系统和挂载状态。") }}</li><li>{{ $gettext("确认原位置、要保留的数据和必要的停机。") }}</li><li>{{ $gettext("由所属应用完成迁移，并验证实际运行与挂载就绪。") }}</li></ol><button v-if="selected.details?.systemVolumePurpose==='docker'" @click="openDocker($event,filesystemFor(selected)?.id||selected.id)">{{ $gettext("查看 Docker 存储接入与迁移") }}</button><button v-else-if="selected.details?.systemVolumePurpose==='lighthost-management'" @click="openHost($event,filesystemFor(selected)?.id||selected.id)">{{ $gettext("查看 LightHost 存储交接") }}</button><a v-else href="/cgi-bin/luci/admin/services/lighthost">{{ $gettext("进入 LightHost 管理") }}</a><p class="storage-muted">{{ $gettext("创建或扩容不会自动切换应用；未核实就绪时保留待核实状态。") }}</p></template>
         <template v-else-if="detailTab==='grow-help'"><h3>{{ $gettext("扩容暂不可用") }}</h3><p class="storage-notice">{{operationIssue(selected,growAction(selected),canManage&&!selectedMissing,!!pendingKey)}}</p><p>{{ $gettext("先核对文件系统、挂载状态及原任务。不能跳过 EXT4 检查；扩大卷不会增加池的物理空间。") }}</p><button @click="detailTab='technical'">{{ $gettext("查看技术资料") }}</button></template>
         <StorageVolumeTechnical v-else-if="detailTab==='technical'&&selected.kind==='lv'" :resource="selected" :resources="resources" :title="title(selected)" />
         <StoragePoolTechnical v-else-if="detailTab==='technical'&&['vg','thin-pool'].includes(selected.kind)" :resource="selected" :resources="resources" />
         <template v-else>
           <StoragePoolDetails v-if="['vg','thin-pool','lv'].includes(selected.kind)" :resource="selected" :resources="resources" :filesystem="filesystemFor(selected)" @select="choose" @new-storage="changeTab('disks')" />
           <dl><dt>{{ $gettext("稳定身份") }}</dt><dd>{{ selected.identity.wwn||selected.identity.serial||selected.identity.key||'未知' }}</dd><dt>UUID</dt><dd>{{ selected.identity.uuid||filesystemFor(selected)?.identity.uuid||'未知' }}</dd><dt>{{ $gettext("文件系统容量") }}</dt><dd>{{ capacityLabel(filesystemFor(selected)?.capacity.filesystemBytes) }}</dd><dt>{{ $gettext("实际范围") }}</dt><dd>{{ selected.extent?selected.extent.startSector+' + '+selected.extent.lengthSectors+' × '+selected.extent.logicalSectorBytes+' bytes':'逻辑容量或实际范围尚未核实' }}</dd></dl>
           <h3>{{ $gettext("来源与使用者") }}</h3><button v-for="parent in parents(selected)" :key="parent.id" @click="choose(parent)">{{ parent.name }} · {{ kindLabel(parent.kind) }}</button><p v-for="consumer in selected.consumers" :key="consumer.id">{{ consumer.purpose }}</p>
           <details><summary>{{ $gettext("原始操作资格") }}</summary><div v-for="op in selected.operations" :key="op.name"><strong>{{ op.name }}</strong><p v-for="reason in op.reasons" :key="reason.code">{{ reason.code }} · {{ reason.message }}</p></div></details>
         </template>
        </template></div><footer v-if="!volumeOperation&&!volumeResult&&!reviewOpen&&!quickFileTarget&&detailTab!=='gpt-repair'" :class="{'ssb-footer':sandboxOpen}"><button @click="detailBack">{{detailReturnLabel}}</button><a v-if="!diskDetail&&overviewPrimary?.href&&!overviewPrimary.issue" class="storage-primary-link" :href="overviewPrimary.href" target="_blank" rel="noopener">{{overviewPrimary.label}}</a><button v-else-if="!diskDetail&&overviewPrimary" class="storage-primary-link" :disabled="!!overviewPrimary.issue" :aria-describedby="overviewPrimary.issue?(selected?.kind==='disk'?'storage-disk-primary-reason':'storage-resource-primary-reason'):undefined" @click="overviewAction(overviewPrimary.name)">{{overviewPrimary.label}}</button><button v-if="sandboxOpen&&sandboxFlow?.actionLabel" class="primary" :disabled="sandboxFlow.actionDisabled" @click="sandboxFlow.submit()">{{sandboxFlow.actionLabel}}</button></footer>
      </aside>
    </div>
    </Teleport>
    <StorageDiskEditor v-if="editorDisk" :disk="editorDisk" :resources="editorResources" :snapshot="snapshot" :can-manage="canManage&&editorDisk.readState==='fresh'" :pending-key="pendingKey" :initial-part="editorInitialPart" :initial-intent="editorIntent" :return-label="editorReturnLabel" :rebuild="editorRebuildGPT" :refresh="refreshForEditor" @close="closeEditor" @task="editorTask" @mount="editorMount" @owner="editorOwner" />
    <StorageDrawer :open="capabilitiesOpen" title="能力与诊断" @close="capabilitiesOpen=false" @modal="auxModal=$event"><dl v-if="snapshot"><template v-for="cap in snapshot.capabilities" :key="cap.feature"><dt>{{ featureName(cap.feature) }}</dt><dd>{{ capabilityState(cap.state) }} · {{ cap.message }} {{ cap.nextAction }}</dd></template></dl><button @click="capabilitiesOpen=false;goAdvanced('inventory')">{{ $gettext("完整设备与结构") }}</button><button @click="exportDiagnostics">{{ $gettext("导出脱敏诊断资料") }}</button><p>{{ $gettext("能力可用仍需写入前核对来源与范围。未知、不支持、检测失败分别保留。") }}</p></StorageDrawer>
    <StorageDrawer :open="advancedView?false:allRecoveryOpen" title="所有恢复点与备份" :inactive="raidModal" @close="allRecoveryOpen=false" @modal="auxModal=$event"><StorageRecovery v-if="allRecoveryOpen" :resources="resources" :can-manage="canManage" @modal="raidModal=$event" @settled="query.refresh(true)" /></StorageDrawer>
  </main>
</template>
<script setup lang="ts">
import {computed,nextTick,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {useGettext} from '/@/plugins/i18n'
import {useStorageQuery} from '../../storage/useStorageQuery'
import {projectStorage} from '../../storage/projection'
import {deviceName,regionUses,regionLabel,filesystemBlock,compareDevicesSystemFirst} from '../../storage/diskLayout'
import StorageDiskList from '../../storage/StorageDiskList.vue'
import StorageDiskOverview from '../../storage/StorageDiskOverview.vue'
import StorageLoopManager from '../../storage/StorageLoopManager.vue'
import StorageInventory from '../../storage/StorageInventory.vue'
import {dailyTitle} from '../../storage/daily'
import StoragePools from '../../storage/StoragePools.vue'
import StorageDrawer from '../../storage/StorageDrawer.vue'
import {localTime} from '../../storage/presentation'
import StorageMaintenance from '../../storage/StorageMaintenance.vue'
import StorageAttention from '../../storage/StorageAttention.vue'
import StorageRecovery from '../../storage/StorageRecovery.vue'
import {refreshAttention,resourceAlias,exportDiagnostics} from '../../storage/attentionClient'
import StorageTaskRecords from '../../storage/StorageTaskRecords.vue'
import StorageRaidWorkspace from '../../storage/StorageRaidWorkspace.vue'
import StorageDiskEditor from '../../storage/StorageDiskEditor.vue'
import StorageGPTRepair from '../../storage/StorageGPTRepair.vue'
import StorageMountFlow from '../../storage/StorageMountFlow.vue'
import StoragePlanReview from '../../storage/StoragePlanReview.vue'
import type {LayoutDraft} from '../../storage/layoutClient'
import {layoutFamily,layoutLabels} from '../../storage/layoutClient'
import StorageVolumeOperation from '../../storage/StorageVolumeOperation.vue'
import {dockerTargetIssue} from '../../storage/dockerTarget'
import {volumeConsumer} from '../../storage/poolView'
import StorageVolumeResult from '../../storage/StorageVolumeResult.vue'
import type {VolumePlanSummary} from '../../storage/layoutClient'
import StorageResourceOverview from '../../storage/StorageResourceOverview.vue'
import StorageVolumeDetails from '../../storage/StorageVolumeDetails.vue'
import StorageVolumeRecoveryOverview from '../../storage/StorageVolumeRecoveryOverview.vue'
import StorageVolumeTechnical from '../../storage/StorageVolumeTechnical.vue'
import StoragePurposePlanner from '../../storage/StoragePurposePlanner.vue'
import {poolEntries,poolVolumes,volumeState,volumePurpose,growAction,operationIssue} from '../../storage/poolView'
import {descendsFrom} from '../../storage/presentation'
import StoragePoolDetails from '../../storage/StoragePoolDetails.vue'
import StoragePoolCapacityOverview from '../../storage/StoragePoolCapacityOverview.vue'
import StoragePoolTechnical from '../../storage/StoragePoolTechnical.vue'
import StorageHostHandoff from '../../storage/StorageHostHandoff.vue'
import StorageDockerHandoff from '../../storage/StorageDockerHandoff.vue'
import StorageSandboxFlow from '../../storage/StorageSandboxFlow.vue'
import StoragePendingSubmission from '../../storage/StoragePendingSubmission.vue'
import StorageFilePartition from '../../storage/StorageFilePartition.vue'
import {restoreStorageOrigin,type StorageCloseDisposition} from '../../storage/storageClose'
import {readPending,savePending,type Ext4DraftItem} from '../../storage/ext4Pending'
import {capacityLabel,kindLabel,storageReviewKey,type StorageResource} from '../../storage/types'
const {$gettext}=useGettext(), route=useRoute(), router=useRouter(), query=useStorageQuery()
const tabs=[{id:'disks',full:'硬盘与分区',short:'硬盘'},{id:'pools',full:'存储池与卷',short:'存储池'},{id:'raid',full:'RAID 阵列',short:'RAID'},{id:'jobs',full:'任务记录',short:'任务'}]
const advancedView=computed(()=>['loops','inventory'].includes(String(route.query.view))?String(route.query.view):'')
function goAdvanced(view:string){closeMore();closeResource();void router.push({query:{...route.query,view:view||undefined,resource:undefined,part:undefined}})}
function openCapabilities(){closeMore();capabilitiesOpen.value=true}
const title=(r:StorageResource)=>resourceAlias(r,resources.value)||dailyTitle(r,resources.value)
const tab=computed(()=>tabs.some(t=>t.id===route.query.tab)?String(route.query.tab):'disks')
const snapshot=computed(()=>query.state.snapshot), resources=computed(()=>snapshot.value?.resources||[])
const projection=computed(()=>projectStorage(snapshot.value)), disks=computed(()=>projection.value.drives), physicalDisks=computed(()=>projection.value.physicalDisks),memberOwners=computed(()=>projection.value.memberOwners),memberDisks=computed(()=>physicalDisks.value.filter(disk=>memberOwners.value.has(disk.id))),visibleDevices=computed(()=>[...projection.value.manageableDevices,...(includeRaidMembers.value?memberDisks.value:[])].sort(compareDevicesSystemFirst)), files=computed(()=>projection.value.files), arrays=computed(()=>projection.value.arrays)
const failedSources=computed(()=>{
 const current=snapshot.value
 if(!current)return []
 const lightHost=current.capabilities.find(c=>c.feature==='lighthost')
 const optionalOwnerInactive=['disabled','missing'].includes(lightHost?.state||'')&&!current.resources.some(r=>r.owner==='incus')
 return current.sources.filter(source=>source.readState!=='fresh'&&!(source.id==='incus'&&optionalOwnerInactive))
})
const canManage=computed(()=>query.state.readState==='fresh'&&!!snapshot.value?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready'))
const volumeResult=ref<{id:string;summary?:VolumePlanSummary;name:string;volumeId?:string;poolId?:string;sourceId?:string;action:string}>()
const volumeOperation=ref(''),fileOperation=ref('')
const quickFileTarget=ref<StorageResource>(),quickFileHeading=ref('格式化并挂载')
const includeLoops=ref(false),includeRaidMembers=ref(false),loopLimit=ref(10),moreMenu=ref<HTMLDetailsElement>(),attention=ref<{open:(view:'active'|'history'|'settings')=>void}>()
function closeMore(){if(moreMenu.value?.open){moreMenu.value.open=false;moreMenu.value.querySelector('summary')?.focus({preventScroll:true})}}
function outsideMore(event:MouseEvent){if(moreMenu.value&&!moreMenu.value.contains(event.target as Node))moreMenu.value.open=false}
function openAlerts(){closeMore();attention.value?.open('history')}
watch(includeLoops,()=>loopLimit.value=10)
const internalDisks=computed(()=>disks.value.filter(r=>r.details?.blockType==='loop'))
const capabilitiesOpen=ref(false),allRecoveryOpen=ref(false),auxModal=ref(false),detailTab=ref('overview'),workspaceRef=ref<{refreshAll?:()=>Promise<void>}>()
const poolTechnicalFromCapacity=ref(false)
function poolTechnicalBack(){if(poolTechnicalFromCapacity.value){detailTab.value='capacity';poolTechnicalFromCapacity.value=false}else backToOverview()}
async function locateFiles(){
 const file=files.value[0];if(!file)return
 await router.push({query:{...route.query,tab:'disks',view:undefined,resource:undefined,part:undefined}})
 const parent=resources.value.find(r=>file.parents.includes(r.id));if(!parent)return
 const loop=disks.value.find(d=>d.details?.blockType==='loop'&&(d.id===parent.id||parent.parents.includes(d.id)))
 if(loop){includeLoops.value=true;loopLimit.value=internalDisks.value.findIndex(d=>d.id===loop.id)+1}
 await nextTick();const target=document.querySelector<HTMLElement>('[data-storage-region-id="'+CSS.escape(loop?.id||parent.id)+'"]');target?.focus({preventScroll:true});target?.scrollIntoView({block:'nearest'})
}
const detailPanelTitle=computed(()=>({purpose:'设置存储用途','file-operation':'核对操作',recovery:'恢复点与备份','recovery-manage':'恢复点与备份',capacity:'容量与空间',maintenance:'维护与提醒',handoff:'应用接入条件','grow-help':'扩容处理方式',technical:'技术资料'} as Record<string,string>)[detailTab.value]||'概况')
function backToOverview(){if(hostOpen.value||dockerOpen.value||sandboxOpen.value){if(!handoffOrigin.value){closeResource();return}const origin=handoffOrigin.value;hostOpen.value=false;dockerOpen.value=false;sandboxOpen.value=false;handoffOrigin.value=undefined;choose(resources.value.find(r=>r.id===origin.id)||{...origin,readState:'stale'})}quickFileTarget.value=undefined;volumeOperation.value='';fileOperation.value='';poolTechnicalFromCapacity.value=false;detailTab.value='overview';void nextTick(()=>dialog.value?.focus())}
function volumeSubpageBack(){if(detailTab.value==='recovery-manage')detailTab.value='recovery';else backToOverview()}
function overviewAction(name:string,target?:StorageResource|Event){
	if(name==='refresh'){void query.refresh(true);return}
	if(name==='gpt-repair'){if(selected.value?.kind==='disk')detailTab.value='gpt-repair';return}
	if(name==='rebuild-gpt'){if(selected.value?.kind==='disk')openEditor(selected.value,undefined,true);return}
 const resource=selected.value;if(!resource)return
 if(name==='use-free'){if(target&&'kind' in target)openEditor(target,target.id);return}
 if(name==='quick-file'){quickFileHeading.value='格式化并挂载';quickFileTarget.value=resource;return}
 if(name==='sandbox'){openSandbox(undefined,resource.id);return}
 if(name==='host-reserved'){openHost(undefined,resource.id);return}
 if(name==='adjust-disk'){openEditor(resource);return}
 if(name==='release-owner-volume'){const consumer=volumeConsumer(resource,resources.value);if(consumer.includes('Docker'))openDocker(undefined,filesystemFor(resource)?.id||resource.id);else if(consumer.includes('LightHost'))openHost(undefined,filesystemFor(resource)?.id||resource.id);else if(consumer.includes('系统沙箱'))openSandbox(undefined,resource.id);else detailTab.value='handoff';return}
 if(name==='finish-delete-system-pool'){const candidate=resource.operations.some(op=>op.name===name&&op.allowed)?resource:resources.value.find(r=>r.kind==='vg'&&r.parents.includes(resource.id)&&r.operations.some(op=>op.name===name&&op.allowed));if(candidate)openVolumeOperation(candidate,name,target instanceof Event?target:undefined);return}
 if(name.includes('-system-')){volumeOperation.value=name;return}
 if(['adjust','purpose','format','delete','clear-filesystem','create-range','prepare','create-system-pool'].includes(name)){openEditor(resource,undefined,false,name==='format'||name==='delete'||name==='clear-filesystem'?name:undefined);return}
 if(['mount','unmount'].includes(name)){fileOperation.value=name;detailTab.value='file-operation';return}
 if(name==='pool'){
  const entries=poolEntries(resources.value).filter(e=>descendsFrom(resource.id,e.resource.id,resources.value)||descendsFrom(e.resource.id,resource.id,resources.value));closeResource();void router.push({query:{...route.query,tab:'pools',pool:entries.length===1?entries[0].resource.id:undefined,resource:undefined,part:undefined}});return
 }
 if(name==='raid'){goToRaid();return}
 detailTab.value=name
 void nextTick(()=>dialog.value?.focus())
}
function continueAfterGPTRepair(){
 const disk=selected.value
 if(!disk||disk.kind!=='disk'||disk.details?.gptHealth!=='healthy'){planningError.value='分区表读回尚未核实，请刷新硬盘信息并核对原任务。';backToOverview();return}
 const free=resources.value.filter(r=>r.kind==='unallocated-range'&&r.parents.includes(disk.id)&&r.readState==='fresh').sort((a,b)=>BigInt(a.capacity.blockBytes||'0')>BigInt(b.capacity.blockBytes||'0')?-1:1)[0]
 if(!free){planningError.value='修复完成，但未找到已核实的未分配空间；请核对实际布局。';backToOverview();return}
 openEditor(free,free.id)
}
function closeQuickFile(disposition:StorageCloseDisposition='restore-origin'){quickFileTarget.value=undefined;quickFileHeading.value='格式化并挂载';if(!restoreStorageOrigin(disposition)){closeResource();return}void nextTick(()=>dialog.value?.focus())}
async function quickFileLayout(id:string){quickFileTarget.value=undefined;await query.refresh(true);const resource=resources.value.find(r=>r.id===id||r.currentPath===id);if(resource)choose(resource)}
function openQuickFilePath(path:string){const mapped=path.startsWith('/mnt/')?'/'+path.slice(5):'/root'+path;window.open('/cgi-bin/luci/admin/services/linkease/file/?path='+encodeURIComponent(mapped),'_blank','noopener')}
async function refreshWorkspace(){closeMore();await Promise.all([query.refresh(true,true),workspaceRef.value?.refreshAll?.()])}
function openAllRecovery(){allRecoveryOpen.value=true}
function openRecovery(r:StorageResource,event?:Event){openResource(r,event);detailTab.value='recovery'}
function raidFor(r:StorageResource){return arrays.value.find(a=>a.parents.includes(r.id)||r.consumers.some(c=>c.purpose.includes(a.name)))}
function goToRaid(){closeResource();changeTab('raid')}
const hostOpen=ref(false),hostPreferred=ref(''),handoffOrigin=ref<StorageResource>()
const sandboxOpen=ref(false),sandboxPreferred=ref('')
const raidModal=ref(false),dockerOpen=ref(false),dockerPreferred=ref('')
const hostOwnerIssue=computed(()=>{const c=snapshot.value?.capabilities.find(c=>c.feature==='lighthost');return c?.state==='ready'?'':c?.message||'LightHost 能力尚未核实，资源归属保留。'})
const highlightedId=ref(''),selectedId=ref(''), dialog=ref<HTMLElement>(), detailBody=ref<HTMLElement>(), retainedSelection=ref<StorageResource>()
const diskOverview=ref<InstanceType<typeof StorageDiskOverview>>(),resourceOverview=ref<InstanceType<typeof StorageResourceOverview>>()
const detailFrames=ref<{resource:StorageResource;scroll:number;focus:HTMLElement|null}[]>([])
const diskDetail=computed(()=>!!selected.value&&['disk','md','partition','filesystem','unallocated-range'].includes(selected.value.kind)&&!hostOpen.value&&!dockerOpen.value&&!sandboxOpen.value&&!volumeOperation.value&&!reviewOpen.value)
const overviewPrimary=computed<{name:string;label:string;issue:string;href?:string}|undefined>(()=>!isResourceOverview.value?undefined:['disk','md'].includes(selected.value?.kind||'')?diskOverview.value?.primary:diskDetail.value?resourceOverview.value?.primary:undefined)
const liveSelection=computed(()=>resources.value.find(r=>r.id===selectedId.value)), selectedMissing=computed(()=>!!selectedId.value&&!liveSelection.value)
const selected=computed(()=>liveSelection.value||(selectedId.value&&retainedSelection.value?{...retainedSelection.value,readState:'stale' as const}:undefined))
const quickFileDisk=computed(()=>{const target=quickFileTarget.value;if(!target)return;return ['disk','md'].includes(target.kind)?target:resources.value.find(r=>['disk','md'].includes(r.kind)&&(target.parents.includes(r.id)||target.parents.some(id=>resources.value.find(p=>p.id===id)?.parents.includes(r.id))))})
const isResourceOverview=computed(()=>!!selected.value&&detailTab.value==='overview'&&!hostOpen.value&&!dockerOpen.value&&!sandboxOpen.value&&!volumeOperation.value)
const volumeDetailOverview=computed(()=>isResourceOverview.value&&selected.value?.kind==='lv'&&!volumeResult.value&&!reviewOpen.value&&!quickFileTarget.value)
const volumeRecoveryOverview=computed(()=>selected.value?.kind==='lv'&&detailTab.value==='recovery'&&!volumeResult.value&&!reviewOpen.value)
const volumeRecoveryPage=computed(()=>selected.value?.kind==='lv'&&['recovery','recovery-manage'].includes(detailTab.value)&&!volumeResult.value&&!reviewOpen.value)
const volumeTechnicalPage=computed(()=>selected.value?.kind==='lv'&&detailTab.value==='technical'&&!volumeResult.value&&!reviewOpen.value)
const volumeSubpage=computed(()=>selected.value?.kind==='lv'&&['recovery','recovery-manage','technical'].includes(detailTab.value))
const detailHeading=computed(()=>{
 if(quickFileTarget.value)return quickFileHeading.value
 if(volumeResult.value)return volumeResult.value.summary?.name||volumeResult.value.name||$gettext('卷操作')
 if(volumeOperation.value)return ['delete-system-pool','finish-delete-system-pool'].includes(volumeOperation.value)&&reviewOpen.value?'核对删除存储池':reviewOpen.value&&volumeOperation.value==='recover-system-pool'?'核对恢复归属登记':reviewOpen.value&&volumeOperation.value==='create-system-volume'?'核对创建卷':$gettext(layoutLabels[volumeOperation.value])
 if(hostOpen.value)return $gettext('LightHost 存储')
 if(dockerOpen.value)return $gettext('Docker 存储')
 if(sandboxOpen.value)return $gettext('系统沙箱')
 if(reviewOpen.value)return $gettext('检查并应用')
 if(detailTab.value==='gpt-repair')return '整理 GPT 分区表'
 if(!selected.value)return ''
 if(diskDetail.value&&detailTab.value==='overview'){
  if(selected.value.kind==='disk')return '硬盘操作'
  if(selected.value.kind==='md')return '阵列空间操作'
  if(selected.value.kind==='filesystem'&&['disk','md'].includes(filesystemBlock(selected.value,resources.value).kind))return '整盘文件系统'
  return '分区空间详情'
 }
 if(isResourceOverview.value&&selected.value.kind==='lv')return '存储卷详情'
 if(detailTab.value==='capacity'&&['vg','thin-pool'].includes(selected.value.kind))return '容量与空间'
 if(detailTab.value==='technical'&&['vg','thin-pool'].includes(selected.value.kind))return '存储池技术信息'
 if(detailTab.value==='technical'&&selected.value.kind==='lv')return '技术信息'
 if(['recovery','recovery-manage'].includes(detailTab.value)&&selected.value.kind==='lv')return '恢复点与备份'
 return isResourceOverview.value&&selected.value.kind!=='lv'?$gettext('分区与空间详情'):title(selected.value)
})
const detailReturnLabel=computed(()=>$gettext(detailTab.value==='recovery-manage'&&selected.value?.kind==='lv'?'返回恢复点概览':detailTab.value==='technical'&&['vg','thin-pool'].includes(selected.value?.kind||'')?poolTechnicalFromCapacity.value?'返回容量与空间':'返回存储池':detailTab.value==='capacity'&&['vg','thin-pool'].includes(selected.value?.kind||'')?'返回存储池':volumeRecoveryOverview.value?'返回卷详情':isResourceOverview.value?(detailFrames.value.at(-1)?.resource.kind==='disk'?'返回硬盘概览':selected.value?.kind==='lv'?'返回卷列表':diskDetail.value?'返回硬盘列表':'返回'):'返回'))
watch(liveSelection,value=>{if(value)retainedSelection.value=value})
const reviewRevision=computed(()=>storageReviewKey(snapshot.value))
watch(snapshot,(value,previous)=>{if(!value&&previous){closeResource();retainedSelection.value=undefined;allRecoveryOpen.value=false;capabilitiesOpen.value=false}})
const submissionInFlight=ref(false)
const restored=readPending(),pendingKey=ref(restored.key),reviewOpen=ref(false),drafts=ref<Ext4DraftItem[]>(restored.key?restored.drafts:restored.drafts.filter(d=>!isLayoutChange(d.operation))),dialogOpen=computed(()=>!!selected.value||reviewOpen.value||dockerOpen.value||hostOpen.value||sandboxOpen.value||!!volumeResult.value)
const planningError=ref(!restored.key&&restored.drafts.some(d=>isLayoutChange(d.operation))?'旧版布局草稿尚未写入，请通过新的硬盘调整流程重新规划。':'')
function isLayoutChange(op:LayoutDraft){return ['prepare-ext4-disk','format-ext4','create-ext4-in-range','delete-unused-partition','create-system-pool'].includes(op.kind)||op.kind==='prepare-purpose-layout'&&!op.keepExisting}
const editorId=ref(''),editorRetained=ref<StorageResource>(),editorInitialPart=ref(''),editorIntent=ref<'format'|'delete'|'clear-filesystem'>(),editorRebuildGPT=ref(false),retainedEditorResources=ref<StorageResource[]>([])
const editorReturnLabel='返回硬盘列表'
const liveEditorDisk=computed(()=>resources.value.find(r=>r.id===editorId.value)),editorDisk=computed(()=>liveEditorDisk.value||(editorId.value&&editorRetained.value?{...editorRetained.value,readState:'stale' as const}:undefined)),editorResources=computed(()=>liveEditorDisk.value?resources.value:retainedEditorResources.value)
function openEditor(resource:StorageResource,part?:string,rebuildGPT=false,intent?:'format'|'delete'|'clear-filesystem'){if(pendingKey.value||drafts.value.length){planningError.value='请先查询原任务或处理现有应用卷计划，再调整硬盘。';return}const block=resource.kind==='filesystem'?resources.value.find(r=>resource.parents.includes(r.id)):resource;const disk=block&&['disk','md'].includes(block.kind)?block:resources.value.find(r=>['disk','md'].includes(r.kind)&&block?.parents.includes(r.id));if(!disk||disk.kind==='disk'&&memberOwners.value.has(disk.id)){planningError.value='RAID 成员硬盘不能单独调整；请到阵列设备规划分区。';return}if(disk.kind==='disk'&&disk.partitionTable==='gpt'&&disk.details?.gptHealth&&disk.details.gptHealth!=='healthy'){openResource(disk);detailTab.value=disk.details.gptHealth==='repairable-relocation'?'gpt-repair':'overview';return}closeResource();editorRetained.value=disk;retainedEditorResources.value=resources.value;editorRebuildGPT.value=rebuildGPT;editorIntent.value=intent;editorInitialPart.value=rebuildGPT?'':part||(block?.id!==disk.id?block?.id:'')||'';editorId.value=disk.id}
async function refreshForEditor(){await query.refresh(true);await nextTick();if(query.state.readState!=='fresh'||!liveEditorDisk.value)throw new Error(query.state.error||'执行后的实际布局尚未核实，请查询原任务或稍后重试。')}
async function closeEditor(){editorId.value='';editorRetained.value=undefined;const pending=readPending();pendingKey.value=pending.key;if(route.query.adjust)await router.replace({query:{...route.query,adjust:undefined,resource:undefined,part:undefined}});await nextTick();document.querySelector<HTMLElement>('.storage-tabs [aria-current=page]')?.focus({preventScroll:true})}
async function editorTask(id:string){await closeEditor();showTask(id)}
async function editorMount(id:string){const r=resources.value.find(r=>r.id===id);if(!r)return;await closeEditor();openResource(r);fileOperation.value='mount';detailTab.value='file-operation'}
async function editorOwner(id:string){const r=resources.value.find(resource=>resource.id===id);if(!r)return;await closeEditor();openResource(r)}
let volumeDraftBeforeReview:Ext4DraftItem[]|null=null
function stageDraft(operation:LayoutDraft,name:string,path:string){if(isLayoutChange(operation)){const resource=resources.value.find(r=>r.id===operation.resourceId);if(resource)openEditor(resource);return}if(drafts.value.some(d=>d.path!==path&&(layoutFamily(d.operation.kind)!==layoutFamily(operation.kind)||layoutFamily(operation.kind)!=='ext4'))){planningError.value=$gettext('请先应用或撤销当前计划，再规划另一种布局或应用卷');return}planningError.value='';if(volumeOperation.value)volumeDraftBeforeReview=[...drafts.value];const index=drafts.value.findIndex(d=>d.path===path),item={operation,name,path};if(index>=0)drafts.value[index]=item;else drafts.value.push(item);if(volumeOperation.value){reviewOpen.value=true;void nextTick(()=>dialog.value?.focus());return}closeResource()}
function backToVolumeCreate(){if(!volumeOperation.value)return closeResource();reviewOpen.value=false;drafts.value=volumeDraftBeforeReview??[];volumeDraftBeforeReview=null;void nextTick(()=>dialog.value?.focus())}
function removeDraft(index:number){drafts.value.splice(index,1);if(volumeOperation.value&&!drafts.value.length){reviewOpen.value=false;void nextTick(()=>dialog.value?.focus())}if(pendingKey.value)savePending(pendingKey.value,drafts.value)}
function openReview(event?:Event){returnFocus=event?.currentTarget as HTMLElement|undefined;if(!dialogOpen.value){originalOverflow=document.body.style.overflow;document.body.style.overflow='hidden'}reviewOpen.value=true;selectedId.value='';void nextTick(()=>dialog.value?.focus())}
function showTask(id:string){closeResource();void router.push({query:{...route.query,tab:'jobs',view:undefined,task:id,resource:undefined,part:undefined}}).then(()=>nextTick(()=>document.getElementById('storage-tasks-title')?.focus()))}
function onPending(key:string){submissionInFlight.value=true;pendingKey.value=key;savePending(key,drafts.value)}
function onRejected(key:string){if(pendingKey.value===key){pendingKey.value='';savePending('',[])}}
function clearPending(){pendingKey.value='';savePending('',[]);closeResource()}
function poolResultSourceId(resource?:StorageResource){if(!resource)return undefined;if(resource.kind==='disk'||resource.kind==='partition')return resource.id;if(resource.kind==='vg')return resource.parents[0];return resources.value.find(r=>r.kind==='vg'&&resource.parents.includes(r.id))?.parents[0]}
function onSubmitted(id:string,summary?:VolumePlanSummary,action?:string){const kind=action||drafts.value[0]?.operation.kind||'',name=selected.value?title(selected.value):drafts.value[0]?.name||'存储卷',volumeId=summary?.id||selected.value?.details?.systemVolumeID,isVolume=!!volumeOperation.value;pendingKey.value='';savePending('',[]);drafts.value=[];volumeDraftBeforeReview=null;if(isVolume){volumeResult.value={id,summary,name,volumeId,action:kind,...(['recover-system-pool','delete-system-pool','finish-delete-system-pool'].includes(kind)?{poolId:selected.value?.id,sourceId:poolResultSourceId(selected.value)}:{})};reviewOpen.value=false;selectedId.value='';volumeOperation.value='';void query.refresh(true)}else{void query.refresh(true);showTask(id)}}
async function volumeSettled(){await refreshAttention();await query.refresh(true);const id=volumeResult.value?.summary?.id,found=id?resources.value.filter(r=>r.kind==='lv'&&r.details?.systemVolumeID===id):[];if(found.length===1)highlightedId.value=found[0].id}
function selectVolumeResult(resource:StorageResource){choose(resource);volumeResult.value=undefined}
function operateVolumeResult(resource:StorageResource,action:string,event:Event){openVolumeOperation(resource,action,event);volumeResult.value=undefined}

let returnFocus:HTMLElement|undefined, originalOverflow=''
const parents=(r:StorageResource)=>resources.value.filter(p=>r.parents.includes(p.id))
const filesystemFor=(r:StorageResource)=>r.kind==='filesystem'?r:resources.value.find(f=>f.kind==='filesystem'&&f.parents.includes(r.id))
const featureName=(key:string)=>$gettext(({authorization:'操作权限',partition:'分区管理',ext4:'EXT4 格式化',ext4grow:'EXT4 扩容','ext4-online-grow':'EXT4 在线扩容','thin-check':'thin 元数据检查','thin-size':'thin 元数据容量评估','thin-monitor':'thin 自动扩容监控',mount:'文件挂载',lvm:'LVM 工具','lvm-file-lock':'LV 扩容身份锁',thin:'thin-pool 内核',raid:'RAID 工具',smart:'SMART','smart-monitor':'SMART 温度监测服务',lighthost:'LightHost 接入','persistent-mount':'开机挂载配置','files-ui':'文件管理入口','sharing-ui':'文件共享入口','ext4-mount':'EXT4 内核挂载',sandbox:'沙箱系统工具'} as Record<string,string>)[key]||key)
const capabilityState=(key:string)=>$gettext(({ready:'可用',missing:'缺少组件',unsupported:'系统不支持',checking:'检测中',unknown:'尚未确认',error:'检测失败',failed:'检测失败',forbidden:'无操作权限'} as Record<string,string>)[key]||'尚未确认')
function changeTab(id:string){closeResource();void router.push({query:{...route.query,tab:id,view:undefined,resource:undefined,part:undefined}})}
function openPoolPanel(resource:StorageResource,view:string,event:Event){if(view==='pool-reset'){openVolumeOperation(resource,'delete-system-pool',event);return}openResource(resource,event);poolTechnicalFromCapacity.value=false;if(view==='sandbox'){openSandbox(event,resource.id);return}detailTab.value=view}
async function openPoolSource(resource:StorageResource,event:Event){
 const sources=resources.value.filter(r=>resource.parents.includes(r.id)&&['disk','partition'].includes(r.kind))
 if(sources.length!==1){openPoolPanel(resource,'technical',event);return}
 await router.push({query:{...route.query,tab:'disks',view:undefined,resource:undefined,part:undefined}});await nextTick();openResource(sources[0],event)
}
function genericDockerIssue(r:StorageResource){if(volumeConsumer(r,resources.value).includes('Docker'))return '';const fs=filesystemFor(r);return !canManage.value||pendingKey.value?'当前状态或操作权限尚未就绪。':!fs?'请先完成文件系统与挂载。':dockerTargetIssue(fs,resources.value)}
function volumeMaintenance(r:StorageResource){return [r.details?.systemVolumePurpose==='generic'?'unmount-system-volume':'',r.details?.systemVolumeState==='reformatting'?'finish-reformat-system-volume':'',growAction(r),r.details?.systemVolumePurpose==='generic'?'reformat-system-volume':'','delete-system-volume'].filter(Boolean)}
function openPoolCreate(resource:StorageResource,event:Event){openVolumeOperation(resource,'create-system-volume',event)}
function prepareHostManagement(){
 const pools=poolEntries(resources.value).filter(entry=>entry.group?.owner==='system'&&entry.group.details?.systemOwnershipState==='verified'&&entry.resource.operations.some(op=>op.name==='create-system-volume'&&op.allowed))
 if(pools.length===1){openVolumeOperation(pools[0].resource,'create-system-volume');return}
 changeTab('pools')
}
function openVolumeOperation(resource:StorageResource,action:string,event?:Event){openResource(resource,event);volumeOperation.value=action}
function choose(resource:StorageResource){highlightedId.value=resource.id;volumeOperation.value='';detailTab.value='overview';reviewOpen.value=false;retainedSelection.value=resource;selectedId.value=resource.id;void nextTick(()=>dialog.value?.focus())}
function openResource(resource:StorageResource,event?:Event){detailFrames.value=[];const trigger=event?.currentTarget as HTMLElement|undefined;returnFocus=trigger?.closest('details')?.querySelector<HTMLElement>('summary')||trigger||document.activeElement as HTMLElement;if(!dialogOpen.value){originalOverflow=document.body.style.overflow;document.body.style.overflow='hidden'}choose(resource)}
function selectRelated(resource:StorageResource){if(selected.value&&selected.value.id!==resource.id)detailFrames.value.push({resource:selected.value,scroll:detailBody.value?.scrollTop||0,focus:document.activeElement as HTMLElement});choose(resource);void nextTick(()=>{if(detailBody.value)detailBody.value.scrollTop=0})}
async function restoreDetailFrame(){const frame=detailFrames.value.pop();if(!frame)return;choose(resources.value.find(r=>r.id===frame.resource.id)||{...frame.resource,readState:'stale'});await nextTick();if(detailBody.value)detailBody.value.scrollTop=frame.scroll;if(frame.focus?.isConnected)frame.focus.focus({preventScroll:true});else if(frame.focus?.dataset.storageDiskPart)dialog.value?.querySelector<HTMLElement>('[data-storage-disk-part="'+CSS.escape(frame.focus.dataset.storageDiskPart)+'"]')?.focus({preventScroll:true})}
function handoffTrigger(event?:Event){const target=event?.currentTarget as HTMLElement|undefined;const trigger=target?.closest('details')?.querySelector<HTMLElement>('summary')||target;document.querySelectorAll<HTMLDetailsElement>('.storage-object-menu[open],.storage-page-more[open]').forEach(d=>d.open=false);return trigger}
const sandboxFlow=ref<InstanceType<typeof StorageSandboxFlow>>()
const dockerFlow=ref<InstanceType<typeof StorageDockerHandoff>>()
function openSandbox(event?:Event,id=''){handoffOrigin.value=selected.value;const trigger=handoffTrigger(event);if(!dialogOpen.value){returnFocus=trigger;originalOverflow=document.body.style.overflow;document.body.style.overflow='hidden'}closeMore();sandboxPreferred.value=id;selectedId.value='';reviewOpen.value=false;dockerOpen.value=false;hostOpen.value=false;sandboxOpen.value=true;void nextTick(()=>dialog.value?.focus())}
function openHost(event?:Event,id=''){handoffOrigin.value=selected.value;hostPreferred.value=id;const trigger=handoffTrigger(event);if(!dialogOpen.value){returnFocus=trigger;originalOverflow=document.body.style.overflow;document.body.style.overflow='hidden'}sandboxOpen.value=false;selectedId.value='';reviewOpen.value=false;dockerOpen.value=false;hostOpen.value=true;void nextTick(()=>dialog.value?.focus())}
function openDocker(event?:Event,id=''){handoffOrigin.value=selected.value;const trigger=handoffTrigger(event);if(!dialogOpen.value){returnFocus=trigger;originalOverflow=document.body.style.overflow;document.body.style.overflow='hidden'}sandboxOpen.value=false;hostOpen.value=false;dockerPreferred.value=id;selectedId.value='';reviewOpen.value=false;dockerOpen.value=true;void nextTick(()=>dialog.value?.focus())}
function detailClose(){if(dockerOpen.value&&dockerFlow.value?.back())return;closeResource()}
function detailBack(){if(dockerOpen.value&&dockerFlow.value?.back())return;if(sandboxOpen.value&&sandboxFlow.value?.back())return;if(detailTab.value==='recovery-manage'&&selected.value?.kind==='lv'){detailTab.value='recovery';return}if(detailTab.value==='technical'&&['vg','thin-pool'].includes(selected.value?.kind||'')){poolTechnicalBack();return}if(hostOpen.value||dockerOpen.value||sandboxOpen.value||detailTab.value!=='overview'||volumeOperation.value)backToOverview();else if(detailFrames.value.length)void restoreDetailFrame();else closeResource()}
function closeResource(){const pending=readPending();if(pending.key&&!pendingKey.value)pendingKey.value=pending.key;if(!dialogOpen.value&&!selectedId.value)return;if(volumeOperation.value&&reviewOpen.value&&!pending.key)drafts.value=volumeDraftBeforeReview??[];volumeDraftBeforeReview=null;quickFileTarget.value=undefined;quickFileHeading.value='格式化并挂载';volumeResult.value=undefined;volumeOperation.value='';handoffOrigin.value=undefined;hostOpen.value=false;dockerOpen.value=false;sandboxOpen.value=false;reviewOpen.value=false;poolTechnicalFromCapacity.value=false;selectedId.value='';retainedSelection.value=undefined;detailFrames.value=[];document.body.style.overflow=originalOverflow;void nextTick(()=>{if(returnFocus?.isConnected&&returnFocus.getClientRects().length)returnFocus.focus({preventScroll:true});else document.querySelector<HTMLElement>('.storage-tabs [aria-current=page]')?.focus({preventScroll:true})})}
function onKey(event:KeyboardEvent){if(event.defaultPrevented||!dialogOpen.value||raidModal.value||auxModal.value)return;if(event.key==='Escape'){event.preventDefault();detailBack()}else if(event.key==='Tab'){const items=Array.from(dialog.value?.querySelectorAll<HTMLElement>('button:not(:disabled),a[href],input:not(:disabled),select:not(:disabled),textarea:not(:disabled),summary,[tabindex="0"]')||[]).filter(e=>e.getClientRects().length);const first=items[0],last=items[items.length-1];if(event.shiftKey&&(document.activeElement===first||document.activeElement===dialog.value)){event.preventDefault();last?.focus()}else if(!event.shiftKey&&(document.activeElement===last||!dialog.value?.contains(document.activeElement))){event.preventDefault();first?.focus()}}}
watch(()=>[route.query.tab,route.query.task,route.query.view],(next,previous)=>{if(next.some((value,index)=>value!==previous[index])){closeResource();allRecoveryOpen.value=false;capabilitiesOpen.value=false}})
watch(()=>[route.query.disk,tab.value,visibleDevices.value.length],async()=>{const id=String(route.query.disk||'');if(!id||tab.value!=='disks'||route.query.resource||route.query.adjust)return;const disk=[...visibleDevices.value,...memberDisks.value].find(r=>r.id===id||r.currentPath===id||deviceName(r)===id);if(!disk)return;if(memberOwners.value.has(disk.id))includeRaidMembers.value=true;highlightedId.value=disk.id;await nextTick();const row=document.querySelector<HTMLElement>('[data-storage-device-path="'+CSS.escape(disk.currentPath)+'"] .storage-disk-heading');row?.focus({preventScroll:true});row?.scrollIntoView({block:'center'})},{immediate:true})
watch(()=>[route.query.resource,route.query.part,route.query.adjust,resources.value.length],()=>{const id=String(route.query.resource||route.query.part||'');if(id&&!selectedId.value&&!editorId.value&&!reviewOpen.value&&!pendingKey.value){const r=resources.value.find(r=>r.id===id||r.currentPath===id);if(r){if(route.query.adjust==='1')openEditor(r,String(route.query.part||''));else openResource(r)}}},{immediate:true})
watch(dialogOpen,(value,old)=>{if(!value&&old){document.body.style.overflow=originalOverflow;selectedId.value='';void nextTick(()=>{if(returnFocus?.isConnected&&returnFocus.getClientRects().length)returnFocus.focus({preventScroll:true});else document.querySelector<HTMLElement>('.storage-tabs [aria-current=page]')?.focus({preventScroll:true})})}})
onMounted(()=>{document.addEventListener('click',outsideMore);document.addEventListener('keydown',onKey)})
onBeforeUnmount(()=>{document.removeEventListener('click',outsideMore);document.removeEventListener('keydown',onKey);if(dialogOpen.value)document.body.style.overflow=originalOverflow})
</script>
<style src="./storage.css"></style>
<style src="./storage-a-layout.css"></style>
<style src="../../storage/diskOverview.css"></style>
