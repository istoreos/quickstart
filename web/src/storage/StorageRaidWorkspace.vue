<template>
  <section data-storage-raid>
    <div :inert="opened||recoveryOpen">
      <header class="storage-section-title"><div><h2>{{ $gettext('RAID 阵列') }}</h2><p class="storage-muted">查看阵列状态与成员；分区和卷在硬盘与分区中设置。</p></div><div class="storage-pool-tools"><button :disabled="!!writeReason('autofix')" :title="writeReason('autofix')" @click="open('autofix',undefined,$event)">{{ $gettext('扫描恢复') }}</button><button class="storage-primary-link" :disabled="!!writeReason('create')" :title="writeReason('create')" @click="open('create',undefined,$event)">{{ $gettext('＋ 创建阵列') }}</button></div></header>
      <p v-if="pendingKey&&submissionInFlight" class="storage-raid-progress" role="status">{{ pendingOperationLabel }}{{ pendingContext?.target?' · '+pendingContext.target:'' }}：正在等待服务器返回，请勿重复提交。</p>
      <StoragePendingSubmission v-else-if="pendingKey" :key="pendingKey" :submission-key="pendingKey" :operation-label="pendingOperationLabel" :target-label="pendingContext?.target" detailed @found-details="onPendingFound" @cancelled="onPendingCancelled" />
      <div v-if="recentMessage" :class="recentResult?.kind==='succeeded'&&!recentNeedsReview?'storage-raid-complete':'storage-raid-progress'" role="status"><span>{{ recentMessage }}</span> <button v-if="recentNeedsReview" @click="refreshRaidStatus">重新检测</button><router-link v-else-if="recentResult?.kind==='succeeded'" :to="{path:'/storage',query:{tab:'jobs'}}">查看任务记录</router-link></div>
      <p v-if="state.listError" class="storage-notice" role="status">{{ state.listError }} · {{ $gettext('保留上次阵列记录，暂停修改。') }}</p>
      <p v-if="baseReason&&!pendingKey" class="storage-notice">{{ baseReason }}</p>
      <p v-if="writeReason('create') && writeReason('create')!==baseReason" class="storage-muted">{{ $gettext('创建 RAID') }}：{{ writeReason('create') }}</p>
      <div v-if="!displayArrays.length" class="storage-empty storage-raid-empty"><span class="storage-raid-icon" aria-hidden="true">▤</span><h3>{{ $gettext(state.loading?'正在读取阵列…':state.listError?'当前阵列尚未核实':'还没有可见的 RAID 阵列') }}</h3><p>{{ $gettext(state.loading?'请稍候。':state.listError?'保留上次信息，读取恢复前暂停修改。':'可以使用多块可用硬盘创建阵列；已有阵列未显示时，先尝试扫描恢复。') }}</p><div v-if="!state.loading&&!state.listError"><button :disabled="!!writeReason('autofix')" @click="open('autofix',undefined,$event)">扫描恢复</button><button class="storage-primary-link" :disabled="!!writeReason('create')" @click="open('create',undefined,$event)">创建阵列</button></div></div>
      <article v-for="array in displayArrays" :key="array.path" :data-array-path="array.path" class="storage-raid-card">
        <header><div class="storage-raid-identity"><span class="storage-raid-icon" aria-hidden="true">▤</span><div><h3>{{ array.name }} <small>{{ array.level==='linear'?'JBOD':array.level.toUpperCase() }}</small></h3><p>{{array.path}}</p></div></div><div class="storage-raid-card-status"><span class="storage-status" :class="{'storage-raid-ok':raidStatus(array)==='正常'}">{{ $gettext(raidStatus(array)) }}</span><button aria-label="管理阵列" @click="openDetail(array,$event)">管理阵列 <span aria-hidden="true">›</span></button></div></header>
        <div class="storage-raid-card-content"><section class="storage-raid-capacity"><span class="storage-raid-label">阵列容量</span><strong>{{array.size||'未知'}}</strong><div v-if="arrayKnown(array)&&mountedFiles(array).length" class="storage-raid-usage"><i :style="{width:Math.max(0,Math.min(100,Number(array.usage)||0))+'%'}"></i></div><p class="storage-muted storage-raid-used-label"><span>{{!arrayKnown(array)?'文件占用尚未核实':mountedFiles(array).length?'文件已用 '+(array.used||'尚未核实'):'分区后可设置文件或存储池'}}</span><span v-if="arrayKnown(array)&&mountedFiles(array).length&&Number.isFinite(Number(array.usage))">{{Math.round(Number(array.usage))}}%</span></p></section><section class="storage-raid-members"><span class="storage-raid-label">硬盘成员 <small>{{array.members.length}}<template v-if="expectedMembers(array)"> / {{expectedMembers(array)}}</template> 块</small></span><div><button v-for="member in array.members" :key="member" @click="openMemberDetail(array,member,$event)"><strong>{{member.replace('/dev/','')}}</strong><small>{{memberResource(member)?'查看成员详情 ›':'成员位置待核实 ›'}}</small></button></div></section><section class="storage-raid-files"><span class="storage-raid-label">阵列空间</span><template v-if="mountedFiles(array).length"><strong v-for="part in mountedFiles(array)" :key="part.path+'@'+part.mountPoint">{{part.mountPoint}}<small>{{part.filesystem?.toUpperCase()||'文件系统待核实'}} · 已挂载</small></strong></template><strong v-else>{{arrayPartitions(array).length?arrayPartitions(array).length+' 个分区 · 可继续设置用途':arrayDevice(array)?'尚未分区 · 可创建一个或多个分区':'布局尚未核实'}}</strong><button class="storage-text-action" :disabled="!arrayDevice(array)" @click="openStorageDetail(array,$event)">管理阵列空间 ›</button></section></div>
        <p v-if="array.rebuildStatus" class="storage-raid-note">{{array.rebuildStatus}}</p><p v-else-if="array.status.includes('degraded')" class="storage-raid-note">成员缺失，当前保护能力降低。请核对硬盘连接后恢复成员。</p><p v-if="!state.arrays.some(a=>a.path===array.path)" class="storage-raid-note">原有管理接口尚未核实，暂停修改。</p><footer><span>{{array.status.includes('degraded')?'成员缺失 · 当前保护能力降低':['raid0','jbod','linear'].includes(array.level)?'性能或容量优先 · 不提供数据冗余':'冗余存储 · 仍需独立备份'}}</span><button v-if="array.status.includes('degraded')" class="storage-primary-link" :disabled="!!writeReason('recover',array)" @click="open('recover',array,$event)">恢复成员</button></footer>
      </article>
      <details class="storage-secondary-records" data-raid-recovery-tools><summary>了解 RAID 与使用须知</summary><p>RAID 使用多块硬盘组成一个存储空间，不能代替独立备份。已有阵列未显示时，可以先只读识别，再按 UUID 恢复。</p><StorageRaidDiscovery /><StorageRaidRecovery :can-manage="query.state.readState==='fresh'&&!!query.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready')" :tools-ready="!!query.state.snapshot?.capabilities.some(c=>c.feature==='raid'&&c.state==='ready')" @modal="recoveryOpen=$event" @settled="controller.refresh();emit('settled')" />
</details>
    </div>
    <Teleport to="body">
      <div v-if="opened" class="storage-workbench storage-shade storage-raid-shade" :class="{'storage-raid-create-shade':draft?.action==='create'}" @click.self="close()" @keydown="onKey">
        <aside ref="dialog" class="storage-drawer" :class="{'storage-raid-create-drawer':draft?.action==='create'}" role="dialog" aria-modal="true" :aria-busy="busy" aria-labelledby="storage-raid-title" tabindex="-1">
          <header v-if="draft?.action==='create'" class="storage-raid-create-header"><div><small>RAID / 存储管理</small><h2 id="storage-raid-title">创建 RAID 阵列</h2><p>选择级别与成员，再核对本次操作的影响。</p><nav class="storage-raid-steps" aria-label="创建阵列步骤"><span :class="{active:!approval,done:!!approval}"><i>1</i>选择配置</span><b>—</b><span :class="{active:!!approval}"><i>2</i>核对并执行</span></nav></div><button :aria-label="$gettext('关闭 RAID 详情')" @click="close()">×</button></header>
          <header v-else><h2 id="storage-raid-title">{{ drawerTitle }}</h2><button :aria-label="$gettext('关闭 RAID 详情')" @click="close()">×</button></header>
          <div class="storage-drawer-body">
            <template v-if="detailPath&&managedArray">
              <span class="storage-overview-identity">{{managedArray.path}}</span><h2>{{managedArray.name}}</h2><span class="storage-status" :class="{'storage-raid-ok':raidStatus(managedArray)==='正常'}">{{raidStatus(managedArray)}} · {{managedArray.level.toUpperCase()}}</span>
              <template v-if="detailView==='member'">
                <nav class="storage-raid-relation" aria-label="成员与阵列关系"><span>物理硬盘</span><b>›</b><span>成员分区</span><b>›</b><span>RAID 阵列</span></nav>
                <div class="storage-raid-object"><span class="storage-raid-icon" aria-hidden="true">▤</span><div><h3>{{detailMember.replace('/dev/','')}}</h3><p>{{detailMember}} · 当前阵列成员</p></div></div>
                <dl><dt>所属阵列</dt><dd>{{managedArray.name}} · {{managedArray.level.toUpperCase()}}</dd><dt>成员设备</dt><dd>{{detailMember}}</dd><dt>物理位置</dt><dd>{{memberResource(detailMember)?.currentPath||'尚未核实'}}</dd><dt>阵列状态</dt><dd>{{raidStatus(managedArray)}}</dd></dl>
                <div class="storage-raid-context"><strong>仍在 RAID 阵列上下文中</strong><p>这里先查看成员与阵列的关系。需要核对温度、序列号或物理位置时，再前往硬盘与分区。</p></div>
                <button class="storage-section-link storage-raid-context-action" :disabled="!memberResource(detailMember)" @click="locateMember(detailMember)"><span><strong>在磁盘管理中定位</strong><small>查看物理硬盘、健康状态和分区位置</small></span><span aria-hidden="true">›</span></button>
              </template>
              <template v-else-if="detailView==='storage'">
                <nav class="storage-raid-relation" aria-label="阵列与分区关系"><span>成员硬盘</span><b>›</b><span>RAID 阵列</span><b>›</b><span>分区</span><b>›</b><span>文件或存储池</span></nav>
                <section class="storage-raid-storage-summary"><div><span>阵列设备</span><strong>{{managedArray.path}}</strong></div><div><span>当前布局</span><strong>{{arrayDevice(managedArray)?arrayPartitions(managedArray).length+' 个分区':'尚未核实'}}</strong></div><div class="wide"><span>已挂载的文件</span><strong>{{mountedFiles(managedArray).map(item=>item.mountPoint).join('、')||'暂无'}}</strong></div></section>
                <div class="storage-raid-context"><strong>{{arrayPartitions(managedArray).length?'继续管理阵列分区':'下一步：创建阵列分区'}}</strong><p>在统一的硬盘与分区页面，可以默认创建一个分区，也可以创建多个；文件系统和存储池都使用阵列分区。</p></div>
                <button class="storage-section-link storage-raid-context-action" :disabled="!arrayDevice(managedArray)" @click="locateRaidStorage(managedArray)"><span><strong>前往硬盘与分区</strong><small>查看阵列空间并规划分区</small></span><span aria-hidden="true">›</span></button>
              </template>
              <template v-else-if="detailView==='technical'">
                <p class="storage-muted">{{detailPath}} · {{managedArray.level.toUpperCase()}}</p>
                <p v-if="detailLoading">正在读取 RAID 信息…</p>
                <pre class="storage-raid-detail">{{detail}}</pre>
                <details><summary>健康检测与维护记录</summary><StorageMaintenance v-if="maintenanceArray" :key="maintenanceArray.id" :resource="maintenanceArray" :can-manage="query.state.readState==='fresh'&&!!query.state.snapshot?.capabilities.some(c=>c.feature==='authorization'&&c.state==='ready')" :tools-ready="!!query.state.snapshot?.capabilities.some(c=>c.feature==='raid'&&c.state==='ready')" /></details>
              </template>
              <template v-else>
                <dl><dt>阵列容量</dt><dd>{{managedArray.size||'未知'}}</dd><dt>成员数量</dt><dd>{{managedArray.members.length}}<template v-if="expectedMembers(managedArray)"> / {{expectedMembers(managedArray)}}</template> 块</dd><dt>挂载位置</dt><dd>{{mountedFiles(managedArray).map(p=>p.mountPoint).join('、')||(arrayKnown(managedArray)?'未挂载':'尚未核实')}}</dd><dt>系统状态</dt><dd>{{managedArray.status||'尚未核实'}}</dd></dl>
                <section class="storage-raid-manage"><h3>管理阵列</h3><p v-if="baseReason||memberEditReason(managedArray)" class="storage-muted">{{baseReason||memberEditReason(managedArray)}}</p>
                  <div v-for="action in memberActions" :key="action"><button class="storage-section-link" :disabled="!!writeReason(action,managedArray)" :title="writeReason(action,managedArray)" @click="open(action,managedArray,$event)"><span><strong>{{raidActionNames[action]}}</strong><small>{{actionDescription(action)}}</small></span><span aria-hidden="true">›</span></button><p v-if="writeReason(action,managedArray)&&writeReason(action,managedArray)!==baseReason&&writeReason(action,managedArray)!==memberEditReason(managedArray)&&!(action==='recover'&&!managedArray.status.includes('degraded'))" class="storage-muted">{{writeReason(action,managedArray)}}</p></div>
                  <button class="storage-section-link" @click="detailView='technical'"><span><strong>技术详情</strong><small>查看当前 RAID 设备的原始信息</small></span><span aria-hidden="true">›</span></button>
                </section>
                <button class="storage-text-action storage-danger" :disabled="!!writeReason('delete',managedArray)" @click="open('delete',managedArray,$event)">{{raidActionNames.delete}}</button><p v-if="writeReason('delete',managedArray)&&writeReason('delete',managedArray)!==baseReason" class="storage-muted">{{writeReason('delete',managedArray)}}</p><div v-if="arrayPartitions(managedArray).length" class="storage-raid-context"><strong>删除阵列前还有 {{arrayPartitions(managedArray).length}} 个分区</strong><p>请先核对并保留所需文件，再到硬盘与分区中逐个删除阵列分区。完成后返回这里删除 RAID；成员磁盘上的 RAID 元数据会在最后一步清除。</p><button class="storage-section-link storage-raid-context-action" :disabled="!arrayDevice(managedArray)||!!baseReason" @click="locateRaidStorage(managedArray)"><span><strong>前往阵列分区管理</strong><small>定位 {{managedArray.path}}，查看并处理现有分区</small></span><span aria-hidden="true">›</span></button></div><p class="storage-muted">任务结束不代表内核同步结束；RAID 不能代替独立备份。</p>
              </template>
            </template>
            <template v-else-if="draft">
              <p v-if="error" class="storage-notice" role="alert">{{ error }}</p>
              <template v-if="!approval">
                <p v-if="draft.array">{{ draft.array.name }} · {{ draft.array.path }} · {{ draft.array.level }}</p>
                <template v-if="draft.action==='create'"><div class="storage-raid-section-heading"><h3>{{ $gettext('选择 RAID 级别') }}</h3><span>当前：{{raidLevels.find(level=>level.value===draft?.level)?.title}}</span></div><div class="storage-raid-levels"><label v-for="level in raidLevels" :key="level.value" :class="{selected:draft.level===level.value,disabled:!!levelReason(level.value)}"><input v-model="draft.level" type="radio" name="raid-level" :value="level.value" :disabled="!!levelReason(level.value)" :aria-label="level.title"><span><strong>{{level.title}}</strong><small>{{levelReason(level.value)||$gettext('至少')+' '+level.minimumMembers+' '+$gettext('块硬盘')}}</small></span></label></div><p class="storage-muted">{{ $gettext(raidLevels.find(l=>l.value===draft?.level)?.description || '') }}</p></template>
                <template v-if="['create','add','recover'].includes(draft.action)">
                  <div class="storage-raid-section-heading"><h3>{{ $gettext(draft.action==='create'?'选择硬盘成员':'选择硬盘') }}</h3><span v-if="draft.action==='create'">已选 {{draft.selected.length}} 块 / 至少 {{createMinimum}} 块</span></div><p v-if="draft.action!=='recover'&&state.candidatesLoading">{{ $gettext('正在读取候选成员…') }}</p><p v-if="draft.action!=='recover'&&state.candidateError" class="storage-notice">{{ state.candidateError }}</p><button v-if="draft.action!=='recover'&&state.candidateError" @click="controller.candidates()">{{ $gettext('重新读取候选成员') }}</button>
                  <div class="storage-raid-member-options"><label v-for="candidate in candidateOptions" :key="candidate.path" :class="{selected:draft.action==='create'?draft.selected.includes(candidate.path):draft.member===candidate.path}"><input v-if="draft.action==='create'" v-model="draft.selected" type="checkbox" :value="candidate.path" :aria-label="candidate.name+' '+candidate.path"><input v-else v-model="draft.member" type="radio" :value="candidate.path" :aria-label="candidate.name+' '+candidate.path"><span class="storage-raid-icon" aria-hidden="true">▤</span><span><strong>{{candidate.model||candidate.name}}</strong><small>{{candidate.path}}</small></span><b>{{candidate.sizeStr}}</b></label></div>
                  <StorageRaidReplacement v-if="draft.action==='recover'||draft.action==='add'" :key="qualificationRevision" :array-path="draft.array?.path||''" :candidate-path="draft.member||''" @finding="onReplacementFinding" />
                  <p v-if="(draft.action==='recover'||!state.candidatesLoading&&!state.candidateError)&&!candidateOptions.length">{{ $gettext('没有可用的候选硬盘。') }}</p><p class="storage-muted">{{ draft.action==='create'?'只显示没有分区、文件系统或其他模块占用的硬盘；下一步会再次核对来源和影响。':draft.action==='recover'?'旧成员和新硬盘会自动识别；执行前还需核对硬盘身份。':'加入前还需核对硬盘身份和影响。' }}</p>
                </template>
                <template v-if="draft.action==='remove'"><h3>{{ $gettext('选择当前成员') }}</h3><div class="storage-raid-member-options"><label v-for="member in draft.array?.members||[]" :key="member" :class="{selected:draft.member===member}"><input v-model="draft.member" type="radio" :value="member"><span class="storage-raid-icon" aria-hidden="true">▤</span><span><strong>{{member.replace('/dev/','')}}</strong><small>当前阵列成员</small></span></label></div><p>{{ $gettext('移除成员沿用现有规则，不会缩小阵列容量。') }}</p></template>
                <p v-if="draft.action==='delete'">{{ $gettext('删除阵列并清除选定成员的 RAID 元数据；阵列上的文件将无法继续通过此阵列访问。已有文件系统必须先卸载。') }}</p>
                <p v-if="draft.action==='autofix'">{{ $gettext('扫描当前 RAID 成员，保存发现的阵列配置并重新组装。这会修改系统配置和阵列状态，请在下一步核对实际成员。') }}</p>
                <div v-if="busy" class="storage-raid-wait" role="status" aria-live="polite"><span class="storage-raid-spinner" aria-hidden="true"></span><span><strong>正在核对硬盘与阵列</strong><small>完成后会显示操作范围和确认按钮。</small></span></div>
                <button v-if="draft.action!=='create'" class="storage-primary-link storage-raid-next" :disabled="nextDisabled" @click="prepare"><span v-if="busy" class="storage-raid-spinner" aria-hidden="true"></span>{{ $gettext(busy?'正在核对…':'核对操作与影响') }}</button><p v-if="writeReason(draft.action,draft.array)" class="storage-muted">{{ writeReason(draft.action,draft.array) }}</p>
              </template>
              <template v-else>
                <h3>{{ $gettext(draft.action==='create'?'核对阵列配置':draft.action==='recover'?'核对恢复方式':'本次操作与来源') }}</h3><p>{{ $gettext(raidActionNames[draft.action]) }} · {{ draft.action==='create'?draft.level.toUpperCase():draft.array?.path||$gettext('扫描全部已发现成员') }}</p><div v-if="draft.action==='recover'" class="storage-raid-recovery-summary"><span>所选硬盘</span><strong>{{draft.member}}</strong><span>检测结果</span><strong>{{approval.effect==='raid/recover-existing'?'原阵列成员 · 保留分区':'新硬盘 · 清空整盘'}}</strong><span>接下来</span><strong>{{approval.effect==='raid/recover-existing'?'核对成员后重新加入':'建立成员分区后加入阵列'}}</strong></div><p class="storage-notice">{{ $gettext(impactText) }}</p><details v-if="draft.action==='recover'&&approval.effect!=='raid/recover-existing'" class="storage-raid-layout-detail"><summary>查看成员分区布局</summary><p>新盘前 32 MiB 的旧内容会被清除，成员分区从 16 MiB 开始；这不会保留旧数据，也不是安全擦除。</p></details>
                <article v-for="resource in approval.check.resources" :key="resource.id" class="storage-resource-card"><strong>{{ resource.name }} · {{ resource.currentPath }}</strong><p>{{ resource.model }} · {{ resource.identity.serial || resource.identity.wwn || resource.identity.key }}</p><p>{{ capacityLabel(resource.capacity?.blockBytes) }} · {{ resource.filesystem }}</p><p v-if="resource.mounts?.length">{{ $gettext('挂载') }}：{{ resource.mounts.join('、') }}</p></article>
                <p class="storage-muted">{{ $gettext('加入后仍需等待重建完成。若任务中途失败，请查看已完成步骤和当前阵列状态，再决定下一步。') }}</p><p>{{ $gettext('本次核对有效至') }}：{{ new Date(approval.expiresAt).toLocaleTimeString() }}</p>
                <label v-if="draft.action==='delete'" class="storage-raid-field">{{ $gettext('请输入阵列名称以确认删除') }}：{{ draft.array?.name }}<input v-model="deleteName" :aria-label="$gettext('阵列名称确认')" autocomplete="off" spellcheck="false"></label>
                <label class="storage-raid-choice"><input v-model="acknowledged" type="checkbox">{{draft.action==='recover'&&approval.effect!=='raid/recover-existing'?'我已核对 '+draft.member+'，确认可以清空这块硬盘。':$gettext('我已核对上述来源与影响，确认执行本次操作。')}}</label>
                <div v-if="draft.action!=='create'" class="storage-raid-actions"><button :disabled="busy" @click="edit">{{ $gettext('返回修改') }}</button><button :disabled="!acknowledged||(draft.action==='delete'&&deleteName!==draft.array?.name)||busy||!!pendingKey||!!writeReason(draft.action,draft.array)" @click="apply">{{ $gettext('确认执行') }}</button></div>
              </template>
            </template>
          </div><footer v-if="draft?.action==='create'" class="storage-raid-create-footer"><button :disabled="busy" @click="approval?edit():close()">{{ approval?'返回修改':'取消' }}</button><button class="storage-primary-link" :disabled="approval?busy||!acknowledged||!!pendingKey||!!writeReason(draft.action,draft.array):nextDisabled" @click="approval?apply():prepare()">{{ approval?'创建阵列':busy?'正在核对…':'核对配置 ›' }}</button></footer><footer v-else><button @click="drawerBack()">{{ $gettext(detailView!=='array'&&!draft?'返回阵列详情':'返回') }}</button><router-link v-if="draft" :to="{path:'/storage',query:{tab:'jobs'}}" @click="close(true)">{{ $gettext('任务记录') }}</router-link></footer>
        </aside>
      </div>
    </Teleport>
  </section>
</template>
<script setup lang="ts">
import StorageRaidReplacement from './StorageRaidReplacement.vue'
import StorageRaidRecovery from './StorageRaidRecovery.vue'
import StorageMaintenance from './StorageMaintenance.vue'
import {computed,nextTick,onBeforeUnmount,onMounted,reactive,ref,watch} from 'vue'
import {useRouter} from 'vue-router'
import {useGettext} from '/@/plugins/i18n'
import request from '/@/request'
import {useStorageQuery} from './useStorageQuery'
import {storageReviewKey,capacityLabel} from './types'
import StoragePendingSubmission from './StoragePendingSubmission.vue'
import StorageRaidDiscovery from './StorageRaidDiscovery.vue'
import {createRaidController,createRaidState,raidArrayReviewKey,retainedRaidRecords,raidFileStorage,newRaidDraft,buildRaidBody,prepareRaid,readRaidPendingReceipt,saveRaidPending,settleRejectedRaidSubmission,raidSubmissionOutcome,type RaidDraft,type RaidApproval,type RaidPendingReceipt} from './raidController'
import {raidLevels,raidStatus,memberEditReason,raidActionNames,raidRefreshMilliseconds,type RaidAction} from './raidRules'
const emit=defineEmits<{modal:[open:boolean];settled:[]}>(),{$gettext}=useGettext(),router=useRouter(),query=useStorageQuery()
const initialPending=readRaidPendingReceipt()
const state=reactive(createRaidState()),controller=createRaidController(request.Raid,state),draft=ref<RaidDraft>(),approval=ref<RaidApproval>(),approvalBody=ref<Record<string,unknown>>(),acknowledged=ref(false),deleteName=ref(''),busy=ref(false),error=ref(''),pendingKey=ref(initialPending?.key||''),pendingContext=ref<RaidPendingReceipt|undefined>(initialPending),submissionInFlight=ref(false)
const recentResult=ref<{kind:'succeeded'|'released';action?:RaidAction;target:string}>()
const pendingOperationLabel=computed(()=>pendingContext.value?.action?raidActionNames[pendingContext.value.action]:'RAID 操作')
const recentNeedsReview=computed(()=>recentResult.value?.kind==='succeeded'&&recentResult.value.action==='delete'&&(state.listError||query.state.readState!=='fresh'||state.arrays.some(array=>array.path===recentResult.value?.target)||!!query.state.snapshot?.resources.some(resource=>resource.kind==='md'&&resource.currentPath===recentResult.value?.target)))
const recentMessage=computed(()=>{
  const result=recentResult.value
  if(!result)return ''
  if(result.kind==='released')return state.loading||query.state.updating?'待确认标识已解除，正在重新读取阵列状态…':'待确认标识已解除；请以当前阵列列表为准。'
  if(result.action==='delete'){
    if(state.loading||query.state.updating)return `${result.target} 删除操作已完成，正在刷新阵列状态…`
    if(recentNeedsReview.value)return `${result.target} 删除操作已完成，但设备状态尚未核实；请重新检测。`
    return `${result.target} 已删除，阵列列表已更新。`
  }
  return `${result.action?raidActionNames[result.action]:'RAID 操作'}已完成，阵列状态已刷新。`
})
const displayArrays=computed(()=>retainedRaidRecords(state.arrays,query.state.snapshot?.resources||[]))
const arrayDevice=(array:Disksinfo)=>query.state.snapshot?.resources.find(r=>r.kind==='md'&&r.currentPath===array.path)
const arrayPartitions=(array:Disksinfo)=>query.state.snapshot?.resources.filter(r=>r.kind==='partition'&&r.parents.includes(arrayDevice(array)?.id||''))||[]
const mountedFiles=(array:Disksinfo)=>raidFileStorage(array,query.state.snapshot).mounts
const arrayKnown=(array:Disksinfo)=>!state.listError&&state.arrays.some(a=>a.path===array.path)&&raidFileStorage(array,query.state.snapshot).known
const memberResource=(path:string)=>query.state.snapshot?.resources.find(r=>['disk','partition'].includes(r.kind)&&r.currentPath===path)
// The legacy create-list deliberately excludes disks with RAID partitions. A
// returning member has such a partition, so recovery must use live inventory.
// The read-only replacement endpoint then decides whether it is an old member
// or a new disk; the UI never silently changes a returning member into a wipe.
const candidateOptions=computed(()=>{
  if(draft.value?.action!=='recover')return state.candidates
  const resources=query.state.snapshot?.resources||[]
  const active=new Set(resources.filter(r=>r.kind==='partition'&&draft.value?.array?.members.includes(r.currentPath)).flatMap(r=>r.parents))
  return resources.filter(r=>r.kind==='disk'&&r.readState==='fresh'&&!r.protected&&!r.readOnly&&!active.has(r.id)).map(r=>({path:r.currentPath,name:r.name,model:r.model||'',sizeStr:capacityLabel(r.capacity.blockBytes)}))
})
function locateMember(path:string){const resource=memberResource(path);if(resource){close(true);void router.push({path:'/storage',query:{tab:'disks',resource:resource.id}})}}
type ReplacementFinding={candidatePath:string;branch:'existing-member'|'new-member';eligible:boolean;reasons:string[];warnings?:string[]}
const recoveryOpen=ref(false),replacementReason=ref(''),replacementFinding=ref<ReplacementFinding>(),qualificationRevision=ref(0),backPath=ref('')
function onReplacementFinding(value:ReplacementFinding|undefined,reason:string){
  if(!draft.value||!['recover','add'].includes(draft.value.action))return
  replacementFinding.value=value?.candidatePath===draft.value.member?value:undefined
  replacementReason.value=reason
  if(value?.eligible)error.value=''
  // The read-only qualification chooses the old-member branch; the user never
  // guesses whether it is safe to erase a returning disk.
  draft.value.checkRaidPartition=draft.value.action==='recover'&&replacementFinding.value?.branch==='existing-member'
  if(draft.value.action==='add'&&replacementFinding.value?.branch==='existing-member')replacementReason.value='已有 RAID 成员不能作为扩充新盘；请使用恢复成员。'
}
function expectedMembers(array:Disksinfo){const raw=query.state.snapshot?.resources.find(r=>r.kind==='md'&&r.currentPath===array.path)?.details?.mdRaidDevices;const count=Number(raw);return Number.isInteger(count)&&count>0?count:0}
const memberActions:RaidAction[]=['add','remove','recover']
const maintenanceArray=computed(()=>query.state.snapshot?.resources.find(r=>r.kind==='md'&&r.currentPath===detailPath.value))
type RaidDetailView='array'|'member'|'storage'|'technical'
const dialog=ref<HTMLElement>(),detailPath=ref(''),detail=ref(''),detailLoading=ref(false),detailView=ref<RaidDetailView>('array'),detailMember=ref(''),opened=computed(()=>!!draft.value||!!detailPath.value)
const managedArray=computed(()=>displayArrays.value.find(a=>a.path===detailPath.value))
const drawerTitle=computed(()=>draft.value?$gettext(raidActionNames[draft.value.action]):detailView.value==='member'?$gettext('成员详情'):detailView.value==='storage'?$gettext('阵列空间'):detailView.value==='technical'?$gettext('技术详情'):$gettext('阵列详情'))
const createMinimum=computed(()=>raidLevels.find(level=>level.value===draft.value?.level)?.minimumMembers||2)
const draftSelectionReady=computed(()=>{
  if(!draft.value)return false
  if(draft.value.action==='create')return draft.value.selected.length>=createMinimum.value
  if(['add','remove','recover'].includes(draft.value.action))return !!draft.value.member
  return true
})
const nextDisabled=computed(()=>!draft.value||busy.value||!draftSelectionReady.value||!!writeReason(draft.value.action,draft.value.array)||(['create','add'].includes(draft.value.action)&&(state.candidatesLoading||!!state.candidateError))||(['add','recover'].includes(draft.value.action)&&(!replacementFinding.value||replacementFinding.value.candidatePath!==draft.value.member||!replacementFinding.value.eligible))||!!replacementReason.value)
let disposed=false,generation=0,aborter:AbortController|undefined,timer:ReturnType<typeof setTimeout>|undefined,returnFocus:HTMLElement|undefined,overflow='',ownsFocus=false
const baseReason=computed(()=>{
  if(pendingKey.value)return $gettext('上次提交结果尚未确认，请先查询原任务。')
  if(state.listError)return $gettext('阵列列表读取失败，请先刷新。')
  if(query.state.error||query.state.readState!=='fresh')return $gettext('当前库存尚未核实，请先重新检测。')
  return capabilityReason('authorization')||capabilityReason('raid')
})
function capabilityReason(feature:string){const cap=query.state.snapshot?.capabilities.find(c=>c.feature===feature);return cap?.state==='ready'?'':cap?.message||$gettext('能力尚未确认')+'：'+feature}
function levelReason(level:string){return capabilityReason('raid:'+(level==='jbod'?'linear':level))}
function actionDescription(action:RaidAction){
  if(action==='add')return $gettext('加入新硬盘，提高容量或冗余能力')
  if(action==='remove')return $gettext('从阵列中安全移除一个现有成员')
  if(action==='recover')return $gettext('核对返回的旧盘，或选择新盘替换')
  return ''
}
function writeReason(action:RaidAction,array?:Disksinfo){
  if(baseReason.value)return baseReason.value
  if(array&&!state.arrays.some(a=>a.path===array.path))return $gettext('原有管理接口尚未核实该阵列，请先刷新。')
  if(action==='create')return (draft.value?.action==='create'?levelReason(draft.value.level):raidLevels.some(level=>!levelReason(level.value))?'':$gettext('尚未确认任何可用的 RAID 级别。'))||capabilityReason('partition')
  if(action==='autofix'&&query.state.snapshot?.resources.some(r=>r.kind==='md'&&r.mounts?.length))return $gettext('已有阵列挂载中；扫描恢复需先卸载。掉盘请使用恢复成员。')
  if(action==='recover'&&array&&!array.status.includes('degraded'))return $gettext('成员完整，无需恢复。')
  if((action==='add'||action==='remove')&&array&&memberEditReason(array))return $gettext(memberEditReason(array))
  if(action==='add')return capabilityReason('partition')
  if(action==='recover'&&draft.value?.member&&replacementFinding.value?.branch==='new-member')return capabilityReason('partition')
  if(action==='delete'&&array&&arrayPartitions(array).length)return $gettext('请先到硬盘与分区中释放用途并删除阵列分区。')
  if(action==='delete'&&array?.childrens?.some(p=>p.mountPoint))return $gettext('请先卸载阵列文件系统。')
  return ''
}
const impactText=computed(()=>{
  if(!draft.value)return ''
  switch(draft.value.action){
    case 'create':return '清空全部选中硬盘的分区并建立阵列；原硬盘文件将丢失。阵列创建后，到“硬盘与分区”为阵列创建一个或多个分区，再选择文件系统或存储池。'
    case 'add':return '清空新硬盘后加入阵列并扩充成员数；不会自动扩容已有文件系统。'
    case 'remove':return '将所选成员标记失效并从阵列移除；不会缩小阵列容量。请核对当前冗余状态。'
    case 'recover':{
      const existing=approval.value?.effect==='raid/recover-existing'
      return existing?'保留所选旧盘的成员分区，核对身份后重新加入；加入后仍需等待重建。':'清空所选新硬盘，建立成员分区后加入；加入后仍需等待重建。'
    }
    case 'delete':return '停止本次确认的阵列并清除这些成员的 RAID 元数据，仅移除该阵列的保存配置；不承诺恢复文件。'
    case 'autofix':return '扫描并恢复上述已发现的 RAID 成员，保存配置并重新组装；保留无关的已有配置，不代表冗余检查已完成。'
  }
})
function focus(event?:Event){if(!ownsFocus){returnFocus=event?.currentTarget as HTMLElement|undefined;overflow=document.body.style.overflow;document.body.style.overflow='hidden';ownsFocus=true}void nextTick(()=>dialog.value?.focus())}
function open(action:RaidAction,array?:Disksinfo,event?:Event){if(writeReason(action,array))return;recentResult.value=undefined;backPath.value=detailPath.value;edit();draft.value=newRaidDraft(action,array);detailPath.value='';detailView.value='array';detailMember.value='';focus(event);if(['create','add'].includes(action))void controller.candidates()}
async function openDetail(array:Disksinfo,event?:Event,view:RaidDetailView='array',member=''){edit();draft.value=undefined;detailPath.value=array.path;detailView.value=view;detailMember.value=member;detail.value='';detailLoading.value=true;focus(event);const current=++generation;try{const data=await controller.detail(array.path);if(current===generation&&!disposed)detail.value=data}catch(e){if(current===generation&&!disposed)detail.value=String(e)}finally{if(current===generation&&!disposed)detailLoading.value=false}}
function openMemberDetail(array:Disksinfo,member:string,event?:Event){void openDetail(array,event,'member',member)}
function openStorageDetail(array:Disksinfo,event?:Event){void openDetail(array,event,'storage')}
function locateRaidStorage(array:Disksinfo){const resource=arrayDevice(array);if(resource){close(true);void router.push({path:'/storage',query:{tab:'disks',resource:resource.id}})}}
function edit(){replacementReason.value='';replacementFinding.value=undefined;qualificationRevision.value++;generation++;aborter?.abort();approval.value=undefined;approvalBody.value=undefined;acknowledged.value=false;deleteName.value='';error.value='';busy.value=false}
function drawerBack(){if(!draft.value&&detailView.value!=='array'){detailView.value='array';detailMember.value='';void nextTick(()=>dialog.value?.focus());return}close()}
function close(force=false){const parent=!force&&draft.value?backPath.value:'';edit();draft.value=undefined;backPath.value='';if(parent){detailPath.value=parent;detailView.value='array';detailMember.value='';void nextTick(()=>dialog.value?.focus());return}detailPath.value='';detailView.value='array';detailMember.value='';document.body.style.overflow=overflow;ownsFocus=false;void nextTick(()=>returnFocus?.focus())}
async function prepare(){if(!draft.value||nextDisabled.value)return;const current=++generation;busy.value=true;error.value='';aborter=new AbortController();try{const body=buildRaidBody(draft.value);const value=await prepareRaid(draft.value.action,body,aborter.signal);if(draft.value.action==='recover'&&((value.effect==='raid/recover-existing')!==(replacementFinding.value?.branch==='existing-member')))throw new Error('硬盘恢复方式已变化，请重新选择并核对。');if(current===generation&&!disposed){approval.value=value;approvalBody.value=body;acknowledged.value=false}}catch(e){if(current===generation&&!disposed)error.value=e instanceof Error?e.message:String(e)}finally{if(current===generation&&!disposed)busy.value=false}}
async function apply(){if(!draft.value||!approval.value||!approvalBody.value||busy.value||!acknowledged.value||(draft.value.action==='delete'&&deleteName.value!==draft.value.array?.name)||pendingKey.value||writeReason(draft.value.action,draft.value.array))return
  if(Date.now()>=Date.parse(approval.value.expiresAt)){edit();error.value=$gettext('核对已过期，请重新核对。');return}
  const bytes=crypto.getRandomValues(new Uint8Array(16)),key=Array.from(bytes,b=>b.toString(16).padStart(2,'0')).join(''),action=draft.value.action,body=approvalBody.value,ticket=approval.value.ticket
  const target=draft.value.array?.path||''
  pendingContext.value={key,action,target};pendingKey.value=key;submissionInFlight.value=true;saveRaidPending(key,{action,target});close(true)
  try{
    const result=await controller.submit(action,body,ticket,key)
    if(disposed)return
    const outcome=raidSubmissionOutcome(result)
    if(outcome==='succeeded')await finishSuccessful(action,target)
    else if(outcome==='rejected')await settleKnownRejection(key)
    // An incomplete reply is unknown. Keep the same key for read-only lookup.
  }
  catch(e){if(!disposed){const reply=(e as {response?:{data?:{success?:number;detail?:string;error?:string}}})?.response?.data;if(reply&&reply.success!==undefined&&reply.success!==0)await settleKnownRejection(key)}}
  finally{if(!disposed)submissionInFlight.value=false}
}
async function finishSuccessful(action:RaidAction,target:string){pendingKey.value='';pendingContext.value=undefined;saveRaidPending('');recentResult.value={kind:'succeeded',action,target};await Promise.all([controller.refresh(),query.refresh(true)]);emit('settled')}
async function settleKnownRejection(key:string){try{const result=await settleRejectedRaidSubmission(key);if(disposed||pendingKey.value!==key)return;if(result.cancelled)onPendingCancelled();else showTask(result.taskId)}catch{/* Keep the original key for manual query or cancellation. */}}
function clearPending(){pendingKey.value='';pendingContext.value=undefined;saveRaidPending('');void controller.refresh();void query.refresh(true);emit('settled')}
function onPendingCancelled(){clearPending();recentResult.value={kind:'released',target:''}}
function onPendingFound(task:{id:string;state?:string;plan?:{request?:{action?:string}}}){const action=task.plan?.request?.action?.replace(/^raid\//,'') as RaidAction|undefined;if(task.state==='succeeded'&&action&&['create','add','remove','recover','delete','autofix'].includes(action)&&!(action==='delete'&&!pendingContext.value?.target)){const target=pendingContext.value?.target||'';void finishSuccessful(action,target)}else showTask(task.id)}
function showTask(id:string){clearPending();close(true);void router.push({path:'/storage',query:{tab:'jobs',task:id}})}
async function refreshRaidStatus(){await Promise.all([controller.refresh(),query.refresh(true)])}
function onKey(event:KeyboardEvent){if(event.key==='Escape'){event.preventDefault();close()}else if(event.key==='Tab'){const items=Array.from(dialog.value?.querySelectorAll<HTMLElement>('button:not(:disabled),a[href],input:not(:disabled),select:not(:disabled),[tabindex="0"]')||[]),first=items[0],last=items[items.length-1];if(event.shiftKey&&(document.activeElement===first||document.activeElement===dialog.value)){event.preventDefault();last?.focus()}else if(!event.shiftKey&&document.activeElement===last){event.preventDefault();first?.focus()}}}
function schedule(){clearTimeout(timer);if(!disposed)timer=setTimeout(async()=>{if(!document.hidden)await controller.refresh();schedule()},raidRefreshMilliseconds)}
function visible(){if(!document.hidden)void controller.refresh()}
watch(()=>opened.value||recoveryOpen.value,value=>emit('modal',value))
watch(approval,()=>{if(opened.value)void nextTick(()=>dialog.value?.focus())})
watch(draft,()=>{if(approval.value)edit()},{deep:true})
watch([()=>storageReviewKey(query.state.snapshot),()=>query.state.readState],()=>{
 if(approval.value||busy.value){edit();error.value=$gettext('库存、能力或读取结果已变化，请重新核对操作与影响。')}
})
watch([()=>state.arrays,()=>state.listError],()=>{
 const currentDraft=draft.value
 if(!currentDraft?.array)return
 const latest=state.arrays.find(a=>a.path===currentDraft.array?.path)
 if(state.listError||!latest||raidArrayReviewKey(latest)!==raidArrayReviewKey(currentDraft.array)){
  edit()
  if(latest){currentDraft.array=latest;if(currentDraft.action==='remove'&&!latest.members.includes(currentDraft.member))currentDraft.member=''}
  error.value=$gettext('阵列成员、状态或读取结果已变化，请重新核对操作与影响。')
 }
})
onMounted(()=>{void controller.refresh();schedule();document.addEventListener('visibilitychange',visible)})
onBeforeUnmount(()=>{disposed=true;generation++;aborter?.abort();controller.dispose();clearTimeout(timer);document.removeEventListener('visibilitychange',visible);if(opened.value)document.body.style.overflow=overflow;emit('modal',false)})
defineExpose({refreshAll:()=>controller.refresh()})
</script>
<style scoped>
.storage-raid-actions{display:flex;gap:.6rem;flex-wrap:wrap;margin:1rem 0}.storage-raid-field{display:grid;gap:.5rem;margin:1rem 0}.storage-raid-field select{padding:.65rem;max-width:100%}.storage-raid-choice{display:flex;align-items:flex-start;gap:.6rem;padding:.75rem 0;overflow-wrap:anywhere}.storage-raid-choice input{flex:none;margin-top:.25rem}.storage-raid-detail{white-space:pre-wrap;overflow-wrap:anywhere;font-size:.85rem}.storage-raid-shade{z-index:1100;padding:0;max-width:none;margin:0}
.storage-raid-create-shade{align-items:center;justify-content:center;padding:24px}
.storage-raid-create-shade .storage-raid-create-drawer{width:min(700px,100%);height:min(792px,calc(100vh - 48px));max-height:calc(100vh - 48px);border-radius:12px;overflow:hidden;box-shadow:0 24px 60px #17223b55}
.storage-raid-create-drawer .storage-raid-create-header{align-items:flex-start;padding:24px 28px 18px}.storage-raid-create-header>div{min-width:0}.storage-raid-create-header small{font-size:10px;font-weight:600;color:var(--storage-muted)}.storage-raid-create-drawer .storage-raid-create-header h2{font-size:22px;margin:8px 0 2px}.storage-raid-create-header p{font-size:12px;color:var(--storage-muted);margin:0}.storage-raid-create-header .storage-raid-steps{margin:16px 0 0;padding:0;border:0}
.storage-raid-create-drawer .storage-drawer-body{padding:22px 28px}.storage-raid-create-drawer .storage-raid-create-footer{justify-content:flex-end;padding:16px 28px;border-bottom:0}.storage-raid-create-footer .storage-primary-link{min-width:94px}
.storage-raid-recovery-summary{display:grid;grid-template-columns:84px minmax(0,1fr);gap:9px 12px;align-items:baseline;margin:16px 0;padding:16px;border:1px solid var(--storage-line,#dce2eb);border-radius:9px;background:var(--storage-surface-soft,#f7f9fc);font-size:13px}.storage-raid-recovery-summary span{color:var(--storage-muted,#66748b)}.storage-raid-recovery-summary strong{overflow-wrap:anywhere;font-weight:600}.storage-raid-layout-detail{margin:12px 0;font-size:12px;color:var(--storage-muted,#66748b)}.storage-raid-layout-detail summary{cursor:pointer;color:var(--storage-primary,#5362de)}.storage-raid-layout-detail p{margin:7px 0 0;line-height:1.5}
.storage-raid-used-label{display:flex;align-items:center;justify-content:space-between;gap:12px}.storage-raid-used-label span:last-child{white-space:nowrap}
.storage-raid-progress,.storage-raid-complete{padding:12px 16px;margin:16px 0;border-radius:8px;border:1px solid var(--qs-card-line,#dce2ea);background:var(--qs-card-soft,#f5f7fb)}.storage-raid-complete{border-color:#a4d8be;background:#edf8f2;color:#236846}
.storage-raid-ok{background:#e8f7ef;color:#218556}
.storage-raid-wait{display:flex;align-items:center;gap:11px;margin:16px 0 10px;padding:13px 14px;border:1px solid var(--storage-line,#dce2eb);border-radius:8px;background:var(--storage-surface-soft,#f7f9fc);font-size:12px}.storage-raid-wait>span:last-child{display:grid;gap:3px}.storage-raid-wait small{color:var(--storage-muted,#66748b);font-size:11px}.storage-raid-spinner{display:inline-block;flex:none;width:17px;height:17px;border:2px solid currentColor;border-right-color:transparent;border-radius:50%;vertical-align:-3px;animation:storage-raid-spin .8s linear infinite}.storage-raid-next .storage-raid-spinner{margin-right:8px}@keyframes storage-raid-spin{to{transform:rotate(360deg)}}@media(prefers-reduced-motion:reduce){.storage-raid-spinner{animation-duration:2s}}
@media(max-width:760px){.storage-raid-create-shade{padding:12px}.storage-raid-create-shade .storage-raid-create-drawer{width:100%;height:calc(100vh - 24px);max-height:calc(100vh - 24px)}.storage-raid-create-drawer .storage-raid-create-header,.storage-raid-create-drawer .storage-drawer-body,.storage-raid-create-drawer .storage-raid-create-footer{padding-left:18px;padding-right:18px}}
</style>
