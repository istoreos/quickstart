# 硬盘与存储：生产开发方案

日期：2026-11-22。状态：开发设计，尚未实施生产接入。

## 1. 基线和本次结论

开发位置固定为当前 worktree 的 `af/3d0a-disk-ui-impl`；上游 `feat/disk-format` 所在目录只读。
核对时两者 HEAD 均为 `ae57186`，已包含指定的 `ae9088f`、`9cabb89`，以及后续
`08aa6a1` 首页微调和 `be11864` VirtIO/沙箱系统盘保护。
当前 `StorageHomeSummaryPrototype.vue` 与上游一致：使用 `WidgetPrimaryAction` 的“管理硬盘”按钮，
底部重复链接已删除。用户提及的微调在本次环境中已经入库；本次不改动该文件。

采用已确认的 A 版交互，不重新讨论产品布局。生产开发的核心是建立可信事实与写入边界，
再把界面接到这些服务；不能将 `workbench` 内存单例、模拟能力、Vite 模板替换或 DOM 事件桥带入正式架构。
先交付真实只读工作台，再按能力和故障验收逐项开放写操作。RAID 展示迁移与既有缺陷修复分别交付，
请求兼容性与安全结果都要验收，不能用“复用旧业务”豁免错误处理。

依据与配套材料：

- [交互场景与范围](storage-scenarios-and-implementation.md)、[能力与操作资格](storage-capability-interaction.md)。
- [RAID 业务复用约定](raid-existing-business-integration.md)、[宿主菜单边界](storage-existing-menu-integration.md)。
- [生产契约 B01–B16 / H1–H8](storage-production-contract-20261122.md)、[既有差距](storage-gap-analysis-20261122.md)。
- [本次后端源码调查](storage-backend-research-20261122.md)：具体接口、代码行号、现有测试和新增风险。
- [实施里程碑与可测试完成目标](storage-milestones-20261122.md)：M00–M11、代码质量与 RAID 持续回归门槛，以及参考/场景/B01–B16/H1–H8 覆盖矩阵。

## 2. 保留的产品行为

| 区域 | 生产行为 | 接入限制 |
| --- | --- | --- |
| 首页卡片 | 硬盘、普通文件存储、池和需关注状态摘要；“管理硬盘”进入工作台 | 摘要来自统一库存，截断列表不参与操作资格计算；保留已确认的按钮与无重复底链样式 |
| 硬盘与分区 | 同屏分区条，右侧详情；已有 EXT4 保留文件挂载；对合格空间规划用途 | 普通 EXT4 独立可用；实际未分配扇区与文件系统内部空闲不同；系统区和未知结构受保护 |
| 存储池与卷 | 来源、所有者、VG/thin-pool、卷、数据/元数据/VG 余量分别展示 | 系统应用与 LightHost/Incus 各自管理 VG/thin-pool；通用页面不直接修改 Incus 卷；沙箱卷待支持 |
| RAID | 卡片、详情抽屉、选择→核对→执行；保持六级别、默认 RAID5、原候选及禁用规则 | 不进入分区/LVM 待执行列表；Create/Add/Remove/Recover/Delete/Detail/Autofix 保持各自协议 |
| 任务记录 | 真实阶段、残留资源、失败原因、下一步；离开页面后续看 | 浏览器超时是查询中断；命令提交成功与 MD 同步完成分别显示；无进度来源不显示百分比 |
| 健康与维护 | 硬盘关联 SMART；容量、就绪、恢复点、备份及提醒从维护抽屉进入 | SMART 保留独立入口；未接入的维护/备份写操作置灰说明归属，不用消息提示代替执行 |

保留 iStoreOS 原系统菜单，手机工作区使用“硬盘 / 存储池 / RAID / 任务”横向短标签。
桌面详情约 440px、手机全宽，背景 inert、独立滚动、Escape/遮罩关闭和焦点返回沿用已确认行为。
用途向导只收集意图和预览，非 RAID 破坏性操作在统一“检查并应用”确认一次；返回修改、范围或身份改变后确认失效。
取消尚未提交的计划可撤销，已经执行的步骤不承诺自动回滚。

## 3. 模块和所有权

以下为拟新增的模块，名称不表示文件或接口已存在。沿用当前 `modules → service 适配器 → 系统工具` 接缝，
不增加独立守护进程、通用编排平台或任意拓扑创建器。

```mermaid
flowchart TD
    H[首页存储摘要] --> Q[前端共享 StorageQuery]
    W[四工作区与详情] --> Q
    W --> P[预检计划 / 执行任务]
    Q --> I[Storage 库存聚合与能力]
    P --> G[共享准入 / 锁 / 步骤日志]
    I --> N[NAS / 分区 / 挂载事实]
    I --> R[既有 RAID / SMART 事实]
    I --> L[系统 LVM / 所有者只读适配]
    G --> N
    G --> R
    G --> L
    W --> O[Docker / LightHost / 备份归属模块]
```

| 拟新增位置 | 责任 | 复用边界 |
| --- | --- | --- |
| `backend/modules/storage/routes.go` | 新版库存、计划、任务查询接口，参数与权限校验 | `backend/server/storage_routes.go` 组装，沿用 HTTP 安全边界；旧 NAS/RAID/SMART 路由保留 |
| `backend/modules/storage/inventory/` | 汇总物理来源、范围、文件系统、挂载、池、所有者、依赖与读取可信度 | 扩展 `nas/diskinventory` 原始采集；新投影不经过过滤后的 `diskstatus` 摘要 |
| `backend/modules/storage/capability/` | 非破坏能力探测，产生结构化原因和操作依赖 | 使用目标机工具/内核/服务证据；不安装包、不建测试 PV、不组装阵列 |
| `backend/modules/storage/guard/` | 统一 ValidateTarget、身份、系统范围、使用者、路径、容量和锁键 | NAS/RAID 新旧写入口都调用；位于低层依赖接口上，避免 storage 与 nas/raid 循环导入 |
| `backend/modules/storage/plan/` | 有限操作模板、范围计算、复合用途预检和确认摘要 | 固定步骤，服务端生成命令；不接受浏览器命令字符串 |
| `backend/modules/storage/task/` | 幂等提交、串行执行、持久阶段、重启事实核对 | 借鉴 installjob 与网络任务日志思路；不复用网络快照回滚或安装任务临时目录 |
| `backend/modules/storage/lvm/` | 系统所有 VG/thin-pool/LV 的发现和受限操作 | Incus 仅通过所有者适配读事实/交接；不得借 root 权限操作其 VG |
| `backend/service/storage_*.go` | 注入采集、命令、配置、时钟、锁与日志存储 | 将底层已有 NAS 命令拆成可报告步骤；不把带格式化/挂载副作用的旧用例当纯原语 |
| `web/src/storage/` | 契约类型、API client、共享查询、计划草稿、任务跟踪和展示投影 | 生产不 import `web/src/design`；fixtures 留在测试和设计入口 |
| `web/src/pages/storage/` | A 版正式工作台、用途向导、资源/维护抽屉 | 按工作区和操作分组件，避免复制巨型原型文件与内存业务逻辑 |
| `web/src/pages/raid/`、`components/action-raid/`、`components/smart/` | 将处理逻辑整理为可供正式视图使用的控制逻辑 | 保留请求、校验和回调；修复生命周期/状态问题，移除正式构建对模板字符串替换的依赖 |

命令执行使用类型化参数、设备路径校验和逐步退出码；能使用 argv 的地方不用拼接 shell。
不能在本次存储改造中直接给全项目批量执行器加 `set -e`，需要先做影响审计；存储路径先改为显式检查每一步。
最新 VirtIO 精确识别、系统盘/系统范围保护及原有测试必须保留；系统盘尾部用途规划仅在证明所选扇区完全独立后开放，
不把“整盘受保护”误做成永远禁止合格尾部空间，也不缩小/移动系统分区。

## 4. 统一库存、能力与数据可信度

新库存至少区分 disk、partition、unallocated-range、md、PV、VG、thin-pool、LV、filesystem、mount。
类型可以逐批增加，但已经发现而尚不能管理的结构必须有只读节点或明确的未知占用标记。
文件系统和挂载分开建模，同一 FS 多挂载不能误认为多个可独立删除的空间。
资源包含父来源、所有者、稳定身份、当前设备路径、容量事实和使用者；所有者未知默认禁写。

建议契约骨架如下，详细字段在第一批实现时用 Go DTO 与共享 JSON 样例固定：

```ts
type ReadState = 'fresh' | 'stale' | 'unavailable'
type Decimal = string // 新接口所有字节/扇区整数统一十进制字符串
type CapabilityState = 'ready' | 'missing' | 'unsupported' |
  'checking' | 'unknown' | 'error' | 'forbidden'
type Snapshot = {
  schemaVersion: 1
  sampledAt: string
  topologyRevision: string
  capabilityRevision: string
  readState: ReadState
  sources: { id: string; readState: ReadState; lastError: string | null }[]
  capabilities: { feature: string; state: CapabilityState; reasonCode: string;
    message: string; nextAction: string | null }[]
  resources: Resource[]
}
type Resource = {
  id: string; kind: string; parents: string[]
  owner: 'system' | 'incus' | 'foreign' | 'unknown'
  currentPath: string | null
  identity: { reliable: boolean; wwn: string | null; serial: string | null;
    uuid: string | null; reasonCode: string | null }
  revision: string; readState: ReadState
  extent: { startSector: Decimal; lengthSectors: Decimal;
    logicalSectorBytes: Decimal } | null
  capacity: { blockBytes: Decimal | null; filesystemBytes: Decimal | null;
    usedBytes: Decimal | null; availableBytes: Decimal | null;
    metadataUsedPercent: number | null; vgFreeBytes: Decimal | null }
  consumers: { id: string; purpose: string; destination: string | null }[]
  operations: { name: string; allowed: boolean;
    reasons: { code: string; message: string }[] }[]
}
```

容量的来源、采样时刻和错误需随字段组返回，骨架省略了具体组织形式。
后端整数计算并检查溢出，前端展示层转换；禁止将格式化 GiB、条形图比例或普通 JS Number 回传为扇区。
EXT4 的 FSSIZE/statfs 与块设备大小独立；thin 数据、元数据、VG 余量与逻辑卷上限独立。
原型的 16 GiB 管理空间、4 GiB 余量、90% 阈值均不进入正式默认策略，目标平台验证后制定配置。

稳定身份优先使用 WWN/serial 结合容量/扇区/父关系，分区、MD、VG/LV UUID 用于各层关联。
重复 UUID、缺失可靠身份、同盘符换盘或范围变化要产生明确原因；未分配空间由父盘身份与起止扇区定位。
文件系统 UUID 不是物理盘唯一证明。拓扑 revision 不包含温度、采样时间等易变展示字段，
避免每次轮询使计划失效；实际占用、能力和容量资格仍需执行前重查。

部分采集失败保留上次成功事实并标 stale，不用空数组覆盖。确实无盘是 fresh + 空资源，
首次完全失败是 unavailable。资源资格按所依赖来源判断：SMART 失败不应禁用无关普通挂载，
但无法确认 holders/系统来源时必须禁止依赖这些事实的破坏性操作。
不能读 LVM 详情时也不能把已检测到的 PV/未知签名当作空盘。

能力按分区、EXT4 格式化、EXT4 扩容、挂载、LVM 工具、thin target、RAID 工具/各级别、SMART、
LightHost 接入、账号授权分别返回。已有对象和获授权历史始终可查看；缺工具不等于已有应用已停止。
按钮旁直接显示原因，手机不依赖 hover；后端缺字段/旧版本结果不能默认 ready。

## 5. 计划与执行协议

以下路径为新接口提案，统一位于 `/cgi-bin/luci/istore/storage/v1`，尚未注册。
保持项目 `success/error/result` 响应风格，新接口增加稳定 `code/details`；旧 API 不改名或改请求体。

| 方法与路径 | 作用与关键字段 |
| --- | --- |
| `GET /inventory/` | 一次返回资源和能力的关联快照；显式重新检测触发同服务的新采样并限频 |
| `POST /plans/` | `operations[]`、对象/范围、资源与能力 revision、用途/容量等参数 → `planId, expiresAt, digest, steps, preservedRanges, affectedRanges, consumers, blockedReasons` |
| `POST /plans/:id/apply/` | `confirmationDigest, idempotencyKey` 及对应确认字段 → `taskId`；返回即表示已持久接收，非已经完成 |
| `GET /tasks/` | 有界分页列表、对象过滤、未完成任务；历史不因当前能力缺失而删除 |
| `GET /tasks/:id/` | 阶段、受影响对象、真实结果、脱敏日志片段、后续处理；不返回无限日志 |

第一批支持 `mount-existing-ext4 / unmount / create-ext4-in-range / format-partition / delete-unused-partition`。
随后增加 `prepare-purpose-layout / create-system-volume / grow-system-volume / delete-unused-system-volume`。
用途向导产生一个复合布局操作，不允许用户搭建任意步骤依赖图。
第一版同一盘的多个布局编辑合并成一次复合操作，不能排队互相矛盾的计划；同池变更统一核算容量。
跨盘待执行列表可统一预检、顺序执行，任一步失败后其余标未执行。
普通挂载无需输入设备名；格式化、删除和重新规划确认具体身份与清空范围。

执行时序：

1. 后端只读预检，生成扇区对齐后的具体计划，绑定登录主体、稳定身份、范围、版本、到期时间和确认摘要。
   预检不创建目录、不卸载、不写 fstab、不初始化 PV；旧 Docker 候选校验有 mkdir 副作用，不能直接调用。
2. Apply 先查持久幂等映射：同键同摘要返回原任务，同键不同摘要拒绝。即使计划已消费或服务重启，已接收任务仍能查回。
3. 获取写锁，在锁内重新读取目标、所有祖先、占用、能力和权限。先核对整份计划，再允许第一项破坏步骤。
   有差异返回 `PLAN_STALE`，不静默改设备或重新计算清空范围。
4. 持久化 intent、任务与幂等映射后，独立于 HTTP 请求执行。每一步先记 intent，再执行并记录退出码，重新读取实际状态验证结果。
   后续步骤校验预期的自身前序变更，不能因本任务已经建分区而误判外部换盘，也不能因此跳过身份核对。
5. 失败立即停止后续步骤，记录已创建的分区/LV、已切换配置等事实。通过新的预检处理残留状态，不自动从头清空。
6. 浏览器断网或关闭不会取消任务。服务重启后执行中任务转 `reconciling`；根据步骤事实判定已完成、未完成或 `needs-attention`。
   无法证明命令是否已经写入时拒绝自动重放。MD 内核同步可能继续，观察者重连同一阵列 UUID。

建议错误码至少包括 `CAPABILITY_UNAVAILABLE`、`PERMISSION_DENIED`、`IDENTITY_UNRELIABLE`、
`PLAN_STALE`、`RESOURCE_BUSY`、`TARGET_IN_USE`、`MOUNT_PATH_CONFLICT`、`IDEMPOTENCY_CONFLICT`、
`PARTIAL_COMPLETION`、`RECONCILIATION_REQUIRED`；界面翻译 reason code，诊断保留原始错误的脱敏版本。
任务顶层区分 queued/running/succeeded/failed/partial/reconciling/needs-attention，
步骤区分 pending/running/succeeded/failed/not-run。查询新鲜度与执行状态是两组字段。

### 锁与持久化的初版取舍

先使用单执行 worker 和主机级存储 flock，保证本服务新旧写操作串行；任务同时记录资源与祖先锁键，
以后确有并发需求再放宽到按资源串行。首版主机忙时返回当前任务入口，不接收排队等待的第二个写任务；
锁从最终预检一直持有到固定步骤收尾，HTTP 返回时将执行及锁的生命周期交给 worker，避免预检与执行之间出现空窗。
这样先解决跨层破坏，不提前实现复杂调度器。
NAS、RAID、沙箱以及 Docker 路径切换都要纳入准入清单；已有入口未纳入前不能宣布写边界完成。
组合用例只在外层持锁，内部已验证原语不重复抢锁，避免死锁。
主机锁不能约束外部 Incus/手工命令，因此执行前和关键阶段仍复查事实，并遵守所有权边界。
重建/reshape 等内核活动即使提交命令已结束，相关资源仍有 busy 状态，不能直接解禁冲突操作。

任务日志拟置于启动可用且受保护的 `/etc/quickstart/storage/`，实施时验证目标 overlay 容量和落盘语义。
预检草稿可只驻内存，重启后过期；已接收任务、幂等映射和恢复必需字段必须持久化。
采用版本化文件、原子替换和落盘策略；输出限长、进度限频、历史限额，未完成记录不按普通历史驱逐。
日志不可写/容量不足时在接收前拒绝新任务，不能先擦盘再发现无处保存结果。
存储目录不得依赖待卸载/格式化目标，`/var/run` 不能承诺整机重启持久。

## 6. RAID、SMART 与应用接入

### RAID 兼容层

先把原 `getDisabled`、候选加载、最少成员检查和请求处理整理成共享控制逻辑，
再将 `raidPresentationTemplates.ts` 的已确认呈现落到正式 Vue 组件；不把模板变换插件接进正式构建。
默认 RAID5、六级别、原候选来源和 Create/Add/Remove/Recover 各自语义保持不变。
现有响应中可选 `checkRaidPartition`、`mountPath` 等字段也需保留，不能只照产品表格简写字段重建模型。
旧路径同步调用同一 guard 和阶段记录；可以渐进增加可选 taskId，但不把旧请求强行改成新计划协议。

必须独立修复/验证：Grow error 传播、Add 后 Grow 失败的部分结果、多命令错误覆盖、
AutoFix 配置与重启错误、新建 `--assume-clean` 策略，以及前端 `jbod`/后端 `linear` 差异。
JBOD 建议在单独兼容修复中保持前端 `jbod` 请求，并在后端显式支持其 linear 别名，测试旧 linear 调用仍兼容；
该修复须明确评审，未完成前不让 mock 转换出虚假成功。

新增只读发现使用 examine/库存信息，不调用 Autofix。选定 UUID 恢复和“原盘重新加入”属于新增后端用例，
没有完整资格检查前置灰；旧“扫描恢复”继续明确表示可能改配置/组装/重启的原操作。
Remove 不宣传缩容，Recover 不当作 Add，也不承诺原盘数据无损；初始化同步和文件系统扩展状态分别显示。

### SMART 与维护

全局 SMART 与硬盘维护抽屉共用一个服务和配置，不保留原型两套示例状态。
先修首次设备编辑丢温度阈值、配置回填、失败/空响应、弹窗卸载与轮询清理，再迁移呈现。
复用现有测试/属性/扩展/日志/计划接口，解释 smartctl 退出位与真实结果；测试提交成功不是测试通过。
SMART 自检、MD 一致性检查与重建按物理来源进行重 I/O 冲突判断；定时维护由后端调度，网页不充当计时器。
未知、不支持、休眠、命令失败和健康异常分别展示，工具缺失仍保留获授权历史。

### 系统 LVM 与归属交接

只开放单范围→独立系统 VG/thin-pool→卷，或单范围→交给 LightHost 的专属存储。
普通文件、主机、应用组合用途形成分区级独立来源，系统池不进入 Incus VG。
系统 VG 所有权需显式登记并与 UUID/标签核对，不能仅凭名称前缀接管外来 VG。
启动时先恢复只读发现；不支持的外来 LVM/RAID/加密结构保留并保护。

系统应用卷只创建 Docker 数据卷和 LightHost 管理卷，创建成功状态先是“未接入”。
扩容按 LV→EXT4→应用验证记录，FS 扩展失败保留“块设备已扩，文件系统未完成”；不提供缩容。
thin 满池、元数据、监控、VG 余量、discard、恢复点持块的策略必须在目标机实测后开放。
LightHost 管理文件目标还要验证真实挂载、可写、可用容量、开机可用性；16 GiB 演示值不作准入依据。
外部交接建议使用稳定资源 ID、归属、预期 FS UUID、挂载和返回目标，由归属模块返回接收状态。
LightHost 接收/管理接口未落实时，只开放已验证的系统应用路径，相应用途按钮保留并解释缺失原因。

Docker 已有迁移/复制/配置实现，应拆解复用，补齐“核对旧新位置→停服务→复制→校验→切换→启动验证”。
需要单一 data-root、停机影响、旧数据保留和各阶段处理方案；新建数据卷不能自动迁移 Docker。
启动守卫由 procd/block-mount/热插拔协作：md→LVM→指定 UUID 实际挂载→应用。
缺盘、错误 UUID、只读或仅有空目录时应用保持停止，不能回落写 overlay。
服务停止期间配置怎样持久生效、热插拔恢复是否自动启动由各应用模块验证，不用固定 sleep 代替。

恢复点、应用一致性、只读备份视图和回收租约由所有者实现；工作台仅聚合与跳转。
MD 维护、离线通知、备份和诊断按 B11/B12/B15/B16 分批接入，未通过完整生命周期验收的入口保持明确禁用。

## 7. 前端与宿主接入

正式路由在 `web/src/plugins/router/index.ts` 增加 `/storage`，保留 `tab=disks/pools/raid/jobs`。
`/raid` 兼容转入 RAID 工作区，`/smart`、`/smart/task`、`/smart/log` 保留。
资源定位使用稳定 ID，兼容旧 `part` 路径参数时只做当前库存解析，不能把 URL 中的盘符直接当写目标。
正式导航使用 router 的 LuCI base，不硬编码原型根路径；来源模块返回信息只接受受控站内目的地。

共享 StorageQuery 负责请求去重、上次成功快照、freshness、失效刷新和订阅释放；页内只维护选择、抽屉和未提交草稿。
首页当前 `useHomeData.ts` 的 disks/raid 两个 reader 要接成同一存储查询订阅，
并适配 widgetContext，避免卡片和工作台各维护一套事实或重复轮询。
旧摘要 API 保留给其他消费者，新首页摘要由完整库存派生；主页物理盘数不把 MD/LV 再算一块硬盘。
统一处理登出清缓存、请求迟到覆盖、隐藏页面暂停查询和任务仍在后台执行。
普通分区/池操作提交后失效相关库存，按任务返回的实际资源 ID 提供下一步；不能只在本地条形图加减容量。

保留 Card、WidgetPrimaryAction、主题、反馈、gettext 国际化与宿主布局。
打开文件沿用真实文件管理能力及安装/配置入口，无可用组件时显示可复制路径。
应用卷创建后进入对应接入向导；LightHost 跳转必须有实际接收契约；RAID 创建后进入真实同步状态。
新页面不得复制 `IStoreHostShellPrototype.vue` 或通过 MutationObserver 实现正式菜单/弹层互斥。

LuCI 菜单、兼容旧 `admin/nas/raid` 地址、启动脚本和固件依赖在独立 LuCI/打包仓库中，
具体边界见[代码结构](../architecture.md)。本仓库完成 Vue 路由不代表系统菜单已上线；
相应集成改动作为独立交付并绑定版本验收。本次不修改该外部仓库或上游 worktree。

只读账号还需要独立权限批次：当前 `secureHTTP` 对所有请求要求 Read 与 Write 同时满足。
对新存储只读路由明确开放获授权读操作，敏感日志单独授权，写请求仍要求写权限；旧路由保持原策略直至逐项审计。
不能简单全局放开所有 GET。保留同源、JSON 写入和请求大小限制，新接口继续走既有 TCP 边界。

## 8. 实施批次与完成门槛

批次是依赖顺序，不是已经创建的 AgentFlow TODO；本次没有修改任务状态。
每批可拆成可回归的提交，交互迁移、缺陷修复和外部集成各自可审阅。
具体交付和完成判定按[里程碑定义](storage-milestones-20261122.md)执行；下表 D1–D8 保留为架构批次索引，
对应关系见里程碑覆盖矩阵，避免同时维护两套完成状态。

| 批次 | 主要工作 / 对应既有任务 | 交付门槛 |
| --- | --- | --- |
| D1 真实只读工作台 | B01/B06/B08：完整库存、分项能力、正式路由、首页同源摘要、四工作区只读呈现 | 无盘/失败/过期分开；系统/MD/外来签名可见；不引入生产 mock；普通 EXT4 与 LVM 独立；保留首页微调 |
| D2 共用执行底座 | B02/B03/B04/B05/B10：guard、主机锁、幂等日志、任务续看；修复吞错与初始化/恢复风险 | H1/H2/H3 对应部分通过；所有旧新相关写路径清单核对完成；未知身份/占用/日志不可写拒绝执行 |
| D3 普通 EXT4 闭环 | 合格挂载/卸载、任意已验证未分配范围建分区、格式化/删除、结果与文件访问入口 | 原数据/UUID 保留；系统和旁分区范围不变；mkfs/挂载失败与路径冲突能续看；刷新/重启幂等 |
| D4 RAID 与 SMART 正式呈现 | RAID 七类原请求、旧 URL 兼容、健康详情；独立修复 SMART 配置/状态/生命周期 | H4/H7/H8 对应部分；默认值/候选/禁用/字段逐项比较；旧 Autofix 明确影响；只读发现不写配置 |
| D5 系统应用存储 | B09：系统 LVM provider、受限组合用途、系统卷创建/扩容/删除和 thin 处理出口 | H5；所有权、池容量、文件系统容量、失败残留与保护正确；Incus VG 无通用写入 |
| D6 应用可用性与交接 | B13/B14：启动守卫、Docker 分阶段迁移、LightHost 接收与返回 | H6 对应部分；缺盘/只读/晚到设备不写 overlay；Docker 各阶段失败、整机重启和旧数据保留验收 |
| D7 维护与支持闭环 | B11/B12/B16：真实维护计划/结果、持久提醒、一种离线通知、别名/诊断 | H7/H8 对应部分；已读与恢复分离；离线投递/失败重试可查；白名单与大小限制 |
| D8 归属模块扩展 | B15：恢复点一致性、备份只读视图租约、目录选择和独立恢复验证 | H6 备份部分；完整创建/恢复/回收/异常解冻；尚未接入前保留禁用说明 |

D4 的只读展示可以随 D1 整合，RAID 写 UI 切换应等 D2 和对应缺陷验收完成。
D3 不依赖 LVM 或 LightHost；D5 不依赖主机存储接收方才能支持系统池。
D5 的“创建卷”不等于 D6 的“应用可用”，产品状态必须如实区分。
第一批可执行开发切片选 D1：新增契约样例→只读库存与能力→正式共享查询/页面→首页接入→只读协议及浏览器检查。
全部真实写入口按后端能力开关逐项开放；回退到旧页面不能绕过 guard，未完成任务日志不随版本回退删除。

## 9. 验证设计

| 层次 | 重点验证 | 通过能证明什么 |
| --- | --- | --- |
| 无设备测试 | 真实采集样例解析、范围/对齐/溢出、稳定身份、部分失败、所有者、权限、reason code、幂等与锁、逐步故障注入 | 业务边界与错误传播正确，不证明内核/工具支持 |
| 前后端契约 | Go handler 和 TS client 共用 `docs/contracts/storage-v1.json` 等拟新增样例；旧 RAID/SMART 请求捕获比较 | 字段、缺失/null、未知状态、七类 RAID 请求及兼容路由无漂移 |
| 正式浏览器 | 使用新正式页面与 mock transport；首页→详情→草稿→核对→任务→结果；390/768/1600、暗色、键盘/焦点、返回 | 生产视图交互符合确认稿，不能只跑 design 替换环境 |
| 可丢弃 QEMU 磁盘 | H1–H8：UUID/文件保留，选定范围外字节对比，工具失败、swap/holders、换盘、双提交、崩溃窗口、MD/LVM/FS 残留 | 实际磁盘链路和故障行为；仍需目标平台验证 |
| 目标 iStoreOS | 记录工具/内核/固件组合、4Kn/USB 等资格、procd/block-mount 启动、缺盘/延迟盘、整机重启 | 对应平台和能力可以开放；不外推所有固件与桥接器 |

现有 fake store 测试继续保留，新增测试围绕真实风险而非复制实现。
重点故障窗口包含：第一条命令失败而末条成功、Add 成功/Grow 失败、分区成功/mkfs 失败、
mkfs 成功/挂载失败、LV 成功/FS 未扩、写盘后记录成功前崩溃、任务落盘失败、同键不同请求、
scan 失败不能清旧配置，以及从网页断线恢复同一任务。
平台能力组合覆盖 no-lvm/no-thin/no-ext4/no-grow/no-raid/部分级别/no-smart/no-LightHost 和 checking/unknown/error/forbidden，
同时验证历史仍可查看、普通 EXT4 不受无关缺失影响、直接调用 API 也受后端检查。

本机未来构建/测试使用 `/var/cache/build-cache/run.sh -- COMMAND`，核验实际产物目录；
项目 `npm test` 当前仅匹配 `.test.cjs`，新增 `.test.mjs` 时需显式纳入命令，不能因脚本成功便称所有 Web 测试通过。
涉及 LuCI 菜单/启动链的验收必须使用实际集成版本，而不是设计宿主外壳。

## 10. 方案制定时的验证与仍待验证项

本次只新增分析文档及走查记录，未修改正式页面、后端、首页原型或设备配置。
此段记录方案制定阶段；随后 M00–M10 的代码实施与自检情况见[实施记录](storage-execution-20261122.md)。
8 组浏览器观察通过：首页按钮/底链微调、四工作区/手机全宽抽屉、缺 LVM 保留 EXT4、
RAID 能力限制、池容量/归属、任务查询中断、SMART 独立入口、390/768/1600 暗色无横向溢出。
记录见[本次走查](ui-design/storage-workbench/development-intake-review.json)。
使用已经运行的上游设计预览，只做浏览器观察，未启动/停止/重建该预览；这不是当前 worktree 的新构建或生产验收。
观察过程没有浏览器 pageerror、网络写请求或真实设备请求；最初浏览器运行环境和一个按钮定位问题修正后重新完成走查。

文档本地引用、源码行号和 whitespace 已检查；本次未运行构建、后端测试、QEMU 故障测试或目标机操作。
生产 B01–B16 / H1–H8 仍待逐批实现和验证，不能把既有原型检查结果转换为生产通过。
尚需实施阶段核实的关键事项是：平台工具及初始化策略、任务落盘的目标文件系统、只读权限策略、
LightHost 接收契约、LuCI/启动配置版本，以及 thin 余量/满池策略；这些不影响开始 D1 的代码开发。
