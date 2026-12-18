<!-- THROWAWAY: disk-map / per-disk / usage-first variants on /storage. All changes are memory-only. -->
<template>
 <main class="sw" :class="{'sw-refinement':refinement}" data-storage-workbench>
  <div class="sw-page" :inert="!!managerDrive||drawerOpen||!!modal||!!carePanel||reviewModal||!!quickAction||!!createTarget">
  <div v-if="!presentation&&!refinement" class="sw-demo"><span>产品交互稿 · 示例设备 · 不操作真实硬盘</span><label>场景<select aria-label="存储演示场景" :value="workbench.scene" :disabled="workbench.busy" @change="changeScene"><option value="normal">多盘布局</option><option value="many">多盘 + 38 个 Loop 块设备</option><option value="raid">已有 RAID 镜像</option><option value="degraded">RAID 成员失联</option><option value="raid-unmounted">RAID 未挂载</option><option value="raid-resyncing">RAID 重同步中</option><option value="raid-missing">扫描恢复 RAID</option><option value="thin-full">应用池空间紧张</option><option value="read-error">读取失败 / 状态过期</option><option value="no-disks">没有硬盘</option><option value="identity-unknown">设备身份不可靠</option><option value="foreign">插入外来存储</option><option value="app-inuse">共享与应用占用</option><option value="mount-wait">开机等待存储</option><option value="mount-failed">目标挂载失败</option><option value="health-unknown">健康状态未知</option><option value="partial-grow">扩容部分完成</option><option value="resume-task">已有任务续看</option></select></label><label>系统能力<select aria-label="系统存储能力示例" :value="capabilities.profile" :disabled="workbench.busy" @change="changeCapability"><option v-for="profile in capabilityProfiles" :key="profile.id" :value="profile.id">{{profile.label}}</option></select></label><label><input type="checkbox" v-model="workbench.failNext" :disabled="workbench.busy" />演示下一项执行失败</label><button :disabled="workbench.busy" @click="reset">重新演示</button><ThemeSelector /></div>
  <nav class="sw-breadcrumb"><router-link to="/">首页</router-link><span>›</span><span>硬盘与存储</span></nav>
  <header class="sw-heading"><div><span class="sw-eyebrow">QUICKSTART / STORAGE</span><h1 tabindex="-1">硬盘与存储</h1><p>看清每块硬盘上的空间，保留现有文件，再按需创建分区、存储池或阵列。</p></div></header>
  <div class="sw-layout">
   <div class="sw-workspace-navigation" :class="{'has-attention':refinement&&alerts.length}" aria-label="存储页内导航">
    <nav aria-label="存储工作区"><button v-for="item in tabs" :key="item.id" :class="{active:tab===item.id}" :aria-label="item.name" :aria-current="tab===item.id?'page':undefined" @click="tab=item.id"><span class="sw-workspace-full" aria-hidden="true">{{item.name}}</span><span class="sw-workspace-short" aria-hidden="true">{{item.shortName}}</span><small v-if="item.id==='jobs'&&runningTasks" class="sw-nav-count" :title="runningTasks+' 项进行中'">{{runningTasks}}</small></button></nav>
    <div class="sw-nav-tools"><button v-if="refinement&&alerts.length" class="sw-attention-entry" :aria-label="'需要关注：'+alerts.length+' 项'" @click="openCare('attention','')">需要关注 <span>{{alerts.length}}</span><span aria-hidden="true">›</span></button>
    <details ref="more" class="sw-more" @keydown.esc.stop.prevent="closeMore"><summary aria-label="更多存储选项">更多 <span aria-hidden="true">⌄</span></summary><div class="sw-more-menu"><button @click="openCare('events','')">存储提醒</button><template v-if="refinement"><button @click="openCare('loops','')">文件虚拟磁盘（Loop）</button><button @click="openCare('sandbox','')">系统沙箱</button><button @click="openCare('docker','')">Docker 存储接入与迁移</button><button @click="openCare('host','')">LightHost 存储交接</button><button @click="openCare('snapshots','')">恢复点与备份（含离线记录）</button></template><button @click="openCare('capabilities','')">能力与诊断</button></div></details></div>
   </div>
   <div class="sw-content">
  <template v-if="!refinement">
  <div class="sw-metrics"><div><span>物理硬盘</span><strong>{{workbench.drives.length}} <small>块</small></strong></div><div><span>普通文件存储</span><strong>{{fileParts.length}} <small>处</small></strong></div><div><span>存储池 / RAID</span><strong>{{workbench.pools.length}} <small>/ {{workbench.raids.length}}</small></strong></div><button class="sw-attention-metric" :class="{alert:alerts.length}" :aria-label="'需要关注：'+alerts.length+' 项'" @click="openCare('attention','')"><span>需要关注 <i aria-hidden="true">›</i></span><strong>{{alerts.length}} <small>项</small></strong></button></div>
  <button v-for="alert in alerts" :key="alert.id" class="sw-alert" @click="openCare(alert.panel,alert.target)"><span>!</span><strong>{{alert.title}}</strong><span>查看处理 ›</span></button>
  </template>
  <p v-if="workbench.refreshing" class="sw-note" role="status">正在后台更新，当前内容保持显示。<button @click="refreshInventory">完成本次更新（演示）</button></p><div v-if="workbench.readState==='stale'" class="sw-note warning sw-read-state"><span>查询失败 · 上次采样 {{care.sampledAt}}；保留旧数据，暂停依赖实时状态的写操作。</span><button @click="refreshInventory">重新读取（演示）</button></div>

  <template v-if="tab==='disks'">
   <header class="sw-section-title"><div><div class="sw-resource-heading"><h2>{{variant==='C'?'按用途查看存储':refinement?'硬盘与分区':'全部硬盘与分区'}}</h2><span v-if="refinement" class="sw-resource-count">{{workbench.drives.length}} 块硬盘<template v-if="fileParts.length"> · <button class="sw-file-count" @click="locateFiles">{{fileParts.length}} 处文件存储 ›</button></template></span></div><p>布局变更先加入待执行列表，应用前可以撤销。 <router-link class="sw-smart-entry" to="/smart">硬盘健康（S.M.A.R.T.） ›</router-link></p></div><div class="sw-legend"><span v-for="kind in legend" :key="kind.kind"><i :class="kind.kind"></i>{{kind.label}}</span></div></header>
   <div class="sw-disk-toolbar"><label class="sw-loop-toggle"><input type="checkbox" v-model="includeLoops" aria-controls="sw-loop-devices">包含 Loop 块设备 <span>（{{workbench.loopDrives.length}}）</span></label><small>按设备名排序，与首页一致</small></div>
   <p v-if="workbench.readState==='loading'" class="sw-note" role="status">正在读取硬盘信息… <button @click="refreshInventory">重新读取（演示）</button></p><div v-else-if="!workbench.drives.length" class="sw-empty"><h2>尚未发现硬盘</h2><p>请检查供电和连接后重新读取；这与读取失败不同。</p><button @click="reset">重新演示</button></div><div v-else-if="variant==='C'" class="sw-usage-view"><section><h3>普通文件 · 沿用 EXT4</h3><button v-for="item in fileParts" :key="item.part.id" @click="select(item.part.id);variantTo('A')"><strong>{{item.part.name}}</strong><span>{{item.part.id}} · {{item.part.size}} GiB · {{item.part.mount?'已挂载':'未挂载'}}</span></button><p>直接访问和共享，不必创建应用卷。</p></section><section><h3>主机与应用存储</h3><button v-for="pool in workbench.pools" :key="pool.id" @click="poolId=pool.id;tab='pools'"><strong>{{pool.name}}</strong><span>{{pool.source}} → {{pool.vg}} → {{pool.volumes.length}} 个卷</span></button><p>主机磁盘由 LightHost 管理；应用卷由系统模块管理。</p></section><section><h3>可安排的空闲空间</h3><button v-for="item in freeParts" :key="item.part.id" @click="select(item.part.id);variantTo('A')"><strong>{{item.disk.id}} · {{item.part.size}} GiB</strong><span>未分配 · 可以创建分区或设置用途</span></button></section></div>
   <div v-else :class="['sw-workspace',{focused:variant==='B'}]">
    <aside v-if="variant==='B'" class="sw-drive-nav"><button v-for="drive in workbench.drives" :key="drive.id" :class="{active:selected?.disk.id===drive.id}" @click="selectDisk(drive.id)"><strong>{{drive.id.toUpperCase()}} · {{drive.size}} GiB</strong><small>{{drive.model}} · {{drive.connected?'在线':'未连接'}}</small></button></aside>
    <section><StorageDiskMapPrototype :drives="variant==='B'&&selected?[selected.disk]:workbench.drives" :selected="diskId?'':partId" :selected-disk="diskId" @select="select" @disk="selectDisk" /></section>

   </div>
   <section v-if="includeLoops" id="sw-loop-devices" class="sw-loop-devices" aria-label="Loop 块设备">
    <p v-if="!workbench.loopDrives.length" class="sw-note">没有发现 Loop 块设备。</p>
    <template v-else><div class="sw-loop-list"><button v-for="disk in visibleLoops" :key="disk.id" class="sw-loop-row" @click="select(disk.parts[0].id)"><span class="sw-loop-name"><strong>{{disk.id.toUpperCase()}}</strong><small>/dev/{{disk.id}}</small></span><span class="sw-loop-purpose"><i class="sw-loop-swatch"></i>{{disk.parts[0].name}}</span><span>{{disk.size}} GiB</span><span aria-hidden="true">›</span></button></div><div class="sw-loop-footer"><small>已显示 {{visibleLoops.length}} / {{workbench.loopDrives.length}} 个 Loop 块设备</small><button v-if="visibleLoops.length<workbench.loopDrives.length" @click="loopLimit+=10">显示更多 Loop</button></div></template>
   </section>
   <section v-if="arrayDrives.length" class="sw-array-files"><h3>阵列文件存储</h3><p class="sw-note">阵列作为一份逻辑设备使用；挂载状态与 RAID 管理同步。</p><StorageDiskMapPrototype :drives="arrayDrives" :selected="diskId?'':partId" :selected-disk="diskId" @select="select" @disk="selectDisk" /></section>
  </template>
  <template v-else-if="tab==='pools'">
   <StoragePoolsRefinementPrototype ref="poolsPanel" v-if="refinement" @source="openPoolSource" @disks="tab='disks'" @modal="reviewModal=$event" @care="openCare" @tasks="tab='jobs'" />
   <template v-else>
   <header class="sw-section-title"><div><h2>存储池与卷</h2><p>从物理来源找到每个卷，分别查看容量上限、实际占用和管理归属。</p></div></header>
   <div class="sw-pool-layout"><aside class="sw-pool-nav"><button v-for="pool in workbench.pools" :key="pool.id" :class="{active:activePool?.id===pool.id}" @click="poolId=pool.id"><strong>{{pool.name}}</strong><small>{{pool.owner}} 管理 · {{pool.size}} GiB</small></button></aside><section v-if="activePool" class="sw-pool-detail"><header><div><span class="sw-eyebrow">{{activePool.owner}} 管理</span><h2>{{activePool.name}}</h2><button class="link" @click="tab='disks';select(activePool!.source)">来源：{{activePool.source}} › 查看硬盘位置</button></div><button v-if="activePool.owner==='系统'" class="primary" :disabled="poolTight||workbench.busy||!!requireFeatures(['lvm','thin','ext4'])" @click="open('volume')">创建应用卷</button><button v-else @click="notify('主机和附加磁盘的创建、删除与恢复应在 LightHost 中完成；通用页面不直接修改 Incus 的卷。')">在 LightHost 中管理</button></header>
    <div class="sw-care-actions"><button @click="openCare('capacity',activePool!.id)">容量与空间处理</button><button @click="openCare('readiness','docker')">应用接入与挂载检查</button></div><p v-if="poolTight" class="sw-note warning">数据或元数据空间紧张，暂不接收新分配。先清理由对应应用管理的恢复点，或评估扩容。可打开“容量与空间处理”查看影响和处理入口。</p>
    <div class="sw-pool-stats"><div><span>实际数据占用</span><strong>{{activePool.used}} / {{activePool.size}} GiB</strong><progress :value="activePool.used" :max="activePool.size"></progress></div><div><span>元数据占用</span><strong>{{activePool.metadata}}%</strong><progress :value="activePool.metadata" max="100"></progress></div><div><span>卷容量合计 / 尚可分配</span><strong>{{allocated}} / {{activePool.size-allocated}} GiB</strong><small>演示采用不超额分配</small></div></div>
    <p class="sw-note">底层区域另留约 {{activePool.reserve}} GiB 用于元数据与余量。实际占用包含卷写入和快照影响，不能用卷容量合计代替。</p>
    <div class="sw-table-wrap"><table><thead><tr><th>卷 / 用途</th><th>容量上限</th><th>实际占用</th><th>使用状态</th><th>操作</th></tr></thead><tbody><tr v-for="volume in activePool.volumes" :key="volume.id"><td><strong>{{volume.name}}</strong><small>{{volume.kind}} · {{volume.snapshots}} 个恢复点</small></td><td>{{volume.size}} GiB</td><td>{{volume.used}} GiB<small>卷内文件占用；池实际分配单独统计</small></td><td>{{volume.attached?'应用使用中':'未接入应用'}}</td><td><button @click="openCare('snapshots',volume.id)">恢复点与备份</button><button v-if="!volume.attached" @click="openCare('readiness',volume.id)">接入说明</button><button :disabled="activePool.owner!=='系统'||poolTight||workbench.busy||!!requireFeatures(['lvm','thin','ext4grow'])" @click="volumeId=volume.id;open('grow')">扩容</button><button :disabled="activePool.owner!=='系统'||volume.attached||!!volume.snapshots||workbench.busy||!!requireFeatures(['lvm','thin'])" @click="volumeId=volume.id;open('deleteVolume')">删除</button></td></tr></tbody></table></div><p class="sw-note">使用中的卷及带恢复点的卷禁止直接删除。Docker 卷创建后还需要停机、迁移和接入；沙箱卷待启动与恢复验证后开放。</p><details><summary>技术信息与管理关系</summary><p>{{activePool.source}} → PV → {{activePool.vg}} → thin-pool → 逻辑卷。LightHost 与系统应用使用不同 VG，由各自管理者操作。</p></details>
   </section></div>
   </template>
  </template>
  <section v-else-if="tab==='raid'" class="sw-raid-surface" data-native-raid>
   <div class="sw-care-actions"><button @click="openCare('discovery','')">识别已有阵列</button><button v-if="workbench.raids.length" @click="openCare('maintenance',workbench.raids[0]?.id||'md0')">健康与维护</button><button v-if="workbench.raids.length" @click="openCare('recovery',workbench.raids[0]?.id||'md0')">换盘与重新加入</button></div>
   <div :inert="workbench.readState!=='fresh'"><ExistingRaidManagement :key="workbench.scene+':'+workbench.raids.map(r=>r.id).join(',')" /></div>
  </section>
  <StorageTasksPrototype v-else @open="id=>openCare('task',id)" />

   </div>
  </div>
  <aside v-if="workbench.changes.length&&!reviewModal" class="sw-pending"><div><strong>{{workbench.changes.length}} 项待执行操作</strong><small>尚未修改示例布局，可以撤销</small></div><button @click="workbench.changes=[]">全部撤销</button><button class="primary" @click="open('review')">检查并应用</button></aside>
  </div>
  <StorageDiskFlowPrototype v-if="drawerOpen&&flowDisk" :suspended="!!carePanel" :key="flowSession" :disk="flowDisk" :initial-part="flowPart" :initial-intent="route.query.adjust==='1'?'layout':undefined" @close="closeDrawer" @action="flowAction" @selection="syncFlowSelection" />
  <p v-if="workbench.busy" class="sw-feedback">正在执行演示任务，请等待结果。</p><p v-else-if="workbench.feedback" class="sw-feedback" role="status">{{workbench.feedback}} <button aria-label="关闭提示" @click="workbench.feedback=''">×</button></p>

  <div v-if="modal" class="sw-shade" @click.self="close"><section :class="['sw-dialog',{wide:modal==='setup'}]" role="dialog" aria-modal="true" :aria-label="modalTitle" tabindex="-1" ref="dialog"><header><span>{{modalTitle}}</span><button aria-label="关闭操作" :disabled="setupBusy" @click="close">×</button></header>
   <StorageDiskAdjustPrototype v-if="modal==='adjust'&&selected" :drive="selected.disk" @close="close" @layout="showLayout" @part="close();select($event)" @planned="finishPlanning" />
   <div v-else-if="modal==='setup'&&setupTarget" class="lh-prototype sw-setup-content"><StorageSetupPrototype :target="setupTarget" :scene="setupScene" initial-purpose="files" :plan-only="true" @busy="setupBusy=$event" @complete="setupComplete" @close="close" @files="close" @volumes="close();tab='pools'" @continue="close" /></div>
   <template v-else-if="modal==='partition'&&selected"><h2>在未分配空间中创建分区</h2><p v-if="requireFeatures(['partition','ext4'])" class="sw-note warning" role="status">{{requireFeatures(['partition','ext4'])}}</p><p>{{selected.disk.id}} · 可用 {{selected.part.size}} GiB · 其他分区保留</p><label>分区名称<input v-model="name" aria-label="分区名称" placeholder="例如：共享文件" /></label><label>容量<input v-model.number="size" type="number" min="1" :max="selected.part.size" aria-label="分区容量" />GiB</label><div class="sw-plan-mini"><span :style="{flex:size}">新建 EXT4 {{size}} GiB</span><span :style="{flex:Math.max(0,selected.part.size-size)}">剩余 {{Math.max(0,selected.part.size-size)}} GiB</span></div><p class="sw-note">普通文件存储直接使用 EXT4。也可以返回“设置存储用途”，安排主机、应用及普通文件区。</p><footer><button @click="close">取消</button><button class="primary" :disabled="!validPartition" @click="submitPartition">加入待执行</button></footer></template>
   <template v-else-if="modal==='volume'||modal==='grow'"><h2>{{modal==='grow'?'扩容应用卷':'创建应用卷'}}</h2><p v-if="requireFeatures(['lvm','thin',modal==='grow'?'ext4grow':'ext4'])" class="sw-note warning" role="status">{{requireFeatures(['lvm','thin',modal==='grow'?'ext4grow':'ext4'])}}</p><p>{{activePool?.name}} · 尚可分配 {{activePool?activePool.size-allocated:0}} GiB</p><label v-if="modal==='volume'">用途<select v-model="volumeKind" aria-label="应用卷用途"><option>Docker 数据卷</option><option v-if="!lighthostAbsent" :disabled="!!featureIssue('lighthost')">LightHost 管理卷</option><option disabled>系统沙箱卷 · 待支持</option></select></label><label v-if="modal==='volume'">卷名称<input v-model="name" aria-label="卷名称" /></label><label>{{modal==='grow'?'扩容后的总容量':'容量上限'}}<input v-model.number="size" type="number" min="1" aria-label="卷容量" />GiB</label><p v-if="modal==='grow'" class="sw-note">当前 {{activeVolume?.size}} GiB。只支持增加容量，文件系统扩展也需要验证。</p><p class="sw-note">创建的是独立逻辑卷，内部使用 EXT4 保存文件；不会自动迁移已有应用数据。</p><footer><button @click="close">取消</button><button class="primary" :disabled="!validVolume" @click="submitVolume">加入待执行</button></footer></template>
   <template v-else-if="modal==='review'"><h2>检查并应用 {{workbench.changes.length}} 项操作</h2><p>以下是演示执行顺序。应用前会再次核对设备身份、占用和容量；这不是可自动回滚的事务。</p><ol class="sw-change-list"><li v-for="change in workbench.changes" :key="change.id"><strong>{{change.title}} · {{change.target}}</strong><p>{{change.impact}}</p><p v-if="requireFeatures(change.features||[])" class="sw-note warning">{{requireFeatures(change.features||[])}} 请撤销或等待能力恢复后重新核对。</p><small>身份：{{change.deviceIdentity||identityLabel(change.target)}} · 计划建立后的设备或布局变化将阻止执行。</small><button @click="workbench.changes=workbench.changes.filter(x=>x.id!==change.id)">撤销此项</button></li></ol><p v-if="tokens.length" class="sw-note warning">含清空或删除操作。请核对目标与备份后继续。</p><label v-if="tokens.length">输入 {{tokens.join(', ')}} 确认目标<input v-model="typed" aria-label="输入受影响目标确认" /></label><details><summary>演示计划失效</summary><button @click="simulateReplacement">模拟同路径硬盘被替换</button><p>更换设备后，原计划不能继续写入；需重新读取并重新规划。</p></details><label class="sw-check"><input type="checkbox" v-model="ack" />我已核对目标、影响范围和必要的备份。</label><footer><button @click="close">返回检查</button><button class="primary" :disabled="!canApply" @click="apply">应用操作（演示）</button></footer></template>
   <template v-else><h2>{{modalTitle}}</h2><p class="sw-note warning">{{deleteMessage}}</p><p>这一步只加入计划；最终应用时还需核对目标和清空范围。</p><footer><button @click="close">取消</button><button class="danger" @click="submitDelete">加入待执行</button></footer></template>
  </section></div>
  <StorageDiskManagerPrototype v-if="managerDrive" :drive="managerDrive" :initial-part="managerInitialPart" :intent="managerIntent" @close="returnFromManager" @part="managerPart" @mount="managerMount" @pool="managerPool" />
  <StorageFilePartitionPrototype v-if="createTarget" :key="createTarget.part.id" :drive="createTarget.drive" :part="createTarget.part" :use-all="createTarget.all" @close="closeFileCreate" @layout="showCreatedFile" @next="continueFileCreate" @files="notify('文件入口：'+$event+'（内存演示）')" />
  <StorageCarePrototype v-for="(entry,index) in careFrames" :key="index" v-show="index===careFrames.length-1" :active="index===careFrames.length-1" :panel="entry.panel" :target="entry.target" @close="returnFromCare" @open="openCare" @navigate="careNavigate" @select="locateBusinessResource" />
  <PrototypeSwitcher v-if="!refinement&&!presentation&&!drawerOpen&&!modal&&!carePanel" :variants="variants" />
 </main>
</template>
<script setup lang="ts">
import {computed,nextTick,onMounted,onUnmounted,ref,watch} from 'vue'
import {lockStoragePageScroll} from './storageScrollLockPrototype'
import {useRoute,useRouter} from 'vue-router'
import StorageFilePartitionPrototype from './StorageFilePartitionPrototype.vue'
import StorageExistingMountPrototype from './StorageExistingMountPrototype.vue'
import StorageDiskManagerPrototype from './StorageDiskManagerPrototype.vue'
import StorageDiskFlowPrototype from './StorageDiskFlowPrototype.vue'
import StorageTasksPrototype from './StorageTasksPrototype.vue'
import StorageDiskAdjustPrototype from './StorageDiskAdjustPrototype.vue'
import StorageCarePrototype from './StorageCarePrototype.vue'
import StoragePoolsRefinementPrototype from './StoragePoolsRefinementPrototype.vue'
import StorageDiskOverviewPrototype from './StorageDiskOverviewPrototype.vue'
import StorageResourceOverviewPrototype from './StorageResourceOverviewPrototype.vue'
import {volumeResult} from './storageVolumeLifecyclePrototype'
import {seedPoolReview,seedSystemVolumeFilesystemFixtures} from './storagePoolsReviewPrototype'
import {seedBusinessReview,seedBusinessCase} from './storageBusinessReviewPrototype'
import {isWholeUnallocated} from './storageDiskEntryPrototype'
import {detailReviewCase,seedDetailReview} from './storageDetailReviewPrototype'
import type {EditorIntent} from './storageDiskEditorPrototype'
import {seedDiskIdentity,diskIdentityScene} from './storageDiskIdentityPrototype'
const props=defineProps<{refinement?:boolean}>(),reviewModal=ref(false),poolsPanel=ref<{restore:()=>Promise<void>}>()
const refinement=computed(()=>!!props.refinement)
import StorageCapabilityNoticePrototype from './StorageCapabilityNoticePrototype.vue'
import {capabilities,capabilityProfiles,lighthostAbsent,featureIssue,setCapabilityProfile,requireFeatures} from './storageCapabilitiesPrototype'
import {care,careAlerts,resetCare,type CarePanel} from './storageCarePrototype'
import ThemeSelector from '../home/ThemeSelector.vue'
import PrototypeSwitcher from './PrototypeSwitcher.vue'
import StorageDiskMapPrototype from './StorageDiskMapPrototype.vue'
// Reuse shipped RAID business handlers and actions; styling and transport are design-only.
import ExistingRaidManagement from '../pages/raid/index/index.vue'
import './raidWorkbenchPreview.css'
import StorageSetupPrototype from './StorageSetupPrototype.vue'
import type {StoragePlan,StorageTarget} from './storagePurposePrototype'
import {workbench,findPart,reason,queueCreate,queueDelete,queueFormat,mountPart,queueSetup,queueVolume,queueGrow,queueDeleteVolume,applyChanges,resetWorkbench,raidDrive,compareDeviceNames,type PartKind,type Drive,type Part} from './storageWorkbenchPrototype'
const route=useRoute(),router=useRouter(),tab=computed({get:()=>tabs.some(item=>item.id===route.query.tab)?String(route.query.tab):'disks',set:(value:string)=>{if(tabs.some(item=>item.id===value)&&value!==tab.value)void router.push({query:{...route.query,tab:value,part:undefined}})}}),partId=ref(''),poolId=ref('apps'),volumeId=ref('')
const includeLoops=ref(false),loopLimit=ref(10),visibleLoops=computed(()=>[...workbench.loopDrives].sort(compareDeviceNames).slice(0,loopLimit.value))
const presentation=computed(()=>route.query.presentation==='1')
const supportedScenes=['normal','many','raid','degraded','raid-unmounted','raid-resyncing','raid-missing','thin-full','read-error','no-disks','identity-unknown','foreign','app-inuse','mount-wait','mount-failed','health-unknown','partial-grow','resume-task','loading','refreshing','hotplug']
const more=ref<HTMLDetailsElement>()
const carePanel=ref<CarePanel|''>(''),careTarget=ref('')
const diskId=ref(''),overviewParent=ref(''),wholeDisk=computed(()=>[...workbench.drives,...arrayDrives.value].find(d=>d.id===diskId.value))
const flowDisk=ref<Drive>(),flowPart=ref(''),flowSession=ref(0)
const drawerOpen=ref(false),detailDialog=ref<HTMLElement>()
let detailTrigger:HTMLElement|null=null,releaseModalScroll:(()=>void)|undefined
const variant=computed(()=>['A','B','C'].includes(String(route.query.variant))?String(route.query.variant):'A'),variants=[{key:'A',name:'多盘布局（推荐）'},{key:'B',name:'逐盘管理'},{key:'C',name:'按用途查看'}]
const tabs=[{id:'disks',name:'硬盘与分区',shortName:'硬盘'},{id:'pools',name:'存储池与卷',shortName:'存储池'},{id:'raid',name:'RAID 阵列',shortName:'RAID'},{id:'jobs',name:'任务记录',shortName:'任务'}]
const runningTasks=computed(()=>workbench.jobs.filter(j=>j.status==='执行中'||j.status==='等待').length+care.tasks.filter(t=>t.state==='执行中').length)
const legend=[{kind:'files',label:'普通文件'},{kind:'hosts',label:'主机存储'},{kind:'apps',label:'应用存储'},{kind:'raid',label:'RAID 成员'},{kind:'free',label:'未分配'}]
const selected=computed(()=>findPart(partId.value)),block=computed(()=>selected.value?reason(selected.value.part):''),fileParts=computed(()=>workbench.drives.flatMap(disk=>disk.parts.filter(p=>p.kind==='files').map(part=>({disk,part})))),freeParts=computed(()=>workbench.drives.flatMap(disk=>disk.parts.filter(p=>p.kind==='free').map(part=>({disk,part}))))
const arrayDrives=computed(()=>workbench.raids.map(raidDrive))

const activePool=computed(()=>workbench.pools.find(p=>p.id===poolId.value)||workbench.pools[0]),activeVolume=computed(()=>activePool.value?.volumes.find(v=>v.id===volumeId.value))
const allocated=computed(()=>activePool.value?.volumes.reduce((s,v)=>s+v.size,0)||0),poolTight=computed(()=>!!activePool.value&&(activePool.value.used/activePool.value.size>=.9||activePool.value.metadata>=90))
const alerts=careAlerts
type Modal='adjust'|'partition'|'volume'|'grow'|'delete'|'format'|'deleteVolume'|'review'|'setup'|''
const managerDrive=ref<Drive>(),managerInitialPart=ref(''),managerIntent=ref<EditorIntent>('layout')
let detailScroll=0,childTrigger:HTMLElement|null=null
const careTrail=ref<{panel:CarePanel;target:string}[]>([])
const careFrames=computed(()=>carePanel.value?[...careTrail.value,{panel:carePanel.value,target:careTarget.value}]:[])
const createTarget=ref<{drive:Drive;part:Part;all:boolean}|null>(null)
const quickAction=ref<'mount'|'unmount'|''>(''),quickDialog=ref<{back:()=>void}>()
function backQuick(){quickDialog.value?.back()}
const modal=ref<Modal>(''),name=ref(''),size=ref(16),volumeKind=ref('Docker 数据卷'),typed=ref(''),ack=ref(false),dialog=ref<HTMLElement>(),setupBusy=ref(false),setupTarget=ref<StorageTarget>()
const setupScene=computed(()=>selected.value?.part.kind==='files'?'ordinary':'new')
const modalTitle=computed(()=>({adjust:'调整硬盘',partition:'创建分区',volume:'创建应用卷',grow:'扩容应用卷',delete:'删除分区',format:'格式化分区',deleteVolume:'删除应用卷',review:'应用待执行操作',setup:'设置存储用途','':''}[modal.value]))
const deleteMessage=computed(()=>modal.value==='deleteVolume'?`删除「${activeVolume.value?.name}」及其中的全部数据。`:`${modal.value==='format'?'格式化':'删除'} ${selected.value?.part.id}「${selected.value?.part.name}」，其中的文件将无法正常访问。`)
const tokens=computed(()=>[...new Set(workbench.changes.map(c=>c.token).filter((t):t is string=>!!t))]),canApply=computed(()=>!!workbench.changes.length&&!workbench.changes.some(c=>requireFeatures(c.features||[]))&&workbench.readState==='fresh'&&ack.value&&(!tokens.value.length||typed.value===tokens.value.join(', ')))
const validPartition=computed(()=>!requireFeatures(['partition','ext4'])&&!!selected.value&&Number.isFinite(size.value)&&size.value>=1&&size.value<=selected.value.part.size),validVolume=computed(()=>!requireFeatures(['lvm','thin',modal.value==='grow'?'ext4grow':'ext4'])&&!!activePool.value&&Number.isFinite(size.value)&&size.value>=1&&(modal.value==='grow'?!!activeVolume.value&&size.value>activeVolume.value.size&&size.value-activeVolume.value.size<=activePool.value.size-allocated.value:size.value<=activePool.value.size-allocated.value))
const drive=(id:string)=>workbench.drives.find(d=>d.id===id),kindLabel=(kind:PartKind)=>({system:'系统保护',files:'普通文件存储',free:'未分配',hosts:'LightHost 管理',apps:'应用存储',raid:'RAID 成员',raw:'未格式化'}[kind])
function simulateReplacement(){const source=workbench.changes.flatMap(c=>c.locks||[]).map(id=>drive(id)).find(Boolean);if(source){source.serial+='-REPLACED';typed.value='';ack.value=false;notify('目标身份已变化（演示）；原计划将在执行前被拒绝。')}}
function identityLabel(target:string){return findPart(target)?.disk.serial||workbench.pools.find(p=>p.id===target||p.volumes.some(v=>v.id===target))?.vg||target}
function closeMore(){if(more.value?.open){more.value.open=false;more.value.querySelector('summary')?.focus({preventScroll:true})}}
function closeMoreOutside(event:MouseEvent){if(more.value&&!more.value.contains(event.target as Node))more.value.open=false}
function rememberDetail(){detailScroll=detailDialog.value?.querySelector('.sw-inspector-scroll')?.scrollTop||0;childTrigger=document.activeElement as HTMLElement}
async function restoreDetail(){await nextTick();const scroll=detailDialog.value?.querySelector('.sw-inspector-scroll');if(scroll)scroll.scrollTop=detailScroll;if(childTrigger?.isConnected&&childTrigger.getClientRects().length)childTrigger.focus({preventScroll:true});else (detailDialog.value?.querySelector<HTMLElement>('.spr-main-action')||detailDialog.value)?.focus({preventScroll:true})}
async function openCare(panel:CarePanel,target:string){closeMore();if(carePanel.value)careTrail.value.push({panel:carePanel.value,target:careTarget.value});else if(drawerOpen.value)rememberDetail();modal.value='';await nextTick();careTarget.value=target;carePanel.value=panel}
function returnFromCare(){const previous=careTrail.value.pop();if(previous){carePanel.value=previous.panel;careTarget.value=previous.target}else{carePanel.value='';if(tab.value==='pools')void poolsPanel.value?.restore();else void restoreDetail()}}
function returnFromManager(){managerDrive.value=undefined;if(!selected.value){const d=drive(managerInitialDisk);if(d?.parts.length)select(d.parts[0].id)}void restoreDetail()}
let managerInitialDisk=''

function locateBusinessResource(id:string){carePanel.value='';careTrail.value=[];includeLoops.value=id.startsWith('loop');tab.value='disks';void nextTick(()=>select(id))}
function careNavigate(value:string){carePanel.value='';careTrail.value=[];tab.value=value}
async function locateFiles(){await router.push({query:{...route.query,tab:'disks',part:undefined}});await nextTick();document.querySelector<HTMLElement>('.sw-part.files')?.focus()}
async function openPoolSource(id:string){await router.push({query:{...route.query,tab:'disks',part:undefined}});await nextTick();select(id)}
function flowAction(kind:string,id:string){if(kind==='files'){notify('文件入口：'+findPart(id)?.part.mount+'（内存演示）');return}if(kind==='pool'){const pool=workbench.pools.find(p=>p.source===id);closeDrawer();void router.push({query:{...route.query,tab:'pools',pool:pool?.id,part:undefined}});return}if(kind==='raid'){closeDrawer();tab.value='raid';return}void openCare(kind==='health'?'health':kind==='settings'||kind==='sharing'||kind==='install'?'destination':'support',kind==='settings'?'mounts:'+id:kind==='sharing'?'sharing:'+id:id)}
function resourceAction(kind:string){const current=selected.value;if(!current)return;const id=current.part.id
 if(kind==='pool'){const pool=workbench.pools.find(p=>p.source===id);closeDrawer();void router.push({query:{...route.query,tab:'pools',pool:pool?.id,part:undefined}})}
 else if(kind==='files')notify('文件入口：'+current.part.mount+'（内存预览，不打开真实目录）')
 else if(kind==='useFree'||kind==='createFile')openFileCreate(kind==='useFree')
 else if(['format','delete','setup'].includes(kind))void manageDisk(current.disk,id,kind as EditorIntent)
 else if(kind==='mount')openMount()
 else if(kind==='adjust')openAdjust()
 else if(kind==='health')void openCare('health',current.disk.id)
 else if(kind==='support')void openCare('support',id)
 else if(kind==='settings')void openCare('destination','mounts:'+id)
 else if(kind==='sharing')void openCare('destination','sharing:'+id)
 else if(kind==='install')void openCare('destination','install:'+id)
 else if(kind==='readiness')void openCare('readiness',id)
 else if(kind==='raid'){closeDrawer();tab.value='raid'}
}
function openFileCreate(all=false){const target=selected.value;if(target?.part.kind==='free'){rememberDetail();createTarget.value={drive:target.disk,part:target.part,all}}}
function continueFileCreate(id:string){const target=findPart(id);if(target?.part.kind==='free')createTarget.value={drive:target.disk,part:target.part,all:false}}
async function closeFileCreate(){createTarget.value=null;await nextTick();if(!selected.value)closeDrawer();else void restoreDetail()}
function showCreatedFile(id:string){createTarget.value=null;if(overviewParent.value)selectDiskPart(id);else select(id)}
function openMount(){if(selected.value){rememberDetail();quickAction.value=selected.value.part.mount?'unmount':'mount'}}
function returnFromQuick(){if(workbench.busy)return;quickAction.value='';void restoreDetail()}
async function manageDisk(d:Drive,part='',intent:EditorIntent='layout'){rememberDetail();close();quickAction.value='';await nextTick();managerInitialDisk=d.id;managerInitialPart.value=part;managerIntent.value=intent;managerDrive.value=d}
function openAdjust(){if(selected.value)void manageDisk(selected.value.disk,selected.value.part.id)}
async function managerMount(id:string){await managerPart(id);await nextTick();openMount()}
function managerPool(id:string){managerDrive.value=undefined;closeDrawer();void router.push({query:{...route.query,tab:'pools',pool:id,part:undefined,adjust:undefined}})}
async function managerPart(id:string){managerDrive.value=undefined;await nextTick();if(diskId.value||overviewParent.value)selectDiskPart(id);else select(id)}
async function showLayout(){const id=selected.value?.disk.id;close();closeDrawer();await nextTick();const row=document.querySelector<HTMLElement>('[data-storage-disk="'+CSS.escape(id||'')+'"]');row?.scrollIntoView({block:'center'});row?.querySelector<HTMLButtonElement>('.sw-part.free,.sw-part.files,.sw-disk-label')?.focus();notify('请选择要处理的分区或空闲范围。删除分区后先应用，再使用释放的空间。')}
function refreshInventory(){if(workbench.readState==='loading')resetWorkbench('normal');workbench.refreshing=false;workbench.readState='fresh';care.sampledAt=new Date().toLocaleString('zh-CN');care.queryInterrupted=false;notify('示例库存已重新读取；生产需再次核对身份和拓扑。')}
function notify(message:string){workbench.feedback=message}
function clearSelection(){diskId.value='';partId.value=''}
function selectDisk(id:string,showDetails=true){const d=[...workbench.drives,...arrayDrives.value].find(d=>d.id===id);if(!d)return;diskId.value=d.id;partId.value=d.parts[0]?.id||'';if(!showDetails)return;overviewParent.value='';quickAction.value='';flowDisk.value=d;flowPart.value='';flowSession.value++;if(!drawerOpen.value)detailTrigger=document.activeElement as HTMLElement;drawerOpen.value=true}
function syncFlowSelection(target:{disk:string;part?:string}){if(target.disk!==flowDisk.value?.id)return;const d=flowDisk.value;if(target.part&&d.parts.some(p=>p.id===target.part)){diskId.value='';partId.value=target.part}else{diskId.value=d.id;partId.value=d.parts[0]?.id||''}}

function selectDiskPart(id:string){const parent=diskId.value||overviewParent.value;select(id);overviewParent.value=parent;void nextTick(()=>detailDialog.value?.focus())}
function backResource(){if(overviewParent.value&&!wholeDisk.value){selectDisk(overviewParent.value);void nextTick(()=>detailDialog.value?.focus())}else closeDrawer()}
function select(id:string){const disk=drive(id),target=findPart(disk?.parts[0]?.id||id);if(!target)return;if(target.part.kind==='free'&&isWholeUnallocated(target.disk)){selectDisk(target.disk.id);return}diskId.value='';partId.value=target.part.id;overviewParent.value='';quickAction.value='';if(refinement.value)workbench.feedback='';if(target.disk.loop)includeLoops.value=true;flowDisk.value=target.disk;flowPart.value=partId.value;flowSession.value++;if(!drawerOpen.value)detailTrigger=document.activeElement as HTMLElement;drawerOpen.value=true}
function closeDrawer(){overviewParent.value='';quickAction.value='';drawerOpen.value=false;flowDisk.value=undefined}
function variantTo(value:string){router.replace({query:{...route.query,variant:value}})}
function changeCapability(e:Event){const profile=(e.target as HTMLSelectElement).value;setCapabilityProfile(profile);void router.replace({query:{...route.query,capability:profile}})}
function changeScene(e:Event){void router.replace({query:{...route.query,scene:(e.target as HTMLSelectElement).value,part:undefined}})}
function reset(){resetWorkbench(workbench.scene);resetCare(workbench.scene);clearSelection();closeDrawer();modal.value=''}
function open(kind:Modal){if(workbench.busy)return;if(kind==='partition'&&selected.value?.part.kind==='free'){openFileCreate();return;}if(selected.value&&['partition','format','delete','setup'].includes(kind)){void manageDisk(selected.value.disk,selected.value.part.id);return;}name.value='';size.value=kind==='grow'?(activeVolume.value?.size||0)+4:16;typed.value='';ack.value=false;modal.value=kind}
function close(){if(!setupBusy.value)modal.value=''}
function finishPlanning(){close();closeDrawer()}
function openSetup(){if(!selected.value||block.value)return;const p=selected.value.part;setupTarget.value={id:p.id,label:selected.value.disk.id+' / '+p.name,capacity:p.size,kind:p.kind==='free'?'free':'partition',token:p.id,effect:p.kind==='free'?'仅使用所选未分配范围，新建分区':'清空并重新规划所选分区覆盖范围',preserved:'同盘其他分区及其他硬盘保留'};open('setup')}
function setupComplete(plan:StoragePlan){if(!setupTarget.value)return;const id=setupTarget.value.id;modal.value='';setupBusy.value=false;if(queueSetup(id,plan))closeDrawer()}
function showPoolSource(id:string){const p=workbench.pools.find(x=>x.source===id);if(p)poolId.value=p.id;tab.value='pools'}
function submitPartition(){if(validPartition.value&&queueCreate(partId.value,name.value,size.value))finishPlanning()}
function submitVolume(){const p=activePool.value;if(!p||!validVolume.value)return;const ok=modal.value==='grow'&&activeVolume.value?queueGrow(p,activeVolume.value,size.value):queueVolume(p,name.value,size.value,volumeKind.value);if(ok)finishPlanning()}
function submitDelete(){let ok=false;if(modal.value==='delete')ok=queueDelete(partId.value);else if(modal.value==='format')ok=queueFormat(partId.value);else if(modal.value==='deleteVolume'&&activePool.value&&activeVolume.value)ok=queueDeleteVolume(activePool.value,activeVolume.value);if(ok)finishPlanning()}
async function apply(){if(!canApply.value)return;const previousResult=volumeResult.serial;modal.value='';tab.value='jobs';await applyChanges();if(volumeResult.serial!==previousResult){await router.replace({query:{...route.query,pool:volumeResult.pool,volume:volumeResult.volume,tab:'pools'}});tab.value='pools'}}
function keydown(e:KeyboardEvent){
 if(e.defaultPrevented||drawerOpen.value||managerDrive.value||carePanel.value||reviewModal.value||createTarget.value)return
 const root=modal.value?dialog.value:drawerOpen.value?detailDialog.value:undefined
 if(!root)return
 if(e.key==='Escape'){e.preventDefault();if(modal.value)close();else if(quickAction.value)backQuick();else closeDrawer();return}
 if(e.key!=='Tab')return
 const controls=Array.from(root.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),summary,a[href]')).filter(el=>el.offsetParent!==null)
 const first=controls[0],last=controls[controls.length-1]
 if(!first){e.preventDefault();root.focus();return}
 if(e.shiftKey&&(document.activeElement===first||document.activeElement===root||!root.contains(document.activeElement))){e.preventDefault();last.focus()}
 else if(!e.shiftKey&&(document.activeElement===last||document.activeElement===root||!root.contains(document.activeElement))){e.preventDefault();first.focus()}
}
watch(()=>workbench.changes.map(c=>c.id).join(','),()=>{typed.value='';ack.value=false})
watch(modal,async value=>{await nextTick();if(value)dialog.value?.focus();else if(drawerOpen.value)detailDialog.value?.focus()})
watch(drawerOpen,async value=>{await nextTick();if(value)detailDialog.value?.focus();else{const control=document.querySelector<HTMLElement>('.sw-disk-maps [aria-pressed="true"]');if(control){control.scrollIntoView({block:'nearest',inline:'nearest'});control.focus({preventScroll:true})}else if(detailTrigger?.isConnected)detailTrigger.focus({preventScroll:true})}})
// The disk flow owns its scroll lock. Lock only this page's own modal here;
// saving the flow's "hidden" value would restore a stale lock after it closes.
watch(()=>!!modal.value,open=>{if(open)releaseModalScroll=lockStoragePageScroll();else{releaseModalScroll?.();releaseModalScroll=undefined}})
watch([()=>route.query.business,()=>route.query.source],([panel,target])=>{const panels:Record<string,CarePanel>={recovery:'snapshots',loops:'loops',docker:'docker',host:'host',sandbox:'sandbox'};if(refinement.value&&panels[String(panel)])void openCare(panels[String(panel)],String(target||''))},{immediate:true})
watch(tab,value=>{if(refinement.value)workbench.feedback='';if(value!=='disks')closeDrawer()})
watch(includeLoops,()=>{loopLimit.value=10})
let selectionRouteMounted=false,selectionRouteVersion=0
watch([refinement,()=>route.query['pool-scene'],()=>route.query['identity-scene'],()=>route.query['detail-case'],()=>route.query.scene,()=>route.query['business-case']],(value,old)=>{
 clearSelection()
 if(!value[0]){const scene=String(value[4]||'normal');if(supportedScenes.includes(scene)){resetWorkbench(scene);resetCare(scene)}return}
 closeDrawer();carePanel.value='';careTrail.value=[];includeLoops.value=false;loopLimit.value=10
 seedSystemVolumeFilesystemFixtures()
 const keepIdentity=Boolean(!value[3]&&value[2]&&!value[1]&&!value[4]&&diskIdentityScene()===String(value[2]))
 if(!keepIdentity){
  seedPoolReview(String(value[1]||'normal'),true)
  if(value[3])seedDetailReview(String(value[3]))
  else if(value[2])seedDiskIdentity(String(value[2]),true)
  else if(value[4]&&supportedScenes.includes(String(value[4])))resetWorkbench(String(value[4]))
  resetCare(value[4]&&!value[1]&&!value[2]&&!value[3]?String(value[4]):'normal')
  seedSystemVolumeFilesystemFixtures()
  for(const pool of workbench.pools){if(!('verified'in pool))Object.assign(pool,{budgetKnown:true,verified:true});for(const v of pool.volumes)if(!('fileKnown'in v))Object.assign(v,{fileKnown:pool.owner==='系统'})}
 }
 seedBusinessReview([value[1]||'normal',value[2]||'a',value[3]||'',value[4]||''].join(':'),!keepIdentity)
 if(value[5])seedBusinessCase(String(value[5]))
 if(selectionRouteMounted)void applyRouteSelection()
},{immediate:true})

async function applyRouteSelection(){
 const version=++selectionRouteVersion;await nextTick();if(version!==selectionRouteVersion||tab.value!=='disks')return
 closeDrawer();clearSelection()
 const part=String(route.query.part||detailReviewCase(String(route.query['detail-case']||''))?.part||''),id=String(route.query.disk||'')
 if(part){if(findPart(part))select(part);else notify('未找到所选分区，请重新选择。');return}
 if(!id)return
 const d=[...workbench.drives,...arrayDrives.value].find(d=>d.id===id)
 if(!d){notify('未找到所选硬盘，请重新选择。');return}
 selectDisk(id,route.query.adjust==='1');await nextTick()
 if(version!==selectionRouteVersion)return
 const row=document.querySelector<HTMLElement>('[data-storage-disk="'+CSS.escape(id)+'"]');row?.scrollIntoView({block:'center'});if(!drawerOpen.value)row?.querySelector<HTMLButtonElement>('.sw-disk-label')?.focus({preventScroll:true})
}
watch(()=>route.query['table-scene'],value=>{if(['gpt','mbr','unknown'].includes(String(value))){const d=findPart(String(route.query.part||''))?.disk||selected.value?.disk||drive('sdd');if(d)d.partitionTable=value as 'gpt'|'mbr'|'unknown'}},{immediate:true})
watch([()=>route.query.disk,()=>route.query.part,()=>route.query.adjust],()=>{if(selectionRouteMounted)void applyRouteSelection()})
// A removed resource cannot leave a stale selection or imply a different partition.
watch(()=>[...workbench.drives,...arrayDrives.value].map(d=>d.id+':'+d.parts.map(p=>p.id).join(',')).join('|'),()=>{
 if(diskId.value){const d=[...workbench.drives,...arrayDrives.value].find(d=>d.id===diskId.value);if(d)partId.value=d.parts[0]?.id||'';else clearSelection()}
 else if(partId.value&&!findPart(partId.value)){const d=flowDisk.value;if(d&&workbench.drives.includes(d))selectDisk(d.id,false);else clearSelection()}
})
function locateStorage(event:Event){const detail=(event as CustomEvent).detail;if(detail?.part){select(String(detail.part))}}
onMounted(()=>{selectionRouteMounted=true;window.addEventListener('quickstart-storage-open',locateStorage);void applyRouteSelection();document.addEventListener('keydown',keydown);document.addEventListener('click',closeMoreOutside)})
onUnmounted(()=>{window.removeEventListener('quickstart-storage-open',locateStorage);document.removeEventListener('keydown',keydown);document.removeEventListener('click',closeMoreOutside);releaseModalScroll?.()})
</script>
<style src="./storageWorkbenchPrototype.css"></style>
<style src="./storageWorkspaceNavigationPrototype.css"></style>
