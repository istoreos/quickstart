<!-- DESIGN ONLY: restores the reviewed RAID workbench without issuing RAID or disk commands. -->
<template>
  <section class="raid-refinement" data-committed-raid>
    <header class="rr-heading">
      <div><h2>RAID 阵列</h2><p>查看阵列的状态、硬盘成员和文件存储。</p></div>
      <div class="rr-heading-actions"><button :disabled="scanning" @click="scan">{{scanning?'正在扫描…':'扫描恢复'}}</button><button class="primary" @click="openCreate">＋ 创建阵列</button></div>
    </header>
    <p v-if="notice" class="rr-notice" role="status">{{notice}}</p>

    <div v-if="arrays.length" class="rr-list">
      <article v-for="array in arrays" :key="array.id" class="rr-card" :class="healthClass(array)">
        <header>
          <div class="rr-array-title"><span class="rr-disk-icon" aria-hidden="true">▤</span><div><h3>{{array.id}} <small>{{levelLabel(array.level)}}</small></h3><p>/dev/{{array.id}}</p></div></div>
          <div class="rr-card-status"><span class="rr-health"><i></i>{{statusLabel(array)}}</span><button @click="openDetail(array)">管理阵列 ›</button></div>
        </header>
        <div class="rr-card-body">
          <section class="rr-capacity"><span>阵列容量</span><strong>{{array.size}} GiB</strong><div class="rr-usage"><i :style="{width:usage(array)+'%'}"></i></div><p v-if="array.storageMode!=='empty'">文件已用 {{array.used}} GiB <b>{{usage(array)}}%</b></p><p v-else>尚未创建文件系统</p></section>
          <section class="rr-members"><span>硬盘成员 <small>{{array.members.length}} / {{array.expectedMembers}} 块</small></span><div><button v-for="member in array.members" :key="member" @click="openMemberDetail(array,member)"><i aria-hidden="true">▤</i><span><strong>{{member}}1</strong><small>查看成员详情 ›</small></span></button></div></section>
          <section class="rr-files"><span>阵列空间</span><strong v-if="array.storageMode==='legacy-direct'">{{array.mount||'整块阵列'}}<small>旧式整阵列 EXT4 · {{array.mount?'已挂载':'未挂载'}}</small></strong><strong v-else-if="array.storageMode==='partitioned'">{{array.partitionCount}} 个分区<small>分区内格式化为文件系统</small></strong><strong v-else>尚未设置<small>先创建分区，再格式化文件系统</small></strong><button class="rr-link" @click="openStorageDetail(array)">{{array.storageMode==='legacy-direct'?'查看旧布局':'在硬盘与分区中管理'}} ›</button></section>
        </div>
        <p v-if="array.status==='degraded'" class="rr-attention">阵列保护能力已降低。请核对硬盘连接，再通过“恢复成员”处理。</p>
        <p v-else-if="array.status==='syncing'" class="rr-attention">成员已加入，正在重建 · {{array.progress}}%。完成前冗余尚未恢复。</p>
        <footer><span>{{array.status==='degraded'?'成员缺失 · 当前保护能力降低':['raid0','jbod'].includes(array.level)?'性能或容量优先 · 不提供数据冗余':'冗余存储 · 仍需独立备份'}}</span><button v-if="array.status==='degraded'" class="primary" @click="openDetail(array,'recover')">恢复成员</button></footer>
      </article>
    </div>
    <div v-else class="rr-empty"><span class="rr-disk-icon">▤</span><h3>还没有可见的 RAID 阵列</h3><p>可以使用多块空闲硬盘创建阵列；已有阵列未显示时，先尝试扫描恢复。</p><div><button @click="scan">扫描恢复</button><button class="primary" @click="openCreate">创建阵列</button></div></div>
    <details class="rr-help"><summary>了解 RAID 与使用须知</summary><p>RAID 使用多块硬盘组成一个存储空间。不同级别在容量、性能和冗余能力之间取舍，但 RAID 不能代替独立备份。</p><p>扫描恢复会尝试恢复已有阵列配置；活动阵列掉盘请使用“恢复成员”。</p><button v-if="arrays[0]?.status==='healthy'" class="rr-demo-link" @click="simulateDrop">演示：一块成员掉线 ›</button><button v-else-if="arrays[0]?.status==='degraded'" class="rr-demo-link" @click="resetDemo">恢复正常演示 ›</button></details>

    <div v-if="selected" class="rr-shade" @click.self="closeDetail">
      <aside class="rr-drawer" role="dialog" aria-modal="true" aria-label="RAID 阵列详情" :aria-busy="reviewBusy">
        <header><span>{{drawerTitle}}</span><button aria-label="关闭" @click="closeDetail">×</button></header>
        <div class="rr-drawer-body">
          <small>/dev/{{selected.id}}</small><h2>{{selected.id}}</h2><span class="rr-health" :class="{attention:selected.status!=='healthy'}"><i></i>{{statusLabel(selected)}} · {{levelLabel(selected.level)}}</span>
          <template v-if="drawerView==='details'">
            <dl><dt>阵列容量</dt><dd>{{selected.size}} GiB</dd><dt>成员数量</dt><dd>{{selected.members.length}} / {{selected.expectedMembers}} 块</dd><dt>阵列空间</dt><dd>{{storageModeLabel(selected)}}</dd><dt>系统状态</dt><dd>{{nativeStatus(selected)}}</dd></dl>
            <section class="rr-manage"><h3>管理阵列</h3>
              <button :disabled="memberChangeBlocked(selected)" @click="drawerView='expand'"><span><strong>扩充阵列</strong><small>添加硬盘成员，扩大阵列容量</small></span><b>›</b></button>
              <button :disabled="memberChangeBlocked(selected)" @click="drawerView='remove'"><span><strong>移除成员</strong><small>从阵列中安全移除一块成员硬盘</small></span><b>›</b></button>
              <button :disabled="selected.status!=='degraded'" @click="openRecovery"><span><strong>恢复成员</strong><small>核对返回的旧盘，或选择新盘替换</small></span><b>›</b></button>
              <button @click="openStorageDetail(selected)"><span><strong>管理阵列空间</strong><small>查看文件系统、挂载与分区布局</small></span><b>›</b></button>
              <button @click="drawerView='technical'"><span><strong>技术详情</strong><small>查看当前 RAID 设备的原始信息</small></span><b>›</b></button>
            </section>
            <button class="rr-delete-link" @click="drawerView='delete';confirmName='';accepted=false">删除阵列</button>
          </template>
          <template v-else-if="drawerView==='member'">
            <section class="rr-relation" aria-label="成员与阵列关系"><span>物理硬盘</span><b>›</b><span>成员分区</span><b>›</b><span>RAID 阵列</span></section>
            <div class="rr-object-heading"><span class="rr-disk-icon">▤</span><div><h3>{{selectedMember?.toUpperCase()}}1</h3><p>/dev/{{selectedMember}}1 · 当前阵列成员</p></div></div>
            <dl><dt>所属阵列</dt><dd>{{selected.id}} · {{levelLabel(selected.level)}}</dd><dt>物理硬盘</dt><dd>/dev/{{selectedMember}}</dd><dt>成员角色</dt><dd>活动成员</dd><dt>阵列状态</dt><dd>{{statusLabel(selected)}}</dd></dl>
            <div class="rr-context-note"><strong>仍在 RAID 阵列上下文中</strong><p>这里先解释成员与阵列的关系。只有需要核对温度、序列号或物理位置时，才前往磁盘管理。</p></div>
            <button class="rr-context-action" @click="$emit('disk',selectedMember!)"><span><strong>在磁盘管理中定位</strong><small>查看物理硬盘、健康状态和分区位置</small></span><b>›</b></button>
          </template>
          <template v-else-if="drawerView==='storage'">
            <section class="rr-relation" aria-label="阵列空间关系"><span>成员硬盘</span><b>›</b><span>RAID 阵列</span><b>›</b><span>阵列空间</span></section>
            <div class="rr-storage-summary"><span><small>当前布局</small><strong>{{storageModeLabel(selected)}}</strong></span><span><small>阵列状态</small><strong>{{statusLabel(selected)}}</strong></span><span class="wide"><small>访问位置</small><strong>{{selected.mount||'尚未挂载'}}</strong></span><template v-if="selected.storageMode==='legacy-direct'"><div class="rr-usage"><i :style="{width:usage(selected)+'%'}"></i></div><p><span>已用 {{selected.used}} GiB</span><span>{{usage(selected)}}%</span></p></template></div>
            <template v-if="selected.storageMode==='partitioned'"><h3 class="rr-space-heading">分区布局</h3><div class="rr-space-part" v-for="number in selected.partitionCount" :key="number"><strong>/dev/{{selected.id}}p{{number}}</strong><small>{{selected.formattedPartitions.includes(number)?'EXT4 · 未挂载':'未格式化 · 未挂载'}}</small><button @click="openSpacePartition(number)">管理分区 ›</button></div><div v-if="selected.freeGiB" class="rr-space-part"><strong>未分配空间 · {{selected.freeGiB}} GiB</strong><small>现有分区保持不变</small><button :disabled="selected.status!=='healthy'" @click="openSpacePlan('add-partition')">新建分区 ›</button></div></template>
            <div v-if="selected.status!=='healthy'" class="rr-impact"><strong>阵列状态需先恢复正常</strong><p>可以查看已有文件；格式化或调整分区需等待成员齐全且同步完成。</p></div>
            <template v-else-if="selected.storageMode==='empty'"><h3 class="rr-space-heading">设置标准分区布局</h3><button class="rr-context-action" @click="openSpacePlan('partitioned')"><span><strong>初始化并创建分区</strong><small>默认 1 个 EXT4 分区；也可规划多个分区</small></span><b>›</b></button></template>
            <template v-else-if="selected.storageMode==='legacy-direct'"><div class="rr-context-note"><strong>兼容旧布局</strong><p>当前 EXT4 直接位于 /dev/{{selected.id}}，没有分区。现有文件可以继续使用；重新设置时按标准建立 GPT 分区和分区内文件系统。</p></div><button class="rr-context-action" @click="openSpaceMount('storage')"><span><strong>管理现有挂载</strong><small>查看占用、解除开机挂载并卸载</small></span><b>›</b></button><button class="rr-context-action" @click="openSpacePlan('partitioned')"><span><strong>重新设置为标准分区</strong><small>默认 1 个分区，可改为多个；原文件会被清除</small></span><b>›</b></button></template>
            <template v-else><button class="rr-context-action" @click="openSpacePlan('partitioned')"><span><strong>重新规划全部分区</strong><small>清除全部现有分区与文件，重新安排</small></span><b>›</b></button></template>
          </template>
          <template v-else-if="drawerView==='space-mount'"><section class="rr-relation"><span>RAID 阵列</span><b>›</b><span>文件系统</span><b>›</b><span>挂载</span></section><div class="rr-storage-summary"><span><small>设备</small><strong>/dev/{{selected.id}}</strong></span><span><small>状态</small><strong>{{selected.mount?'已挂载':'未挂载'}}</strong></span><span class="wide"><small>访问位置</small><strong>{{selected.mount||'尚未设置'}}</strong></span></div><template v-if="selected.mount"><h3 class="rr-space-heading">释放步骤</h3><button class="rr-context-action" :disabled="!demoBootMount" @click="demoBootMount=false"><span><strong>1. 解除开机挂载配置</strong><small>{{demoBootMount?'先停止下次开机自动挂载':'已解除'}}</small></span><b>›</b></button><button class="rr-context-action" :disabled="demoBootMount" @click="releaseSpaceMount"><span><strong>2. 卸载文件系统</strong><small>{{demoBootMount?'完成上一步后可操作':'确认应用和共享不再使用'}}</small></span><b>›</b></button></template><button v-else class="rr-context-action" @click="mountSpace"><span><strong>挂载文件系统</strong><small>演示挂载到 /mnt/{{selected.id}}</small></span><b>›</b></button><p class="rr-muted">此页为设计演示；真实操作需再次核对占用与挂载配置。</p></template>
          <template v-else-if="drawerView==='space-partition'"><section class="rr-relation"><span>RAID 阵列</span><b>›</b><span>阵列分区</span><b>›</b><span>文件系统</span></section><div class="rr-storage-summary"><span><small>设备</small><strong>/dev/{{selected.id}}p{{spacePartition}}</strong></span><span><small>文件系统</small><strong>{{selected.formattedPartitions.includes(spacePartition)?'EXT4':'未格式化'}}</strong></span></div><div class="rr-impact danger"><strong>{{selected.formattedPartitions.includes(spacePartition)?'重新格式化会清除本分区文件':'格式化会清除所选分区的数据'}}</strong><p>只处理 /dev/{{selected.id}}p{{spacePartition}}；其他阵列分区和 RAID 成员保持不变。</p></div><label v-if="spacePartitionStage==='review'" class="rr-check"><input v-model="spacePartitionAccepted" type="checkbox" />我已核对分区设备与清除范围。</label><p class="rr-muted">文件系统始终位于阵列分区内。挂载在文件系统创建后单独设置。</p></template>
          <template v-else-if="drawerView==='space-plan'">
            <section class="rr-relation" aria-label="阵列空间规划"><span>RAID 阵列</span><b>›</b><span>阵列空间</span><b>›</b><span>核对操作</span></section>
            <div class="rr-operation-intro"><strong>{{spaceIntentLabel}}</strong><p>/dev/{{selected.id}} · {{selected.size}} GiB · {{storageModeLabel(selected)}}</p></div>
            <div v-if="selected.mount" class="rr-impact"><strong>需先释放使用并卸载</strong><p>{{selected.mount}} 正在使用；完成释放后返回这里重新核对。</p><button @click="openSpaceMount('space-plan')">去释放与卸载 ›</button></div>
            <div v-else-if="selected.status!=='healthy'" class="rr-impact"><strong>阵列尚未就绪</strong><p>成员齐全且同步完成后，再修改文件系统或分区。</p></div>
            <template v-else-if="spaceStage==='choose'"><div class="rr-space-step"><strong>安排分区 · /dev/{{selected.id}}</strong><small>与硬盘分区规划一致：默认 1 个普通分区，使用全部可用空间。</small></div><div v-if="spaceIntent==='partitioned'" class="rr-space-count" role="group" aria-label="新建分区数量设置"><span>在此空间创建几个普通分区</span><div><button v-for="number in [1,2,3]" :key="number" :aria-pressed="spaceCount===number&&!spaceCustomCount" @click="spaceCount=number;spaceCustomCount=false">{{number}}</button><button :aria-pressed="spaceCustomCount||spaceCount>3" @click="spaceCustomCount=true">自定义</button></div><small v-if="spaceCount===1&&!spaceCustomCount">推荐 · 使用全部可规划空间</small></div><label v-if="spaceCustomCount&&spaceIntent==='partitioned'" class="rr-space-control">自定义分区数量 <input v-model.number="spaceCount" type="number" min="1" max="128" /></label><div class="rr-space-sizes"><label v-for="number in Math.min(128,Math.max(0,spaceCount||0))" :key="number">/dev/{{selected.id}}p{{spaceIntent==='add-partition'?selected.partitionCount+1:number}} <span><input v-model.number="spaceSizes[number-1]" type="number" min="0.02" step="0.01" :aria-label="`分区 ${number} 容量 GiB`" /> GiB</span></label></div><p v-if="spacePlanIssue" class="rr-muted" role="alert">{{spacePlanIssue}}</p><div class="rr-space-preview"><strong>调整后布局 · GPT</strong><div class="rr-space-map" aria-label="阵列分区规划预览"><span v-for="number in Math.min(128,Math.max(0,spaceCount||0))" :key="number" :style="{flexGrow:spaceSizes[number-1]||1}">{{selected.id}}p{{spaceIntent==='add-partition'?selected.partitionCount+1:number}}</span><span v-if="spaceRemaining>=0.02" class="free" :style="{flexGrow:spaceRemaining}">未分配</span></div><p>先创建 {{spaceCount}} 个分区，再在各分区内格式化为 EXT4；{{spaceRemaining>=0.02?`保留 ${spaceRemaining} GiB 未分配空间。`:'使用全部可规划空间。'}}</p></div><div class="rr-impact" :class="{danger:selected.storageMode!=='empty'&&spaceIntent!=='add-partition'}"><strong>{{spaceIntent==='add-partition'?'现有分区保持不变':selected.storageMode==='empty'?'建立标准分区布局':'现有文件将被清除'}}</strong><p>{{spaceIntent==='add-partition'?'只使用阵列上的未分配范围；不更改其他阵列分区。':selected.storageMode==='empty'?'仅在 /dev/'+selected.id+' 建立分区表与分区；RAID 成员盘保持不变。':'清除 /dev/'+selected.id+' 的旧文件系统或分区；RAID 成员关系保持不变。'}}</p></div></template>
            <template v-else><div class="rr-recovery-review"><span>目标</span><strong>/dev/{{selected.id}}</strong><span>执行顺序</span><strong>{{spaceIntent==='add-partition'?'新建分区 → 格式化 EXT4':'建立 GPT → 新建分区 → 分区内格式化 EXT4'}}</strong><span>影响</span><strong>{{spaceIntent==='add-partition'?'只使用未分配空间':selected.storageMode==='empty'?'创建新布局':'清除现有文件'}}</strong></div><p class="rr-muted">完成后显示实际分区与文件系统。失败时按当前真实布局继续处理，不把待执行状态当成完成。</p><label class="rr-check"><input v-model="spaceAccepted" type="checkbox" />我已核对阵列设备、分区数量与数据影响。</label></template>
          </template>
          <template v-else-if="drawerView==='technical'"><pre>{{technicalText(selected)}}</pre></template>
          <template v-else-if="drawerView==='delete'">
            <div v-if="selected.mount" class="rr-impact"><strong>请先卸载文件存储</strong><p>当前阵列仍挂载在 {{selected.mount}}。请先确认没有共享或应用占用并卸载，再返回删除。</p><button @click="openSpaceMount('delete')">去释放与卸载 ›</button></div>
            <template v-else><div class="rr-impact danger"><strong>删除后，阵列中的文件将无法正常访问</strong><p>将删除 /dev/{{selected.id}} 的阵列配置并释放成员关系，此操作可能造成数据丢失。</p></div><label class="rr-field">输入阵列名称 {{selected.id}}<input v-model="confirmName" autocomplete="off" /></label><label class="rr-check"><input v-model="accepted" type="checkbox" /> 我已核对阵列和成员，并确认重要文件已有备份。</label></template>
          </template>
          <template v-else-if="drawerView==='recover'&&operationStage==='review'">
            <div class="rr-operation-intro"><strong>核对恢复方式</strong><p>{{selectedCandidate?.label}} · /dev/{{operationMember}}</p></div>
            <div class="rr-recovery-review"><span>检测结果</span><strong>{{selectedCandidate?.kind==='returning'?'原阵列成员 · 保留分区':'新硬盘 · 清空整盘'}}</strong><span>接下来</span><strong>{{selectedCandidate?.kind==='returning'?'核对成员身份后重新加入':'建立成员分区后加入阵列'}}</strong></div>
            <div class="rr-impact" :class="{danger:selectedCandidate?.kind==='blank'}"><strong>{{operationImpactTitle}}</strong><p>{{operationImpact}}</p></div>
            <details v-if="selectedCandidate?.kind==='blank'" class="rr-layout-detail"><summary>查看成员分区布局</summary><p>每块新成员盘会清除前 32 MiB 的旧签名，并从 16 MiB 处建立成员分区；这不表示保留旧数据，也不是安全擦除。</p></details>
            <label v-if="selectedCandidate?.kind==='blank'" class="rr-check"><input v-model="accepted" type="checkbox" />我已核对 /dev/{{operationMember}}，确认可以清空这块硬盘。</label>
            <p class="rr-muted">加入成功后仍需等待重建完成。若任务中途失败，请查看已完成步骤和当前阵列状态，再决定下一步。</p>
          </template>
          <template v-else>
            <div class="rr-operation-intro"><strong>{{operationTitle}}</strong><p>{{operationDescription}}</p></div>
            <div class="rr-member-options">
              <label v-for="item in operationCandidates" :key="item.id" :class="{selected:operationMember===item.id}"><input v-model="operationMember" type="radio" name="raid-member-operation" :value="item.id" :disabled="reviewBusy" /><i aria-hidden="true">▤</i><span><strong>{{item.label}}</strong><small>/dev/{{item.id}}<template v-if="drawerView==='recover'"> · {{item.kind==='returning'?'检测到原阵列成员，不清空':'新盘替换，将清空整盘'}}</template></small></span><b>{{item.size}} GiB</b></label>
            </div>
            <div v-if="drawerView==='recover'&&reviewBusy" class="rr-wait" role="status" aria-live="polite"><i class="rr-spinner" aria-hidden="true"></i><span><strong>正在核对硬盘与阵列</strong><small>完成后会显示恢复方式和操作范围。</small></span></div>
            <p v-if="!operationCandidates.length" class="rr-muted">当前没有符合条件的硬盘成员。</p>
            <div v-if="drawerView!=='recover'" class="rr-impact" :class="{danger:drawerView==='remove'}"><strong>{{operationImpactTitle}}</strong><p>{{operationImpact}}</p></div>
          </template>
        </div>
        <footer>
          <template v-if="drawerView==='details'"><button @click="closeDetail">返回阵列列表</button></template>
          <template v-else><button @click="backFromOperation">{{drawerView==='space-plan'||drawerView==='space-partition'?'返回阵列空间':drawerView==='space-mount'?'返回':drawerView==='recover'&&operationStage==='review'?'返回选择':'返回详情'}}</button><button v-if="drawerView==='space-plan'" class="primary" :disabled="!!selected.mount||selected.status!=='healthy'||!!spacePlanIssue||spaceStage==='review'&&!spaceAccepted" @click="spaceStage==='choose'?(spaceStage='review',spaceAccepted=false):applySpacePlan()">{{spaceStage==='choose'?'核对操作与影响 ›':'确认执行（演示）'}}</button><button v-if="drawerView==='space-partition'" class="primary" :disabled="selected.status!=='healthy'||spacePartitionStage==='review'&&!spacePartitionAccepted" @click="spacePartitionStage==='choose'?(spacePartitionStage='review',spacePartitionAccepted=false):formatSpacePartition()">{{spacePartitionStage==='choose'?'核对格式化范围 ›':'确认格式化（演示）'}}</button><button v-if="['expand','remove','recover'].includes(drawerView)" class="primary" :disabled="reviewBusy||!operationMember||(drawerView==='recover'&&operationStage==='review'&&selectedCandidate?.kind==='blank'&&!accepted)" @click="drawerView==='recover'&&operationStage==='choose'?startRecoveryReview():applyMemberOperation()"><i v-if="reviewBusy" class="rr-spinner" aria-hidden="true"></i>{{drawerView==='recover'&&operationStage==='choose'?(reviewBusy?'正在核对…':'核对恢复方式 ›'):operationTitle}}</button><button v-if="drawerView==='delete'&&!selected.mount" class="danger" :disabled="confirmName!==selected.id||!accepted" @click="removeArray">确认删除</button></template>
        </footer>
      </aside>
    </div>

    <div v-if="createOpen" class="rr-modal-shade" @click.self="closeCreate">
      <section class="rr-create" role="dialog" aria-modal="true" aria-label="创建 RAID 阵列">
        <header><div><small>RAID / 存储管理</small><h2>创建 RAID 阵列</h2><p>选择级别与成员，再核对本次操作的影响。</p></div><button aria-label="关闭" @click="closeCreate">×</button></header>
        <template v-if="createResult">
          <div class="rr-create-result"><span>✓</span><h3>阵列已创建</h3><p>{{createResult}}，可以返回列表查看状态、成员和文件存储。</p></div><footer><button class="primary" @click="closeCreate">查看阵列</button></footer>
        </template>
        <template v-else>
          <nav class="rr-steps"><span :class="{active:createStep===1,done:createStep===2}"><i>1</i> 选择配置</span><b>—</b><span :class="{active:createStep===2}"><i>2</i> 核对并执行</span></nav>
          <div class="rr-create-body">
            <template v-if="createStep===1">
              <div class="rr-section-title"><h3>选择 RAID 级别</h3><span>当前：{{levelLabel(createLevel)}}</span></div>
              <div class="rr-levels"><label v-for="level in levels" :key="level.id" :class="{selected:createLevel===level.id}"><input v-model="createLevel" type="radio" name="raid-level" :value="level.id" /><span><strong>{{level.label}}</strong><small>至少 {{level.minimum}} 块硬盘</small></span></label></div>
              <p class="rr-level-info">{{levelDescription}}</p>
              <div class="rr-section-title"><h3>选择硬盘成员</h3><span>已选 {{createMembers.length}} 块 / 至少 {{minimumMembers}} 块</span></div>
              <div class="rr-create-members"><label v-for="disk in createCandidates" :key="disk.id" :class="{selected:createMembers.includes(disk.id)}"><input v-model="createMembers" type="checkbox" :value="disk.id" /><i aria-hidden="true">▤</i><span><strong>{{disk.label}}</strong><small>/dev/{{disk.id}}</small></span><b>{{disk.size}} GiB</b></label></div>
              <p class="rr-muted">只显示没有分区、文件系统或其他模块占用的硬盘。</p>
            </template>
            <template v-else>
              <div class="rr-review-title"><span class="rr-disk-icon">▤</span><div><h3>{{levelLabel(createLevel)}}</h3><p>{{createMembers.length}} 块硬盘组成新阵列</p></div></div>
              <div class="rr-review-members"><div v-for="id in createMembers" :key="id"><span><strong>{{diskById(id)?.label}}</strong><small>/dev/{{id}}</small></span><b>{{diskById(id)?.size}} GiB</b></div></div>
              <div class="rr-impact danger"><strong>所选硬盘的所有分区和文件将被清除</strong><p>将使用 {{createMembers.join('、').toUpperCase()}} 创建 {{levelLabel(createLevel)}}。其他硬盘保持不变，实际可用容量以创建结果为准。</p></div>
              <details class="rr-layout-detail"><summary>查看成员分区布局</summary><p>每块成员盘会清除前 32 MiB 的旧签名，并从 16 MiB 处建立分区。保留区不保留旧数据，也不能代替安全擦除。</p></details>
              <label class="rr-check"><input v-model="createAccepted" type="checkbox" /> 我已核对所选硬盘，理解清空范围，并确认重要文件已有备份。</label>
            </template>
          </div>
          <footer><button @click="createStep===2?(createStep=1,createAccepted=false):closeCreate()">{{createStep===2?'返回修改':'取消'}}</button><button v-if="createStep===1" class="primary" :disabled="createMembers.length<minimumMembers" @click="createStep=2">核对配置 ›</button><button v-else class="primary" :disabled="!createAccepted" @click="createArray">创建阵列</button></footer>
        </template>
      </section>
    </div>
  </section>
</template>

<script setup lang="ts">
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import {raidDesignArrays,type RaidDesignArray as RaidArray} from './storageRaidDesignState'
type Candidate={id:string;label:string;size:number;kind?:'returning'|'blank'}
type DrawerView='details'|'member'|'storage'|'space-plan'|'space-mount'|'space-partition'|'expand'|'remove'|'recover'|'technical'|'delete'
const emit=defineEmits<{disk:[id:string];files:[id:string]}>()
const arrays=raidDesignArrays
// Design facts model the backend's two mutually exclusive Recover branches.
// A returning member must keep its metadata; only a verified new disk may be erased.
const availableDisks:Candidate[]=[{id:'sdd',label:'NAS 硬盘',size:1024},{id:'sde',label:'原成员硬盘',size:1024,kind:'returning'},{id:'sdf',label:'备用新硬盘',size:1024,kind:'blank'},{id:'sdg',label:'空闲硬盘',size:1024,kind:'blank'},{id:'sdh',label:'空闲硬盘',size:1024,kind:'blank'}]
const levels=[{id:'jbod',label:'JBOD（线性）',minimum:2},{id:'raid0',label:'RAID 0（条带）',minimum:2},{id:'raid1',label:'RAID 1（镜像）',minimum:2},{id:'raid5',label:'RAID 5',minimum:3},{id:'raid6',label:'RAID 6',minimum:4},{id:'raid10',label:'RAID 10',minimum:4}]
const selected=ref<RaidArray|null>(null),selectedMember=ref<string|null>(null),drawerView=ref<DrawerView>('details'),operationMember=ref(''),operationStage=ref<'choose'|'review'>('choose'),confirmName=ref(''),accepted=ref(false),notice=ref(''),scanning=ref(false)
const reviewBusy=ref(false)
const spaceIntent=ref<'partitioned'|'add-partition'>('partitioned'),spaceStage=ref<'choose'|'review'>('choose'),spaceAccepted=ref(false),spaceCount=ref(1),spaceCustomCount=ref(false),spaceSizes=ref<number[]>([]),demoBootMount=ref(true),returnFromMount=ref<'storage'|'space-plan'|'delete'>('storage'),spacePartition=ref(1),spacePartitionStage=ref<'choose'|'review'>('choose'),spacePartitionAccepted=ref(false)
let reviewTimer:ReturnType<typeof setTimeout>|undefined
const createOpen=ref(false),createStep=ref(1),createLevel=ref('raid5'),createMembers=ref<string[]>([]),createAccepted=ref(false),createResult=ref('')
const createCandidates=computed(()=>availableDisks.filter(disk=>disk.kind==='blank'&&!arrays.value.some(array=>array.members.includes(disk.id))))
const minimumMembers=computed(()=>levels.find(item=>item.id===createLevel.value)?.minimum||2)
const levelDescription=computed(()=>({jbod:'将多块硬盘顺序拼接为一个空间，不提供冗余保护。',raid0:'把数据分散写入多块硬盘，提高性能，但任一硬盘故障都会影响全部数据。',raid1:'在两块或更多硬盘保存相同数据，可承受一块成员故障。',raid5:'至少需要 3 块硬盘，通过分布式校验兼顾容量与冗余。',raid6:'至少需要 4 块硬盘，可同时承受两块成员故障。',raid10:'至少需要 4 块硬盘，结合镜像与条带，兼顾性能和冗余。'} as Record<string,string>)[createLevel.value])
const drawerTitle=computed(()=>({details:'阵列详情',member:'成员详情',storage:'阵列空间', 'space-plan':'调整阵列空间','space-mount':'挂载与释放','space-partition':'管理阵列分区',expand:'扩充阵列',remove:'移除成员',recover:'恢复成员',technical:'技术详情',delete:'删除阵列'} as Record<DrawerView,string>)[drawerView.value])
const spaceIntentLabel=computed(()=>spaceIntent.value==='add-partition'?'在未分配空间新建 EXT4 分区':selected.value?.storageMode==='legacy-direct'?`转换为 ${spaceCount.value} 个标准分区`:selected.value?.storageMode==='partitioned'?`重新规划为 ${spaceCount.value} 个分区`:`创建 ${spaceCount.value} 个 EXT4 分区`)
const spaceBudget=computed(()=>Math.max(0,(spaceIntent.value==='add-partition'?selected.value?.freeGiB:selected.value?.size)||0)-0.008)
const spaceRemaining=computed(()=>Math.max(0,Number((spaceBudget.value-spaceSizes.value.reduce((sum,size)=>sum+(Number(size)||0),0)).toFixed(2))))
const spacePlanIssue=computed(()=>{if(!Number.isInteger(spaceCount.value)||spaceCount.value<1||spaceCount.value>128)return '分区数量需为 1–128。';if(spaceSizes.value.length!==spaceCount.value||spaceSizes.value.some(size=>!Number.isFinite(size)||size<0.016))return '每个分区至少需要 16 MiB。';if(spaceSizes.value.reduce((sum,size)=>sum+size,0)>spaceBudget.value+0.01)return '分区容量超过可规划空间。';return ''})
function distributeSpace(){const count=spaceIntent.value==='add-partition'?1:spaceCount.value;if(!Number.isInteger(count)||count<1||count>128)return;const each=Math.floor(spaceBudget.value/count*100)/100;spaceSizes.value=Array.from({length:count},()=>each)}
watch(spaceCount,distributeSpace)
function storageModeLabel(array:RaidArray){return array.storageMode==='legacy-direct'?'旧式整阵列 EXT4':array.storageMode==='partitioned'?`${array.partitionCount} 个 GPT 分区`:'尚未设置'}
function openSpacePlan(intent:'partitioned'|'add-partition'){spaceIntent.value=intent;spaceStage.value='choose';spaceAccepted.value=false;spaceCount.value=1;spaceCustomCount.value=false;distributeSpace();drawerView.value='space-plan'}
function openSpaceMount(returnTo:'storage'|'space-plan'|'delete'){returnFromMount.value=returnTo;demoBootMount.value=true;drawerView.value='space-mount'}
function releaseSpaceMount(){if(!selected.value||demoBootMount.value)return;selected.value.mount='';notice.value='设计演示：已解除开机挂载并卸载；返回后可重新核对操作。';drawerView.value=returnFromMount.value}
function mountSpace(){if(!selected.value)return;selected.value.mount='/mnt/'+selected.value.id;notice.value='设计演示：文件系统已挂载。';drawerView.value='storage'}
function openSpacePartition(number:number){spacePartition.value=number;spacePartitionStage.value='choose';spacePartitionAccepted.value=false;drawerView.value='space-partition'}
function formatSpacePartition(){if(!selected.value||selected.value.status!=='healthy'||!spacePartitionAccepted.value)return;if(!selected.value.formattedPartitions.includes(spacePartition.value))selected.value.formattedPartitions.push(spacePartition.value);const partition=selected.value.partitions?.find(part=>part.id===`${selected.value!.id}p${spacePartition.value}`);if(partition)partition.fs='EXT4';notice.value='设计演示：仅所选阵列分区已格式化；其他分区保持不变。';drawerView.value='storage'}
function applySpacePlan(){if(!selected.value||!spaceAccepted.value||spacePlanIssue.value||selected.value.status!=='healthy'||selected.value.mount)return;const array=selected.value;if(spaceIntent.value==='add-partition'){array.partitionCount++;array.formattedPartitions.push(array.partitionCount);array.partitions=[...(array.partitions||[]),{id:`${array.id}p${array.partitionCount}`,size:spaceSizes.value[0],kind:'files',fs:'EXT4'}];array.freeGiB=spaceRemaining.value}else{array.storageMode='partitioned';array.partitionCount=spaceCount.value;array.freeGiB=spaceRemaining.value;array.formattedPartitions=Array.from({length:spaceCount.value},(_,index)=>index+1);array.partitions=spaceSizes.value.map((size,index)=>({id:`${array.id}p${index+1}`,size,kind:'files',fs:'EXT4'}));array.used=0}notice.value='设计演示：已按建 GPT、建分区、在分区内格式化的顺序完成；真实操作以任务和库存复核为准。';drawerView.value='storage'}
const operationTitle=computed(()=>drawerView.value==='expand'?'确认扩充':drawerView.value==='remove'?'确认移除':'开始恢复')
const operationDescription=computed(()=>drawerView.value==='expand'?'选择一块空闲硬盘加入当前阵列。':drawerView.value==='remove'?'选择从阵列中移除的成员硬盘。':'选择检测到的原成员，或使用新硬盘替换。')
const operationCandidates=computed<Candidate[]>(()=>drawerView.value==='remove'&&selected.value?selected.value.members.map(id=>diskById(id)||{id,label:id.toUpperCase(),size:1024}):availableDisks.filter(disk=>!arrays.value.some(array=>array.members.includes(disk.id))&&(disk.kind==='blank'||drawerView.value==='recover'&&selected.value?.id==='md0'&&disk.kind==='returning')))
const selectedCandidate=computed(()=>operationCandidates.value.find(item=>item.id===operationMember.value))
const operationImpactTitle=computed(()=>drawerView.value==='remove'?'移除会降低保护能力':drawerView.value==='recover'&&selectedCandidate.value?.kind==='blank'?'将清空所选新硬盘':drawerView.value==='recover'?'保留原成员数据':'执行期间阵列性能可能下降')
const operationImpact=computed(()=>drawerView.value==='expand'?'系统会添加成员并同步数据；扩充阵列不等于自动扩展其中的文件系统。':drawerView.value==='remove'?'移除后阵列会降级，请先确认重要文件已有备份。':selectedCandidate.value?.kind==='returning'?'核对阵列 UUID、角色和事件后重新加入；不会清空这块旧盘。加入后仍需等待重建。':'先清空所选新硬盘，再建立 RAID 成员分区并加入阵列；其他硬盘保持不变。')
function usage(array:RaidArray){return Math.round(array.used/array.size*100)}
function levelLabel(level:string){return levels.find(item=>item.id===level)?.label||level.toUpperCase()}
function statusLabel(array:RaidArray){return array.status==='healthy'?'正常':array.status==='degraded'?'已降级':'同步中'}
function nativeStatus(array:RaidArray){return array.status==='healthy'?'clean':array.status==='degraded'?'clean, degraded':`clean, resyncing (${array.progress}%)`}
function healthClass(array:RaidArray){return array.status==='healthy'?'healthy':'attention'}
function memberChangeBlocked(array:RaidArray){return ['raid0','jbod'].includes(array.level)||array.status!=='healthy'}
function diskById(id:string){return availableDisks.find(item=>item.id===id)}
function technicalText(array:RaidArray){return `/dev/${array.id}:\n  Version : 1.2\n  Raid Level : ${array.level}\n  Array Size : ${array.size} GiB\n  State : ${nativeStatus(array)}\n  Members : ${array.members.map(id=>'/dev/'+id+'1').join(' ')}`}
function simulateDrop(){const array=arrays.value[0];if(!array||array.status!=='healthy')return;array.members=array.members.filter(id=>id!=='sde');array.status='degraded';notice.value='演示状态：原成员 sde 已掉线。可以在阵列详情中查看两种恢复路径。'}
function resetDemo(){const array=arrays.value[0];if(!array)return;array.members=['sdd','sde'];array.status='healthy';array.progress=100;notice.value='已恢复正常演示状态。'}
function cancelReview(){clearTimeout(reviewTimer);reviewBusy.value=false}
function startRecoveryReview(){if(!operationMember.value||reviewBusy.value)return;reviewBusy.value=true;reviewTimer=setTimeout(()=>{reviewBusy.value=false;operationStage.value='review';accepted.value=false},1800)}
function backFromOperation(){cancelReview();if(drawerView.value==='space-plan'||drawerView.value==='space-partition'){drawerView.value='storage';spaceStage.value='choose';spaceAccepted.value=false}else if(drawerView.value==='space-mount'){drawerView.value=returnFromMount.value}else if(drawerView.value==='recover'&&operationStage.value==='review'){operationStage.value='choose';accepted.value=false}else{drawerView.value='details';operationMember.value=''}}
function openRecovery(){cancelReview();drawerView.value='recover';operationStage.value='choose';operationMember.value='';accepted.value=false}
function openDetail(array:RaidArray,view:DrawerView='details'){cancelReview();selected.value=array;drawerView.value=view;operationMember.value='';operationStage.value='choose';accepted.value=false}
function openMemberDetail(array:RaidArray,member:string){selectedMember.value=member;openDetail(array,'member')}
function openStorageDetail(array:RaidArray){if(array.storageMode!=='legacy-direct'){closeDetail();emit('disk',array.id);return}selectedMember.value=null;openDetail(array,'storage')}
function closeDetail(){cancelReview();selected.value=null;selectedMember.value=null;drawerView.value='details';operationMember.value=''}
onBeforeUnmount(cancelReview)
function scan(){scanning.value=true;notice.value='';window.setTimeout(()=>{scanning.value=false;notice.value='扫描完成：没有发现需要恢复的其他阵列。'},500)}
function openCreate(){createOpen.value=true;createStep.value=1;createLevel.value='raid5';createMembers.value=[];createAccepted.value=false;createResult.value=''}
function closeCreate(){createOpen.value=false}
function createArray(){const id='md'+arrays.value.length,selectedDisks=createMembers.value.map(id=>diskById(id)).filter(Boolean) as Candidate[],smallest=Math.min(...selectedDisks.map(d=>d.size)),count=createMembers.value.length,size=createLevel.value==='raid1'?smallest:createLevel.value==='raid5'?smallest*(count-1):createLevel.value==='raid6'?smallest*(count-2):createLevel.value==='raid10'?smallest*(count/2):smallest*count;arrays.value.push({id,level:createLevel.value,size,used:0,members:[...createMembers.value],expectedMembers:count,mount:'',status:'syncing',progress:4,storageMode:'empty',partitionCount:0,freeGiB:0,formattedPartitions:[]});createResult.value=id}
function applyMemberOperation(){if(!selected.value||!operationMember.value)return;if(drawerView.value==='recover'&&(operationStage.value!=='review'||!selectedCandidate.value||(selectedCandidate.value.kind==='blank'&&!accepted.value)))return;if(drawerView.value==='remove'){selected.value.members=selected.value.members.filter(id=>id!==operationMember.value);selected.value.status='degraded';notice.value='成员已移除，阵列保护能力已降低。'}else{selected.value.members.push(operationMember.value);selected.value.status='syncing';selected.value.progress=12;notice.value='成员已加入，正在重建。请等待阵列恢复正常后再断开硬盘。'}drawerView.value='details';operationMember.value='';operationStage.value='choose';accepted.value=false}
function removeArray(){if(!selected.value)return;arrays.value=arrays.value.filter(item=>item!==selected.value);closeDetail();notice.value='阵列已从设计示例中移除。'}
</script>

<style src="./storageRaidRefinementPrototype.css"></style>
