# A 版存储生产开发：里程碑与验收账本

> 阶段记录：本文进度、待办与问题状态属于原记录的上下文，不代表当前版本状态。阅读边界见[产品资料索引](README.md#阶段记录)。

> 2026-12-05最新优先级：先保证后端契约/模型/实现，UI对照后置。C1/C2已完成，af3fa98e已部署用户重启后的30.7，C3的59接口传输/认证/响应、有效预检、撤销回执及旧RAID安全拒绝通过；正向磁盘实写/使用方与根启动不计完成，待可信专用资源/配套运行时/固件。详见[独立账与后续有限门禁](storage-production-20261130/api-contract-20261205/README.md)。


> 最新（2026-12-04，F1授权追加单轮已停止）：3a166e62标准部署/摘要核对与本地索引重建已执行；实际冷缓存base目录与mirror同时缺失，仍进入SDK全历史clone，未编译包。已核实唯一容器身份后受控停止，OOMKilled=false，0新VM/业务apply/旧VM重启/外层部署。新真Git红绿锁定冷路径，修复910a12df完整33项通过但未部署；单轮授权已用尽，等待再追加实际SDK验收。原E3同boot、九任务/根/点/配置/独立文件摘要与设备节点保持、OOM0；M5.3/M5.4仍未完成。见[本轮分账与具体续作](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/f1-sdk-extra1/README.md)。

> 最新（2026-12-04，F1三轮停止）：已确认阻断态生产源7ccbc7c1、完整后端/race、206项Web和8组合16图的候选只读检查已通过。新0.18.1-test20261204a三架构runtime/40项资产已构建；正式SDK三轮未产出合格四包：R1固定pin全历史fetch、R2 canonical TLS超时、R3缺索引导致SDK抛弃seed基础库并全量clone。R1/R3受控停止，非OOM，0新VM/业务apply/外层部署。builder固定pin修复1c0125c已实用；索引修复3a166e62本地31项通过但未部署，按三轮上限等待追加1轮实际构建授权。新原生实装/系统专用回写、LightHost/Incus与完整A仍待验。见[F1当前分账与具体续验](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/f1-sdk-r3/README.md)。

> 最新（2026-12-04，已确认阻断态接入候选）：用户已确认3c241bcc；生产内容扫描保留特殊文件拒绝，结合原Docker登记、当前配置与实际inode/bind视图说明来源，只有两个已知写前代码进入“暂不能回写”。206项Web、类型/生产构建、storage/RAID和相关race通过；第3轮生产构建+真实原API/候选内容接缝8组16图/10项通过，16只读检查、0apply/重启/安装。9原任务/控制/boot保持。直接测试进程的运行时身份拒绝未放宽；新SDK包/新不可变系统及真实原生API仍另验。下一F1→F2→F3有限三轮，M5.3/M5.4与外层部署未完成。见[本轮分账与任务树](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/production-source-blocked-r1/README.md)。

> 最新（2026-12-04，E3重置组合限定通过）：独立ROOTMAINT 2核/1 GiB VM的原生根/两点/选点恢复分别通过，正常重置15项、随后普通boot13项，生产A只读8组16图/10项通过；同LV/FS UUID、原任务/点历史与独立Docker内容保持。宿主可用内存最低15.33 GiB、SSD39.66 GiB、来宾OOM0。回写预检拒绝，原生只读诊断定位到基础层保留旧Docker目录的backingFsBlockDev块设备节点；9原任务/控制字节保持，0回写/重启/删除/移动旧来源，不放宽guard。已知写前拒绝的独立A提案待人工确认；E2所有者安装契约只读核对完成，配套runtime/Incus实样仍未通过。M5.3/M5.4与外层部署未完成。见[E3分账](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/README.md)。

> 最新（2026-12-04，E1第二次追加限定通过）：只新增2 CPU/1 GiB的rootqual5，重任务串行。正常迁移11项、真实rsync部分中断14项（4/128完整叶子）、原目标显式续作11项、一次普通启动12项通过；同根/UUID/文件/容器及15个原任务字节/状态保持，续作0格式化。Python28/lab Go2通过，工件包清单绑定与VM分配前资源余量门禁已补；完整A/外层部署仍0。本轮daemon约1秒正常退出，仅取得基线栈，原512 MiB强杀原因/修复未解决，不把1 GiB配置当最低内存或产品修复。验收后仅宿主暂停35个已核实旧QEMU，保留RAM/COW，当前VM运行，外层保持。下一Incus只读前置发现原生程序存在、配套runtime/env/init缺失，CanPlan正确关闭；M5.3/M5.4未完。见[实证与资源分账](storage-production-20261130/M5/consumer-continuity/e1-extra2-20261204/README.md)。

> 最新（2026-12-04，E1用户授权追加一轮停止）：已重读用户重置后的外层旧包/普通EXT4根，未部署或写入外层。仅新rootqual4：有效单网卡夹具6项、原根开启只读15项、两点/选点恢复16项、退出16项、原LV重新开启16项通过；正常迁移前置首次捕获native TERM后5.075686秒KILL dockerd并KILL containerd、shim仍在，后端60秒后DOCKER_STOP_NOT_CONFIRMED拒绝，未复制/切换。7项只读保全、17项本地Python通过；测试注入rsync信号0，实际部分复制/续作/普通迁移后boot与完整A仍未通过。按本轮上限停止，不改native超时或强卸载；旧失败现场/外层保持。见[追加轮最终分账](storage-production-20261130/M5/consumer-continuity/e1-extra1-20261203/README.md)。M5.3/M5.4未完成。

> 最新（2026-12-03，E1三轮停止）：Q3限定通过已提交f97a51ee。继续真实复制中断：R1观察器环境失败但迁移正常完成；R2原生stop后遗留容器merged挂载，原复制接缝安全拒绝；R3新VM唯一次原生stop 2.284秒正常退出，未观察强杀/残留，具体原因未复现。真实中断/续作仍未通过，已按三轮上限停止修改与重跑；7项只读保全、0中断信号/0旧VM重启或卸载。见[E1失败与保全账](storage-production-20261130/M5/consumer-continuity/e1-stop-20261203.md)。未改生产Go/guard/Web或SDK/native init，不加超时或放宽保护；M5.3/M5.4未完成。

> 最新（2026-12-03，Q3限定通过）：锁定SDK四包原生离线安装7项、新v5不可变工件8项、基础资格15项、真实LV根开启15项、两点/选点恢复16项、退出12项、原卷重新开启16项分别通过；独立Docker同容器/镜像、点后文件与内容/硬链接/符号链接/xattr保持。只初始化新的可信raw LV，4次业务请求的新boot，0手动reboot/服务start；原任务后验不重放。26项本地Python回归，Go/backend/guard/Web未变，本轮0完整A浏览器。旧包在线升级仍安全拒绝；Incus配套运行时/实样、真实复制中断、新包重置/回写组合与M5.4仍待验，M5.3不标整项完成。失败轮次及证据见[Q3独立账](storage-production-20261130/M5/consumer-continuity/root-package/q3/README.md)；全部旧根/原始镜像/失败现场/外层保持。此条优先于下方历史“根资格未通过”。

本轮基线：`storage-development-handoff-20261130.md` 及其最新优先级。设计已确认，生产不能导入内存原型或模拟成功。每项首次验收失败后最多修正三次；记录原因与结果，通过即继续。新增产品语义先补原型并交人工确认。

## 需求、流程、入口与验收映射

| 需求 | 已确认原型流程 | 生产入口 / API（均为 storage/v1 下） | 开始时现状 / 缺口 | 验收方法 |
| --- | --- | --- | --- | --- |
| 首页轻量操作及 A 四工作区 | HomeSummary、HomeDiskDialog；Workbench、PoolsRefinement | pages/index、home、StorageHomeSummary/HomeDiskDialog；pages/storage；inventory/ | 已有生产组件与四工作区；新字段、卷行主操作和原型存在差异，须逐项对照 | 生产构建浏览器桌面/手机、明暗；简单弹窗/复杂跳转；选择、返回、取消、滚动及焦点 |
| 整盘/分区/空闲范围 GPT 规划 | DiskFlow/Adjust + storageDiskEditorPrototype；数量/滑块、4 MiB 默认/1 MiB 高级、GPT 名称 | StorageDiskEditor、diskEditorDraft/Client；editor/inspect/、editor/plans/、layout/apply/；ext4/editor*、purpose/editor_owner | 已有真实卸载、idle 检查、签名最终计划、多 draft、阶段执行；生产前端仅逐个指定容量，缺数量、滑块、对齐和命名接入 | 512/4096 扇区、保留邻分区/引导、名称边界；未确认不写、忙失败停止、身份改变拒绝；专用 Loop 文件/UUID/配置证据 |
| 保留 EXT4 挂载 | HomeDiskDialog、FilePartition | StorageMountFlow；plans/、plans/apply/、editor/mount-point/；ext4/writeguard | 已有唯一 UUID 资格例外和 blockphy 目录推荐；通用 LV 不能滥用普通分区例外 | 哨兵文件与 UUID 前后相同；目录冲突、符号链接、占用；卸载/开机配置分别核对 |
| 通用卷与分阶段初始化 | PoolsRefinement + volumeLifecycle；名称/容量/默认格式化挂载，高级仅格式化或仅建卷 | StorageVolumeOperation/Pools/ResourceActions；lvm/plans/、layout/apply/；lvm/volume_*、ownership、inventory/system_volumes | 生产限定 docker/lighthost-management，用途与使用方耦合；固定格式化 EXT4；已有原卷 finish 机制可复用 | 三种初始化结果真实读回；持久阶段、未知受理仅查询、失败续作不重复 LV/mkfs；旧登记兼容 |
| Docker 文件系统使用方 | 已挂载卷 → 后续使用 → Docker | StorageDockerHandoff、dockerClient；docker/*；dockerapp、appvolume、appmount | 已有迁移/目录核对及启动保护；LV proof 限定历史用途，需要接收可信通用卷，保持消费者互斥 | 目标挂载 proof、迁移失败续作、回读 data-root、源文件保留；另一使用方/Incus 拒绝 |
| LightHost/Incus 所属模块管理 | 主机存储单独入口；管理目录由 LightHost 选择 | StorageHostHandoff；host/*；hostapp，inventory | 已有登记与保护；通用创建移除新用途选择，同时兼容旧 LightHost 管理卷 | 通用操作拒绝 Incus 内部卷，旧登记可读；主机模块及 storage/RAID 回归 |
| LV 系统沙箱一键设置 | Sandbox/Dialog；可信未格式化 LV → 核对 → 初始化/重启 → 实际运行 | 首页 LauncherToolAction；旧 nas/sandbox、nas_sandbox_usecase；storage 尚无 LV 沙箱闭环 | 旧清盘协议不可复用；缺 LV 准入、外部控制状态、启动期 proof、重启后 root upper 对账 | 独立 VM 可启动物理来源；真实冷启动 boot ID + VG/LV/FS UUID + upper；现有沙箱只读，不覆盖 |
| 沙箱恢复点与维护 | 创建恢复点、恢复、退出/重置/回写分别确认 | recovery/system*、freeze、旧沙箱脚本 | 有通用恢复点与冻结模块；不能绕过根保护，需离线根恢复与基础版本/外部状态协议 | 根写入一致性、外部挂载不在范围、控制状态不回退、离线恢复/失败证据 |
| 任务、能力与安静刷新 | 待确认、受理未知、部分失败、缺组件、后台更新保持表单 | execution/statefile/lease/lvmguard；query/useStorageQuery、PendingSubmission、TaskRecords | 已有持久任务、锁、签名、幂等、取消受理；须覆盖每个新增阶段及进程恢复 | 故障注入和 race；重启对账、任务不重复写；浏览器轮询保持 DOM/输入/几何 |
| RAID 既有契约 | 原 RAID 选择/核对/执行 | StorageRaidWorkspace、raidController；原 raid 路由及 storage 适配 | 保留既有实现，不进入普通布局批次 | storage/RAID 回归、原请求协议不变 |

## 有限任务树

1. **M0 基线核对**：读文档/源码、打开健康检查所属预览、VM 只读核对；产出本矩阵和保护基线。
2. **M1 GPT 与普通挂载**：补齐服务端名称/对齐契约 → 同一生产编辑器数量/滑块 → 领域/故障检查 → 专用资源真实闭环和浏览器结果断言。
3. **M2 通用卷生命周期**：兼容登记 → 仅建卷/格式化/挂载阶段 → 后端生成稳定目录 → 原任务续作 → 按原型前端列表及详情接入。
4. **M3 使用方**：Docker 接收通用已挂载 EXT4 → 迁移/回读；LightHost 归属及旧登记回归；消费状态与维护入口对齐。
5. **M4 LV 沙箱**：现有状态只读识别 → 准入/外部状态/早期启动接缝 → 新专用 VM 来源启动验证 → 根恢复点与独立维护。不能用当前运行后才出现的 Loop 证明冷启动可达。
6. **M5 综合交付**：生产构建浏览器矩阵、后台刷新/焦点/滚动、后端 storage/RAID/race；部署记录版本/备份/摘要/读回；列明所有未验证范围。

每项通过条件包含相应生产 API 的真实结果；仅单元测试或原型通过不可标为已部署/已真操作。复用现有模块，避免另建平行执行器。

## 分账记录

| 里程碑 | 原型对照 | 后端/前端本地验证 | VM 真操作 | 部署验收 | 修正轮数 |
| --- | --- | --- | --- | --- | --- |
| M0 | 文档、源码和 5180 A 实际页面已核对；`/health` 归属为本 worktree | 矩阵与任务树已建立 | SSH 只读：6.6.144；sdc1 → /ext_overlay；root upper=/ext_overlay/upper；现有 LVM 来源为 Loop | 不适用 | 0 |
| M1 | 普通 GPT 规划已接入数量、滑块、边界、名称与对齐；完整 A 仍有下列缺口 | storage/RAID/server 及旧 NAS 回归、90 项前端存储测试、相关 race、类型检查和生产构建通过；安装器拒绝/恢复与 hotplug race 通过 | 专用新镜像 512/4096 扇区真实执行通过；第 3 次授权追加普通 GPT/挂载门禁 17 项、10 图通过，文件哈希与 UUID 保留 | 后端/Web/guard/hook 配套部署及真实 Ready 验证通过；原 VM 沙箱及 boot ID 不变 | 原生 1 次修正；浏览器三轮及前两次单轮追加失败，第 3 次授权追加的普通 GPT 子范围通过；整版 A 尚有未实施缺口 |
| M2 | 名称选填与生命周期对照已接入；用户确认 4 MiB，原型默认 8 项/4 图复核通过 | 96 项前端测试、类型/生产构建、storage/RAID/server/guard 及相关 race 通过；增加配置与生产转换回归 | 专用镜像三种初始化、后续初始化、卸载/手动重挂、配置失败续作及 lvcreate 后真实进程中断续作通过；生产浏览器 20 项/13 图/6 任务通过；文件/UUID/根及 boot ID 保留 | 后端/guard/hook/Web 配套 r2 通过；后续 Web 容量修复已部署 | 原生第 3 次通过（先前 1 次误中断、1 次配置策略缺口）；浏览器第 1 次修正后第 2 轮通过 |
| M3 | 通用卷进入既有 Docker 流程；Incus 所属入口和长名称布局对齐 | 98 项前端、类型/构建、storage/RAID/server/guard/service/NAS 与相关 race 通过 | 隔离子 VM 真迁移/失败续作 9 项/5 图；外层 Incus 只读 6 项/4 图通过 | 后端/guard/Web 配套部署通过；Unix LuCI 网关前置拒绝测试通过 | Docker 环境占用诊断 1 次后续作通过；Incus 手机换行修正 1 次后通过 |
| M4 | LV 开启/续作/重启对账及共用 A 首页/侧栏已接；根恢复点与维护仍缺 | 七包 race、完整 storage/RAID/server/guard/service/NAS、129 项前端及类型/生产构建通过 | M4b/c/d 及 M4e 首次开启子门禁见下；生产 UI 续作仍待真操作 | 外层保持 M4a r3；新 M4e 专属 VM 当前根配套 R3，通过副本分别保留 | M4 总体未完成；不混算原型与各次生产子门禁 |
| M4c 子门禁 | 复用已确认的卷/使用方边界；未改原型 | 全局归属与同池 namespace 回归、相关 race、完整后端回归通过；原生 supervisor 新增 3 项 race 回归通过 | 同池生命周期 22 项/3 任务；授权追加第 2 轮原生 Docker 冷启动 26 项通过 | 独立 final COW 内原生候选补丁；ROM/containerd/init 保持，外层未部署 | 原三轮与追加第 1 轮失败保留；追加第 2 轮子门禁通过，正式原生包集成仍待验收 |
| M4d 子门禁 | 已确认的失败续作与保留文件语义；未改原型 | 当前 boot 与历史任务分离、续作拒绝变更 FS/固件；领域及 storage/RAID 回归、相关 race 通过 | 缺盘 8 项、源返回 11 项、原卷续作真实启动 9 项、文件/Docker 22 项及 6 组前后比较；最终失败/运行浏览器 14 项/8 图通过 | 仅独立 lifecycle COW 的基础根与根 LV 配套 R2；原始与已通过父镜像 SHA/外层均保持 | 此限定子门禁通过；API/首页与根恢复点维护继续分账 |
| M4e 首次开启 | 同一 A 组件：首页居中/管理侧栏，真实名称与所选原卷 | HTTP 严格权限/签名/最终确认；本地前后端检查通过 | 生产交互 11 项/17 图；真实启动 15 项；最终运行态视觉 9 项/8 图；一次 apply、一次格式化 | 新专属 VM 首次根与配套 R3；外层未部署，基础根仍 R2 | 第 1 轮首页别名失败；第 2 轮功能/启动通过而视觉未过；第 3 轮视觉通过。续作子门禁待验收 |
| M4e 生产续作 | 共用 A 失败与继续流程，已确认含重启 | 缺失来源理由、真实 SFC 回执终态/未知边界；133 项前端、类型/构建、完整后端与相关 race 通过 | 缺盘 10 项、源返回 12 项、显式 UI 续作真实启动 14 项；缺盘 UI 5/4，继续 UI 10/9，最终运行 UI 9/8 | 独立 shared-resume 子副本基础根/实际根均配套最终候选；父与外层保持 | 徽标红色检查后修正；完整继续与真启动第 1 轮通过；M4 总体仍缺恢复点和维护 |
| M5 | 待实施 | 待实施 | 未执行 | 未部署 | 0 |

本轮不进行物理硬盘破坏测试。认证值不进入代码、报告、截图或日志。

## M1 本轮已实施和仍待完成的边界

已实施：现有 GPT 与可信空白盘的普通多分区规划；4 MiB 默认、1 MiB 高级对齐；GPT 名称及 UTF-16 长度检查；计划与最终确认分离；新建/格式化后保持未挂载；结果跳转现有保留文件挂载。签名、身份、任务、锁、hotplug 协调及普通 EXT4 执行继续使用现有模块。保留旧独立“格式化并挂载”的协议，显式 `formatOnly` / `noMount` 才选择新流程。

真实执行修正：数据盘选中独立范围时，准备和执行两阶段均只检查所选范围；原先执行阶段仍要求邻分区空闲，已修正并加回归。中文名称在 VM 的 parted 中即使指定 UTF-8 locale 仍可能被丢失，现通过原有受保护块句柄只更新 GPT 名称字段及主备 CRC，并读回检查全部其他字段/邻区。未放开系统保护或 Incus 权限。

尚未完成：MBR 清空重建入口仍禁用；执行器仍有每份计划 12 项上限；LVM 组合推荐、各用途数量、128 分区规模、批量挂载以及整个首页/四工作区完整新 A 对齐尚未全部接入。不得将上述 M1 子范围描述为 M1 全部或总目标完成。M2/M3 的后续结果见各自记录；LV 沙箱整体和本段完整 A 缺口仍未完成。

浏览器记账：

- 第一轮：16 个命名场景检查、9 张截图；真实手机创建 32/16 MiB EXT4、GPT 名称、未挂载读回和结果入口实际挂载通过。因临时会话缺 UCI ACL，出现 4 条页面错误，整体记失败。
- 第二轮：专用载体余量不足测试脚本最初的 256 MiB 保守门槛，在创建资源前停止，无本轮写入。按 128 MiB 镜像 + 32 MiB 余量修正测试门槛；生产分配检查未改变。
- 第三轮：桌面明暗通过，手机亮色“核对方案”后等待核对页超时；页面异常 0。由于未捕获响应和顶部提示，原始根因不能追认。仅创建了专用镜像，未到最终应用步骤。
- 用户明确授权追加 1 轮：同一空白专用镜像的只读 API 及手机流程探针成功，原超时未稳定复现。已修正规划预检错误被上方滚动遮盖的问题：错误在固定底栏显示、聚焦，草稿不丢。新增预检响应证据、拒绝可见性故障注入与真实 API 后续断言。
- **追加轮仍失败**：[报告](storage-production-20261130/M1/extra-round/browser/review.json)、现场：`storage-production-20261130/M1/extra-round/browser/failure.png`（历史产物，已清理）。桌面明暗真实预检通过；手机亮色故障注入验证拒绝可见、聚焦、保留草稿且无布局写入，通过。接着真实预检返回 `PROCESS_BUSY: 进程 6437 正在使用所选来源，请先停止使用后重试`，测试停止，没有受理最终布局应用。无页面异常。该 PID 随后已退出，无法据新 PID 或猜测把它归为 lsblk、blkid、LuCI 或业务程序；第三轮原始超时仍不能完全追认。禁止通过白名单任意进程或绕过 idle 检查让门禁变绿。

用户随后明确授权再追加 1 轮诊断修复（本轮为第 2 次单轮追加）：

- 新增最小进程证据：读取 `stat` 的进程名、PPID、启动 tick，记录匹配的设备与 FD/映射类别；不读取 `cmdline`、环境或文件路径。进程已退出时仍保留检查开始时的身份，不向重用的 PID 追认父进程。
- [只读探针证据](storage-production-20261130/M1/extra-round2/diagnosis-aligned/occupancy.json)：明确专用空镜像，8 次预检中 1 次捕获 `lsblk` PID 1809 / start 20947312；父进程为 quickstart PID 25988 / start 20936769，匹配 `raw-block/fd/4 device=7:41`。这证明本服务并行读探测会与占用检查冲突，不把先前已经退出的 PID 6437 追认为同一来源。镜像始终为零分区。最初探针漏传起始扇区，被对齐校验拒绝，修正为显式 4 MiB 后才获得有效占用证据；原始报告保留于 diagnosis 子目录，不计作有效占用检查。
- 新增小型 `blockprobe` 协调窗口：读探测可并行；空闲检查等待已有读探测结束，检查期间暂停本服务新探测。覆盖库存命令/EXT4 几何、编辑器 GPT/空盘探测及旧 NAS 两处 lsblk；不按 PID、进程名、父进程或只读标记豁免占用，不参与写入授权。外部句柄、命名空间挂载、内核独占检查保持拒绝。
- storage/RAID/server/storage-guard 回归，旧 service/NAS 库存回归，blockprobe/EXT4/inventory 及 service/NAS race 均通过。新增测试覆盖读探测排空、检查窗口阻止新读、取消等待，以及同名外部 lsblk 仍被拒绝。Web 源码及生产资源与上一轮相同，沿用其类型、生产构建及 90 项测试记录。
- 修复版已部署，最终后端摘要 `0724d2900e8208d47c57854bcfc73cb9b7105b016bfc642ef7f31b92edf0884b`，备份 `/root/quickstart-backups/storage-a-gpt-20261130-extra2-final`；见 部署记录：`storage-production-20261130/M1/extra-round2/deploy-final.log`（历史产物，已清理）。
- **本轮唯一一次完整浏览器门禁仍失败**：[报告](storage-production-20261130/M1/extra-round2/browser/review.json)。14 个命名检查、9 张场景截图（另有失败现场）；四尺寸/主题组合的真实预检、返回/取消、草稿保留均通过，手机暗色真实 30 秒刷新保持 DOM/输入/焦点/滚动，通过；5 次真实预检响应均成功。故障注入拒绝可见性通过，浏览器异常为零。最终已受理任务 `30981b2dc541a49492a153fef8ca218c10e7dfdcbbfbf1e2261121d0f35655ae` 进入 failed，错误 `RECOVERY_HOTPLUG_UNTRUSTED`；没有进入布局写入，也没有重放失败任务。
- 只读核对确定新的拒绝原因：[权限和运行证据](storage-production-20261130/M1/extra-round2/readonly-host.txt)。`/usr` 与 `/usr/libexec` 均为 root:root、目录模式 **2775**，含组写权限；现有 `appmount.Open` 按明确规则拒绝组可写目录。guard 为 root:root 0755，hook 为 root:root 0644。本轮没有修改这些目录权限，也没有放宽保护。部署 smoke/摘要检查已通过，但没有覆盖父目录可信性，因此部署功能验收仍不通过，不能据此归咎于占用修复或宣称热插拔保护可用。
- [最终库存与任务读回](storage-production-20261130/M1/extra-round2/final-readonly.json)：目标仍为 fresh、可信、零分区，无文件系统；根仍为 sdc1 → /ext_overlay，boot ID 与本轮开始相同，未重启或覆盖已有沙箱。本轮最终创建、挂载及哨兵文件卸载/重挂验收未到达；不得沿用首轮旧通过值冒充本轮通过。

第 2 次追加额度已用完，停止修改与重跑，等待用户决定是否追加修复 VM 目录权限及部署前可信性检查，再进行一次完整门禁。M1 整体仍未通过，M2–M5 未因此自动记为完成或开始。

用户明确授权第 3 次单轮追加：修复上述两处目录权限、补部署前可信性检查，再跑完整门禁。

- [权限修正](storage-production-20261130/M1/extra-round3/permission-repair.txt)：先核对两处均为非符号链接、root:root 2775，再仅去掉组写位，结果为 2755；没有递归改权限。fstab SHA256 保持 `7e78f672dbd86a1b1b1d8f16adc3deb4c89cb97dad6c481e2e44a76d5a3b9da7`，原沙箱 UUID `8fa0b1ff-56ab-4296-8796-87e776f3f19d`、boot ID 和 root upper 证据留档。目录权限修正获本次授权，不由安装器自动执行。
- `hotplug.Native.CheckInstallPaths` 复用 `appmount.Open` 只读验证 guard/hook 的既有父目录（须已存在且可信），拒绝符号链接及不可信权限；guard 新增只读 `hotplug-install-check [ROOT]`、`hotplug-ready [ROOT]` 命令。前者用于安装器替换/停服务前检查，后者复用原 `Native.Ready` 核对实际组件、父目录、hook 内容和协议，失败恢复旧部署。`verify.sh` 对配套 guard 部署再次检查 Ready。
- 安装器回归：`storage-production-20261130/M1/extra-round3/installer-tests.log`（历史产物，已清理）：保留现代/旧 LuCI、明暗资源、Web-only、健康失败恢复与配套组件恢复场景；新增前置拒绝不替换/不停服务、安装后拒绝恢复配套发布，通过。hotplug 与 storage-guard race、storage/RAID/server 回归通过。
- 部署：`storage-production-20261130/M1/extra-round3/deploy.log`（历史产物，已清理） 成功，备份 `/root/quickstart-backups/storage-a-gpt-20261130-extra3`；后端 SHA256 `86d76751df3af43c34a3af96dd4b0b116929ec0cdeda33b4ec19b221a4bb1db0`。VM 上两种新只读检查均通过，见 [组件核对](storage-production-20261130/M1/extra-round3/installed-readiness.txt)。Web 未改变，继续使用上一轮已验证的类型/构建/90 项存储测试及资源摘要。
- **本轮唯一一次完整生产浏览器门禁通过**：[报告](storage-production-20261130/M1/extra-round3/browser/review.json)，17 个命名检查 / 10 张场景图，拒绝可见性另记故障注入检查，页面异常为零。桌面/手机 × 明暗四种组合、返回/取消、草稿保留、焦点、滚动、真实后台刷新通过。5 次真实预检成功，最终创建/挂载/卸载/重挂共 4 个独立任务全部 succeeded，未重放前一轮失败任务。
- [最终实际读回](storage-production-20261130/M1/extra-round3/final-readonly.json)：32/16 MiB EXT4 与中文 GPT 名称正确，新建结果均未挂载；结果入口进入通用保留文件挂载，随后写哨兵并卸载/换手动目录重挂，UUID `ea0348c3-4f74-4c4b-9e7c-0dd20ec19d92`、文件 SHA256 `92c3b756bc77cd0d0822eab66b0644b21945957740025fd79a7f0b27416b3248` 保持，卸载前后 fstab 摘要相同。重挂后的 fstab 按新目录正常更新，不将其与整个测试前的配置摘要作相等断言。
- [既有沙箱核对](storage-production-20261130/M1/extra-round3/host-after.txt)：原 sdc1 EXT4 UUID、root upper 来源、boot ID 均未变；未重启、未覆盖。此结果只证明上述普通 GPT 子范围；前述 MBR、128 分区规模、组合规划等缺口依然保留。

## M2 实施细分与明确门禁（本项计数从 0 开始）

1. 兼容旧登记，新增通用卷身份、显示名称与初始化目标；不伪装为 Docker/LightHost 卷。内部名/UUID/自动目录保持稳定，消费者独立。
2. 扩展原 LVM 计划与执行：仅建 LV、仅格式化、格式化并挂载三种结果；初始化和挂载均以实际 UUID/签名读回。原有 `finish-system-volume` 续作复用，未知受理只查询，已有匹配 EXT4 不重复 mkfs。
3. 复用现有 EXT4 挂载、目标目录、fstab 原子更新与钉住句柄校验，增加所属 LVM 的准入证明；不扩大普通 EXT4 无硬件身份例外，不改 Incus 内部卷。保留旧业务请求语义。
4. 生产表单按原型改为名称、容量和高级初始化选项；卷/文件系统/目录/消费者分层，结果选中新卷，维护收拢，失败显示实际剩余步骤。自动目录由后端返回，手动路径推荐 /mnt。
5. 领域/故障/幂等/并发/race 与 storage/RAID 回归；新建独立可销毁池真操作三路径、部分失败续作、文件/UUID/fstab 保留；前端类型/构建和桌面/手机明暗真实浏览器对照。未通过最多优化三次，需要产品语义或额外资源时按原约定询问。

### M2 前期开发检查点（历史，后续状态见下）

- 原 `lvm` 计划/执行扩展通用卷；旧 Docker/LightHost 显式用途请求保持原格式化语义。新增 `initialization=raw/format/mount`、初始化/挂载/卸载操作；自动目录为后端卷 ID 派生，名称仍选填，空名称沿用“存储卷”。复用现有 attention 别名服务，在已受理任务的 host lease 内保存初始别名；续作不覆盖之后的人工改名，不另建命名登记。
- 原所有权登记兼容读取旧记录，保留通用卷意图、预期 FS UUID、挂载与开机设置。快照分别展示未格式化/EXT4 未挂载/已挂载/使用方；LV 容量和文件系统容量保持分离。创建入口能力按三种初始化结果分别检查，缺格式化/挂载能力不假称只建卷也不可用。
- 原 LVM 工作流复用 LV 创建、格式化和 `finish-system-volume` 续作；新增只消费原 LV 的初始化/挂载/卸载。挂载通过所属 LVM 的来源、池和 UUID 证明构造钉住句柄绑定，再复用 EXT4 原生挂载、正常卸载和 fstab 原子更新；没有扩大普通 EXT4 的无硬件身份资格例外。挂载目录读取错误也按未知停止，不将错误当作空目录。
- 补 `lvcreate` 实际完成但 UUID 登记尚未保存的对账间隙：创建意图先持久化卷专属 nonce 标记，创建时写入该 tag。续作仅在专属 tag、池、来源、名称、容量、空白且未占用均吻合时登记观察到的 UUID；标签缺失、容量漂移、已有签名、Incus 归属均拒绝。清空服务及任务管理器内存后的领域测试通过，证明未重建或格式化；尚未证明 VM 进程崩溃/重启场景。
- 组件/故障及相关 race 通过，日志在 [M2](storage-production-20261130/M2/)；前端新增通用计划摘要和下一步状态投影，92 项测试、类型检查和生产构建通过。类型检查初次发现 4 处可选 `details` 访问错误，已修正。全后端首次回归在未改动的 freeze 成功子测试触发其 30 ms deadline；单独重复 10 次：`storage-production-20261130/M2/freeze-timeout-diagnosis.log`（历史产物，已清理）、串行全 storage/RAID/server/guard 回归：`storage-production-20261130/M2/checkpoint-backend-tests-serial.log`（历史产物，已清理）通过，没有扩大生产冻结超时或修改冻结测试。
- 产品决策已确认：用户明确选择“后端要求 4 MiB 对齐”。[容量候选](ui-design/storage-volume-alignment-20261130/README.md) 已转为原型默认，历史 1 MiB 仅由比较参数保留。生产滑块与精确容量均按 4 MiB；17 MiB 明确拒绝，20 MiB 可规划，禁止暗中舍入。
- 前端已接入名称选填、容量滑块/精确值、三种初始化、后端实际目录摘要、手动目录及独立开机策略；列表按卷/容量/文件系统/目录/操作组织，维护收拢；结果先查询原任务，再核对唯一卷、实际容量、文件系统 UUID 和挂载后提供下一步。新建文件系统的预检 UUID 与已有 UUID 分别核对，任务成功但结果未核实不得提供下一步。
- **仍待完成**：专用 VM 真操作、完整生产浏览器门禁、配套部署与实际启动/崩溃对账。当前开发不能视为 M2 生产完成；Docker 通用卷消费与 LV 沙箱仍属 M3/M4。M2 构建产物独立存放 SSD 的 `work/bin/m2`；必须配套部署后端与 guard 后再写通用卷登记，不能让旧版解码器读取新增字段。

没有结束或白名单放行占用进程。历史原生失败记录中的签名已脱敏；会话值扫描未发现认证信息写入本轮证据。

部署单独记账：前两次错误健康地址均触发安装器恢复；第三次使用 HTTP API 的 `http.sock` 成功。此机已有 `quickstart-storage-lab` 部署元数据，后续使用其现成 Unix 健康入口，不把内部 `local.sock` 当 HTTP API。最终后端和 Web 摘要/备份分别见 `storage-production-20261130/M1/deploy-final.log` 及追加轮部署记录。现有 sdc1 沙箱未被替换，也未重启 VM。

证据目录：[M1](storage-production-20261130/M1/)。原型历史 586 项检查未在本轮重跑，也不计入生产验收。VM 冷启动、沙箱 LV、物理硬盘未验证；专用测试镜像保留用于续查，不清理其他任务资源。


### M2 本次执行记录（进行中）

- 容量规则用户已确认 4 MiB；默认原型的桌面/手机明暗复核 8 项通过、4 图，见 [已确认原型](ui-design/storage-volume-alignment-20261130/approved-review.json)。历史候选结果不改写。
- 创建、初始化、挂载与实际结果前端已完成接入；95 项存储测试、生产构建通过。提交在途期间暂停未知受理查询，避免正常响应与原任务查询竞争结果页；传输失败或退出后仍按同一 key 查询，不自动重交。
- 专用新镜像 `m2-generic-03e3216dea56586b.img`，仅此镜像及其新池 `ab0bc2a4dcff96e2f9c74179` 用于 M2 写入。所有任务保存在原生产任务目录，受理 ID 立即落证据；报告不保存签名计划或认证信息。
- 原生第 1 次运行被我误判为停顿并用 SIGQUIT 终止；栈和后续阶段证明它仍在推进，不能记为死锁。池与 raw 创建已完成，format 任务停在意图登记前。只读核实无该卷意图、无同名 LV、无写命令步骤后，通过原任务 Reconcile 确认中断，保留旧记录，再进行新的预检；没有重放成功任务。证据：[中断阶段](storage-production-20261130/M2/native-r1-interrupted.json)、后续 `interruptionReconciled`。
- 原生第 2 次在手动重挂关闭开机策略时暴露 `FSTAB_VERIFY_FAILED`：实际挂载成功，但旧 Fstab(false) 只禁用原记录，保留原目录，也不为新 UUID 建禁用记录。新增针对新 UUID 与变更目录的真实文件事务回归，修复前失败：`storage-production-20261130/M2/mount-policy-red.log`（历史产物，已清理）、修复后通过：`storage-production-20261130/M2/mount-policy-green.log`（历史产物，已清理）。通用卷 ConfigureMount 复用原原子事务，完整保存目录与启用策略；原 Fstab(false) 继续只禁用，不改变旧业务语义。
- [第 3 次原生运行](storage-production-20261130/M2/native-r3.json)通过：原池续作、卸载/重挂及原 raw 后续初始化均完成；配置故障后原任务保留 preparing，finish 只保存配置与归属，没有 lvcreate 或 mkfs。哨兵 SHA256 `e703e59cd6402de8516df0ed0793ea26e0a63df0a32ec7a4dd958a26a21bb952`，EXT4 UUID `270d5fc8-b288-4459-89fe-8a5feb1bb6ca`；root 挂载与 boot ID 前后相同。
- 当前配套部署 `storage-m2-generic-20261130-r2`，后端/Web/guard/hook 与真实 Ready 检查通过；部署记录：`storage-production-20261130/M2/deploy-r2.log`（历史产物，已清理）。完整 storage/RAID/server/guard：`storage-production-20261130/M2/backend-r2-full.log`（历史产物，已清理）、相关 race：`storage-production-20261130/M2/race-r2.log`（历史产物，已清理）通过。原型、单测、原生与浏览器分别记账，尚不能视为 M2 交付。

- 生产浏览器第 1 轮未提交写入即复现容量校验 TypeError：es2015 转换将 BigInt 幂运算变成 Math.pow。补同目标真实 esbuild 转换回归，修复前：`storage-production-20261130/M2/capacity-build-red.log`（历史产物，已清理）失败、修复后：`storage-production-20261130/M2/capacity-build-green.log`（历史产物，已清理）通过；使用十进制位数构造 BigInt，保持精确整数和 4 MiB 规则。96 项前端存储测试及类型/生产构建通过；Web 配套部署：`storage-production-20261130/M2/deploy-web-r2.log`（历史产物，已清理）通过，浏览器第 2 轮执行中。


### M2 验收结果：通用卷生命周期门禁通过

- [生产浏览器第 2 轮](storage-production-20261130/M2/browser-r2/review.json)：20 项、13 张截图、6 个真实任务，零页面异常。包含四种视图、17/20 MiB 对齐反馈、一半/全部、手动目录/独立开机策略、取消/返回/撤销、最终确认前零 apply、实际库存轮询保持输入/焦点/滚动、三种真实创建与后续初始化/挂载、结果选中新卷、响应丢失后原 key 找回唯一任务。脚本 `storage-generic-live.cjs` 后续仅补“受理后立即落任务 ID”的证据保存，不改变本轮交互断言；源摘要另记。
- [真实进程中断续作](storage-production-20261130/M2/native-crash-finish.json)：专用新 32 MiB raw 卷在真实 lvcreate 返回后、UUID 保存前以预定退出码 93 终止实验进程；[退出证据](storage-production-20261130/M2/native-crash-marker.json)。新进程 PID 不同，只读发现带卷专属标记的唯一 LV，Reconcile 原运行任务后 finish；原 UUID `8rvzvv-FHMQ-cQ1T-iOHF-VeL0-N0Cq-ZqstKt` 保持，未出现 mkfs 或重复 lvcreate。该证据证明应用进程丢失后的持久对账，不代表整台 VM 重启/冷启动挂载验证。
- [VM 最终只读证据](storage-production-20261130/M2/vm-final-readonly.txt)：现有沙箱 root/boot ID 未变，哨兵哈希保留，hotplug Ready 通过。未覆盖旧沙箱，未重启 VM，未选择物理盘测试。
- 本地检查：96 项前端存储测试、类型检查和生产构建通过；storage/RAID/server/guard、旧 service/NAS（含 sandbox）及相关 race 通过。原型 8 项/4 图与生产结果分开记账。
- 当前 Web 发布 `storage-m2-generic-20261130-web-r2`，配套后端/guard/hook 为 `storage-m2-generic-20261130-r2`。最新摘要见 [当前构建](storage-production-20261130/M2/current-build-artifacts.json)；前期 checkpoint 摘要保留历史意义。
- 范围限制：Docker 消费与 LV 沙箱属 M3/M4；整台 VM 的启动挂载、真实断电时点、卷扩容/删除的新增 VM 浏览器操作、物理硬盘尚未验证；已有扩容/删除领域及旧业务回归通过。M1 的完整 A 缺口仍保留，不因 M2 通过而宣称全产品完成。

### M3 有限任务与验收目标

1. 在现有 appvolume proof 和 Docker Preflight 中接收已核实、已挂载的 generic EXT4；普通 EXT4 和历史 Docker 卷协议不变。使用方登记归 dockerapp，卷 Purpose 保持 generic；未知/只读/Incus/其他应用占用拒绝，启动恢复仍按原持久 UUID binding。
2. 原通用卷“后续使用”进入既有 Docker 核对、停止/复制/校验/切换/启动流程；不自动迁移，不另建执行器。候选理由与服务端一致；LightHost/Incus 只进入所属模块，缺组件保留归属与禁用原因。
3. 领域/故障/race、旧 Docker/LightHost/NAS/storage/RAID 回归；前端类型/构建/生产浏览器检查真实目标。Docker 真迁移只在新建、可销毁的隔离测试系统中执行，不停用或覆盖当前 VM 的既有应用与沙箱。


### M3 当前开发与隔离环境（尚未交付）

- appvolume 复用原稳定 FS/祖先 proof，允许 Docker 使用已核实 generic EXT4，仍拒绝 Incus、未知归属、其他使用方和只读；首次迁移要求实际已挂载，既有绑定的启动恢复仍可按 UUID 恢复未挂载文件系统。Purpose 不变，Docker 使用方记录保存在原 dockerapp store。新增领域用例修复前失败、修复后通过；旧 Docker/LightHost 与相关 race 通过。
- 前端通用卷“后续使用”进入原 Docker 迁移组件，按实际挂载资格选择目标；未挂载先说明原因，已有 Docker 引用可进入所属状态核实。Incus 归属不改，LightHost 能力未知或缺失显示所属模块原因。98 项前端存储检查、类型与生产构建通过，完整 storage/RAID/server/guard/service/NAS 回归通过。尚未部署外层 VM，外层继续使用 M2。
- 外层 VM 中创建全新目录 `/etc/quickstart/storage/m3-isolated-20261130`；基础盘只从虚拟 `/dev/sda` 读取一次生成独立 qcow2，另新建 512 MiB 与 1 GiB 空盘。QEMU 不以外层设备作为写入盘。子 VM boot ID `25fb491f-bed4-44c0-aa4b-4472f02fc96d`，外层仍 `6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807`；串口/SSH 执行在写入前核对该 ID 和新盘的 t10 WWID。仅本机回环转发 SSH/HTTP；实验容器使用 network=none，子 VM 自有 nft 表仅放行管理响应、环回及已建立连接。
- 准备期发现并记录：QEMU serial 应置于设备参数；stdio 中断曾终止子 VM，改用独立 Unix 串口后正常引导/初始化。基础副本存在旧外置根 UUID，因未连接原数据盘，启动在自身 2 GiB 区完成；未修改外层沙箱。子 VM 的实际 ATA WWID 可核实，但 lsblk SERIAL 为空；没有伪造硬件身份，generic 池仍使用新建、专属登记镜像的真实原生路径。复制的基础区含旧 Docker 登记，旧目录保留；源夹具改用全新空盘文件系统与空 data-root，不把旧容器当作迁移夹具。
- 补齐同一已验收的静态 thin-provisioning-tools v1.0.12（SHA256 与 M05 记录一致），仅安装到子 VM；新目录和可信父目录准备后部署候选版。基础固件的 LuCI 适配器仍连接 TCP3038，后端已采用 Unix HTTP，实际 API 曾报 connect failed。子 VM 备份旧文件后复用外层已审查的 Unix 转发器（SHA256 `93f0c3e3e20db7a1dcf986b053dcac8773a504b96a21b5eef9df58cb28a19f3d`），真实库存 API 恢复 fresh；M5 必须补部署前检查，不能只凭 Unix 监听健康称整条网关可用。
- 子 VM [通用卷夹具原生验证](storage-production-20261130/M3/nested-generic-fixture-r2.json)通过，包含三种初始化、卸载/重挂及配置故障续作。第一次缺 test-disks 目录在创建前失败，没有任务写入；随后准备专属目录后通过。当前正在准备 Docker 容器文件/硬链接/权限/xattr 证据与真实迁移门禁。


### M3 验收结果：通用卷消费和 Incus 边界通过

- [Docker 真实浏览器第 2 轮](storage-production-20261130/M3/browser-r2/review.json)：四视图、独立核对/返回、最终手机确认、持久任务及原生 stop/copy/verify/switch/start 共 9 项、5 图，零页面异常。卷仍为 generic，消费者为 Docker；新 data-root 实际就绪，容器及镜像身份保持；文件 SHA256、硬链接、640/1234/2345 权限属主、符号链接和 xattr 保持，原目录保留。
- 首轮在 stop 阶段安全拒绝、未复制/切换：基础副本自动启动的历史容器 shim 仍存活，与本次夹具容器和新 source 无关。[最小占用证据](storage-production-20261130/M3/stop-shim-binding.json)记录 PID/start tick/cwd/旧容器来源。只在本任务独立子 VM 核对 boot ID、PID 启动时刻和路径后，通过其原生 runc 结束旧容器，再 TERM 原 shim；未放宽生产停止判定、未强杀、未操作外层服务。保留首轮任务 `478fea4d2ff28a2a87b4d83cbe206d4bd481ea961ae5f2799835a2f8700a19a7`，由原状态 resume 任务 `fd95e905b17116b581cb0df4c55cecd8a38053bbd98b5eb5805de5cd1b16ee41` 完成，不重建目标或重放已成功迁移。
- [Incus 生产只读第 2 轮](storage-production-20261130/M3/incus-readonly-r2/review.json)：6 项/4 图，桌面/手机明暗、详情返回、滚动、实际归属/能力原因、通用初始化预检拒绝；23 个资源稳定身份/容量保持，零 apply。首轮手机长内部名称造成横向溢出，最小测量定位后修正按钮换行及抽屉标题宽度，复核无溢出。没有修改 Incus 内部卷。
- 外层安装后端/guard/hook 发布 `storage-m3-generic-20261130-r1`，Web 长名称修正发布 `storage-m3-generic-20261130-wrap-r2`；配套部署：`storage-production-20261130/M3/outer-deploy.log`（历史产物，已清理）、Web 部署：`storage-production-20261130/M3/outer-deploy-wrap-r2.log`（历史产物，已清理）。安装器/verify 新增已知 Unix LuCI 网关前置检查，旧 TCP3038 或缺失适配器在停止/替换前拒绝；安装器回归：`storage-production-20261130/M3/installer-gateway-tests.log`（历史产物，已清理）通过。适配器由独立平台仓库维护，本仓库不自动重写它；子 VM 复用已有已审查版本，真实 API 单独验证。
- 证据边界：部署前 Incus 基线读取与部署意外重叠，HTTP 断开，该次不能作为有效基线。`outer-incus-baseline.json` 是部署后采样，仅后续只读检查前后可比，不声称已证明本轮部署前后资源一致。外层 root upper、sdc1 来源与 boot ID 在 [最终只读记录](storage-production-20261130/M3/outer-final-readonly.txt)仍与原基线一致；未重启或覆盖外层沙箱。
- 完整 A 的 M1 缺口和 M4 根沙箱生产闭环依然未完成；子 VM 普通通用卷/Docker 验收不等同于根 LV 冷启动、根恢复点、物理盘或外层已有沙箱迁移验收。

### M4 细分任务与门禁（计数从 0 开始）

1. 只读识别实际根 upper/work、普通 EXT4 与受管 LV 身份；候选要求可信未格式化 generic thin LV、独占使用方、健康池和启动前可达来源。未知事实显示明确阻止原因，不根据运行时 LVM 工具存在开放开启。
2. 外部权威控制记录与待启用保护，复用现有 execution/statefile/lease 及 LVM 固定身份执行；最终确认前无格式化/启动配置写入。系统沙箱专用挂载，不暴露普通路径/自动挂载选项。
3. 独立子 VM 的专用启动链：实际根挂载前激活、离线操作及控制状态可达；已存在的 ROM mount_root 行为必须实证。原有 Loop 通用池不作为根沙箱冷启动来源；基础 ROM 缺少的 thin 工具或启动钩子必须明示平台依赖，不能只在运行期安装后称支持。
4. 新 LV 开启与真实重启读回，恢复点冻结/解除、离线合并和基础版本代次、退出/重置/回写各自任务；复制/标记消失不代表成功。仅独立可销毁子 VM，可保留外层既有普通 EXT4 沙箱并只读核对。
5. 分账记录领域/故障/race、前端类型/构建、原型对照、真实启动/故障及浏览器；三次失败或新增产品语义才提问。没有通过的子能力保持禁用并列明原因，不冒充完整交付。


### M4a：现有根识别与只读入口通过；M4 整体未通过

- 新增 `inventory.InspectRootOverlay`，复用原 mountinfo 解析；只接受唯一的实际 host root，upper/work 位于同一完整、可写 EXT4 挂载的标准目录。容器 overlay、空的 ext_overlay 目录、跨来源 work、bind 子目录、重复/只读挂载和不完整事实不能变成“使用中”。
- `sandboxapp` 与 GET `storage/v1/sandbox/` 返回当前 boot ID、根 upper/work、实际 EXT4 UUID/来源、容量和候选阻止原因；没有新增 apply/reboot 写入口。预备候选复用系统池稳定 proof 和池压力校验，拒绝已格式化/被用卷、未知/Incus/漂移及 Loop 未证明启动来源。普通 EXT4 明确没有 LVM 恢复点。
- 首轮真实状态读回拒绝：现有 QEMU 根卷缺可靠硬件序列号。原始 [只读库存](storage-production-20261130/M4/root-inventory-diagnosis.json)、真实失败断言：`storage-production-20261130/M4/root-readback-red.log`（历史产物，已清理）及领域红灯：`storage-production-20261130/M4/root-observation-red.log`（历史产物，已清理）保留。将“观察到的当前根挂载”与“稳定来源写入资格”分开：以实际设备号、挂载和 fresh EXT4 超级块显示普通根，另报 identityReliable=false；没有改变 inventory 身份、普通格式化/挂载/根保护规则。领域复核：`storage-production-20261130/M4/root-observation-green.log`（历史产物，已清理）通过。
- 正式存储页“更多 → 系统沙箱”和未格式化通用卷的同侧栏入口接入只读状态；返回原上下文，加载/后台更新保留内容。M4a 尚未替换首页旧沙箱动作，也未接入初始化、最终确认/任务、重启、恢复点和维护，不能将只读页面称为完整 A 沙箱交付。旧 NAS 协议保持。
- [r3 生产浏览器](storage-production-20261130/M4/browser-readonly-r3/review.json) 7 项/4 图，四视图、实际 30 秒后台响应保留 DOM/展开项/手机滚动，返回恢复焦点与页面滚动；零 storage 修改请求、零页面异常。r2 同范围通过，但人工截图复核发现初始加载时显示内部 resource ID，r3 改为后端实际设备名/路径并加真实断言；不将内部 ID 放在来源首屏。
- 后端 完整回归：`storage-production-20261130/M4/backend-final-r2.log`（历史产物，已清理）、相关 race：`storage-production-20261130/M4/race-r2.log`（历史产物，已清理）、r3 领域回归通过；100 项前端存储测试、类型检查与生产构建通过。r3 只增加显示字段，最终摘要另记。r3 配套部署：`storage-production-20261130/M4/deploy-readonly-r3.log`（历史产物，已清理）通过。`outer-before.txt` 与 `outer-after.txt` 对 root 来源/boot/UUID/fstab/启动脚本的输出完全相同；后续最终只读另记。没有重启外层 VM、修改根/引导分区或覆盖沙箱。
- [ROM 启动依赖证据](storage-production-20261130/M4/firmware-boot-readonly.txt)：现有 LVM preinit、lvm2 启用、dm-thin-pool 模块可见；三个标准 ROM 路径未发现 thin_check，ROM 未带当前 storage guard。公开 iStoreOS 24.10 `package/base-files/files/usr/sbin/mount_root` 的 SHA256 与实际 ROM 完全一致（`e0035736317e79d4f5f884eb6e997973eb939c25d5ed1ee26ac0a98fb3fd2ccb`），可作为固件接入补丁的精确参考。运行后安装工具不能证明冷启动。
- M4b 将围绕既有 mount_root 的根挂载前控制接缝与独立可销毁子 VM 继续验证；固件源路径问题已找到公开同摘要参考，不再把它当作必需用户输入。尚无固件补丁、LV 初始化/重启/恢复的生产完成证据；继续保持新写入口关闭。


### M4b 开发检查点：预留保护与重启等待（尚未部署/未真启动）

- `ownership.SandboxStore` 将根沙箱关联固定放在基础区 `/overlay/upper/etc/quickstart/sandbox/root.json`，复用私有 statefile/CAS；卷仍为 generic。记录绑定池/卷、任务、初始化前 boot ID、固件与基础 UUID，未知字段/阶段、同 boot ID 假 active、Loop 启动来源均拒绝。尚无生产创建此记录的入口，未来启用前仍要验证真实来源与启动协议，不能只凭 JSON 登记视为可信。
- inventory 将有效待启动记录投影为精确 LV/文件系统的沙箱使用方，通用写入含 `use`/grow/旧 system-runtime 均拒绝预留对象；不把预留冒充实际内核根保护，也不波及无关资源。权威记录损坏后保留上次引用，冷进程无缓存也使应用引用未知并停止写入。领域测试曾抓出 app sources 追加重复项导致首条 fresh 仍放行的问题；已改为更新原来源状态，修复后领域：`storage-production-20261130/M4/claims-domain-green.log`（历史产物，已清理）通过。现有测试 host 对新可选文件的缺失按真实 ENOENT 建模，不将真正读取错误当作不存在。
- execution 增加最终步骤的重启边界：等待状态和步骤先持久化、释放原写 lease，然后仅调用一次重启请求；请求错误/异常保持 `awaiting-reboot`，重复提交不重放。新 manager 从同目录读回，普通中断确认不能释放；仅所属模块按已受理计划验证新 boot/outcome 后完成。未知事实维持等待，失败显式记失败；迟到的请求错误不能覆盖已核实的结果。无新增可任意完成任务的 HTTP API。前端任务记录将其显示为“等待重启核实”并归入进行中。
- 任务领域：`storage-production-20261130/M4/reboot-domain.log`（历史产物，已清理）、相关 race：`storage-production-20261130/M4/claims-reboot-race.log`（历史产物，已清理）、完整 storage/RAID/server/guard/service/NAS：`storage-production-20261130/M4/claims-reboot-full.log`（历史产物，已清理）通过；101 项前端存储测试及类型检查通过。这里的新 manager 验证是本地持久记录测试，不是整台 VM 真重启证据。尚未构建/部署此检查点，外层仍安装 M4a r3。
- M3 夹具是执行一次属性验证后退出 0 的容器，不是长期运行服务；迁移证明了容器/镜像记录和重新启动校验程序，未证明持续运行容器的重启策略。该边界不改写 r2 原始通过记录；M4 共存与启动验证将另设持续运行夹具。
- 准备独立 M4 子 VM 前再次只读确认 M3 Docker data-root、容器身份和原文件 SHA。首次关机身份防线因 WWID 尾部空格比预期少一格而拒绝（退出 92，未关机）；核对实际 WWID 后按折叠空格的完整字段匹配再申请正常 poweroff。只关闭本任务的 M3 子 VM，不关闭外层。原数据镜像保留，新 M4 基础与原数据盘复制到另一专属目录，加一块新 8 GiB NVMe qcow2，不传入任何外层物理块设备。`storage-sandbox-lab-vm.sh` 要求外层既有 boot ID、已停源 VM 和明确目录；QEMU 镜像锁不关闭，网络 restrict=on，仅开放显式本机管理转发。准备和启动结果后续追加，不能先记为成功。


### M4b 独立环境已连通（仍未初始化 NVMe / 未切换根）

- 新子 VM boot ID `22cfb84a-09da-465b-b035-fe889b1b7736`，基础盘 WWID 为 `QS-M4-BASE-20261130`；只连接 M4 专属目录内三个镜像。准备、启动与原始镜像摘要见 `nested-prepare.log` / `nested-start.log`。外层仍为原 boot ID 和 sdc1 根沙箱，见 `outer-after-nested-start.txt`。
- 新 `/dev/nvme0n1` 实测为 8 GiB、空白，lsblk SERIAL 与内核 serial 均为 `QS-M4-ROOT-20261130`（设备填充空格按实际 trim）。这是真实虚拟 NVMe 控制器报告的序列号，不是给 Loop 伪造身份；物理硬盘测试仍未开始。NVMe 内核驱动属于 ROM modules.builtin；dm-thin 有早期模块登记，但 thin_check 仍须固件侧补齐，不能据此声称根 LV 已可启动。
- SSH 首次未就绪。只读控制台确认新 boot/磁盘身份、10.0.2.15 地址、22/80 监听和路由存在；经新 VM 内仅允许私有管理来源 10.0.2.2 的两端口规则后连通，并通过本任务独立命名的原生 firewall rule 持久化，reload 后复核。没有修改外层防火墙，QEMU restrict=on 保持，只保留本机显式转发。
- 冷启动后复制的 M3 实验 Loop 没有早期自动映射，原生 Docker 在未挂载的临时目录启动，容器数为零；原数据仍保存在复制的已登记镜像中，未格式化或重建它。[事实](storage-production-20261130/M4/nested-docker-startup-readonly.txt)。按 [原生服务边界](storage-native-service-boundary-fix-20261125.md)，QuickStart 不能因此注入 Docker/LightHost/Incus 启动钩子，`GuardReady` 仅服务于自己的显式操作。此结果不改写 M3 迁移通过，也不证明原生启动缺盘保护；后续 M4 共存测试将用非 Loop 的虚拟 NVMe 及独立持续运行夹具核实原生挂载顺序。
- M4b 的新外部控制关联、任务等待和沙箱卷只显示“管理沙箱”保护仍为本地开发；101 项后新增预留卷 UI 边界后为 102 项前端通过，类型检查通过。尚未将此检查点部署到外层，外层仍 M4a r3；M4 子 VM 仍是 M3 候选代码副本。没有新 RootStore 控制记录，未运行 Root LV 格式化、启动选择或根恢复。


### M4b 固件接缝开发检查点（尚未真启用 Root LV）

- 新增固定的 sandboxboot 启动归属模块；复用库存、LVM 身份事实、私有 statefile/CAS、execution 主机 lease 和已固定句柄的 EXT4 挂载校验。根与预备 `/mnt` 分别读取，不根据容器 OverlayFS、只读根或目录存在推断已切换。控制记录在 lease 内再次比对，实际 root 校验前不标 active。
- 固件暂存只匹配已核实的 mount_root 摘要；七项不可变依赖和确切内核纳入清单。无关联返回 10 并保留原生 extroot；有关联而失败时跳过旧 extroot/维护标记。补真实 shell 流程夹具：模拟 guard 拒绝、stage 仍挂载，断言不会重放旧 reset/commit；去掉保护条件的变异版本会失败。
- 构建预检发现并修正：!ventoy 辅助目录误算内核、只读清单更新、目标变量复用误写 thin_check。新增完整暂存/重复构建/逐文件 SHA 和 ELF 类型断言；错误暂存产物均未启动。fakeroot 解包后的 console 普通占位文件也不作为合格 ROM，最终包要求实际字符设备 5:1。
- 完整 storage/RAID/server/guard/service/NAS 检查点通过，见 boot-seam-domain-full.log；之后的 root 只读标志/预 pivot 识别及 guard 变更有定向回归。相关 race 已通过一个检查点，最终候选还将再核对。补沙箱 GET 的显式只读角色授权，修复前 read-role 用例失败、修复后通过；没有授权写入。
- M4 子 VM 已按 boot ID、新 NVMe 序列号和基础 UUID 核对后正常 poweroff；外层未关机。当前原始 qcow2 保留，离线副本读取 GPT 时发现源固件备份 GPT 后还有零填充；产物工具先验证全为零。最终打包大小 267,460,608 字节可容纳于原 ROM 区；只替换副本 ROM，GPT 和 ROM 以外所有字节区间读回 SHA 相同，不修复或调整原分区。早期扩大 ROM 的准备产物未启动，不作为最终候选。真实启动结果仍待记录。
- 此检查点仍无 LV 开启/续作 API、无 RootStore 创建、无 Root LV 格式化/冷启动/恢复点/维护成功证据。前端保护状态为已有 102 项检查点，外层部署仍 M4a r3。独立固件产物的构建/启动不等同于业务功能完成。


### M4b 固件启动门禁第 1 轮：无关联启动正常，固件核验拒绝

- R1 使用新文件 base-boot-preserved.qcow2，原始镜像保留；[产物区间读回](storage-production-20261130/M4/firmware-composed-preserved.json)证明 GPT、引导、基础 EXT4 及全部 ROM 以外字节不变。新 ROM 七项依赖摘要与 console 字符设备读回通过。首次构建中的增长镜像和错误暂存产物均未启动。
- 新 boot ID 为 de812d55-0494-41db-984e-b3f40611e17f，实际仍为 /dev/sda3 → /overlay、根 upper=/overlay/upper，基础 UUID aeff47af-c4e3-43a2-a78b-92f13cfe5655 保持。RootStore 不存在，NVMe 未初始化。首次立即发起的 SSH 探针在 banner 期超时，后续控制台确认地址/路由/22、80 监听及原生管理规则正常，独立新 SSH 连接随后成功；未修改防火墙。它是就绪探针结果，不据此把固件记为启动失败或伪造网络根因。
- 真正门禁失败为 ROM /usr/share 的 mode 0775（与此前运行期 /usr 的 2775 是两处不同事实）。不可变文件核验仍按共享 appmount 目录信任规则拒绝 APP_PATH_UNTRUSTED；未绕过检查。原生红灯见 firmware-audit-native-red.log；暂存完整用例补同样的组写目录，修复前失败、修复后通过。新离线产物仅对所需依赖父目录去 g+w/o+w，保留其他模式位；运行机 ROM 不修改。
- 此外在创建/打开启动 lease 前先核对基础控制目录，pivot 后先证明全局控制目录来自基础区；未知或不可信目录不能因加锁产生文件。此部分仍无 RootStore 创建者或写 API。
- R1 已按实际新 boot ID、专属 NVMe 序列号及无 RootStore 核对后正常 poweroff，原 R1 文件保留；外层 boot ID 不变。R2 将使用另一份新文件，源仍为无业务写入的专用初始副本。无 LV 开启任务被受理，不存在回退用户任务的问题。下一轮包含 SSH 的有界就绪等待和真实 ROM audit 断言；未通过前不能开放开启。


### M4b 固件无关联启动门禁第 2 轮通过；LV 开启仍未完成

- [R2 原生结果](storage-production-20261130/M4/firmware-native-r2/review.json) 13 项通过，新 boot ID 02f1a888-39c0-4a20-988f-c286bb453008；SSH 在 36.23 秒就绪。固件身份 ae9669d91abf5cd697d4968c885877c9bad52d0d054e77ec014db56a458f093c、内核 6.6.144 和 ROM thin_check 1.0.12 实际核实。
- 实际仍为原 /dev/sda3 完整可写 EXT4 与 /overlay/upper，基础 UUID 保持，无 /ext_overlay 活动挂载；NVMe 序列号/8 GiB/无分区/无文件系统核实。无关联 guard 返回 10，未创建 RootStore，调用前后 fstab 和 dockerd 摘要相同。只证明新固件无关联时的原生启动与依赖，不证明 LV 已激活、根已切换、恢复点或维护完成。
- [R2 产物](storage-production-20261130/M4/firmware-composed-gate-r2.json) 是另一份独立文件；全部 ROM 以外字节和 GPT 保持，R1 及原始文件未覆盖。外层仍 M4a r3，未重启或改根来源。最终候选在本地已过完整领域检查点与相关 race；随后新增运行期预检仍需最终回归。

### M4 开启闭环的下一有限门禁

1. 预检必须只读，绑定原始 raw generic 卷、创建标记、4 MiB 容量、未来 FS UUID、基础 UUID、boot ID、固件和启动驱动。拒绝现有普通 EXT4 根、已格式化卷、Loop（含分区父来源）、未完成命名/初始化、未知能力、占用和 Incus。
2. 最终确认后由现有 execution 保存任务和外部初始化意图，复用 LVM 固定句柄格式化与 EXT4 挂载。失败记录实际阶段；已有完整 FS 必须核实并沿用，不能重复 lvcreate 或 mkfs，未知初始化状态停止。卸载未核实不得请求重启。
3. 在同一独立 VM 的专用 NVMe 上验证原卷真实启动，完成 boot ID + VG/LV/FS UUID + upper/work + 外部控制目录对账。持续运行 Docker 夹具与同池普通卷分别验收；不能因根来源受保护而错误阻断无关卷，也不能放开根卷通用操作。
4. 前端只接已确认的选择 → 核对 → 开启并重启 → 实际状态流程；返回/取消不写入，未知受理仅查询原键，刷新保持输入/焦点/滚动。此范围通过后再做根恢复点、维护和现有普通 EXT4 的离线迁移。

当前实现检查点：只读签名预检已有领域用例，确认前 RootStore 目录和任务日志均不创建；14 类准入拒绝通过。启动驱动核对只接受实际基础启动链已用驱动或审计内核的 builtin，不能凭运行期 lsmod。own pending claim 的续作范围只解除精确原卷/任务的预留冲突，保留内核保护、只读、身份、其他消费者和 Incus 拒绝；红灯/绿灯用例已记。随后已补本地 Native 初始化、失败续作和所属服务重启对账，尚未注册 HTTP 写路由或执行真实根卷初始化。


### M4b 开启任务本地检查点与专用夹具

- `sandboxapp` 已接同一 execution 的初始化意图 → 原卷 EXT4 → 校验/正常卸载 → 重启等待。初始化先持久关联，未完成卸载不请求重启；已有正确 EXT4 与原 UUID 沿用。续作读取原受理计划与嵌套命令日志；出现可能的格式化但无可核实文件系统时停止，不重试 mkfs。未开放 HTTP 写入口。
- 重启后由所属后台 worker 对账，独立于 GET，跟随后端 policy context 退出。先核对原计划、新 boot、基础 UUID；实际仍为基础根则明确失败，未知事实保留等待，只有精确 VG/LV/FS、root upper/work、外部控制绑定与 ROM 身份核实才记成功。
- 实际本地测试曾抓到嵌套步骤追加后执行器误找最后一项的问题；现改为定位唯一 waiting 步骤。已补嵌套命令/迟到请求错误及新 manager 对账回归。完整 storage/RAID/server/guard/service/NAS 检查点见 `M4/bootstrap-backend-checkpoint.log`；工作流与执行器、server/backend 入口 race 见 `M4/root-workflow-final-race-r2.log`。首次定向命令目录/参数错误单列旧日志，不算领域通过。
- 专用 8 GiB NVMe 已通过现有生产 API 创建池 `ff3e1229ecab42222047d575` 与 4 GiB raw generic 卷 `e46b46405cae59e91dcc8aae`，见 `nvme-pool-fixture-r2.json` / `root-raw-volume-fixture.json`。原 LV UUID `Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7`、未来 FS UUID `27842762-2031-43fa-86d8-03c2c07672fb` 固定；这些创建成功不代表根已启用。第一次 API apply 因 Python ASCII 转义改变签名参数而在受理前拒绝，未改签名协议，客户端改保留 UTF-8 后通过。
- `storage-lvm-lab enable-root-exclusive-m4` 只接受本任务 R2 子 VM boot、NVMe 序列号、基础 UUID、精确原池/LV/FS/容量，调用同一生产 Service.Preflight/Apply。夹具预先保存原键和预检，已有 RootStore 或夹具记录拒绝重新初始化。配套新后端/guard 部署并通过核验后才运行；当前仍无 RootStore、真实根卷格式化或新根重启证据。


### M4b 真实原卷开启第 1 轮：初始化通过，启动失败已明确对账

- 配套候选已部署到专用子 VM，见 `M4/deploy-root-start-r1.log`；外层仍 M4a r3。前端类型与生产构建通过 `M4/root-start-web-build.log`，尚未开放沙箱 HTTP 写路由或新启用 UI。
- 原生产 Service 接受任务 `8603256d767a0087be2a9949a2a6c5bc752339058556c405081b44a6c0af7158`。初始化意图先持久化，原 4 GiB LV 仅格式化一次，沿用预登记 FS UUID；只读 e2fsck、标记、upper/work、正常卸载、prepared/boot-requested 均成功。见 `root-enable-r1-task-checkpoint.json`、`root-enable-r1-result.json`。
- 新 boot `29ee535b-03da-4c8e-b171-461e365a2586` 实际仍是基础根，原任务由新后端从等待重启记为 failed，关联 phase=boot-failed，明确未启用，不自动回滚。见 `native-root-enable-r1/review.json`、`root-enable-r1-task-after.json`。原卷/UUID/标记及控制记录保留；没有再次 mkfs 或创建第二个卷。
- 内核启动日志证实 native LVM preinit 找到 VG、激活两个 LV，随后 guard 报 SANDBOX_FILESYSTEM_CHANGED。运行期同一 FS 超级块 fresh。私有挂载命名空间/chroot 的只读夹具复现 pre-udev 设备命名：只有实际 mapper 节点时，旧库存强行改为不存在的 /dev/dm-4，超级块 ENOENT；原始结果 `root-early-node-red.json`。夹具没有调用初始化/激活/修改控制记录，命名空间退出后挂载消失。
- 修正为优先选择经实际设备号核实的 kernel 节点，缺失或设备不符时只用同 major:minor 的真实 resolved mapper 节点；无可信节点保留未知。原有 O_NOFOLLOW、固定句柄、UUID/几何及挂载检查继续生效。领域回归先红后绿 `early-node-domain-{red,green}.log`；同一原生隔离诊断通过 `root-early-node-green.json`。
- 只读核对失败 boot、专属 NVMe、原 RootStore/task/FS 后正常 poweroff，保留 R2 基础镜像，见 `root-enable-r1-preserved-poweroff.txt`。下一轮构建另一份固件副本，只改 ROM、保留实际基础区/全部 ROM 外字节；新固件启动后由原失败任务的续作核实并沿用已有 EXT4，不再格式化。真实开启门禁已使用第 1 轮，最多到第 3 轮。恢复点、维护、同池持续 Docker 共存与完整 A 前端仍未验收。


### M4b 真实开启第 2 轮：沿用 EXT4 通过，系统服务就绪未通过

- 新固件 v7 / 审计身份 `526ce3aee0b1c6cf31ae1023e4759f52775f277fc6591f87501b23b789e43723`，`firmware-packed-root-r2.json` / `firmware-composed-root-r2.json` 核对七依赖、console 与全部 ROM 外字节。转换后的基础 boot `d8246be1-472f-4290-bb53-a8b0f91775dc` 保留原 EXT4/失败关联；旧关联与新固件身份不同，因此按预期先使用基础根，不自动重新开启。fstab / Docker 配置与原生启动脚本摘要保持，见 `firmware-transition-base-r2.txt`。
- 新候选 `deploy-root-state-r2.log` 已部署到专用子 VM；运行 guard 摘要与 ROM 配套相同。状态接口增加原受理任务和 starting/failed/running/unknown，GET 只读日志与关联，不获取写 lease、不对账、不重放。相关 race、103 项前端存储测试、类型/生产构建通过；外层未部署此候选。浏览器尚未核实新增失败/运行界面。
- 续作任务 `c0ad2f62ef9e46c8bd1c18b20639326b058d264487fc647ce222649101c9a8a9` 关联原失败任务，`allowFormat=false`，核实原文件系统后请求重启，见 `root-enable-r2-result.json`。该夹具的 passed 仅指初始化准备与重启请求返回，不能当作整体启动通过。
- `native-root-enable-r2/review.json` 的 150 秒 SSH 就绪门禁失败。串口没有可执行提示符。只读读取这台专属 QEMU 的 RAM，只输出限定启动文本、不保存原始内存：第一份扫描 512 MiB 的记录中，当前内核日志区在 0x30bd000 附近，明确挂载原 FS UUID、三次 guard 成功，随后 procd early/ubus，未见 init；远处还有前次 dmesg 的历史副本，不能混作当前启动。第二份仅读取该区域 32 KiB；其旧工具字段 RAMBytesScanned 指映射大小而非这次实际读取量，此处明确纠正。见 `root-r2-boot-text-readonly.json` / `root-r2-ubus-stage-readonly.json`。未取到后台任务终态，按原任务等待/未知保留；不认定成功。
- 领域回归复现初始化 upper=0700：共享 appmount 的私有目录默认被直接用于根 upper，会阻止普通用户遍历叠加后的系统根。`upper-mode-red.log` 为原代码红灯；修正仅在已受理的沙箱初始化内将 upper 设为 0755，work 保持 0700，已有 sentinel 不变；守卫在启动前/观察时另核对根模式。`upper-mode-green-race.log` 和 `root-mode-full.log` 通过。它是当前优先根因，真实 ubus/服务就绪仍须第 3 轮验证，不能仅据单测称修好。
- 查阅 OpenWrt 一手实现 `https://lxr.openwrt.org/source/procd/state.c`、`https://lxr.openwrt.org/source/procd/ubus.c`：普通 ubus 用户启动与连接成功后才进入 init 的实现，与上述阶段证据相符；这是源码参考，不替代本 VM 读回。
- 专用 guest 不能正常关机。核对外层 boot、专属 PID/完整镜像参数后只对该 QEMU 发送 TERM，等待退出并保留基础镜像及 `nvme-after-root-r2.qcow2`，见 `root-r2-isolated-stop.txt`。这不是干净的 guest 卸载，不作为文件系统健康证明；下一轮必须重新实证，不忽略 fsck/挂载失败。外层现有普通 EXT4 沙箱未改、未重启。第 3 轮为本门禁最后一轮，追加串口原始日志留在专属私有目录，报告仅摘录允许的诊断事实。


### M4b 真实开启第 3 轮：原卷只读检查拒绝；达到三轮上限

- 固件 v8 / 审计身份 `e5944552ca32861f63fb07d6f64835ee0996fa8750e5d900fc3e6bc63cc9cdd0`，见 `firmware-packed-root-r3.json`、`firmware-composed-root-r3.json`。ROM 外字节与第 2 轮停止后源镜像保持；新文件 base-boot-preserved-r4.qcow2，所有前轮文件与 NVMe 副本保留。QEMU 增加串口日志，仅存专属 0700 目录，报告不复制原始认证/系统日志。
- 新基础 boot `0a8a263a-ac7d-4353-825c-d0e5892698d5` 能正常启动，原池/LV/FS UUID 保持，见 `firmware-transition-base-r3.txt`。ROM 因旧关联固件身份不同而保留基础根；后台按这个新启动的实际基础根将第 2 轮原任务记为 failed、保留 boot-failed 关联，未删除等待任务或重放初始化。配套 `deploy-root-mode-r3.log` 通过。
- 生产失败状态浏览器 `browser-failed-r1/review.json` 的 7 项/4 图功能检查通过：四尺寸主题、原卷名/原任务、真实 30 秒刷新保留组件/展开/滚动、返回焦点、零存储修改请求。人工复核发现手机标题被 LuCI 菜单图标遮挡，自动检查没有覆盖该叠层；因此只登记功能通过，视觉验收未通过，不能把这份结果称为完整前端 A 通过。尚未修改或重跑该问题。
- 第 3 轮续作任务 `21f119210da5fbfa435a89443619bd8ab0a9594285a705ab92fd93b9e29f215a` 绑定原第 2 轮任务与原卷，allowFormat=false。初始化意图先持久化，随后只读 `e2fsck -f -n` 返回 4：日志未回放、空闲块/索引计数不符与 orphan_present；没有忽略错误。`root-enable-r3-result.json` / `root-enable-r3-task-after.json` 留存完整阶段。尚不能仅据这些输出断定只是待回放日志，亦不能断定可安全修复。
- 本轮没有格式化命令，没有进入挂载/upper 权限修正/后续准备，也没有请求重启。关联保留 phase=initializing 与原任务、原 FS UUID；实际 boot 仍 0a8a263a...、实际根仍基础系统。见 `root-enable-r3-association-after.json`、`root-enable-r3-native-after.txt`。debugfs 在该固件不可用，未安装其他工具，未声称已经从原生 inode 读回 upper 模式；权限根因目前有真实启动阶段证据与原代码回归，尚无修复后的真实启用证明。
- 本门禁三轮已用尽，停止代码修改与重跑，等待用户是否追加一轮。可审查的下一范围：先在保留的独立镜像副本区分日志待回放与真实损坏，核实受管卷的正常 EXT4 日志恢复路径；不重新格式化、不自动 fsck 写修复、不覆盖原镜像；随后重验原任务续作、root 0755、ubus/SSH/后端就绪、实际根与任务对账，并修复/补断言手机标题叠层。新增自动修复或放宽文件系统错误准入仍属未决定、未实施。
- 外层只读终检 `outer-after-root-r3.txt`：原 boot `6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807`、/dev/sdc1 UUID `8fa0b1ff-56ab-4296-8796-87e776f3f19d`、fstab 与原 ROM 摘要保持，无新 RootStore；没有重启或覆盖现有普通 EXT4 沙箱。

后续仍未完成：根沙箱 HTTP 写路由/首页 A 共用启用流程、同池普通卷与持续 Docker 共存、恢复点/维护及普通 EXT4 离线迁移，M1 的完整 A/128 项规划与 MBR 重建，M5 全量部署验收。旧 nas/sandbox 创建入口尚需补“已有受管关联时全局转所属工作流”的保护；现有精确 Root LV/FS 保护不能替代这个入口归属核对。新写路由保持关闭，未部署到外层。


### M4b 用户授权追加第 1 轮：副本诊断、修复与启动子门禁通过

用户授权追加一轮诊断修复与验收；不自动 fsck 写修复、不重新格式化、不覆盖原镜像。

- 原 guest boot/FS UUID 只读核对后正常 poweroff；以已关闭的原基础/NVMe/source 镜像作只读后备，创建诊断与最终验收两组独立 COW 副本。原镜像摘要写入专属 `extra1-original-sha256.txt` 并在启动前核对，三张原镜像均不作为可写顶层。诊断/最终虚拟机分别由独立 SMBIOS 标记限制夹具调用，盘序列号/VG/LV/FS 仍按真实原登记核实。见 extra1/prepare-copies.log、original-poweroff.txt。
- 诊断初次在获取 host lease 时被 STORAGE_BUSY 拒绝，没有进入挂载；只读核查时锁归属已经消失，不追认 PID。夹具改为只在进入 callback 前有界等待锁，进入 callback 后绝不自动重放。第二次成功复现原只读检查返回 4。
- `extra1/journal-diagnosis-waited.json`：原 superblock 校验正确、内部日志且 needs_recovery=true、未标记 filesystem-error；仅在诊断副本正常挂载、内核回放现有日志并正常卸载后，needs_recovery=false，原 `e2fsck -f -n` 通过，UUID/关联保持，未调用格式化或 fsck 写修复。实际读回 upper 为 0700，证实此前权限缺陷；marker SHA256 `ee24f9afe2a5dd1cbb480884863424c5d8704560971564dbbd57ba6003349dbb` 保留。该结果只证明这份副本的该次日志状态，不能推广为所有 exit 4 都可恢复。
- 一手参考 `https://docs.kernel.org/admin-guide/ext4.html` 明确普通 ext4 挂载会回放日志（包括单独 ro）；`https://docs.kernel.org/filesystems/ext4/super.html` 定义状态/日志字段。本次诊断按普通挂载处理，在可写副本进行，没有把它称为只读磁盘操作。
- Native 初始化新增受限路径：仅已有精确归属的 FS、可靠超级块、内部待回放日志且未记录错误时，复用固定句柄/UUID/挂载目标执行正常挂载与正常卸载，再要求只读完整性检查通过。新建格式化结果异常、未知校验、外部日志、已记录错误、挂载/卸载失败、回放后检查失败与取消均停止；没有 fsck 修复命令。策略原行为红灯、修正后 race 及完整后端回归通过，见 extra1/journal-policy-{red,green-race}.log、backend-full.log。
- 手机标题断言复现 `.showSide` 覆盖，见 extra1/browser-title-red-r2。主详情改用已有其他存储弹层同样的 body Teleport，保留字号、几何与事件，不靠任意提高 z-index。extra1/browser-title-green 7 项/4 图、标题命中/明暗/手机/实际刷新/焦点滚动通过，人工复核手机暗色标题干净。103 项前端测试、类型和生产构建通过。首次诊断脚本错误地要求旧 boot-failed 阶段，已按该原失败的 initializing 阶段固定断言，原日志保留，不算标题复现。
- 诊断副本正常 poweroff 后保留；最终验收采用另一组从原未回放镜像创建的副本，boot `203bacdb-9657-4924-a9bb-c17139553894`，DMI 为 FINAL；关联仍指原任务 21f11921...，未沿用诊断副本的正常挂载结果。随后只执行一次续作/重启，最终结果见下。

- 最终独立副本受理续作任务 `537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf`，绑定原 21f11921... 及原 VG/LV/FS；allowFormat=false，操作前真实超级块仍 needs_recovery=true。正常日志回放 → 正常卸载 → `e2fsck -f -n` → upper 0755 → 正常卸载 → prepared/boot-requested 成功，无新 lvcreate、mkfs 或 fsck 写修复；见 [原执行结果](storage-production-20261130/M4/extra1/final-task-result.json)与[新启动原任务](storage-production-20261130/M4/extra1/accepted-task-after-boot.json)。
- [真实启动门禁](storage-production-20261130/M4/extra1/native-outcome-verified-node/review.json) 17 项通过；新 boot `67b4a852-94a5-4fae-bf13-b590b9a18e4b`，guard prepare/bind/verify 成功，ubus 进入 init，SSH 和实际后端可用。根 upper/work 确为原 4 GiB LV，原 VG/LV/FS UUID、marker SHA 保持，根和 upper 均 0755；全局任务控制绑定基础区，新后台对账原任务 succeeded，关联 active+observedBootId 为实际本次启动。fstab、Docker 配置与原生启动脚本摘要保持。
- 首次只读门禁在 6 项后因 `block info` 对 LVM 符号链接返回空而停止，见 extra1/native-outcome/review.json；此时真实后端已 succeeded，未再次受理/初始化/重启。脚本现从实际挂载 major:minor 查 sysfs 唯一 kernel node，再核对 LVM alias 与 kernel node 的设备号一致后探测，正确读回原 EXT4 UUID。保留原失败报告和 native-alias-diagnosis.txt，不把脚本断言错误混作业务重新开启。
- [运行态生产浏览器](storage-production-20261130/M4/extra1/browser-running/review.json) 7 项/4 图通过：桌面/手机明暗、原名/实际启动任务、标题命中无覆盖、真实周期响应保持展开/组件/手机滚动、返回恢复焦点/滚动，零写请求、零页面异常。人工复核手机亮色与桌面暗色；恢复点与维护继续明确禁用。本轮失败态与运行态合计 14 项/8 图；原型验收另账，不能据此称完整 A 启用前端已接入。
- [原始后备与外层只读终检](storage-production-20261130/M4/extra1/original-hashes-and-outer.txt)：原 base/source/NVMe 三镜像 SHA256 均保持，诊断与最终 COW 顶层分别保留；外层 boot `6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807` 与 sdc1 UUID 保持，无新 RootStore。外层未部署本候选、未重启或覆盖已有普通 EXT4 沙箱。物理硬盘测试未执行。

### M4c 下一有限门禁：归属保护与同池共存（每项最多三轮）

1. 已存在受管根关联时，旧 nas/sandbox 开启/回写/重置/退出全部转所属模块拒绝，含 LV 缺失、失败关联与状态损坏；无关联的已有普通 EXT4 业务保持。回归要求所有写阶段前停止，不能只拦精确原卷而允许格式化另一盘。
2. 允许经登记身份核实的同池普通卷生命周期；根卷本体、根文件系统、PV/分区/系统布局仍保护，禁止通用操作取得根权限。先补真实当前库存与红灯，再在新建可销毁的小卷验证创建/格式化/挂载/卸载及 RootStore/根 UUID 保持。
3. 同池独立挂载卷上的持续 Docker 夹具按原生服务启动规则工作，QS 不注入 init hook。原有 M3 一次退出的夹具不算持续启动证明。该门禁通过后，再接已确认的 HTTP/首页共用开启流程及根恢复点/维护。


### M4c 归属与同池生命周期检查点

- 库存保留内部全局 RootSandboxTask，正确克隆到缓存；卷缺失也不丢失全局归属，损坏状态按 unknown 保留。共享 writeguard 在任何旧 nas/sandbox 开启/回写/重置/退出之前拒绝受管关联，普通无关联业务仍沿用原协议。领域红/绿见 coexist/global-owner-{red,green}.log；未添加对原生 Docker/LightHost 启动的拦截。
- 当前真实库存证实保护从 root LV 向 thin 池、VG/PV 传播；原 `create-system-volume` 预检拒绝 SYSTEM_PROTECTED，见 coexist/preflight-red.json。早期请求字段误用 drafts 被严格解码拒绝，仅是测试调用错误，另存 preflight-schema-refusal.json。没有对此放宽 API。
- 已登记 thin 池的分配只作用池元数据，不把既有子卷作为擦除范围。只有原卷工作流能设置私有的 native volume namespace；每次命令仍复核原 PV/池/卷、已签范围及主机 lease。共享 PV 的会话拒绝 PV/VG/thin 池重新初始化及其他卷参数，目标 LV/FS 的 protected、只读和使用方检查保持。领域先红后绿，相关 race 与完整 storage/RAID/server/service/NAS 通过；首次 namespace 负例错误地用了无效 FS UUID，先在 UUID 检查拒绝，改用合法 UUID 后确实验证 namespace 拒绝，原日志保留。
- 配套候选 storage-m4c-coexist-20261130-r1 只部署独立最终副本，coexist/deploy-r1.log 核验通过。[同池真操作](storage-production-20261130/M4/coexist/native-r1/review.json) 22 项、3 个任务通过：新 128 MiB generic EXT4 自动挂载、正常卸载、原 UUID/文件/640/root 属主重挂；每项重复同键返回原任务，唯一新 LV。根通用卸载/删除/扩容及四个旧入口均拒绝，RootStore 字节、root/boot/UUID 保持。peer LV UUID `kLCoPp-2WvI-9jf2-MwUa-gw1H-sYmh-8BbSVk`、FS UUID `3b49616a-1c7b-4258-b919-1fd57477c826`，挂载 /mnt/m4c-data。
- 持续 Docker 准备前两次均在首个写步骤之前因 Shell 未去掉 NVMe sysfs 序列号末尾空格停止，owned 目录、目标目录及配置哈希确认未变。只读 sh -x 最小跟踪定位后，与库存相同地裁剪末尾空白；完整只读预检查通过，再进行第 3 次准备。另将 block info 固定到本 boot 已核实的 peer kernel node，因为这份 OpenWrt 的无参数扫描也会遗漏 DM 节点；UUID/实际挂载断言保持。
- 第 3 次原生夹具准备成功，见 coexist/docker-prepare-r3.log。只在独立副本备份旧配置，配置新的 /mnt/m4c-data/docker，原生 dockerd init SHA 保持；不增加 init hook，不删除或伪造旧 QS handoff 登记（其旧 Loop 当前不可达）。本次证明原生 Docker 能在该独立卷启动，即使 QS 旧登记不就绪；它不等于把旧业务迁移到了新卷，也不把 QS 消费状态误记为 ready。专属容器 network=none、restart=always，保持运行并每 30 秒校验文件、硬链接、640/1234/2345、符号链接和 xattr。独立冷启动与重启后持久证据尚待完成。

- 冷启动第 1 轮：正常 guest poweroff、原 QEMU 退出后，以相同 final COW 顶层重新启动（512 MiB/单核未变）。原 LV 根再次由 ROM verifier 核实 active，observedBootId 为新 boot `348d619b-921c-4d3f-8ddc-12aa84c6da4e`；peer 实际 EXT4/挂载和哨兵仍在。持续容器 150 秒门禁失败，原生 dockerd 记录 `failed to start containerd: timeout waiting for containerd to start`，未见 OOM；尚未定位原因，不认定整体冷启动通过，见 coexist/coldboot-after-r1、coldboot-*-evidence-r1.json。
- 只对独立夹具执行一次原生 dockerd start 后，同容器恢复运行且文件校验保持，见 coexist/native-restart-readback.json；没有修改 init、QS handoff 或重新导入镜像。这是同次启动内的恢复证据，不能替代冷启动成功。初始短周期 CLI 诊断的 10 秒本地查询超时且未保存其内存 samples，后续实际进程/日志和终态单独留存，不能据该工具异常称原生启动失败或成功。
- 第 2 轮保持单核/512 MiB、卷/配置/容器不变；仅把高频大体积 Docker CLI 就绪探针替换为禁用 curl 用户配置/代理的轻量 Unix API、有界查询。首个 2 秒关机前探针超时，未执行 poweroff；10 秒有界显式 Unix 查询实际 0.16 秒核实同一运行容器后，正常 poweroff。探测负载影响启动仍是假设，未追认为第 1 轮根因；新冷启动结果待记录。

- 冷启动第 2 轮仍失败：新 boot `f0b0c653-9a1c-4ad1-9e5c-c3cc7b9e17e8`，原生 containerd 启动超时，轻量探针未消除此断点；不能确认首轮是探针造成的。当前 CPU 的只读两秒采样发生在启动失败之后，只能说明采样时负载低，不能追认故障瞬间的进程归属或资源根因。
- 仅独立夹具备份 warn 配置后开启原生日志 debug、原生 start，同容器在 37.08 秒内恢复，coexist/debug-fixture-start.json 留存。原 init、QS handoff、卷/镜像/容器未替换。正常 poweroff 后进行冷启动第 3 轮；仍保持单核/512 MiB。
- 冷启动第 3 轮仍未通过，见 [门禁结果](storage-production-20261130/M4/coexist/coldboot-after-r3/review.json)。先核对专属 DMI、新 boot、RootStore active/observedBoot 及原受理任务，再依据上游 v1.7.22 已注册并记录 starting containerd 的阶段，对精确 PID/start tick/exe 发送一次原生 SIGUSR1。该信号只要求运行时转储栈，不是 QuickStart 启动挂钩；[版本化源码参考](storage-production-20261130/M4/coexist/containerd-signal-reference.json)和[最小栈证据](storage-production-20261130/M4/coexist/containerd-native-stack-r3.json)保留。原始栈仅在子 VM tmpfs，报告去掉函数参数值和地址，只留等待态/函数/源码位置。
- 栈捕获时 server.New → AUFS 插件 → aufs.supported → exec.CombinedOutput/Wait 正在等待子命令；上游实现调用 modprobe aufs，这是源码支持的解释，当前具体子进程 PID/参数没有捕获，不能据此认定某个进程占用或唯一根因。此后 [原生时间线](storage-production-20261130/M4/coexist/native-startup-timeline-r3.json)记录 containerd successfully booted in 7.634411s，但父 dockerd 的监控连接持续报告 ENOENT/未连接，随后超时并退出。该错误可能包含连接重试缓存；没有证明 socket 被其他进程删除、命名空间不同或发生布局错误。
- 本门禁三轮已用尽，停止业务修改、原生 start/重启与门禁重跑，等待用户是否追加一轮。可审查的下一范围是原生 containerd 模块探测、启动/连接时序和预算的诊断修复，再重验专属 VM 冷启动；沿用原生应用启动边界、原卷和数据，不以 QS 登记或 init 挂钩代替原生就绪。
- M4b 授权追加轮仍单独记为通过；M4c 的全局旧入口保护与同池卷生命周期已通过；持续 Docker 的手动恢复不算冷启动通过。HTTP 开启写路由/首页共用流程、根恢复点/维护/迁移仍未接入，不因此开放。已成功任务之后再回到基础根的明确失败/再开启对账也尚未覆盖；当前状态会保留关联并显示未知，不能宣称已完成该故障分支。
- 证据中的三个已失效受理计划签名已遮盖（权威任务原文保留在私有 VM store），避免在报告中留能力签名；实际会话/认证值继续仅留私有临时文件。最终只读原始镜像/外层结果与当前根状态见 coexist/final-*，未覆盖原镜像或外层现有沙箱。


### M4c 用户授权追加第 1 轮：原生连接时序复验未通过，按单轮上限停止

授权范围：诊断修复原生 containerd 模块探测与启动连接时序，重验一次专属 VM 冷启动；保留原镜像/卷/任务，沿用原生应用启动边界。先恢复本地管理隧道（外层 QEMU 仍为原 PID 11019，未重启），再只读核对 boot/DMI/原受理根关联。

有限任务与验收：① 区分启动耗时/重试预算、AUFS 子命令耗时、socket 可见性三类假设，保存实际版本及单变量证据；② 仅修复已证实的断点并以真实命令核验；③ 正常关闭/重新启动同一专属 final COW 副本一次，要求原根/peer VG-LV-FS/文件/外部控制/任务均保持，同一容器由原生服务启动并校验内容与属性。一次重验未通过则停止本门禁并询问，不以手动 start 或降低断言记通过。


- 只读现场与原生版本保持：专属 final COW guest 原 boot 9b59a750...、DMI、原 537781d5... 根任务 active；Docker 客户端/守护进程均 27.3.1，containerd 1.7.22，init SHA 与前轮相同。最初本地隧道已退出，恢复转发后核对通过，未据连接失败重启 VM。
- 已核实 [Moby v27.3.1 supervisor](https://github.com/moby/moby/blob/v27.3.1/libcontainerd/supervisor/remote_daemon.go) 的 startupTimeout=15 秒、healthCheckTimeout=3 秒；内部 client 的 60 秒拨号参数不等于父级启动预算，不能把两者混用。原第 3 轮从创建子进程到 socket 服务就绪约 12.4 秒，父端仍未连上后退出。版本化 SHA 见 coexist-extra1/primary-references.json。
- 空闲态真实命令对照：containerd --version 在 nofile=1024/1048576 均快速完成，modprobe aufs 均约 0.16–0.18 秒并以 255 拒绝，符合本机未提供 AUFS；见 limit-timing-readonly.json / aufs-native-probe.json。没有复现“始终挂死”或高 nofile 导致的延迟，不将这些猜测写作根因。
- 原生 start 用于取得关机前基线，同一容器恢复（21.35 秒）；[19 项基线](storage-production-20261130/M4/coexist-extra1/coldboot-before/review.json)通过，不作为冷启动通过。镜像、容器、配置、数据和 init 均保持。修正仅限专属测试夹具新增显式 --start-coexist-extra1，原单核入口保留；CPU 1→2，与外层测试机 CPU 数相同，内存仍 512 MiB。没有修改第三方 init、原生程序、QS 归属规则或引入产品最低 CPU 限制。
- 正常 guest poweroff、旧 QEMU 退出、原始三镜像 SHA 再核对后，以相同 final COW 顶层实际冷启动一次。新 boot `6a772d9c-fcb5-40d4-8edc-af1acf1490a0`，实际 2 CPU、MemTotal 482948 KiB，见 start.log / native-cold-timeline.json。containerd 创建于 13:55:07.565，13:55:19.516 才完成启动（自身记录 9.043545 秒）；父 dockerd 的监控连接仍报 ENOENT，13:55:22.946 停止等待，随后退出。子进程在约 12 秒时才就绪、父级 15 秒预算到期前未完成连接已被实证；连接退避缓存、实际 socket 可见性及 AUFS 冷启动子命令耗时之间的精确因果尚未实证，不承诺已修复。
- [本轮冷启动门禁](storage-production-20261130/M4/coexist-extra1/coldboot-after/review.json)仍因原生容器未就绪失败；CPU 增加不是充分修复。已按授权单轮上限停止代码修改、原生 start、重启及门禁重跑，不继续调参或降低断言。下一可审查范围应先用最小原生连接复现/系统调用与 socket 命名空间证据区分原因，再形成原生应用所属模块的修复，最后重验一次；QuickStart 不叠加启停守卫。
- [只读终检](storage-production-20261130/M4/coexist-extra1/final-root-status.json)：根仍 running、原 FS UUID 与原任务 succeeded；根/upper 0755，原 marker 和 peer 哨兵哈希保持，控制目录仍绑定基础区，配置/init/旧 QS handoff 哈希保持。dockerd/containerd 均已退出，不报告 Docker 就绪。原始镜像三 SHA、外层 boot 与 sdc1 UUID 保持，无新 RootStore；见 final-guest-readonly.txt / final-originals-and-outer.txt。
- 本轮没有新增生产业务实现或外层部署，未运行无需重复的 npm/Go 构建；脚本语法与 git diff --check 单独核对。M4b 原卷启动及 M4c 同池生命周期的既有通过结果继续独立保留，完整 A/HTTP 开启/首页共用流程、根恢复点与维护等仍未交付。


### M4c 用户授权追加第 2 轮：原生迟到 socket 诊断与一次冷启动验收

授权范围：建立迟到 socket 最小复现，捕获真实模块子进程/连接系统调用/命名空间证据，确认后修复原生组件，并重验专属 final COW 冷启动一次。任务树为 ① 原因区分与红灯；② 原生所属层候选和 race 回归；③ 保留身份、文件、安全能力及原生启动边界的一次冷启动。失败即停止本门禁，成功才进入下一生产缺口。

- 原 Go 1.23.12、Moby 27.3.1、containerd 1.7.22、grpc-go 1.62.0 已核实。原监控选项经 WithDialOpts 替换 containerd 默认连接选项，使用 gRPC 网络退避；上一轮错误中的 ENOENT 不能当作该时刻实时 socket 结果。最小迟到 socket 复现捕获第 12 秒开始监听后，默认退避到 15 秒仍不连接；200 ms 上限的对照约 12.03 秒完成健康查询。真实 supervisor 选项的 120 ms / 750 ms 快速回归也先红，见 coexist-extra2/native-monitor-red.log。初次测试因 SSD 临时路径超过 Unix socket 长度限制拒绝，未把 EINVAL 误认作根因；改用短路径 socket 后才得到真实 ENOENT / DeadlineExceeded 红灯。
- 专属 guest 的有界原生 procd 系统调用跟踪捕获实际 PID 20083 的 `/sbin/modprobe aufs`，约 2.13 秒后 exit 255；父监控 connect 的间隔从约 1 秒增长到数秒，socket 于 1796048003.339669 建立后到 1796048005.475728 才发生成功连接。父子挂载/网络命名空间一致，实际 socket 21:768 相同，未见监听后被删除。此为带跟踪的同次启动内原生 start 证据，不能据此宣称精确冷启动 AUFS 耗时或永久模块故障；原始跟踪仅留私有 tmpfs，持久报告限相关命令、socket、PID/start tick 与命名空间。观察器返回 1，部分样本保留，不记作验收通过。早期观察器的 BusyBox readlink/小数 sleep/不存在 timeout 适配错误另记，期间没有 guest 冷启动。
- 原生源码候选补丁位于 scripts/firmware/native-dockerd，仅限定本地 containerd 监控重连退避为初始 100 ms / 最大 200 ms（保留 20% 抖动），不延长 15 秒门禁、不绕过健康服务、不中断/禁用 AUFS 功能，不向 QuickStart 增加 hook。真实 supervisor 三项 race 回归通过，包含第 12 秒出现的 socket 在原预算内约 12.20 秒连通，以及 socket 缺失遵守调用方截止时间；native-monitor-green-race.log。
- 候选使用原 Go 1.23.12、CGO=1、原 static/netgo/osusergo 标签及全部 vendor 版本，Zig musl 静态编译；无排除驱动或安全功能的标签。源码包 SHA 按 OpenWrt 包核实；独立版本标记 41ca978-qs-native-backoff1，程序 SHA db27a4c451c174f0e73a716dea1572d92791f5b4bf0b1ae573ca6b945084c32a。当前仅在专属子 VM 原子替换上层 dockerd，ROM 原字节、containerd、init、配置和 QS handoff 保持；不是正式固件包集成或外层部署。
- 候选由未变的原生 procd 启动后，关机前门禁 22 项通过：原根/peer LV-VG-FS、marker/文件/外部控制/任务、同一容器与镜像、overlay2、seccomp/cgroupns、原配置/ROM/containerd 字节保持，见 coexist-extra2/coldboot-before。随后只请求一次正常 poweroff；本轮冷启动结果在后续记录。

- 本轮唯一一次冷启动通过：[26 项完整结果](storage-production-20261130/M4/coexist-extra2/coldboot-after/review.json)，新 boot `55e4d82c-257f-486a-8158-fdba4cb956be`，原生 procd 启动同一持续容器，无手动补 start。containerd fork 于 14:22:22.572、socket 服务于 14:22:29.115，父 dockerd 继续初始化并于 14:22:48.771 开放 API，未发生 15 秒启动超时。此轮实际子进程约 6.54 秒就绪，不能单凭此次时长改善认定原故障全部由单一原因造成；源码红/绿测试另外证明连接退避断点已修复。
- 根沙箱实际 API 为 running，原成功任务保留历史响应；根/peer 的 VG-LV-FS/文件/属性、同一容器与镜像、安全能力、init/config、ROM 和 containerd SHA 均保持。三个原始后备 SHA、外层 boot 与 sdc1 UUID 保持，无新外层 RootStore，见 coexist-extra2/final-*。第一次终检误用了不存在的 sandbox/root 路径返回 404，改按真实只读 sandbox/ 路由取得结果；没有因此重启或重跑冷启动。
- M4c 此限定子门禁通过；原型、原生源码测试、VM 冷启动、生产固件包部署分别记账。正式 OpenWrt 包集成、多架构/资源矩阵、外层生产部署仍未完成；完整 A、HTTP 写路由、首页共用开启、根恢复点与维护仍未交付。按原约定自动进入 M4d 当前启动故障对账，暂不开放尚未通过的操作。

### M4d 下一有限门禁：历史成功与当前启动故障分离

1. 后端后台 worker 识别历史已启用成功后，新 boot 的实际基础根；保存本次 boot-failed 关联，原 succeeded 任务字节与历史响应保持。未知/陈旧事实不改变关联，GET 不写、不重启、不格式化；正常后续受管启动仍核对新 boot。
2. 失败态继续保留同一卷与 UUID，明确原任务历史成功与本次未启用。恢复入口须复用已确认的继续开启语义，只能绑定原卷、已有精确 EXT4、正常挂载检查和新任务；不重放历史格式化，不放开通用操作。
3. 先领域与故障/race、storage/RAID 回归，再在新专属 COW 故障副本真实验证基础根与后续恢复；已通过的 final 副本与外层沙箱保留。每个门禁最多三轮；涉及确认过原型之外的新交互先补原型并询问。

- M4d 领域检查点：先复现 succeeded 分支被跳过，随后后台只在新 boot、可信实际基础根/原 UUID、主机 lease 下更新当前关联为 boot-failed，原 succeeded 任务/响应不变；同 boot 轮询不写。后续另一基础 boot 也重新核实本次事实；正常 ROM 已确认的 active boot 无需每轮强制采集/加写锁。GET 无任何阶段变更。
- 继续开启复用既有 resume 工作流，只在已核实后续启动失败、原 EXT4 仍精确存在时允许新任务，AllowFormat=false；原任务字节保持。缺失/改变 FS、受保护根卷/FS、其他使用方等均拒绝。同键返回新受理原任务，不再初始化/重启第二次。旧策略的隔离 SSD 负对照仍按原 succeeded guard 拒绝，证实回归覆盖此缺口；见 later-boot/{domain-red,resume-negative-control,domain-race,backend-full}.log。
- 实施自检的首轮并发断言误以为两个后台争同一主机 lease 都应立即成功；修正为允许 STORAGE_BUSY，并断言后续 tick 读回唯一结果。第二轮夹具保留了上一 managed-root boot 的 Protected 标志，初始化范围按预期拒绝；仅按真实基础根场景修正夹具，并增加 protected/other-consumer 负例，未放宽生产保护。第三轮领域检查通过，相关七包 race 与完整 storage/RAID/server/backend/guard/service/NAS 回归通过。
- 新生产候选后端 SHA f4922f7e8264c4a9effbcf5f45fcfe73c63d2fb23e45f4331486ac0f71ac3177，guard 与完整前端包摘要见 later-boot/candidate-artifacts.json。尚未部署外层。已对通过的 final guest（boot 55e4d82c...）正常 poweroff，只从它建立独立 base/source/NVMe 三张 COW 子副本；父原字节摘要固定，每次新夹具启动均核对。接下来只在子副本部署/缺盘故障/续作，不能用其后写入改写此前 final 通过记录。

- 故障副本基线 boot a7641f11...，新候选仅部署其根 LV，配套安装核验通过；[26 项基线](storage-production-20261130/M4/later-boot/baseline-deployed/review.json)证明原根/peer/文件/安全能力/持续容器及历史任务保持。原历史任务文件 SHA 固定为 5756b77ba4a28ddc7a4670448cf0d8dc4aebef98e7d91699cd4b5b2fe2050a31。
- 正常关闭故障副本后，以同一 base/source COW 启动但不连接 NVMe（未改分区、未伪造 API 故障），新 boot fd7d2501...。旧基础区后端确实返回 actual base + 原关联 active + unknown，复现了未覆盖分支；见 later-boot/missing-before-deploy.json。NVMe COW 在缺盘启动前后 SHA 完全一致，三个已通过 final 父镜像摘要保持，见 missing-source-disk-protection.json。随后将同一候选配套部署到此故障副本的基础根，未直接编辑 RootStore 或历史任务，等待所属后台对账断言。

- 缺盘故障真实断言第 1 轮在 6 项已通过后，因把“受管根内的显式控制 bind 必须同 inode”错误套用于基础根而停止：基础 OverlayFS 的虚拟 st_dev 为 22，物理基础 EXT4 为 2051，两个视图的历史任务字节 SHA 完全一致。修正仅限验收：基础根要求实际 upper=/overlay/upper、物理控制属于该基础设备、两个视图原任务 SHA 一致且无更深覆盖挂载；恢复到受管根仍要求显式 bind 的 dev:inode 一致。未放宽生产状态校验或变更挂载。第 2 轮同一 boot 的只读 [8 项门禁](storage-production-20261130/M4/later-boot/missing-verified-r2/review.json)通过；后台确实已保存 boot-failed + 本次 boot，原 succeeded 任务逐字节保持。随后正常 poweroff、重新连接同一 NVMe COW，准备验证返回后的明确失败态和原卷续作。

- 原 NVMe 返回后的新基础 boot d6153178...：[11 项只读检查](storage-production-20261130/M4/later-boot/source-returned-r1/review.json)通过。原 LV/VG/EXT4 UUID 可读，仍未挂载到 /ext_overlay；后台把当前明确失败更新到本次 boot，原成功任务 SHA 保持。不会因源重新出现而擅自重启或重新格式化。
- 自检同时补上新开放历史成功续作分支的固件边界：若已成功沙箱对应的审计固件身份变化，拒绝直接套用旧 upper，保留卷与文件；需要独立兼容性核实。该拒绝遵循已确认方案的下层版本约束，不增加新的交互或迁移动作；初次未完成任务的已有开发修复路径没有因此重写。新增负例与 sandboxapp race 通过，正式基础版本代次及恢复点兼容性仍待 M4 后续实现，不把单个固件摘要说成完整基础 overlay 内容证明。

- 失败历史态生产浏览器 [7 项/4 图](storage-production-20261130/M4/later-boot/browser-failed-history-r1/review.json)通过：桌面/手机明暗、当前失败与历史成功并列、原别名、关闭写入口、标题命中、实际周期刷新、焦点和滚动，零存储写请求/零页面异常。人工复核手机暗色，标题无遮挡、原因与原卷清楚。
- 只在故障子副本提交一次显式 resume，受理新任务 `1d7c9b4c9c08f9ff8dc29d0f6a531bedc8cf5d5276c0f84a104518fc55fa6f2a`，绑定原成功 537781d5...，AllowFormat=false，同一原 LV/VG/FS，审计固件未变。新 boot `b3e524a6-5986-4912-aad7-2c77a931702c`：原生 ROM 与后台完成真实启动/成功对账，[9 项启动与历史断言](storage-production-20261130/M4/later-boot/restored-r1/review.json)、[22 项实际文件/挂载/Docker 断言](storage-production-20261130/M4/later-boot/restored-files-r1/review.json)通过；没有格式化步骤、没有重复提交。原历史任务 SHA 逐字节保持，新任务与旧任务分离。
- 前后比较另外核实 root marker、peer 哨兵及属性、fstab/Docker/init/QS 配置、native 程序/ROM/containerd、安全选项与 daemon 身份、LV/VG/容量完全保持，见 root-and-independent-data-comparison.json。容器/镜像相同且在本 kernel boot 由原生启动，属性验证保持。程序配套候选 R2 SHA 96d713998b166dfd7901f7dba513057b1ae3be8fb343be2a41dbe22f35256065 已在基础根部署，并将同步核验恢复后的根；原生 Docker 补丁不改。当前 HTTP 写路由、完整 A 开启页面和根恢复点/维护仍未开放。

- 恢复后的根最初仍是先前部署的 R1；该实际运行浏览器 [7 项/4 图](storage-production-20261130/M4/later-boot/browser-running-restored-r1/review.json)通过。首次同步 R2 使用了基础根同名发布编号，根 OverlayFS 能看到基础 lower 中的同名备份，安装器在任何替换前以 release backup already exists 拒绝；保留失败日志，不删除备份、不称 R2 已部署。随后改用唯一 root-r2 发布编号，部署与浏览器核验单独记录。

- 独立 root-r2 发布编号的配套部署核验通过；实际运行后端 SHA 已读回 96d713998b166dfd7901f7dba513057b1ae3be8fb343be2a41dbe22f35256065。最新运行态浏览器另 [7 项/4 图](storage-production-20261130/M4/later-boot/browser-running-final-r2/review.json)通过，最终失败/运行场景合计 14 项/8 图；另有恢复后 R1 运行态 7 项/4 图独立保留，不混成更多功能覆盖。
- 只读终检证明新任务对应实际原 LV 根、历史任务摘要/根 marker/peer 文件与属性保持；原三镜像和已通过 final 三父镜像均保持，外层原 boot/sdc1 UUID/无新 RootStore 保持。最新候选未部署外层，物理盘未测试。新报告认证扫描为零，签名能力字段已遮盖；原生权威任务仍留私有 store。
- M4d 本限定门禁通过，自动进入 M4e（A 版首页/管理页共用的开启/续作 HTTP 与生产交互）。不将本阶段只读按钮禁用状态误记为完整 A 已交付；恢复点、退出/重置/回写及基础版本代次仍未实现。


### M4e 有限任务树与生产接入验收（尚未开始计失败轮）

| 需求 | 已确认原型流程 | 生产入口/API | 当前缺口 | 可测试目标 |
| --- | --- | --- | --- | --- |
| 从可信原始通用卷开启 | StorageSandboxPrototype choose → enable → 明确开启并重启 | GET sandbox/；拟接 sandbox/plans/、sandbox/apply/ | 只有只读状态，服务端完整工作流尚未注册写路由 | 严格 JSON/权限/签名/目标/最终确认；预检不写布局；只受理原 Raw thin LV |
| 首页与管理页同流程 | StorageSandboxDialogPrototype 居中弹窗；管理页同组件侧栏；预选卷 | LauncherToolAction、StorageSandboxStatus、卷结果/概况入口 | 首页仍走旧初始化表单，新侧栏只读且无最终核对 | 同一生产组件、实际目标与名称、选择/返回/取消/焦点/滚动一致，无模拟数据 |
| 原任务部分失败与当前启动失败续作 | 原卷保留 → 继续开启；不重复完成步骤 | sandboxapp resume，拟复用同一 preflight/apply；GET task/、task-by-key/ | 无可用 HTTP/前端续作接入 | 原 FS/UUID/文件不重格式化；新任务关联历史任务；未知受理只查询/不重放 |
| 能力与后台刷新 | 能力原因、在原表单内保留状态 | Status + Native read-only boot/source checks | 启用原因仍统一 BootUnavailable，缺真实可用性 | 无 ROM/不可信来源/非系统卷/已有 FS/Incus/系统根均拒绝；后台刷新不替换输入 DOM/选择/滚动 |

有限门禁：① 接服务端只读能力及 HTTP，复用 execution/task 查询/取消未受理能力，不另建任务引擎；② 接生产共用组件及首页入口，严格保持 A 选择/确认/继续/返回，既有普通 EXT4 根业务入口保留，不给它 LVM 恢复点；③ 领域/故障/接口/race、storage/RAID、前端测试/类型/构建；④ 新专属 VM 资源经真实生产浏览器执行开启与丢响应查询/重启对账，桌面/手机明暗、取消返回/焦点/滚动/刷新。每个门禁失败最多三轮；需要新增产品语义时先补原型供确认。根恢复点/维护不混入此门禁。

- M4e 本地接入检查点：新增专属 sandbox/plans 与 sandbox/apply 严格 HTTP 接缝，复用原签名、主机 lease、任务与幂等键；GET 基于实际 raw/system thin LV 与固件能力发布可用性，EXT4/Incus/缺失卷不进入选择。首页居中弹窗和管理侧栏共用生产组件，普通 EXT4 只有核实实际来源后才沿用旧业务；LV 不走旧清盘入口。预检/提交均有有界等待，未知受理保存浏览器回执并只查询原任务，绑定原卷/操作/启动身份。刷新失败保留原 DOM、选择和滚动，暂停提交。
- 本地七包 race、完整 storage/RAID/server/backend/guard/service/NAS、类型检查和生产构建通过；前端此前完整 126 项通过，追加原卷回执/续作边界的 3 项也通过（最终合并数量随后记账）。新 HTTP/页面尚未部署外层；不能据本地检查宣称实际首页开启完成。
- 专属首次开启夹具从未运行的原始 base 离线副本制作，只替换 ROM v8，逐字节核实 GPT/boot/基础 EXT4 均未变；原图 SHA 双端匹配。离线 debugfs 证实根关联不存在，旧通用卷登记保留，不清除既有状态。上一个已通过的 M4d 副本已正常 poweroff，另建固定 DMI、空白 8 GiB NVMe 的新副本；后续只操作该新资源，外层与历史副本不改。

- M4e 生产浏览器第 1 轮：管理页桌面/手机明暗及实际后台刷新通过；首页首个核对页未显示真实别名，门禁停止，未发生 sandbox/apply。只读别名端点证明别名与资源身份正确；原因是共用组件依赖管理页旁路订阅别名，首页没有该订阅。修复为共用组件自身订阅既有 attention 查询，首次名称核实前暂停确认；未另建别名缓存/接口。核对页同时按原型只留目标、步骤与影响，技术信息保留在选择/使用中折叠区。两个 raw 卷和无根关联保持，R1 报告不改成通过，准备第 2 轮完整门禁。

- M4e 第 2 轮功能门禁通过 11 项/17 图：首页/管理页、桌面/手机明暗、真实后端预检、目标选择、焦点/返回/取消、实际后台刷新通过。只发送一次最终 root apply，并在服务端真实受理后丢弃响应；前端查询原任务后清除回执，没有重复发送。受理任务 9b96c3d4...；新 boot 0c1cb101... 的 15 项真启动检查通过：实际原 LV 根、预留 FS UUID、root upper/work、外部控制 bind、原任务 succeeded、格式化命令恰一次、另一 raw 卷原 UUID/容量/零数据保持，整个新夹具只有一个 root 任务。
- 截图人工复核另发现首页暗色 h3 继承旧 LuCI 白底卡片，自动功能通过不等于视觉通过。以实际使用中“恢复点”标题形成独立红色浏览器检查，computed background=rgb(255,255,255)；保留 heading-red-r2。仅为共用组件 h3 明确清除背景、padding、border 和 shadow，准备第 3 轮视觉/只读状态核验；不为了样式重放开启或再格式化。

- M4e 第 3 轮视觉/运行态只读门禁通过 9 项/8 图，人工复核首页手机暗色标题正常；没有追加开启请求。R3 仅部署新专属 VM 的当前 LV 根，配套安装核验通过，实际 asset version=0.17.1-rc20261028-candidate-eb7b597eb898；基础根仍是 R2，后续故障副本部署时另记账。首次开启子门禁因此通过：功能/交互 11 项/17 图、运行态视觉 9 项/8 图、真实启动 15 项分别记账，不混成原型验收。前端完整 129 项、本地类型/构建通过；外层未部署。
- 自动进入 M4e 续作子门禁：① 正常关闭并固定首次通过的 base/NVMe 父镜像摘要，在新 COW 子副本缺 NVMe 实际启动，要求后台明确失败且历史原任务保持；② 连接原 NVMe 返回基础根，首页/管理页继续入口绑定同一 LV/已有 EXT4，返回/取消不受理；③ 只从生产 UI 发送一次 resume，真实新 boot 后原文件/UUID/任务对账通过且格式化次数为零。先补保存哨兵文件，首次通过副本与外层保持。每个验收门禁最多三轮，已通过的首次开启不重做、不重复格式化。

- M4e 续作准备：已在首次通过根内保存专用哨兵，SHA ec1023fa...、640/root:root，两个实际视图一致；正常 poweroff 后固定 base/NVMe 父摘要，另建共享启动链 COW 子副本，DMI QS-M4-SHARED-RESUME-20261130。缺盘 boot fe1e0440... 确认没有 NVMe。初期旧进程状态持续 unknown，历史参数与关联逐项一致，未捕获旧阶段原因；不把重新部署后的收敛追认为已定位旧根因。原告警写 stdout，但实际 FD1=/dev/null、FD2=procd pipe，已把此处所属 worker 的告警接到 stderr，未改全局日志或应用启停。
- 另以完整 succeeded→后续基础根→原卷缺失路径复现能力理由误报“固件未核实”，修正仅为通用未核实理由，不放宽原卷/固件/格式化准入。领域先红后绿、七包 race、完整后端回归通过。新候选 b4df2392... 仅配套部署故障子副本的基础根，当前 worker 已保存本 boot-failed，原 succeeded 任务保持；首次通过父副本与 NVMe 子镜像未覆盖，日志和候选记录分开保留。

- M4e 续作缺盘门禁第 1 轮通过：10 项真实状态/历史检查；首页/侧栏手机明暗 5 项/4 图通过，实际缺盘导致继续入口关闭，没有任何存储 POST。后台将本次 base boot 与原 succeeded 任务分开，原任务 SHA 及 global control 两视图保持。缺盘前后 NVMe 子镜像 SHA a4b708f0... 完全一致，首次通过的 base/NVMe 父摘要核验通过。接回前先正常关闭该故障子副本；后续源返回与显式 UI 续作继续分别记录。

- 原 NVMe 返回的新基础 boot d3f777d1...：12 项真实检查第 1 轮通过，后台已自动保存本次 boot-failed，原 LV/EXT4 UUID 仍在且未挂载，resumeReason 为空，原成功任务/全局历史摘要保持。未请求自动继续或格式化。
- 人工复核缺盘手机截图发现通用 warning 类被旧 LuCI 强制设为 khaki；实际来源返回失败页的只读红色检查证实 background=rgb(240,230,140)，不等于原型暗色 token rgb(70,55,36)。只把生产徽标改成组件私有修饰类，既有状态语义和配色 token 不变，避免用全局样式补丁覆盖其他业务。原红色报告保留，后续完整续作浏览器断言包含实际明暗徽标颜色。

- 续作前补上 UI 已受理终态边界：新任务若在替换原关联之前失败/中断，旧页面会因仍有原关联而永久保留已知 taskId 的回执且无撤销入口。现仅释放已确认终态的本地回执，保留接受任务的链接与错误；未知/无关/活动任务仍保留，不自动再提交。直接编译并运行真实 SFC 脚本、使用 Vue refs 与真实客户端任务解码的 4 项测试通过；SSD 上旧代码负对照确实失败，未临时回退工作树。完整前端现 133 项、类型和生产构建通过。
- 最新候选基础根配套部署通过，backend=b4df2392...、asset=0.17.1-rc20261028-candidate-44f8f4b23ec3。来源返回后的完整生产浏览器第 1 轮通过 10 项/9 图，首页/侧栏、桌面/手机明暗、真实失败/历史成功/原卷/继续能力/返回、实际徽标 token 通过。最终只从首页点击一次继续开启，受理任务 880d2524...，发出的真实签名参数绑定原卷与原任务，allowFormat=false；尚待真实新启动证明，不据受理记成功。

- M4e 显式续作后的新 boot a4368077...：第 1 轮 14 项真启动/原文件/历史检查通过。原 FS UUID 6ae799ce-0133-4061-8f20-a7b9433762e4、Root LV 身份及哨兵 ec1023fa.../640/root:root 保持；新任务 succeeded、allowFormat=false、格式化命令为零，只有原开启与本次续作两个 root 任务。任务控制仍显式 bind 到基础区，原任务 SHA 保持。
- 恢复后根最初仍运行其原 A1 后端，不混记为最新候选；已以独立 root-final 发布编号配套同步 b4df2392... 与 asset 44f8f4b23ec3，安装和实际读回通过。最终运行态首页/侧栏四尺寸主题另 9 项/8 图通过，零存储 POST/零页面异常。基础根与当前根现均为同一最终候选。
- M4e 本阶段通过：首页/侧栏首次选择/核对/开启、未知受理查询、实际根启动；缺盘能力关闭、原任务历史与当前失败分离、来源返回、显式继续、原文件/UUID/无重格式化与最终页面均有独立记录。尚未验证普通 EXT4→LV 迁移、根恢复点/维护、完整 A 遗留布局组合/规模；物理硬盘未测试。下一项 M4f 将只审查并接根恢复点所需的基础版本与安全快照接缝，复用现有 recovery/freeze/LVM，不直接开放通用根操作。

### M4f 有限任务树：根恢复点的真实基础与安全快照

1. F0 先补基础层内容身份：固定实际基础 EXT4/固件/upper，内容、权限、属主、硬链接与 OverlayFS xattr 纳入摘要；只排除已确认的外部权威控制子树，必要任务写入不得造成假版本变化。目录/设备替换、跨挂载、并发变化、不可读和超界均返回未核实，不把固件字符串或 FS UUID 当内容证明。只读 CLI 及领域检查先完成，生产恢复点按钮仍关闭。
2. F1 复用现有 recovery/SystemPoints、freeze 原生 LVM supervisor 与 namespace，增加根卷专用窄作用域；不放开通用 protected。LVM 已自行冻结，不能再次 FIFREEZE；其临时配置、备份/归档、任务/监督路径必须在根被冻结时仍可使用。先证明监督/解除，再在新的 COW 子副本验证只读快照、原 LV/FS/文件及同池通用卷持续正确；一致性未知不记 available。
3. F2 再接 A 版名称选填、创建/列表/删除、历史与真实能力刷新，复用签名/任务/未知受理。挂载前离线合并及恢复前保护另作后续门禁；未通过之前恢复动作保持关闭，不能把在线创建当作完整恢复已支持。基础版本变化按实际摘要/代次重新判资格，旧点保留。每个子门禁最多三轮；新增产品语义先补原型。

验收分别记账：本地领域/故障/race，专属 VM 只读基础核实、真实快照/故障解除与文件证据，生产前端对照，配套部署；M4e、外层普通 EXT4 与全部父镜像保持。

- M4f/F0 本地内容摘要、硬链接/xattr/特殊节点、边界/取消与晚期已读节点变化检查通过；真实节点结束前二次 fstat，挂载覆盖一律拒绝，固件/UUID 相同而内容不同也不兼容。完整 storage/RAID 回归及 sandboxboot/guard race 通过。amd64/arm64/ARMv7 guard 构建通过，ARM 尚未实际运行。
- 在仍运行的 M4e 专属子 VM，仅通过私有 tmpfs 中的诊断 guard 只读运行两次：739 个节点、201,186,705 字节，6.474/6.284 秒，整体摘要 ec1c059d... 完全一致；未创建快照或变更生产程序/HTTP。该结果是基础层身份采样，不是根快照通过。准备自有文件变更验证前，已正常关闭通过的 M4e resume VM，再建立新的 points COW 子副本；父摘要固定，后续测试写入只落新子副本。
- F0 专属 points 子副本 boot c314b144... 的 [8 项真实文件门禁](storage-production-20261130/M4/points/base-fence-r1/review.json)通过：必要控制写入不改变身份；新建基础文件、原地改内容、改权限分别改变摘要；只删除本次自有测试文件后完整身份恢复。6 次实际采样约 4.8–8.9 秒，原根哨兵、属性、任务与 boot 均保持，未创建快照、未替换生产 guard，恢复点能力继续关闭。此处仅标记 F0 通过，不等于在线根快照或恢复已支持。
- F1a 执行器前提：实际 LVM 2.03.25 配置显示默认归档/备份落在 /etc/lvm；新增固定 ROM loader/LVM/库、私有 tmpfs 配置和共享原生锁目录的只读核实。专属 VM [4 项预检](storage-production-20261130/M4/points/runtime-native-r1/review.json)通过，未执行快照或改宿主配置。根专用超时监督器先 SIGKILL、取消时解除、等待后再次解除；仅清理错误不丢失。初轮 race 捕获测试自身观察 ProcessState 的竞争，修正测试后及追加“等待依赖解除”回归均通过，未把它写成内核故障已复现。该监督器尚无生产写调用；通用卷路径不变。F1b 的窄根 namespace、外部日志/独立 guard、真实根冻结/快照及同池回归仍待完成，F2 未开始。
- F1a 最终候选追加核实原生 `/var/run`、`/dev` 实际为 tmpfs，[最终 4 项预检](storage-production-20261130/M4/points/runtime-native-final/review.json)通过；不与初次结果累加功能覆盖。当前 amd64 程序 SHA 与 VM 运行候选一致，arm64/ARMv7 仅构建；完整后端与相关 race 通过，未因无前端变更重跑其已通过的 133 项。再次核对 points/M4e 父镜像、原三镜像及外层 boot/普通 EXT4 UUID/无新 RootStore 保持，见 points/final-parents-and-outer.txt；外层未部署、未重启，恢复点及维护未开放。

### 2026-12-01：已提交基线，F1b 进入真实根快照门禁

- 已按用户要求提交 `b30f8eaa`，包含此前生产接入及验收证据，未推送。提交前 1,042 个变更文件认证扫描无匹配；终端原始输出和统一补丁上下文按专用 attributes 保留，Python 缓存不入库。
- F1b 有限任务树：① 窄根快照 session 复用 PV/LV 固定与 fresh 身份核实，通用受保护卷仍拒绝；② 复用 SystemPoints 的存储/历史/孤立冻结核对，根记录单独落在基础控制区，先持久意图再执行；③ 独立 guard 从密封 memfd 执行，继承同一主机锁与固定 PV，只用 ROM LVM/库及 tmpfs 配置，在根被冻结时不向 worker 流式写输出；④ 专属 points COW 实际创建只读、未激活快照，再做文件/身份、故障解除与同池通用业务门禁。每个真实 VM 门禁最多三轮，未知结果只核对已有记录，不重复创建。前置本地代码/夹具检查单独留证，不冒记 VM 已执行。
- 本地开发容器实际为 Linux 4.15；显式 MFD_EXEC 返回 EINVAL。兼容旧内核时仅退到仍受强制封印及实际 exec 核实的 memfd，不退到根上的可写副本。SSD cache 父目录为 2775，测试夹具改放私有 tmpfs，生产可信路径检查不放宽。相关领域与 race 通过，见 points/root-native-domain-race.log；根恢复点 HTTP/UI 尚未开放，删除与离线恢复仍关闭。
- F1b 配套候选仅部署 points 子 VM 当前根，部署及实际读回通过；ROM、基础根、外层及父镜像未覆盖。首次 VM 启动夹具因缺 nohup 未启动 worker，未有恢复点日志，R1 如实记失败；本地协调器停止前未落报告，补记来源和已核实的无执行范围，不冒充业务返回。改为 lab 自身 Setsid、固定结果路径、独占创建输出文件后，第 2 轮真实创建 [9 项检查](storage-production-20261130/M4/points/create-native-r2/review.json)通过，约 36.9 秒。恢复点 59c05fc4...、快照 LV lMpjjn-KmSm-4AE0-LviE-icOX-OWB8-yKE8BX，原根/FS/哨兵/属性/任务历史保留；登记先 held/preparing，再 released/available，基础摘要前后兼容。这里只证明 native owner 创建，不记作签名 HTTP 验收、恢复已支持或完整冻结故障验收。
- 进入 F1b 只读内容子门禁：受管只读点保留原 FS UUID，实际设备、只读属性、登记与 origin 均核实后，才在根证明中区别于未知可写 UUID 冲突；普通 EXT4 的重复 UUID 保护不放宽。将只读激活原点读取文件，核对快照排除创建后新增的自有根文件，再解除映射；相关 race 与完整后端回归通过，配套只读核实候选只更新 points 子 VM。尚待 VM 真读结果，不据代码通过宣称快照内容已验收。
- 只读内容第 1 轮失败：VM 没有 debugfs，随后 generic DUPLICATE_UUID 标记使根拥有者清理的证明失败，原点只读映射保留。没有格式化、恢复或写原文件。修复使用现有 SystemViews 的内核只读/noload 挂载方式；根拥有者只对已登记、实际只读、精确 origin/设备/UUID 的快照局部核实，inventory 通用重复 UUID 标记不改变，状态端也只在当前受管关联已核实时采用此局部资格。新增边界与状态测试通过。
- 只读内容 [第 2 轮 9 项](storage-production-20261130/M4/points/read-native-r2/review.json)通过：实际快照保留原 FS UUID、哨兵 SHA/640/0:0，快照不包含其创建后新增的自有根文件；只删除该新文件并成功解除只读挂载与映射，点登记字节保持，原根/boot/原文件保持。未使用 fsck 写修复、未回放快照日志、未恢复根。根点创建及只读内容分别记账，HTTP/UI 仍关闭。
- worker 丢失子门禁第 1/2 轮未能注入：worker 都已正常完成，未发送终止信号，两个新点明确 available，不重放、不删除。R1 外层观察未捕获，R2 已只读确认 VM 不提供 /proc/tid/children，不能把空子进程表认作实际无子进程。旧失败结果保留；第 3 轮改 VM 内读取进程 stat 的父 PID/启动身份与精确 memfd 可执行文件，并核对独立进程组、FD3/FD4 后仅终止对应 worker。此为本子门禁最后一轮，尚待结果，不先记独立 guard 故障通过。
- worker 丢失第 3 轮在认证前置返回 SSH 255，未启动新 worker、未发送信号、未创建本轮点；[失败结果与核实限制](storage-production-20261130/M4/points/worker-loss-native-r3/review.json)保留。随后只读 SSH 为横幅交换超时，当前子 VM 最新哨兵/控制记录不能重验。外层 boot 6a6f7699...、无 RootStore，QEMU 26667 仍 running；外层观测 MemAvailable=153,520 KiB、无 swap、根余量约 385 MiB。没有已捕获证据证明它们就是 SSH 根因。按三轮上限停止新尝试，没有强停 VM、清理镜像或重放已完成创建。
- 当前 F1b 的“创建/只读内容”限定通过，“worker 丢失/冻结故障/同池真实业务/离线恢复”未通过或未执行。最终领域 race 与完整 storage/RAID/server/backend/guard/lab/service/NAS 回归通过；前端无本轮变更，既有 133 项未因后端诊断重复执行。根 HTTP/UI、删除与维护继续关闭；下一阶段还须将已登记内部根快照保持在所属模块，通用页不能把它们当通用应用卷。物理盘、外层部署、原普通 EXT4 迁移均未执行。

### 2026-12-01：worker 丢失授权追加第 1 轮

- 用户明确授权追加一轮“先恢复 VM 可观测性，再验证 worker 丢失”。本轮首先复现本地 24072 转发拒绝连接；恢复明确绑定 127.0.0.1 的 SSH 转发后，外层直连 23072 与转发均及时收到 dropbear 横幅，guest SSH 可用。历史横幅超时本轮未再复现，不能据此确定历史故障全部来自转发；没有重启或修改 VM 网络/服务配置。
- 新只读复核：同一 boot c314b144...，原 FS UUID、哨兵 ec1023fa... 和 640/0:0 保持，原三个点仍 available；计划中的 r3 worker/结果文件与对应意图不存在。见 points/worker-loss-extra1/preflight.json。复用此前从未执行的 r3 夹具作为本次唯一验收，不重放三个已完成创建。
- 本次 worker 已启动，但在 `SANDBOX_SOURCE_UNKNOWN: blocks` 前置失败，未进入新恢复点持久意图、guard 或终止信号阶段；仍为原三个点。协调器原先先断言再保存启动结果，造成报告空错误，现改为先保存结果/退出码再判定；根证明透传失败来源的 LastError，补领域测试并通过相关 race。未在本次失败后重跑门禁。
- 事后只读来源刷新 blocks/mounts/LVM/归属/根关联均 fresh，不能追认为失败时也 fresh，也没有捕获失败时的底层 lsblk 原因。高频进程扫描对资源的影响仍属待验证假设，不宣称为根因。原根、boot、哨兵、三个点已再次核实，见 points/worker-loss-extra1/postmortem.json。追加轮未通过，按单轮授权停止；恢复点/维护入口关闭，未部署这次诊断代码到 VM，未清理镜像或证据。
- 末次 Web 状态只读请求被远端关闭（RemoteDisconnected），之后 SSH 只读命令也超时，不能记作当前连接健康。前置已核实同 boot、UUID、哨兵/属性；worker 失败后一次成功 SSH 又取得失败结果、三个点登记和原哨兵哈希。此后最后时刻的内核根/挂载状态与新 blkid 未核实，postmortem 明确注明来自此前成功观测，不冒充末次脚本完整读回。后续需分别核对 SSH、HTTP 与块探测，不能合并为“VM 全部恢复正常”。

### 2026-12-01：worker 追加第 2 轮通过，F1c 根/池解除闭环

- 用户授权的单轮首先再次捕获本地转发拒绝，恢复后同一 guest boot、原哨兵、三个点和 HTTP running 均只读核实。精确 lsblk 探测在无扫描/旧 5ms 全进程扫描/无扫描下分别为 0.243/0.293/0.186 秒；扫描读取 7,697 次 stat，未复现此前 blocks 超时，不能将其写成已确定的历史根因。新 lab 观察器改为仅在持久意图 callback 经管道通知后扫描；EOF/拒绝/取消不能触发终止。生产准入不放宽。
- [唯一 worker 丢失尝试](storage-production-20261130/M4/points/worker-loss-extra2/native/review.json) 9 项通过，约 70.6 秒：已核实独立组/密封 memfd/FD3 主机锁/FD4 原 PV 后，仅 SIGKILL worker 19554；guard 20390 存活并结束。新点 8ef6af65... 的 UUID KHCzbx-F5QE-Xvzf-lghI-0yP9-E2LO-ahgpbn 只通过核对原记录接纳，保持 unverified/unknown/recovered，不冒记文件系统一致。原三个 available 点完全等价；原根/文件/权限/boot 保持。失败来源 LastError 现在能透传，但本次未重现先前 blocks 失败。
- 自动进入 [同池生产业务](storage-production-20261130/M4/points/coexist-native-r1/review.json)，25 项/3 个签名任务通过。128 MiB 独立通用 EXT4 卷创建、初始化挂载、实际卸载和保留文件重挂均成功，原 FS UUID 63a9f76b...、文件 36dd1faa.../640/0:0 保持；root 与旧 nas/sandbox 写入继续拒绝。根点登记、原根控制、哨兵及 boot 均未改变。该新卷独立挂载于 /mnt/m4f-points-data，仍不属于根点覆盖范围。
- [真实原卷阻塞 I/O 取消](storage-production-20261130/M4/points/root-cancel-native-r1/review.json) 9 项通过：专属 test binary 只在固定 DMI/boot/原 Root LV、tmpfs 可执行文件与主机锁下，暂停精确 origin，使用 O_DIRECT 只读 I/O 观察真实内核 D 状态。SIGKILL 后仍 D，原生产监督器约 69ms 内先解除、回收子进程、再次解除；10 秒救援未触发。没有执行 fsck、格式化、恢复或创建新快照。
- 新 [thin-pool 第 1 轮](storage-production-20261130/M4/points/pool-cancel-native-r1/review.json) 精确复现实际缺口：origin 本身未暂停而其唯一 tpool 依赖暂停时，原清理只看 origin，子进程始终 D，直到独立测试救援在约 10 秒解除精确池 UUID 后才回收。修复根专用 ResumeRootOwned：核对 canonical RootStore、实际根设备、当前主机锁与唯一直接 tpool 依赖，按内核 UUID 先解除池再解除原卷；不激活/重载/修复映射，不触碰通用协议。根 guard、正常根创建收尾、同 boot 孤立意图核对复用同一入口。[第 2 轮](storage-production-20261130/M4/points/pool-cancel-native-r2/review.json) 9 项通过，约 365ms，救援未触发，四个点/两组文件/控制/boot 完全保持。
- 配套候选仅部署 points 当前根：m4f-root-pool-resume-r2-20261201，backend 86eba99e...，Web asset 44f8f4b23ec3 不变，安装/运行读回通过。修复后的实际密封 guard [正常创建回归](storage-production-20261130/M4/points/create-after-pool-native-r1/review.json) 10 项通过，点 7694a04a... available/filesystem/released，原四个点完全保留。此时共 4 个 available、1 个 unknown/unverified；不重放此前键。仍为 native owner 验收，尚无公开签名 HTTP/生产浏览器根点流程。
- 完整 storage/RAID/server/backend/guard/lab/service/NAS 回归与相关 race 通过，见 f1c-backend-full.log、f1c-domain-race.log。首轮完整回归仅旧成功用例误用 30ms 截止而失败；测试改为正常分支 3 秒、超时分支仍 30ms，生产时限未变。原失败转录明确标注非原始 stdout。新增边界覆盖外来池 UUID、public -pool 别名、空/多依赖、设备变化、读取失败、无 lease 拒绝；native fixture 默认跳过，只可固定 VM 显式运行。
- 已逐个核对本地同 SHA 副本和无运行进程引用，移除 10 个已完成的自有 tmpfs 二进制；保留结果、错误日志、当前 guard/lab/test 与全部镜像。MemAvailable 从 62,672 增至 146,256 KiB，不能据此倒推历史超时根因。清单与结果单独留证。
- F1 当前限定通过：正常 native 创建/只读内容、worker 丢失、真实 origin 与 tpool 阻塞取消解除、同池签名生命周期。未覆盖实际 LVM 每个内部 ioctl 窗口组合、内核故障/断电、元数据修复、多架构运行或离线根恢复，不能声称自动回滚或全部冻结故障可恢复。生产根点/维护仍关闭。

下一有限里程碑 F2：① 批量核实基础身份与快照事实，GET 只读缓存并保留上次行，取消/来源未知时停用操作，避免逐点重算摘要；② 复用签名计划/任务/幂等，窄根 owner 仅开放创建、核对和已核实的点删除，普通 EXT4、通用保护、Incus/RAID 保持；③ 接 A 版名称选填/创建/列表/历史/返回与手机焦点，真实未知受理只查询原任务；④ 专属 VM 签名写入、重启对账及桌面/手机/明暗浏览器单独记账。恢复、退出、重置、回写仍是后续离线里程碑，各子门禁最多三轮。

### F2a：批量观察与只读状态 API

- 根点列表改为共享一份库存/归属观察及一次实际基础摘要；不逐点再次采样。记录 task/pool/volume 与实际只读快照 UUID/tag/origin/所属投影逐项核对，来源失败、取消、基础变化或单点异常保留原行；unknown consistency 永不提升，显示不回写根点登记。待核实冻结意图先读外部记录即停下，不能用文件系统探测阻塞核对路径，更不会在 GET 内解除或接纳点。
- [专属 VM 五点只读门禁](storage-production-20261130/M4/points/list-batch-native-r1/review.json) 5 项通过，列表约 9.73 秒：4 个 available/filesystem、1 个 unverified/unknown，根点登记字节不变。这是批量事实观察，不是恢复/删除或签名写入通过。
- 新增 GET sandbox/points/，独立只读角色须有明确 ACL；未开放此命名空间任何 POST。显示快照由后端生命周期内的按需 worker 在 host lease 下更新并保存外部显示缓存，GET 仅读脱离共享引用的内存快照并通知观察兴趣。页面未打开时无持续基础哈希；30 秒合并观察，90 秒过期或错误保留行并停用资格。重启先把持久显示标记为未核实，不从缓存授予修改资格。普通 recovery API/Incus/RAID 不改归属。
- 观察器本地 race 覆盖：20 个并发 GET 不等待阻塞的事实取样、不重复启动采样；深拷贝隔离、取消/来源失败/过期保留行、未知一致性不提升、待冻结记录不读库存。新增只读路径首轮 ACL 测试红灯，修复精确 GET 白名单；无授权、POST 及嵌套 plans/apply 仍拒绝。新 Server-Timing 仅记录认证至响应的耗时，不缓存或输出会话信息；测试保持既有 JSON -1001 拒绝契约。
- HTTP 状态门禁 [第 1 轮](storage-production-20261130/M4/points/status-native-r1/review.json) 与[第 2 轮](storage-production-20261130/M4/points/status-native-r2/review.json) 因严格 2 秒整链路预算失败，分别出现 2.197/2.115 秒；五行保留、没有存储 POST。分层诊断同一时窗有 LuCI 2.148 秒、Unix HTTP 93ms，后续同一请求的 Server-Timing 认证+后端为 2–57ms、整链路 0.09–0.84 秒。历史约 2 秒波动的确定根因仍未知，不能写作冷链路性能已根治。证据分别保存，不改认证时限，不用身份缓存绕过检查。
- 保留原 2 秒预算的[第 3 轮](storage-production-20261130/M4/points/status-native-r3/review.json) 16 项/9 次读取通过，最长 1.774 秒；缓存行与同一次 sampledAt 稳定，原控制/五点/根及独立数据文件哈希、权限保持。所有恢复、删除及沙箱主按钮仍关闭。该门禁证明对应候选的状态读取，不证明所有冷启动/负载的延迟上界；持续冷链路性能留在后续部署验收中。
- 配套候选仅部署 points 当前根，最终 m4f-root-points-timing-r3-20261201，backend 6e7a58e9...，Web 44f8f4b23ec3 未变。完整后端与相关 race 分别见 f2a-backend-full-final.log、f2a-domain-race-final.log。一个新增时序测试误把既有 HTTP 200 + JSON 拒绝码当成 HTTP 403，原失败日志保留并按真实契约修正；未改生产拒绝协议。无本轮前端改动，没有重计原型或浏览器数量。

下一项 F2b 先接根点的签名创建/原点核对及独立启动对账，再做真实删除保护和 A 版 UI；复用现有 recovery Service/Manager/maintain 资格及窄 native owner，不另建任务引擎。离线恢复和维护仍不开放。

### F2b：签名创建、原点核对与真实重启对账

- RootService 组合现有 recovery Service、Manager、SystemPoints 根模式与显示观察器；复用 maintain 资格，不另建任务引擎或全局放开 protected。专属 sandbox/points/plans 与 apply 只接受当前根的 create/inspect，计划绑定原沙箱 taskId 和 observed boot；通用端点不接受根计划，根端点不能接普通 EXT4/Incus/其他卷。名称选填、最多 48 字，默认“系统改动恢复点”，与 A 原型一致。原有普通/LightHost 必填名称及 80 字规则保持。原生 guard/ROM/tmpfs 配置在预检和后台能力中核实，未就绪仅停用创建。
- 所属模块独立 Run 先读取外部意图，必要时在同一 host lease 下解除已登记孤立冻结，之后复用 Manager 的观察中断协议；只把其原始签名任务标为 interrupted，不确认成功、不自动 acknowledgement、不重放创建。任务归属同时校验 task/boot、system/root_overlay、源卷与唯一 maintain 目标，活 worker/guard 持锁时不能对账。显示完成后请求新观察而不清空原行。
- [签名第 1 轮](storage-production-20261130/M4/points/signed-native-r1/review.json) 丢弃响应后未找到任务，点数仍 5、哨兵保持。本地复现夹具 Python 默认 ASCII 转义改变 RawMessage 表达，会被既有 HMAC 拒绝；原计划表达校验通过。夹具改为和正式 JS 客户端一样保留返回 JSON 表达，不放宽签名校验。确定未受理后只复用原键；[第 2 轮](storage-production-20261130/M4/points/signed-native-r2/review.json) 19 项/2 个签名任务通过：丢弃响应体后先按键查询，找回任务 755d908b...；显式幂等重放返回原任务，仅新增 98fd14b9... available/filesystem/released，默认名称正确。原未知点的 inspect 成功但仍 unknown/unverified，六点无重复创建；原文件、模式、UUID、boot 与开启任务保持，restore/delete/clone 及通用根接管仍拒绝。签名计划、会话和 token 不写报告。
- [服务重启第 1 轮](storage-production-20261130/M4/points/backend-restart-native-r1/review.json) 在发送信号前拒绝锁路径字符串：生产从 /etc 的控制 bind 打开，实际与基础路径同设备/inode/UID/0600。没有终止进程，原任务正常成功，be46be03... 点保留不重放。观察器改为 canonical inode/权限与独立组/原 PV 描述符证明；没有放宽生产 guard 的原验证。
- [服务重启第 2 轮](storage-production-20261130/M4/points/backend-restart-native-r2/review.json) 13 项通过：固定任务意图后仅 SIGKILL 专属 backend 11336，密封 guard 14111 存活，procd 自动重启。原任务 5ba7b438... 被后台只观察对账为 interrupted，点 842f8e6c... recovered/preparing/unknown；显式确认旧任务后，新签名 inspect 89320b92... 只接纳既有 UUID 为 unverified，创建 apply 仍只有一次。此前七点、原根和两组文件/权限保持。不声称此门禁杀死了 guard、模拟内核故障或断电。
- 自动进入[真实 VM 重启](storage-production-20261130/M4/points/boot-native-r1/review.json)，10 项通过：一次正常 reboot，新 boot **bc9395fd-18f2-4b83-8a4b-f853efda90ea**，实际根仍为同一 LV/EXT4 UUID 6ae799ce...；只更新原根控制 observed boot，原开启任务 SHA 不变。八个点的外部登记字节等价，6 个 available、2 个 unverified/unknown；独立数据自动挂载、哨兵和 640/0:0 保持，原任务 succeeded/已确认中断 failed 历史不改。未格式化、未发 storage apply 或重新创建，公开 A 主按钮及维护仍关闭。
- 当前候选仅在 points 子 VM：m4f-root-points-reconcile-r1-20261201，backend 2d97d0db...，asset 44f8f4b23ec3。新增领域/race、完整 storage/RAID/server/backend/guard/lab/service/NAS 回归通过，最终日志 f2b-domain-race-final、f2b-backend-full-final；外层与父镜像只读证明单列 f2b-outer-parents。测试夹具原失败保留，物理盘、ARM 真运行、生产前端根点流程和外层部署未执行。

下一项 F2c 做根点真实删除：仍由所属模块按已登记只读快照 UUID/tag/origin 与任务证明执行，不能删除根 LV，不把未知结果重发为另一次删除。随后 F2d 接 A 名称表单、列表/历史、焦点返回和真实浏览器/未知受理。离线恢复、退出、重置、回写、解除关联仍是后续里程碑。


### F2c：精确根点删除与中断续查

- 复用 RootService/Manager 的签名计划与任务，仅在根 owner 开放 delete；删除前独立核实原根实际启动、PV 固定、只读 snapshot UUID/tag/origin/尺寸、根点投影及挂载/消费者。窄 RootRecoverySession 只增加 DeletePoint，仍不提供根卷删除、格式化、扩容或合并。独立密封 guard 复核外部删除意图与 running 原任务，固定 ROM/tmpfs lvremove 的 UUID+VG 选择器，沿用根/tpool 解除监督；不退回根文件系统上的 LVM 执行。
- 创建 TaskKey、Root/Base、pool/volume 和已知 snapshot UUID 均保持不变；独立 deletion.taskId/state 登记 pending/unknown/done/retained。后端丢失只解除并将原任务记为 interrupted，不能推断删除成功或重放命令。显式 inspect 在新鲜且归属核实的库存中才可确认快照缺失为 deleted；不可把来源失败当作缺失。保留点原有一致性证明，未知一致性也不升级。基础内容变化不阻止精确删除旧点，但不放宽恢复资格。
- [正常签名删除首轮](storage-production-20261130/M4/points/delete-native-r1/review.json) **18 项/2 个任务通过**：另建 a91d956b...，取消确认未受理，最终确认前登记不变；仅增加并移除本轮自有基础测试文件，实际基础摘要变化后仍可按精确点身份删除。丢弃删除响应体后通过原键找回、完成后同键返回原任务，报告中已固定的 snapshot UUID 实际消失；八个旧点保持，原 root/EXT4 UUID、开启任务、根与独立数据文件/640/0:0 均保持。基础测试文件已移除。
- [删除中后端退出首轮](storage-production-20261130/M4/points/delete-backend-loss-native-r1/review.json) 成功注入：仅终止已核实 backend 18332，guard 22213 保持独立组并存活，FD3 canonical inode/0600/root 与 FD4 /dev/nvme0n1 已核实。新建专用点 9b311fc5... 的删除任务 df37c864... 被后台记为 interrupted，deletion unknown、freeze recovered、原 filesystem 一致性与创建绑定保持。随后测试夹具的显式确认请求遇后台观察租约 STORAGE_BUSY，首轮门禁记失败，未再次发送删除。
- [第 2 轮续查](storage-production-20261130/M4/points/delete-backend-loss-native-r2/review.json) **14 项通过、创建/删除请求均为零**：只沿用同一原任务/点/启动及原失败证据，显式确认中断，再用新签名 inspect 核实原 snapshot 确已消失，登记 deleted/done。中断任务保留 failed 历史，不冒称成功。夹具补已知 STORAGE_BUSY 时的有界等待，仅用于预检/同一任务确认，实际存储 apply 从不自动重发。旧失败保留；本子门禁只用 2 轮。
- 候选仅部署专属 points 子 VM：m4f-root-point-delete-r1-20261201，backend ded910f5...，Web asset 44f8f4b23ec3 保持。领域/race 与完整 storage/RAID/server/backend/guard/lab/service/旧 NAS 回归通过，日志 f2c-domain-race-final、f2c-backend-full-final。当前共十条点历史，八个旧点未删（6 available、2 unknown/unverified），两个本轮专用点均已删除但保留登记；实际根 boot 仍 bc9395fd...。未执行本轮 guest reboot、根恢复、退出、重置、回写、物理盘、ARM 真运行或外层部署。

下一项 F2d：严格复用确认过的 A 版名称选填/默认名、创建、五行与显示更多、删除独立确认及历史记录，首页弹窗/高级侧栏共用生产组件；后台刷新保留表单/焦点/行，未知受理只查询原键。前端类型/生产构建、桌面手机/明暗及真实 VM 写入单独验收，各门禁最多三轮。恢复按钮与更多维护保持关闭，直到后续离线里程碑分别通过。


### F2d：A 版根点生产页面与实际结果闭环

- 首页居中弹窗与高级管理侧栏共用 StorageSandboxFlow/StorageSandboxPoints，按已确认 A 接名称选填/48 字/默认“系统改动恢复点”、创建表单、五行/显示更多、删除独立确认和已删除历史；普通 EXT4 继续走原边界，Incus/RAID 不改。根点实际资格来自 sandbox/points/ 的所属模块状态与逐动作能力，当前根观察不能授予写权限。根恢复、退出、重置、回写仍禁用，未通过离线验收。
- 独立前端 client 验证原 root task/boot/source/resource、单 maintain target、动作及具体点，不改写返回的完整签名计划/Unicode 表达。先持久保存原键与绑定再发一次 apply；未知响应只通过现有 StoragePendingSubmission 查询原任务，刷新/重开保留同一回执，异源任务不能接纳。中断回执保留至显式核对原任务；任务成功仍须在新鲜列表中核对同一真实点，才结束处理中状态。
- 后台更新保留名称、原选择和列表 key/DOM，失败保留行并停用操作；返回会中止尚未提交的预检并拒绝迟到结果，不能取消已受理写入。根点记录按稳定 ID 找回返回焦点并恢复列表滚动。已知一致性未核实点只读展示；原点 inspect API 已有，但新增人工核对交互未纳入此 A 页面子范围。
- [浏览器第 1 轮](storage-production-20261130/M4/points/browser-a-r1/review.json)：桌面亮色删除确认返回时焦点落到容器，旧按钮因视图切换失效；未发送存储 POST，未创建或删除点。修正稳定 ID 重新定位/滚动恢复后，[第 2 轮](storage-production-20261130/M4/points/browser-a-r2/review.json) **13 组检查、25 图通过**：首页/高级页 × 桌面/手机 × 明/暗，名称/返回/删除取消/历史/真实滚轮/标题遮挡/横向溢出、表单焦点及列表 DOM 的安静刷新均通过；前八组没有任何存储 POST，原点登记不变。
- 同一浏览器门禁内，仅在专属 points COW 手机亮色真实创建一次新点 7163d45f...，丢弃实际 apply 响应并暂时阻断浏览器原任务查询，然后刷新页面，从持久原键找到任务 aec4e2cf...；仅在新鲜列表与完成任务相符后提示已创建。最终 UI 只删除这个新点，另一次 apply；原十条记录完整保持，新点的原 snapshot UUID 已在实际库存消失，登记 deleted/done，原开启任务/根哨兵及独立数据文件 SHA/640/0:0 保持。没有模拟后端成功数据，没有重发创建，也没有删除八个旧证据点。
- 当前专属 VM 候选 m4f-root-points-a-ui-r2-20261201，backend 575fd0f7...、asset 22539a94649b，配套部署/读回通过；没有外层部署或 guest reboot。144 项前端测试、类型检查及 SSD 独立目录中的生产构建通过（f2d-web-local-r2）；后端相关 race 及完整 storage/RAID/server/backend/guard/lab/service/NAS 分别通过（f2d-backend-domain-race、f2d-backend-full-final）。5180 /health 核对属于本工作区，只用作已确认原型参考，不混算生产通过项。

下一有限里程碑 F3：先核实不可变预根入口与版本化恢复能力，保持现有 v8 实际根创建/删除兼容；再在新专属副本实现并验证“保存意图 → 实际重启 → 原根未挂载时精确恢复内容（原生 merge 调查后不直接采用） → 文件/UUID/独立控制与数据核对 → 原任务对账”。正常恢复、受理未知/失败/中断与基础变化拒绝分别设门禁，每项最多三轮。不原地覆盖已通过镜像或 ROM，不提前打开根恢复按钮。退出/重置/回写/解除关联随后分别实现，完整 A 的 M1 缺口及 M5 总验收仍保留。


### F3a：未挂载根的基础身份前提（限定只读）

- 将同一固定路径/限额的实际基础内容采样提取给运行态和预根 owner 复用，普通现有 SampleBase 的准入保持；Prepare 原有“实际无挂载、仅允许该沙箱自身占用声明”抽成同一私有检查，不能把保留关联当成已卸载，更不自动解除其他消费者。
- 新的 SampleBaseBeforeMount 在采样前后都须持有主机租约、审计 `/` 为不可变 SquashFS/匹配固件、对应 active 原归属、已发生新的实际 boot、外部登记/源/文件系统/基础 UUID 新鲜且精确、根无挂载/外部引用；没有 restore/merge 调用。诊断 guard 入口无路径或设备参数，不接 HTTP 写路由。
- 本地首轮因函数与旧测试夹具同名而编译失败（f3a-domain-race-r1），改名后第二轮领域/race通过（f3a-domain-race-r2）；完整 storage/RAID/server/backend/guard/lab/service/NAS 通过 f3a-backend-full-final。前端没有本轮修改，144 项不重复计数。
- [专属 VM 只读首轮](storage-production-20261130/M4/points/boot-base-readonly-native-r1/review.json) **7 项通过**：新二进制仅放私有 tmpfs，运行 OverlayFS 明确以 SANDBOX_FIRMWARE_NOT_IMMUTABLE 拒绝预根采样，原运行态实际摘要仍为 ec1c059d...。十一条历史、RootStore/原任务、原根与独立数据文件/模式/启动身份保持；业务写入为零。本结果 **不证明实际预根正向采样或根恢复**；当前安装仍为 F2d，未替换 ROM、生产 guard 或后端。
- 下一门禁前只读资源预检显示外层 `/` 普通可用空间为 0，证据 f3a-resource-readonly。停止在外层根新增镜像与写门禁，不清理任何旧镜像/证据。开发容器 SSD 尚有足够余量，本地容器 sudo 可访问 KVM API 12；将只读复制已关闭的通过父链，在 SSD 另建专属副本，原当前 points VM 不切换、不覆盖。

后续 F3b 先验证两个独立前提：原生 thin snapshot 合并对同源其它恢复点的真实影响，及不可变预根正向采样。保持 A 版“仅消耗所选点、其它点保留”语义，不在尚未验证的合并行为上开放根恢复。随后再接外部恢复意图、重启执行/核实和失败边界；每项仍最多三轮。


### F3b：独立 SSD 副本与原生合并调查（限定通过）

- 新专属 SSD VM 的来源为只读复制且已关闭的通过父链，新 COW/独立 256 MiB 测试盘与当前 points VM 分离。启动 R1 为已启动后夹具权限检查失败，R2 仅核实既有进程通过；不覆盖原镜像、不清理旧证据。准备/启动详情见 [points 记录](storage-production-20261130/M4/points/README.md)。
- 原生调查三轮依次暴露不支持的 lvcreate 参数、BusyBox 字段处理夹具错误并修正；[R3 八项通过](storage-production-20261130/M4/points/merge-behavior-native-r3/review.json)。所选点合并后原 LV/FS UUID 与内容符合该点，但兄弟点失去 origin 关系，第二次 merge --test 拒绝。因此 **调查已完成，原生 merge 方案不符合 A，不是生产根恢复通过**。测试只作用于独立盘新建的小卷，实际根与原点未合并。
- 后续任务树：① 先补恢复中断/清理部分失败的内存原型，人工确认新增语义，正常 A 不变；② 保留其它点关系的离线内容恢复执行器及版本化不可变入口；③ 实际预根正向采样、正常恢复和真实重启/任务对账；④ 未知受理、基础变化拒绝、中断保留与明确续查；⑤ 退出/重置/回写/解除关联分别门禁；⑥ 完整 A 余项及 M5。每个门禁仍最多三轮，原型/后端/VM/部署分别记账。
- 当前生产仍仅 F2d，F3a 为临时只读诊断；根恢复及维护写入全部关闭。新失败语义原型确认前不实现对应生产流程。


F3 新增异常边界原型已具体完成，**尚待人工确认**：独立分支 poc/storage-root-restore-failure-20261201、4dbde2b0；异常 R3 456/40、A 回归 R1 244/28、首页实际入口 R2 20/4，合计 720 项/72 图，仅设计。完整记录与评审链接见 [提案指针](storage-root-restore-proposal-20261201.md)。类型/SSD 生产构建与设计标记隔离通过，生产恢复/维护没有因此开放。当前 5180 owner 为独立原型工作树，应以 /health 核对。按用户“新增需求先原型人工确认”的要求，等待中断与清理部分失败语义确认；不要求改变已确认 A 或放宽其它点保留。


2026-12-01 用户已确认 F3 两条新增交互并要求继续实施，4dbde2b0 原型合入作为语义依据。有限下一门禁 F3c：① 在同一原卷离线复制差异内容、保留全部点的 origin/LV/FS UUID；写前比较量/池余量，写前持久标记、同步及全量读回；② 本地故障/race；③ 新 SSD 专属 VM 独立小盘正常恢复与注入中断，最多三轮。这里只验证窄内容执行器，尚不开放 HTTP 根恢复；后续再接版本化不可变预根入口、外部意图、真实重启/实际根核实与原任务对账，最后单独清理及生产 A UI。退出/重置/回写/解除关联及完整 A 余项仍依次推进。


### F3c：保留点关联的离线内容原语（限定通过）

私有内容复制/物理余量准入、durable writing 前置、同步及全量读回已实现；短写、I/O、同步、来源/原内容变化、取消、容量/元数据未知与阶段存盘失败均不产生 verified。领域/race 与完整旧业务回归通过；夹具容量类型错误及两次测试命令包路径错误分别留证，没有隐去失败轮。

[专属新小盘 R1](storage-production-20261130/M4/points/content-copy-native-r1/review.json) 9 项通过：连续 A/B 两次复制保留所有点和原卷 UUID/thin_id/origin、原 FS UUID/文件/权限/硬链接；注入一次写入错误后 writing 保留，部分卷未挂载/重放。生产根 owner/HTTP 没有接入，本结果不证明根恢复或断电。全部旧实际根控制/任务/哨兵保持。下一门禁 F3d：版本化不可变预根入口、外部意图及 boot gating，实际预根正向与失败落基础系统必须分别证明；随后才允许真实恢复/任务重启对账与生产 A UI。


### F3d：版本化启动保护与外部恢复意图（本地门禁）

已接严格外部 RestoreStore，绑定原根/点 UUID/基础摘要/任务/启动；CAS 与单向阶段禁止重绑、跳过读回或重放 interrupted。Prepare 在任何挂载前读意图，缺原关联也不能退回 legacy；只有同一 boot 的完整 copied 及原 awaiting-reboot 任务严格匹配才具备后续挂载前提，当前 requested 执行器仍关闭。version=2 是新离线固件保护协议；默认 v1 继续支持已验证旧业务，生产根恢复 API 未开放。

库存新增仅保护的恢复占用，原关联丢失仍保留卷引用；未知意图令应用来源未知。旧 enable/resume 的预检、应用、worker 阶段和后台对账读同一意图；GET 不改任务，不把恢复中断呈现为“继续开启”。根点创建/删除及独立 guard 同样拒绝未结束恢复。

意图领域/race 第 3 轮通过：前两轮分别是新测试使用 group-writable 缓存父路径、旧 inventory fixture 未声明新增文件的 ENOENT，修正测试夹具并保留生产目录信任/未知失败策略。旧开启防绕过专项首轮通过；完整回归另见 f3d-backend-full-r1。Python stage 四项同时验证 v1/v2、前置拒绝与原 legacy 防重放。**这些仍为本地保护检查，未声称实际不可变预根正向、冷启动或根恢复通过。** 下一项接同一原卷内容原语的窄离线 owner 与已受理任务/点/基础双重核对，再构建新固件和专属新 VM；每项最多三轮。


F3e 最新本地状态：窄 OfflineRootRecoverySession 仅暴露 CopyPoint，不提供格式化/扩容/卷删除/合并；自身再核对 `/` 只读 SquashFS 与新 boot、canonical RootStore、未挂载及唯一 owner、两个固定块句柄，原子 writing 后才复制。不可变 Prepare 复核原 waiting task 的点 UUID/基础与外部点记录，复制前后采样基础，失败只从实际已提交状态转 rejected/interrupted，不从未存盘的局部变量猜测。公共 restore plans/apply 仍拒绝；后端启动对账、清理及生产 UI 待后续。

离线 owner 领域/race R2 与完整后端 R1 通过；首轮新测试误按数组位置修改了其它资源，改为按原 LV/FS ID 精确定位，生产准入未放宽。amd64/arm64/armv7 guard 构建通过（ARM 仅编译）；[新固件离线包](storage-production-20261130/M4/points/firmware-v2-r1/review.json) 核对七个依赖字节、version=2、console 字符节点 5:1、GPT/引导/基础与 ROM 外字节不变。新源 base-original.raw 经只读 EXT4 核实无 RootStore，未覆盖旧 VM/ROM。

新 VM 冷启动 R1 在实际 NVMe 序列号核对处停止，磁盘仍空白，无沙箱关联；设备实际完整值 QS-M4-RESTORE-V2-ROO 与配置长串不同。夹具改为绑定已核实完整实际值，不接受前缀、不伪造后端身份；R2 继续只读门禁，记录独立目录。此时尚未接生产 restore HTTP 或完成实际根恢复，不把新固件包构建或基础系统冷启动计为恢复通过。


### F3e 原生限定结果（2026-12-01）

新 v2 VM 的独立固件包/依赖/ROM 外字节、基础冷启动 R2（11 项）、真实根开启 R1（15 项）通过，具体来源/序列号、镜像不覆盖原则见 points README。两个真实根点与独立数据准备 R2 通过；首次 STORAGE_BUSY 明确拒绝后只读查原键，再进入下一轮，未重放已受理工作。

[真实根恢复 R2](storage-production-20261130/M4/points/restore-v2-native-outcome-r2/review.json) **16 项通过**：未挂载根上的真实基础前后采样、同一原 LV 内容恢复、同步/4 GiB 全量读回、实际重启进入 version-a，原 LV/FS UUID、所有兄弟 origin 关联与独立数据/开启历史保持。R1 是 native 夹具严格窄 JSON 解码拒绝，已核实无任务/意图/重启再修复。原恢复任务还在 awaiting-reboot、意图 copied，A/B 均未删；不能记作生产 API 或任务/清理闭环。

下一有限 F3f：① 实际原任务重启对账，复用 Manager.ReconcileReboot，不以可连接代替实际根；② 正常只清理所选已用点并保留历史与兄弟点；③ 清理部分失败保持实际根成功事实，只有明确新清理任务可继续，不能重放恢复/重启；④ 真实 VM 故障/后端重启与幂等，随后 F3g 签名生产 API 和 A 浏览器。各子门禁最多三轮。退出/重置/回写/解除关联及完整 A 余项仍未支持或验收。


### F3f：原任务实际根对账与独立清理（限定通过）

- 复用 Manager.ReconcileReboot，核实实际新 boot、原 LV/FS/固件/基础摘要后，持久记 boot-verified，再清理所选点。外部恢复意图与原开启历史不回退；中断只记录原任务，不能借旧开启入口启动部分卷。所有其他沙箱修改在恢复/清理结束及原任务终结前继续暂停。
- 根 SystemPoints 增 restoration 与独立 deletion.restoreTaskId；所选点清理前在内部保留原 UUID 归属，产品投影为 used，避免旧不可变固件把仍保留的只读点误判为未知重复 UUID。只有新鲜、完整、所属模块核实的实际缺失才记 used/done；兄弟点及原创建绑定保留。
- 新 recovery-cleanup 签名动作只接受当前实际原根、cleanup-pending、已失败且精确绑定的原恢复任务。确认词为“确认清理”，沿用原删除 session/密封 guard，独立窄协议复核 task/point/snapshot/base/冻结归属；只执行所选 UUID 删除，不复制、不格式化、不重启。未知受理仅按原键查询；已有删除意图的后台对账只观察，不能自动重试。新任务终结后后台才解除修改暂停。
- 领域/race 最终通过（f3f-cleanup-domain-final），完整 storage/RAID/server/backend/guard/lab/service/NAS 通过（f3f-backend-full-final）。新增断言曾误以为 used 历史不应被窄投影保留，R2 红灯留证；实际库存会跳过 used 的快照保护，修正测试而未放宽生产检查。窄 guard 和现有删除动作保持独立模式。
- [真实清理能力缺失故障 R2](storage-production-20261130/M4/points/restore-cleanup-unavailable-native-r2/review.json) 通过：同一已恢复根上的原 native 任务记录 failed，同时 response 保留实际根 verified；intent cleanup-pending，A/B 实际快照、文件/权限/UUID/原开启历史保留。连续三次对账没有提交恢复、清理或重启。R1 因新状态服务漏传必需 Ownership 路径而拒绝，未改任务/点；只读诊断证明实际 Observe 成功，补齐传参后再验。
- [独立清理续查 R2](storage-production-20261130/M4/points/restore-cleanup-live-r2/review.json) **10 项通过，本轮 apply 为零**。R1 已真实受理并成功执行唯一清理任务 a961c85d...，丢弃响应后按原键找回；验收脚本误把既有动态命令步骤计为多余步骤而报失败，原失败保留，未重发清理。R2 仅查询同一成功任务：A 对应精确 snapshot UUID 消失，A 历史 used/deletion done/restoration done 保留，B 登记、thin ID/origin、原根/FS UUID、文件/640 权限、独立数据、原失败恢复和开启任务字节均保持；同一 boot，无恢复/重启。
- [后端重启首轮](storage-production-20261130/M4/points/restore-cleanup-backend-restart-r1/review.json) 通过：仅重启专属 VM backend，PID 22348→24435；外部 intent/points/清理任务字节保持，重复 10 项实际结果只读核对通过，恢复/清理 apply 和 guest reboot 均零。
- 候选仅部署新 v2 专属 VM：m4f-root-restore-cleanup-r1-20261201，backend 4142d183...，Web 22539a94649b 保持；部署可信检查/读回通过，ROM、FWID、旧 VM/镜像与外层不改。没有新增前端代码或本轮浏览器通过数。本结果证明已受理 native 恢复任务的部分失败与独立清理闭环；正常生产 restore plans/apply、自动清理正向、实际恢复中断落基础系统、生产 A 浏览器尚待 F3g，不计作整版恢复交付。

下一有限 F3g：① 连接当前原根/可用精确点/基础一致/不可变 v2 能力的正常 restore 签名计划与一次受理，持久意图后沿用既有 reboot step；② 正常真实重启/自动清理原任务完成与兄弟点保留；③ A 首页/高级共用恢复确认、原任务续查、中断和单独清理；④ 未知受理、后台重启、基础变化拒绝与实际恢复中断各自门禁。各门禁最多三轮。随后维护各动作、完整 A 余项及 M5 分别推进，物理盘/ARM 真运行/外层部署仍未执行。


#### F3g-1 正常生产恢复 API（限定通过）

RootService 在专属命名空间接 recovery-restore，沿用既有 root 来源/点列表与基础摘要观察；仅 filesystem 一致、available、无 restoration/未知删除、精确 snapshot UUID/原根/当前 boot、实际 v2 固件及 runtime copy/cleanup guard 就绪可预检。普通恢复 Service 和普通 EXT4/Incus 不获得根资格。最终确认后，worker 重编译完整签名绑定，在外部存 requested，再沿用 Manager reboot step；未知受理不能重发，重启连接不代表完成。新 HTTP 入口当前尚未对应前端恢复按钮。

领域/race 首轮及完整后端首轮通过（f3g-restore-domain-r1、f3g-backend-full-r1）；专属 VM 部署 m4g-root-restore-api-r1-20261201，backend 20b332e7...，Web 22539a94649b 与 ROM 保持。[受理门禁 R1](storage-production-20261130/M4/points/root-restore-http-r1/review.json) 9 项：在该候选上新建仅本轮点 C 96b8c379...，预检/取消不写，已知基础内容变化拒绝；精确移除本轮自有基础探针后，实际只受理一次恢复，丢弃响应体。

[实际完成门禁 R1](storage-production-20261130/M4/points/root-restore-http-outcome-r1/review.json) **13 项通过**：原键 ca98c612... 关联原任务，实际新 boot **3d5160d8-891b-4d56-b3b0-7dcc24f8320e**；同一根 LV/EXT4 UUID，version-d 恢复为 C 中的 version-a，完整4 GiB读回与同一 write boot、自动清理所选 C 后原任务 succeeded/intent done。C 的 used 历史保留，旧 A 历史及 B 的 available/UUID/thin ID/origin 保持；原开启、此前失败恢复/成功清理任务、独立数据、ROM摘要保持。最后明确测试已知完成请求同键幂等返回同一成功任务，无第二次重启或点变更；不用于未知受理重试。签名请求仅私有0600临时文件，不入证据。

F3g-2 接生产 A 共用页面的恢复确认、跨重启原任务查询、恢复中断与独立清理；对应实际浏览器、真实中断、服务重启分别验收，不重复计算此前原型或API通过项。维护及整版余项仍未完成，物理盘/ARM真运行/外层部署未执行。


#### F3g-2 A 版恢复页面与真实手机闭环（正常路径限定通过）

首页弹窗与高级侧栏继续共用 StorageSandboxPoints/Flow，接已确认的“恢复沙箱”目标/时间、重启及配置回退提示、独立数据范围、返回与确认。恢复和单独清理计划的原根/原 boot/具体点/snapshot UUID/基础摘要/原恢复任务完整绑定；在 apply 前持久保存同一原键和证明。未知受理只查询，恢复/清理期间不显示撤销未接收入口。跨重启保留原 binding，不因当前 boot 更新而改写原请求。

只读 sandbox 状态新增 external intent 的原恢复/原卷投影，恢复中断即使已经落基础系统也不会丢失原关联，不提供继续开启；清理资格复用同一个 compileCleanup，只在实际根、原失败任务、所选点及 runtime 校验都通过时显式给出空 cleanup 拒绝项，旧后端缺字段保持禁用。RootPointMonitor 保留原行，原任务结束与清理结果核实后请求新观察。管理程序最终写入口仍重新验证任务及实际资源，不从显示缓存授予权限。

- 后端领域/race 与完整 storage/RAID/server/backend/guard/lab/service/NAS 通过 f3g-ui-runtime-domain-final / f3g-ui-backend-full-final；恢复与清理资格复用既有 ROM/tmpfs LVM runtime 预检，不能仅因协议命令存在就开放。
- 前端最终 **150 项**通过，类型与 SSD 独立目录 es2015 生产包通过。首次旧组件夹具未补新的 binding helper/HTMLButtonElement 而失败，f3g-web-tests-r1 留证，修正夹具后新增实际行为检查通过。对真实 Go BaseIdentity 复核发现 bytes 为十进制字符串，早期客户端/夹具错误使用数值；已按真实生产证据增加合同测试，原始签名 JSON 不改写，数值/非规范/超限均拒绝。
- [实际浏览器对照 R2](storage-production-20261130/M4/points/root-restore-ui-review-r2/review.json) **10 组/16 图通过**：两入口×桌面/手机×明暗，实际 B 目标、取消不写、稳定焦点/DOM/滚动、已用历史与关闭返回。R1 确认返回落在删除菜单，因原列表被卸载后只查找删除按钮；现按恢复/清理入口恢复焦点。两轮存储 POST 均零。旧点 B 在此仅用于取消对照，不能据此记作其旧运行时内容可恢复。
- [手机真实门禁 R1](storage-production-20261130/M4/points/root-restore-ui-live-r1/review.json) **5 组/3 图通过**：仅本轮创建 D fecbb74f...，实际手机恢复到 D，故意丢弃真实响应/暂阻查询，保留原键、完整证明且没有继续开启/撤销入口；真实重启后重新认证并重开页面，从原键找到 70a90a11...，仅在实际 used 历史观察后清回执。浏览器 restore apply **1 次**，没有幂等重放；原任务 succeeded/实际根 verified/cleanup done。原 A/C 历史和 B 的 UUID/origin、原 LV/EXT4 UUID、文件/640、独立数据及原任务历史保持。
- 当前仅 v2 专属 VM：boot **f932dad9-2afb-47d2-97db-28c032ff7bde**，候选 m4g-root-restore-a-ui-r3-20261201，backend **815910a6...**，Web **dacc6d7a8243**（index7e6c0c14...），ROM/FWID6e3...不变。部署/读回均通过；/health 仍指向已确认原型的独立 SSD 工作树，不混算设计为生产。

下一步先核实旧测试点中管理程序/启动能力的兼容资格（旧 B 创建于恢复对账尚未接入的候选，当前仅保留/只读，不对它执行恢复）；再用新专用点验证真实清理失败后的 A 页面和一次单独清理，实际恢复写入中断另用独立资源验收。中断/单独清理的本地代码与原型不冒充新生产浏览器通过。原型、后端、VM、部署继续分账，各未通过门禁最多三轮。维护与整版余项尚未完成。


#### F3g-3 管理运行时资格与部署权限（资格子门禁通过）

只读核实旧 B 的 upper 没有当前 backend/guard 覆盖（legacy-runtime-readonly-r2）；R1 在取得主机租约前 STORAGE_BUSY，未进入读取。历史点不能由当前安装版本借出恢复能力。新点创建前后核实实际运行 self、安装 backend、guard、启动脚本、Web 字节和可信权限，并要求实际开机启动链接；只在两次一致且完成原生 filesystem 点创建时保存独立 runtime 证明。它不替代文件系统一致性。证明不可移除、重绑或补给历史点，旧 B/未取证明的新 E 保留 UUID/内部归属，列表显示资格未核实，仅核对或删除，restore 预检拒绝。普通 EXT4/Incus 不能获得根资格。

本地资格领域/race、完整旧业务回归、前端测试、类型与 SSD 生产包通过（f3g-runtime-*）。原 VM 中“新 E 创建成功却未取证明”的真实失败定位到 ZIP 的 0775/0664：runtime 信任检查保持拒绝。部署现在只规范化新私有 Web 树为目录0755/文件0644，拒绝特殊资产；共享父目录存在 symlink、非当前所有者或组/其他写入权限时，在替换/停服务前拒绝，不擅自改共享目录。旧 installer 对新增回归失败、新 installer 完整成功/回退/仅Web/guard配对回归通过，见 runtime-permissions-r2。

专属 v2 VM 的 `/www/luci-static` 核实 root 所有、非链接后仅改0755；仅Web部署 m4g-runtime-web-permissions-r2-20261201，backend e7e00f22...、index9ac9f766...字节不变，点登记/外部意图/开启任务/文件/独立数据SHA和实际boot保持。ROM、旧VM、父镜像及外层未改。

清理异常门禁分账：准备R1未取得新E证明，零restore/reboot；准备R2新E2取得证明并只受理一次恢复，实际新boot789347b9...、原根核实/自动清理成功，但只读占用夹具未成立，不能计清理异常通过（cleanup-readonly-fault-outcome-r1）。只读设备夹具R1/R2分别暴露activation skip与/tmp nodev；R3用精确snapshot UUID/kernel DM UUID和专属/dev节点，ro,noload挂载、解除及恢复inactive通过，原登记/意图不变，零恢复/清理/重启（cleanup-device-readonly-r3）。第三轮使用另一个新点E3，原E2只读核对完成后不重放；实际故障结果及浏览器仍待单列验收。该轮失败达到三轮则停止该门禁询问，不自行扩轮。


#### F3g-4 清理部分失败的真实 A 闭环（限定通过）

第三轮准备只对新E3 d960ea410d6ee0c291d149a5b5cc0430提交一次恢复；[真实异常结果](storage-production-20261130/M4/points/cleanup-readonly-fault-outcome-r2/review.json) **11项通过**。新boot352f4ed3-d962-4c88-82dc-b13812590891，实际原LV/EXT4根已核实、4GiB全量读回，原任务9b9b9a5c...failed、response.restoreState verified，外部intent cleanup-pending。精确所选只读快照占用阻止自动清理，原E3/所有兄弟origin、7条点历史、原开启任务、文件/640与独立数据保持；连续GET不重放。ROM/外层/旧VM未改。

生产浏览器分两道门禁：占用中R1误等待普通used历史文案，而该点正确显示更精确“系统已恢复，所选恢复点清理未完成”；失败截图保留。另发现原始RECOVERY_SNAPSHOT_BUSY只显示技术码，补中文占用原因与核对动作。前端152项、类型、SSD独立es2015生产包通过；仅Web部署m4g-cleanup-a-ui-r2-20261201（asset7d7ef26f9617/indexbc8365f9...），backend e7e00f22...和ROM不变。

- [占用中R2](storage-production-20261130/M4/points/cleanup-ui-blocked-review-r2/review.json) **10组/16图**：两入口×桌面/手机×明暗，精确所选点和失败原任务、占用原因、禁用清理与其他修改、原任务查询、稳定行/焦点/滚动/返回；零存储POST。
- [精确解除只读消费者](storage-production-20261130/M4/points/cleanup-owned-consumer-release-r1/review.json) 核对boot/task/point、完整只读挂载和kernel DM UUID后，仅解除测试view/node，点登记/意图/原失败任务及文件SHA保持，零apply/reboot。
- [可清理R1](storage-production-20261130/M4/points/cleanup-ui-ready-review-r1/review.json) **10组/16图**：同样8种组合，独立清理目标/范围/确认、取消不写、返回焦点/滚动和后台刷新保持；原失败恢复只允许查询，其他沙箱修改继续暂停；零存储POST。
- [手机暗色真实清理R1](storage-production-20261130/M4/points/cleanup-ui-live-r1/review.json) **5组/3图**：真实cleanup apply仅1次，主动丢弃响应后保留父恢复任务/snapshot/base/原键，重开页面只查原键找到619924c7...succeeded；没有重发、恢复或重启。仅E3对应snapshot物理消失，其used/deletion/restoration历史及runtime证明保留；B/E、旧A/C/D/E2、全部剩余thin ID/origin/UUID、原失败恢复和开启任务、文件与独立数据/ROM保持。同一boot，外部intent done后才解除修改暂停。
- [夹具移除及后端重启R2](storage-production-20261130/M4/points/cleanup-fixture-release-and-backend-restart-r2/review.json) **5项通过**：精确自有init/link/config/ready已移除，后端PID变化但原失败恢复、成功清理、外部intent/点历史/文件SHA和实际boot保持；业务apply/reboot零。R1仅因start-only脚本没有K09链接而在任何移除/重启前停止，修正夹具准入且保留失败，不删除未知链接。

本门禁证明已获用户确认的“系统已恢复、只重试清理”语义与生产A一致，不证明真实根写入中断或维护。下一有限F3h：① 新独立VM/新测试固件，仅用测试启动夹具观察durable writing并中断真实生产复制进程，保留当前通过VM及ROM；② 实际落基础系统/原任务failed与interrupted意图、原LV/点保留且不挂载/不重放；③ 两入口/两尺寸/明暗下仅查原任务、旧开启/通用写入口拒绝、后台重启持续保护；④ 单独记账后再进入退出、解除关联、重置、回写各门禁，完整A余项和M5后续。各未通过门禁仍最多三轮，不引入生产故障开关，不自动fsck写修复，不在通过VM制造部分根。


#### F3h 进行中：独立中断环境与夹具反馈

只修改新测试固件中的mount_root包装，不给生产guard/API增加故障参数；仍执行原生产guard526a9dfd...及版本化外部意图。R1离线字节检查通过但审查拒绝：仅物理扇区不足以排除页缓存已含全部差异，未启动该包。R2增加“已完成写入 + 全部MemTotal + 8MiB仍小于planned difference”的保护，在私有/dev/shm夹具最初遇noexec，转至专属SSD临时目录后壳/信号检查通过；该检查不冒充VM结果。

R2新VM（独立SSD镜像，DMI QS-M4-INTERRUPT-20261201，完整实际NVMe序列号QS-M4-INTERRUPT-ROOT，24472/24480）通过离线8项、冷启动11项、新建pool/两个raw卷及真实根开启15项。候选e7e00f22.../Web7d7ef26f9617在开启前安装于基础系统，以便落回基础系统后仍可管理。两个新filesystem点有创建时runtime证明，专属1152MiB随机/零数据差异超过512MiB VM内存，独立文件另卷保存；未使用任何旧通过点或外层磁盘。

原请求0be673d0...仅apply1次。结果观察R1等连接超时，R2发现没有中断证明；只读核实实际是正常恢复完成（root-interrupt-http-outcome-r2/normal-result-readonly.json）：新boot948b5550...、原LV Cuftzp.../FS76c47f84...保持，A07caa213...消耗并保留used历史，B54d3b1aa...、独立数据/原开启任务/ROM保留，bulk完整符合A。**不计作中断通过**。诊断捕获预根BusyBox拒绝小数sleep，使轮询在writing开始前耗尽。normal结果核实后只对该专用R2 VM正常关机一次，镜像与B继续保留且无活动文件所有者（interrupt-r2-closed-preserved）；不覆盖它来重试。

已用同一ROM的壳和sleep做私有路径、真实子进程/信号反馈，先复现旧timer在延迟writing时失败，再验证整数timer、buffered-completion不得终止、错误设备/任务不得终止（interrupt-watcher-timing-r1）。第三轮新固件包完整读回包含当前整数timer和内存上界，FWID1af6d1b1...，同一原生产guard不改；新独立R3 VM PID3172、初始boot7e9fd57d...通过冷启动11项，目前在准备新的专属资源。R3是本门禁最后一轮修正复验；仍失败则停止该门禁询问，不继续造新副本扩轮。实际partial/base-fallback、生产中断浏览器、后端重启与下一维护尚未通过，不与此前正常恢复/清理结果混算。


F3h第三轮最终记录：新pool51959777...、root4b0b987b.../LVqEAfwG.../FS087f828d...，真实开启15项及两个有资格的点/1152MiB差异/独立数据准备10项通过。资源准备尚未结束时，编排曾过早调用开启脚本，因缺最终rootResourceId在任何plan/apply前停止；interrupt3-enable-r1明确记录apply0，未重跑建卷。补上完成态前置与仅核对既有自有anchor后，interrupt3-enable-r2真正只提交1次，原开启任务2be3c2a9...成功。没有把此编排错误隐去或重复格式化。

真正恢复716c333a...仅apply1次，选择新A19573fb7...，新B22a259a0...保留。[实际结果R3](storage-production-20261130/M4/points/root-interrupt-http-outcome-r3/review.json)已通过**9项**：新boot37bc072c-9083-406b-8650-87143d56055e，durable writing前置、实际25728扇区写入；已完成写入+全部482948KiB内存+8MiB仍小于1208680448差异字节，证明不是完成后才终止。原任务failed/restoreState interrupted/cleanup not-started，外部意图interrupted且原绑定/摘要/进度保持；实际为原基础EXT4，部分根从未挂载/旧extroot未重放；A/B登记、runtime证明、LV/快照UUID/origin/thin ID均保持，无删除。

**完整F3h仍未通过，按三轮上限停止修改与重跑。** 末尾文件证据命令因`/mnt/f3h-independent/f3h-independent`在基础系统未挂载而失败；final-readonly-diagnosis已核实挂载缺失、独立LV1ZgVlf...仍存在，原开启任务/基础anchor/ROM摘要保持。没有据此声称独立文件丢失，也尚未证明其内容保持。尚未执行独立卷只读视图核实、余下禁止enable/resume/连续查询断言、中断浏览器或后端重启，更没有挂载/修复/续作部分根。下一步需用户批准一次只读续验：区分独立数据与随根回退的挂载配置，核实独立卷文件/UUID，继续原任务及已确认中断页面；不再提交恢复、不新建点或覆盖镜像。维护及完整A/M5仍待后续。

#### F3h 获批追加一轮只读续验（2026-12-01，完整门禁仍未通过）

用户要求“提交代码。再追加 1 轮只读续验”。只使用现有 R3 专属 VM、原失败任务和保留点，不重发恢复，不改生产实现，不修复挂载配置。此前提交 c50c681c 保留完整第三轮失败记录，本轮新增证据不覆盖它。

- [只读续验](storage-production-20261130/M4/points/root-interrupt-readonly-extra1/verified/review.json) **12 项通过**，与原生 9 项分别计账。独立卷的 EXT4 UUID、哨兵 SHA/640/0:0 保持；仅用 ro,noload 读取该卷与已经激活的只读 A 快照，临时节点/视图已释放，部分根未挂载。原 fstab 中独立卷 UUID/目标/启用配置存在于 A 的根视图，当前基础系统 fstab 中没有；这是挂载配置随根视图变化，不能当成数据丢失，也不计作基础系统自动挂载通过。原任务、点登记、卷登记、fstab、anchor、ROM 字节均保持。enable/resume 预检明确 ROOT_RESTORE_PENDING；连续查询仅核对原键。
- [严格生产浏览器](storage-production-20261130/M4/points/root-interrupt-ui-readonly-extra1/review.json) 在桌面亮色等待恢复点行超时，真实 API 返回 stale/partial、空 sources/points。为定位而运行的[诊断矩阵](storage-production-20261130/M4/points/root-interrupt-ui-readonly-extra1-diagnostic/review.json)完成 **10 组其他检查/16 图**，覆盖首页/高级、1440/390、明暗；保留 **16 个显示缺口**（每例缺点列表与所选点名称），总状态仍 failed，绝非完整浏览器通过。恢复中断/基础系统事实、禁止开启及修改、仅原任务查询、背景容器稳定、滚动标题、焦点返回通过；零存储 POST、无页面异常、控制文件和 boot 不变。诊断模式有缺口会退出非零，默认严格行断言保留。
- [后端重启](storage-production-20261130/M4/points/root-interrupt-backend-restart-extra1-verified/review.json) **8 项通过**，只重启一次 backend：procd serve PID10417→31135，kernel boot 不变。原任务对象与响应、根/点/意图/卷登记、开启历史、fstab/anchor/ROM 摘要保持；部分根在所有挂载路径均不存在；没有复制、清理、guest reboot。前置脚本曾用 pidof 命中共享二进制的 startdhns 而停止（restart0）；核实 procd 命令精确归属后才执行唯一重启，原失败记录保留。

根因：`recovery/rootpoint_monitor.go` 在显示采样前要求 `currentRoot()`；`rootSources`、`rootPointList` 同样要求该条件。`currentRoot` 要求当前 boot 已激活根，恢复中断落基础系统时正确拒绝写权限，却同时阻止原登记的只读显示。无历史显示缓存时页面永久空列表；重新启动后端不能解决。**不得通过放宽 currentRoot、伪造 ObservedBootID、挂载部分根或依赖旧缓存补救。**

下一有限修复建议：从可信外部原根登记、原恢复意图及原任务的严格绑定投影只读点身份/所选名称，明确未知或不可操作；写资格仍使用实际当前根和原 guard。补无缓存基础系统中断、绑定不符、损坏/缺失登记、重复刷新/后端重启的领域及 race 验证，再部署同一专属 VM 候选，仅做同任务生产浏览器复验。既有确认异常语义不变，不增加恢复/重启/部分根挂载。本轮只读授权已完成，**尚未实施或部署此修复，等待下一修复轮授权**。F4 维护、完整 A 余项和 M5 继续未完成；原型、旧领域/构建通过数均未重复计入本轮。

#### F3h 追加一轮显示修复与验收（用户确认后，限定通过）

用户“同意，继续”授权严格绑定的只读显示、领域/race/前端检查、仅专属 VM 部署与同一原任务的八场景复验。部署前快速 API 断言再次复现原 A/B 空列表，保留 before-api-red.json。复用原 SystemPoints.load、restorePointRecord、MatchesRestoreBinding、projectRootPoints；monitor 在主机 lease 下按可信外部登记投影 interrupted 的原点，不采样基础、不访问/挂载部分根，不改 ObservedBootID。原源及所有修改动作禁用，原 available 点只显示 unknown/未核实，fresh 仅表示原登记读取完成，不授予实际恢复资格。普通 active-root 来源/点与所有写入口的 currentRoot/guard 未放宽。

- 本地新增 13 个无缓存/绑定/任务/登记故障子用例，两个新 manager/monitor 模拟重建及重复刷新；Reader 调用零、持久文件字节不变。四包 recovery/sandboxboot/execution/sandboxapp race、完整 storage/RAID/server/backend/guard/lab/service/NAS 通过；152 项前端、类型与 SSD es2015 生产构建通过。各命令、日志及源码摘要见[本轮目录](storage-production-20261130/M4/points/interrupted-display-fix-extra1/README.md)，未将旧原型 720/72 重复计入。
- 仅 R3 专属 VM 部署 m4h-interrupted-display-extra1-20261201，backend **abdf8791291971e1b1c876e10b9c612788933144b0d1b0654243586d516c8cb2**。Web/indexbc8365f9.../asset7d7ef26f9617、runtime guard、ROM/FWID 不变；新 Web 构建仅验构建，部署沿用原已通过资产。路径信任检查、安装与运行读回通过。旧正常恢复/清理 VM、R2 关机镜像及外层均不改。
- 部署前 **4 项**、部署后 **10 项**只读核对通过：实际同一基础 boot37bc072c...，原任务716c333a...完整文件 SHA/原 failed/interrupted 响应、根/点/意图/卷登记、开启历史、fstab/anchor/ROM/runtime guard/Web 摘要保持；部分根在所有路径均未挂载。两个原点和原名称显示 unknown，所有源动作禁用；enable/resume 实际预检仍 ROOT_RESTORE_PENDING。证据省略即使已过期的计划签名，完整任务字节由 SHA 核对。
- [严格生产浏览器](storage-production-20261130/M4/points/interrupted-display-fix-extra1/browser-strict/review.json) **10 组/16 图通过**，diagnostic=false、gaps=[]。首页/高级×1440/390×明暗，原 A/B 行及所选 A 名称、仅查询原任务、背景原行 DOM 保持、滚动标题/无横溢、返回焦点及页面滚动锁均通过；零存储 POST、无页面异常、原任务/点/意图/登记/anchor/fstab 与 boot 保持。未重发恢复、清理、格式化或 VM reboot。

F3h 实际进程中断、部分根隔离与已确认中断交互的限定门禁通过；此前原生 9 项、只读续验 12 项、后端重启 8 项与本轮结果分别保留，不冒充一次全通过或物理断电测试。独立文件此前 ro,noload 已证明保持，本轮未再次挂载；当前基础系统缺原根视图的独立挂载配置仍明确保留。下一自动进入 F4 维护，先做入口/协议与实际根准入审查，再分退出、解除关联、重置、回写独立门禁；每个新门禁最多三轮，现有中断 VM 永久保持只读，不作为维护写入资源。

### F4 维护入口/协议审查

已完成[需求→原型→生产入口/缺口→验收与有限任务树](storage-sandbox-maintenance-production-20261201.md)。生产三个按钮仍禁用；旧 NAS facade 会调用旧 sandbox 命令并重启，不能接入 LV 页。现有 exited 可作为根挂载拒绝状态，但尚无维护原任务/实际基础回退对账；失败 resume 会创建新的开启归属，不能直接用作正常退出后的重新开启，否则保留点的原归属可能失效。后续维护任务须与原沙箱归属分离，复用现有 execution、外部状态、点登记/删除和离线 owner。

顺序固定 F4a退出/原卷重新开启 → F4b停止态点删除/解除关联 → F4c重置 → F4d回写 → 完整A/M5，各自最多三轮；具体可测试结果见审查记录。当前仅完成审查，没有新增维护生产接口或真操作通过，现有中断及已通过根保持。


### F4a 退出与原卷重新开启（新专属VM限定通过，2026-12-01）

[需求/实现/API/实际证据与失败账](storage-production-20261130/M4/maintenance/README.md)。复用execution/host lease/签名预检/原任务对账，增加独立维护外部意图；RootStore原开启TaskID和pool/LV/FS/初始boot不因退出或重新开启改变。运行时只有资格、实际观察与重启，无初始化/格式化/挂载/复制接口。未知事实等待，控制部分写成功后失败停止、不重启/回滚/重放，其他根修改继续拒绝。已确认A的首页/高级共用确认与状态恢复，保留DOM/焦点/滚动。

本地领域、故障、七包race和完整storage/RAID/server/backend/guard/lab/service/NAS通过；最终前端163项、类型和SSD es2015构建通过。专属新VM为QS-M4-MAINT-20261201，24572/24580，精确NVMe原始20字节序列号包含四个尾空格；仅该VM部署backend e53b62b5…/Web e922091282bc，原ROM/FWID6e3…不变。环境与部署前置错误共三轮内纠正，原始失败记录未覆盖。旧正常恢复/清理VM、部分根R3、关机R2及外层不改。

原开启15项、独立卷/两点/文件硬链接夹具独立记账。native exit12项+reenter13项，四次维护分别对应四次真实新boot，原LV/FS、thin ID/origin、文件及硬链接inode/nlink/640/0:0、两点登记、独立数据、原任务、fstab/ROM保持。两状态生产只读矩阵各10组/16图，storage POST均零；手机真实门禁R1明确预检busy且apply0，R2退出只apply1次并完成真实新boot与原键查询，但点行异步断言过早失败；R3不重复退出，仅续验同一结果并真实重新开启apply1次，4组/4图通过。每次真实响应route.abort后沿用原键，无重放。实际新boot94630fca…；后端单次restart六项通过，serve PID变化但同一boot/完整原任务/所有文件控制SHA保持，apply/reboot零。

F4a限定通过，自动进入F4b停止态点删除/解除关联，再F4c重置、F4d回写和完整A/M5。每个新门禁最多三轮。当前停止态点删除/解除、重置/回写仍关闭；不计物理断电/物理盘/ARM/外层部署或整版通过，不重算原型720/72。


### F4b-1 停止态点删除（限定通过）

[本轮需求/API/故障/候选与结果](storage-production-20261130/M4/maintenance-stopped-points/README.md)。停止根由已完成原退出、实际基础/无挂载、精确LV/FS/声明及唯一预留核实，窄LVM接口只删精确只读快照；原登记格式和创建freeze/base/runtime保持，新增exit/boot/snapshot只在签名任务中绑定。未知删除暂停其他根修改；不放宽currentRoot或通用guard。实际只读资格首轮误拒绝kernel Protected=false，捕获完整原卷字段并先RED后GREEN，修复为精确应用reservation，而非假装仍是系统根。基础领域首两次编译/夹具错误均保留，第三轮通过；最终五包race、完整旧业务、166项前端/类型/SSD构建通过。

仅维护VM，真实手机A apply1次/丢响应/同tab原键续查通过4组3图，native7项证明仅A UUID消失、原根/FS/peer/pool/B及历史保留、同boot、未冻结未挂载原根。原卷reenter13项证明文件/硬链接inode/nlink/640/UUID保留；backend restart6项无重放。初次只读8场景10组16图通过，视觉复查再修正停止态保留点数量和标签不折行，最终同样10组16图只选B取消，storage POST0，不重复删除A。当前base boot fe34f9a9…，退出任务c8667106…，最终两视图候选backend7a34a192…/guard0ce199af…/Web081802f5…(asset1d95a61effa6)，ROM6e3…不变。

F4b-1限定通过，B仍存在、解除按钮仍关闭，自动进入F4b-2解除关联和普通EXT4保留文件挂载；每个新门禁最多三轮。F4c重置/F4d回写/完整A/M5、跨版本升级、物理断电与外层部署未通过，不重算原型。


### F4b-2 解除关联与普通EXT4闭环（限定通过）

[需求/A/API/源码/验收和完整失败账](storage-production-20261130/M4/maintenance-release/README.md)。复用maintenance plans/apply、外部意图、host lease、可信RootStore CAS和原点/任务事实；全部精确快照与原删除/清理结果核实后才解除。原开启归属不重绑，缺控制本身不解锁；仅可信原成功任务及精确结果可解除inventory预留。中断后台只观察已发生结果，不重放解除，不将终态failed改成功；未核实仍保护。前端沿用确认过的release交互、精确exit绑定与持久回执，成功按A返回。

本地域/故障七包race、配置资格修正后六包race及点任务绑定补测通过，完整旧storage/RAID/server/backend/guard/lab/service/NAS最终R2通过；前端173项/类型/SSD es2015包通过。保留B时实际预检拒绝且apply0；删除B R1本地脚本失败apply0，R2仅apply1，原生7项。只读确认R1正确阻止继承的未知overlay配置；仅专属VM作精确单字节fixture修正，代码只放行可信当前基础UUID，先RED后GREEN；R2只读10组16图通过。准备性原卷重新开启和退出分别13/12项，最后重开首次续验基线仍旧fstab失败，明确修正证据后只续查同一原任务通过，无重放。

真实手机解除apply1/丢响应原键续查/同boot/返回4组3图，原生10项；普通卷挂载沿用现有协议，手机apply1和真实挂载3组3图，原生9项证明原文件/硬链接inode131091/nlink2/640/0:0及FS UUID保持。另一次明确测试重启后11项证明实际boot6670c250…、基础根、普通卷自动挂载、独立卷UUID/文件与原任务/历史/配置保持。重启后两入口8场景10组8图只读通过，实际自然轮询保留DOM/焦点/滚动，零POST，历史完成不关闭新弹窗。浏览器四门禁合计27组30图，不含旧原型统计。

最终候选backend4db0d1b0…/guard16cb09c1…/Web72c061bc…、assetc05ed90bae2a，两根视图分别安装核对，ROM6e3…不变；外层未部署。当前原LV/EXT4在/mnt/f4b-released-root普通自动挂载，控制关联已解除，A/B物理点已明确删除且历史保留，原开启096b09f9…不变。解除失败修复交互、无可核实清理证据的历史故障点、物理断电/物理盘/ARM/跨版本和自动双视图升级未通过。自动进入F4c重置，再F4d回写及完整A/M5，各门禁最多三轮，新语义仍先补原型确认。


### F4c / C1 本地安全基础

[有限三门禁及映射](storage-sandbox-reset-production-20261201.md)、[本地证据/失败账](storage-production-20261130/M4/maintenance-reset/README.md)。实现私有有界FD清理、外部reset意图与原任务/实际boot绑定、纯不可变boot准入、管理Runtime共享与基础视图只读匹配；保留原点/意图格式及v1/v2能力。只读headroom复用原预算。C1树、意图与固件历史负例各首轮失败原因和修正原样保存，第2轮通过；最终六包race、完整旧业务及最后针对性验证通过。原维护VM只读核实同boot/任务/文件/UUID/配置/安装版本保持，无部署/apply/reboot。

当前仍未在Native.Prepare调用清理，也没有v3工件/新VM/实际重置、生产reset plans/apply或前端接入通过；不能称为重置功能完成。继续C2唯一不可变调用方及新专属资源，C3共用A确认和实际原键续查，再F4d/完整A/M5。独立挂载在开启后变更的配置必须单列验证，不做自动修复推断。


### F4c / C2 接入与独立真操作（进行中）

复用原maintenance/execution/host lease/RootStore/点登记，backend不暴露删除/格式化/挂载能力，v3不可变Prepare为唯一清理owner。原任务awaiting-reboot、真实新boot、原Root/LV/FS、Base/Runtime/point摘要及headroom共同核实；writing先落外部、失败不重放，原归属及全部点保留。详情及各失败账见[重置目录](storage-production-20261130/M4/maintenance-reset/README.md)和c2子目录。

本地工作流/故障与领域race、完整storage/RAID/server/命令/service/NAS通过。新v3离线工件与冷启动、专属候选部署分别核实；首个真实重置门禁R1止于基础管理Runtime预检（apply0/reboot0）。原Root/两点/文件/UUID/挂载配置同boot不变，已正常关机保留，未修改其ROM或基础以绕过资格。最小RED确认ROM目录775误判和正常网页opaque=y；修正按真实只读SquashFS及精确mount ID核实，opaque完整upper可用、缺项不回退。修正后的本地race/全回归与原夹具临时只读探针通过；探针不替代真实预根执行或后台自身核实。

第二轮使用最终源码的新v3工件、另一新COW与空盘，尚在真实开启/数据/点/重置门禁。C3生产网页仍未接reset，未重算旧原型或旧浏览器数。独立配置在开启后修改/新增的场景必须实测并分开记账，不自动重建配置。F4d回写、完整A/M5、物理断电/盘/ARM及外层部署继续未通过。


C2第二轮限定真重置已通过：原任务35aff70d…apply1、实际bootc146…，原LV/FS/开启归属、28/28清理、基础文件/whiteout、两个物理点及独立数据保持；别名UUID读取误判的首次断言与内核节点只读续验均保留，续验14项通过，不重复提交。随后独立普通重启10项通过，boot8718…、后写文件保持、原结果历史不改、两点fresh/available，无重置重放。

配置另记为未通过：post-enable目标after/new随根fstab清除，实际旧卷回before，新卷未挂载。不得自动修复或把文件仍在当成业务连续性通过。新增[配置差异停止重置提案](storage-root-reset-config-proposal-20261201.md)已在独立657a733c保存，822项/84图仅原型，人工未确认，C3未开放。真实部分删除中断、应用使用方连续性、F4d及完整A/M5继续未通过；待该产品边界确认再继续依赖实现，不越过门禁。


## F4c/C2b 配置保护：用户确认后的有限实施

用户已确认657a733c推荐语义：配置不同或无法核实停止重置，保留现状，不自动改写或提供忽略继续。设计合入f11cc787；此前822/84仍仅设计。有限任务与验收见[配置保护账本](storage-production-20261130/M4/maintenance-reset/config-protection/README.md)：P1领域/API→P2新v4不可变启动/专属VM→P3生产A。

P1完整storage/RAID/服务回归、五领域race复验、v1-v4离线stage及候选构建通过；首次领域轮仅因历史未知版本测试仍将v4视为未知而失败，改测v5后复验通过。P2/P3尚未通过；旧v3已完成结果可读，新受理不赋予旧ROM配置保护能力。旧VM、部分根与外层保持，真实部分删除中断、F4d和完整A/M5未通过。

配置保护P2按三轮上限停止：新v4原生开启15项、同配置计划及五类差异21项通过，无效语法因既有FSTAB_PENDING_UNKNOWN先拒绝而不满足脚本过窄原因断言。8项只读证据保留原根/文件/UUID登记/两点及同boot，reset apply与reboot为0；故障测试配置原样保留。真实重置/普通启动、after-arm/部分删除故障与生产A仍未通过，入口关闭；下一轮须用户追加许可。完整日志和工件哈希见[本轮结果](storage-production-20261130/M4/maintenance-reset/config-protection/README.md)。

## F4c配置保护授权追加轮通过（限定范围）

见[结果账本](storage-production-20261130/M4/maintenance-reset/config-protection/extra1/README.md)：8类配置负例完成，确认后变更原任务fee5807e…首步失败，arm/reboot未执行；脚本汇总错误层级误读保留失败记录，只读原键补核8项，不重放。正常独立确认f1a44737…一次apply、实际boot e1b7fe19…、22/22对象清除及数据/配置15项通过；随后独立普通启动11项通过，新哨兵/原UUID/两点与两个自动目录保持，历史任务与意图字节稳定。当前普通boot 373dcc58-4b27-46cb-99cd-828b4a220919，原开启073292e7…保持。候选/部署沿用config-v4-r2；生产A未接reset结果，不计浏览器通过。下一有限故障门禁：arm后配置变化、真实部分删除中断与后续普通boot不重放，各用新的专用资源与原任务；每门禁最多3轮，生产入口继续关闭。

## F4c/C2c arm后配置变化限定通过

见[故障门禁账](storage-production-20261130/M4/maintenance-reset/fault-gates/README.md)。新24872 VM仅一次原任务1d7ada53…，inotify原armed证明后注入自身fstab注释；实际新boot eddd9580…在writing/unlink前rejected，任务failed且RootStore原字节保持，base运行/其他沙箱修改暂停。14项原结果只读核对及同启动/dev/kmsg具体拒绝原因，共15项；三轮夹具/断言失败保留，没有第四次作用。原4GiB根未挂载，仅私有只读副本证明文件/硬链接/UUID/marker及改后配置保持，点/native origin和独立数据保持。生产guard未加入故障参数。下一：新测试固件/新VM实际部分删除进程中断和后续普通boot不重放；C3/F4d/完整A/M5仍未通过。

## F4c/C2c 真实部分删除及后续启动通过

[独立结果](storage-production-20261130/M4/maintenance-reset/fault-gates/partial-summary.json)：生产guard不加故障参数，只有新测试固件的manifest绑定包装在已持久writing和实际部分unlink后杀死原进程。第三轮f0e11a3d…一次reset，4118对象，删除f003904而f004032保留；12项原boot+只读未挂载副本核实通过。随后普通启动11项，4GiB原根完整SHA 2cf3bcd8e7be4f55625e2f9be48875e8210da0fbfa779e904906cd295d217f6e 不变、未挂载/重放，原失败任务、意图、点与登记不变；三种新计划预检拒绝。当前base boot c07137f8-d3ba-47b4-ab6d-87b523ab89b7。R1序列填充夹具拒绝前无删除、R2池创建显式busy且原键not-found，均保留；第三轮未换池键/Root失败键绕过。生产A仍未接入reset，下一C3；物理断电/盘/ARM及双控制丢失不计本门禁。


## 2026-12-02 F4c/C3 生产重置限定通过

[任务树、轮次与证据](storage-production-20261130/M4/maintenance-reset/c3/README.md)、[最终摘要](storage-production-20261130/M4/maintenance-reset/c3/summary.json)。统一maintenance客户端接reset与严格原卷/启动/基础/runtime/fstab范围；持久回执先于apply，受理未知/失败只查原任务，缺失能力关闭，配置差异/未知遵循已确认阻止页。保留点计数与操作可用性分离，暂停中不显示假0。

180项前端、类型和SSD生产构建/zip通过；后端/guard不变，既有95d7edd6回归与race不重跑重计。最终r4先部署新25372/25380基础根，再真实开启及两点：正常A8组/16图含Tab/Shift+Tab、手机Esc/桌面取消、返回/焦点/滚动/无闪动；手机1次apply丢响应并原键核对3项/3图，独立原生15项。原reset任务3c755c6b…，实际boot95a45a38-2123-4b81-b050-9d6fe70e58f6；原LV4IlMV6…/FS57391f3c…、两点、独立文件/UUID/fstab/自动目标保持。原型统计不重算。旧r3正常VM通过24组配置对照/48图，另留真实手机与原生证据；未将它冒充最终r4。

真实after-arm拒绝和partial删除两个旧故障VM只读代理对照最终生产包，共16组/16图/20项分组核对；全Root原始4GiB SHA、任务/意图/点/登记/配置和安装旧Web不变，0存储POST、0页面异常。只列举LuCI读取RPC，所有存储写与未列举RPC拒绝，不计为故障VM新Web部署。after-arm代理R1/R2失败留证，R3通过；partial R1通过。计数修正后另建新正常VM补最终包部署及实际重置，未覆盖已通过VM。

外层、旧正常/故障Root、镜像与Incus业务保持。F4d回写仍关闭，完整A/M5、重置时Docker/LightHost使用方连续性、正式原生Docker包集成、物理断电/盘/ARM、双canonical控制同时损坏/丢失未通过。按既定顺序进入F4d：D1失败语义原型/人工确认→D2基础内容与不可变owner/签名和本地故障门禁→D3专属VM正常/部分失败/普通启动→D4共用A生产入口/未知受理与完整A/M5；每项最多3轮。


## 2026-12-02 F4d/D1 异常交互原型待人工确认

C3生产代码已提交8ed039a7并限定通过，按既定顺序进入回写。正常A的回写成功语义保持，但现有原型没有基础部分写入和原卷清理中断的独立表示。已在隔离分支`poc/storage-root-commit-boundary-20261202`提交`de5f3cf1f9c0`，仅4个design源文件及独立证据，未合入生产代码。

本轮新异常608项/48图，复用现有断言1278项/124图，合计1886项/172图均R1通过，仅设计；0设备/外部请求，类型/SSD生产构建隔离通过，index/app字节与已验收C3包相同。手机亮色中断、手机暗色清理、桌面暗色清理已人工复核。原型源码与有限D2/D3/D4任务树可用`git show de5f3cf1f9c0:docs/product/ui-design/storage-commit-failure-20261202/README.md`读取。

待确认的新语义来自用户“实际新增且有价值的需求，先补回原型供人工确认”的要求，并非技能另行要求审批：①基础写入中断/结果未知，基础可能已部分变化，保留卷/点/原任务并暂停其他沙箱修改，仅查询原任务；②基础内容已写入并核实但原卷清理未完成，单独说明该事实，不直接启用部分清理卷、不再次回写，不新增未经确认的清理按钮，仍仅查原任务。两种异常均不自动回写/清理/重启、不提供忽略继续；正常A不变。

[中断首页评审](http://192.168.98.2:5182/?sandbox-demo=1&pool-scene=sandbox-commit-interrupted&presentation=1)、[清理未完成管理页](http://192.168.98.2:5182/storage?review=pools&tab=pools&pool=apps&business=sandbox&pool-scene=sandbox-commit-cleanup&presentation=1)。`/health`已核对owner为独立root-commit-prototype/docs/product/ui-design、PID9282、vue-design-built；5180/5181保持。生产回写按钮仍关闭，无Base写入或部署。确认后再进入D2不可变owner/阶段/签名与本地故障门禁，D3新专用VM，D4生产A/M5；每项最多3轮。


## 2026-12-02 F4d系统专用v5限定验收与M5入口

用户确认D1后，D2本地后端/前端、正常真实根回写第3轮27项/独立新基础读回、普通boot12项、正常A与手机一次丢响应原键续查分别通过，见[正常账](storage-production-20261130/M4/maintenance-commit/README.md)及normal-summary.json；旧点保持原基础归属且不可恢复，不自动改绑。

[真实中断独立账](storage-production-20261130/M4/maintenance-commit/fault-gates/README.md)：基础中断前两轮夹具未命中、正常完成，失败现场关机保留；第3轮实际5新507旧，SIGKILL退出137、原卷4096叶完整，21项通过，后来普通boot17项/原卷完整SHA不变。清理中断另台VM第1轮4967对象基础核实并发布新代次后中断，4096叶剩2855，24项通过，后来普通boot20项/原卷完整SHA与任务历史不变。两种异常A各8组8图/10检查，实际GET只读代理拒绝存储POST，前后原卷SHA不变；不是向故障VM部署或物理断电证明。生产guard无运行时故障开关，无原卷挂载/修复/重复apply，原点/UUID/开启归属/独立文件保持。

下一[完整A/M5有限需求矩阵](storage-production-20261130/M5/README.md)已对照当前代码列出4 MiB与12项旧限制、其余规划核对、Docker/Incus归属及正式包、完整A/部署。内嵌Docker层仍安全拒绝，系统专用实验归档不是生产迁移。Go/npm入口当前因SSD低于25 GiB拒绝；16个旧解包tree约14.19 GiB清理范围已核实SHA/无打开FD，等待确认，未删除。旧正常/故障根、原始来源/镜像/只读证据与外层保持。


## 2026-12-02 M5.1 读回追加轮限定通过，继续聚合卸载准备

[独立结果](storage-production-20261130/M5/partition-planning/extra2/README.md)。5f78f8a4 复用 blockprobe，在已授权且固定句柄的实际块效果边界排空/暂停本服务读探测，身份/使用/外部进程/lease检查均保留，不提高15秒读回或日志/请求上限。实际命令接缝两项先红后绿，错误/取消释放及完整storage/RAID/NAS/server/cmd/service和必要race通过。57b932fd 的受限lab工具捕获一真实窗口：占用检查后新只读FD导致GPT已写但内核忙拒绝，修复后等FD关闭再成功。两组各64原生删除未复现历史FACT_TIMEOUT，历史具体时序仍单列未知，不把两种错误等同。夹具误选、旧工件抢跑及原失败卷/任务保留，有效fixed2具有完成构建和显式SHA证明。

新专用VM6配套部署10项，复用无源码变化的5e069f12 Web包；4K生产桌面/手机明暗/30秒稳定刷新/返回取消/预检错误/真实13分区/丢响应原键查询/保留文件挂卸载改目录，共19项/10图通过。唯一完整256方案353915字节，原任务2c0fcdaa…d6170f37成功，128删除/新建/EXT4及GPT独立7项通过；264条/417197持久字节，未放宽512KiB/512条。

另5项验证只替换末分区而保留挂载首分区文件/硬链接与127邻分区，原历史不改；一次普通boot另5项验证全部128+13 UUID、两处明确挂载及其余NoMount、文件/硬链接/手动目录/完整配置/完成任务字节，无重放。程序字节读回与冻结原盘SHA一致；旧VM4失败任务/78原分区与UUID/13UI/文件/配置只读保持，旧VM3/M4/外层未写。

这不代表完整A或正式原生包已交付。当时M5.1还缺[单盘128项卸载准备](storage-production-20261130/M5/partition-planning/unmount-preparation/README.md)，仅8个既有16项任务作测试前置；该缺口的后续结果见下。M5.2–M5.4、外层、ARM和物理盘另验。SSD门槛已解除，未执行旧清理提案。

## 2026-12-02 M5.1 单任务128项卸载准备通过，进入M5.2

c8494296仅对可信单盘编辑准备签署17–128项范围，复用原16项编译器与原生卸载，在同一任务内分组；普通16项、writeguard全局32目标、64外层步骤和512记录/512KiB保持。范围/预算先红后绿，混合/伪造/确认后变化零效果、部分失败停止及原键不重放通过；完整storage/RAID/NAS/server/cmd/service和必要race通过。

P3三轮保留：R1路由query过窄断言零提交；R2实际单任务128卸载及11项数据核对通过，但人工看图发现原键已知后旧网络错误残留，未计最终视觉通过。bbe2c6cb回调清除旧错误先红后绿，前端191项/类型/SSD es2015生产构建通过。R3新VM8配套部署10项、生产浏览器12项/9图通过，最终ready无旧错误画面人工核对通过。手机丢受理响应仅查原键，任务3f8ab51c…成功，388838请求字节、11日志/455439持久字节。

独立原生11项确认128分区/FS UUID、原GPT首尾字节、全部配置与历史任务保持；另两次明确普通挂载验证首末哨兵及硬链接inode/模式/属主/内容，仅两卷挂载，126卷仍卸载。准备本身布局/格式化/重启均零，不混同之后两次挂载的正常目录配置保存。终检字节匹配、无根关联、冻结来源SHA与0400保持；VM6/7、旧故障现场、M4和外层不更新。

结合extra2完整256/邻范围/普通boot及原生4K，M5.1限定完成，自动进入M5.2只读准入。原型无新增；后端、Web本地、VM、局部生产浏览器和候选部署分别记账，完整A/刷新后持久未知受理/正式包/ARM/物理盘不在本次通过范围。详见[独立账](storage-production-20261130/M5/partition-planning/unmount-preparation/README.md)。


## 2026-12-02 M5.2 三轮C结果：重建通过，普通boot续验停止

5305ac7e已提交原编辑器MBR明确重建、同一任务实际卸载及受限旧签名清除；已知VFAT复用起点先清除再命名，原生授权/通用erase/RAID不放宽。结果展示等真实fresh资源刷新后才完成，受理未知及执行中不再显示原文件仍保留的草稿承诺。准确红/绿、完整后端与相关race、198项前端/类型/生产构建通过。

C1错误按钮名称停止（0布局）；C2真实命名在VFAT残留保护停止（2删除/GPT/首个创建，0格式化），保留各自现场。C3生产512/4K 24项/20图、独立原生20项、卸载后原文件只读6项、保留文件挂载5项通过。2次布局apply原键续查各成功，4个新EXT4初始均NoMount；普通挂载周期3原任务文件/硬链接/UUID保持。一次普通reboot已产生新boot，但observer在SSH就绪等待前fence而255停止，0启动后断言；不得计M5.2完成或自动加轮。

[最终分账与保全](storage-production-20261130/M5/mbr-rebuild/gate-c/README.md)记录当前新boot、原4个任务字节及无根关联保持，仅保全不替代完整boot门禁。待用户追加1轮只读续验当前同一boot，不再次重启/重建/格式化/重放。M5.3仅完成[只读基线/有限P0–P3任务树](storage-production-20261130/M5/consumer-continuity/README.md)，其他仓库未改；M5.4完整A/正式包/外层/ARM/物理盘仍未通过。当前代码已提交，未push。


## 2026-12-02 M5.2授权追加只读轮通过，继续M5.3

观察器首次SSH拒绝真实CLI红灯后，将observe身份门禁移至有界SSH等待后、API认证前，并绑定停止时确切新boot；身份/boot不符不认证不读库存。三项本地回归通过。唯一VM11只读续验4项及7原任务字节/成功状态通过，1库存GET/7任务GET/0存储POST/0新重启；四个EXT4/PARTUUID/精确范围、一个显式挂载与其余NoMount、文件SHA/硬链接/inode/权限及全部配置保持。

M5.2普通MBR明确清空重建GPT限定完成，既有24项/20图生产、20原生、6旧文件只读/5挂载周期与本轮4项分别记账，旧三轮失败及部分盘不改。生产源码/程序仍5305ac7e，Python-only不重复Go/npm检查。[最终限定账](storage-production-20261130/M5/mbr-rebuild/gate-c/README.md)。自动继续M5.3 P0包归属/基线，正式包/完整A/原生NTFS-exFAT/外层-ARM-物理盘仍未通过。


## 2026-12-03 M5.3 P0完成，P1所属包接缝本地通过

P0固定canonical feed/Unix gateway/root会话限制、block-mount脚本归属、已部署builder及SDK官方SHA。新隔离nas与builder工作树不改主树/旧current。nas 5ae6164仅安装原归档guard与保留/etc/quickstart/控制状态；主hook7场景shell红/绿、完整后端及6包race通过。P1仍待固定feed补丁/SDK构建/解包，未进入新VM包真操作，不计M5.3完成。[P1账](storage-production-20261130/M5/consumer-continuity/p1/README.md)。原M5.2生产程序与旧根/失败现场保持。


## 2026-12-03 M5.3 P1限定通过，P2三轮在旧网络错误处停止

P1保留两次SDK失败，4d273f3修复原生target目录收集后第三轮正式流程构建/fetch/SDK摘要/六feed锁/实际补丁快照及严格四包字节通过；nas 5ae6164、builder隔离工作树均未推送/发布，旧两个current不改。未发布x86_64测试包不等于ARM运行或根固件Runtime资格。

P2 R1暴露opkg user标记断言过窄及同版本hold Docker旧字节跳过；R2在安装前暴露hold与hold,user阶段差别，均保全。R3新专属VM原生包15项、通用卷生产20项/13图、Docker功能10项/5图通过；真实一次迁移丢响应找回原键、源文件/硬链接/权限/属主/xattr及原容器保持，9个本轮原任务成功，12个历史任务/原池/5旧卷登记与同父镜像副本字节/条目保持。原生block-mount升级导致/overlay挂载入口不可见，逻辑控制字节保持；普通存储按生产Store路径核实，根Runtime仍未授予，不手动补mount。

截图复查发现已找回原任务仍显示Failed to fetch，原10项脚本遗漏过期alert清理断言；不能将其status=passed视为完整P2通过。按三轮上限停止修改/构建/重跑，P3未请求重启；[最终分账](storage-production-20261130/M5/consumer-continuity/p2/final-scope.json)、[只读保全](storage-production-20261130/M5/consumer-continuity/p2/final-readonly-preservation.json)及[最小修复/追加目标](storage-production-20261130/M5/consumer-continuity/p2/remaining-gap.md)。新包Incus实样、真实Docker复制中断续作、普通boot/根恢复后引用、完整A及外层/ARM/物理盘均未验证。


## 2026-12-03 M5.3 P2授权追加轮与P3普通启动限定通过

51a885cd只在确认找回原任务后清旧错误；真实组件3场景先红后绿，180项前端/类型/版本相关Go及3传输检查通过。隔离builder648db66固定新runtime及40资产，新SDK BuildID通过正式构建/fetch/四包解包，未发布。旧两个builder current、nas主树及旧VM保持。

全新consumer4四包原生部署15项，通用卷生产20项/13图、一次真实Docker迁移/丢响应原键查询10项/5图通过；过期alert=0、pending清空、task相同与仅一次apply联合断言，截图人工复核通过。原键私有保存，源/目标文件及容器/image/权限/硬链接/xattr保持。

P3仅一次reboot，原生自动启动同一容器。R1单挂载假设、R2误读raw状态分别停止保留；实际采样先红后绿，9项本地回归通过。R3绑定同一be465acb…新boot只读14项通过，SDK字节/源目标UUID与文件/5新通用卷及NoMount/配置/9原任务字节保持，0再重启/0迁移重放/0手动start。见[独立账](storage-production-20261130/M5/consumer-continuity/p2-extra1/README.md)及[最终分账](storage-production-20261130/M5/consumer-continuity/p2-extra1/final-scope.json)。

P2正常路径与未知受理、P3普通boot仅限定通过；新包根Runtime资格、Incus实样、真实Docker复制中断续作、根恢复后的外部引用及M5.4完整A/外层仍待验，M5.3不计整项完成。旧正常/部分根/镜像/外层不改，未push或公开发布。


## 2026-12-03 M5.3根资格缺口定位与在线包停止保护

P2/P3限定结果提交9c13f940后，Q0只读发现consumer4根Overlay的/overlay路径不可达，沙箱unknown关闭正确；ROM v5七项文件摘要通过不等于实际根运行资格。新rootpkg1唯一一次原生fstab stop重现/overlay与/rom入口消失和目录删除，6项通过，UUID及逻辑配置保持；IDE序列号错误断言R1作用前停止，R2保留FD/实际挂载/UUID与两NVMe/DMI核实后复现，重放被持久receipt拒绝。原consumer/旧根与外层不改。

四包lab部署入口新增先于所有来宾修改的停止门禁，实际危险old prerm不允许进入native service stop/安装；根未知及未知脚本也停止，无忽略、自动改fstab/脚本或补mount。真实采样先红后绿，8项本地回归；另一rootpkg2两次只读预检均拒绝，前置SSH早采失败保留，第二次5项精确前后保全通过。0包安装/0服务停止/0布局/0格式化/0重启。

仅安全拒绝已验收，原生在线升级协议未修复，新的不可变包/根工件和实际根启动/使用方资格仍待Q3；不能把早前包15项或普通Docker启动计为根升级通过。详见[有限Q0–Q3任务树与证据](storage-production-20261130/M5/consumer-continuity/root-package/README.md)。真实Docker复制中断/Incus实样/根恢复外部引用及完整A/外层/ARM/物理盘仍分别未验证；生产Go/Web/guard本轮未改，不重跑重计构建/race。


## 2026-12-04 F1第二次授权追加轮：base冷缓存通过，来源漏项停止

910a12df的33项与预检通过后标准release/deploy/verify，唯一extra2构建真实depth1获取base精确pin，可达提交1个，完整本地索引生成。最终来源检查在编译前拒绝packages旧SDK origin/HEAD；不是新的全历史clone失败。只读证据与真实Git复现锁定seed仅遍历可选mirror表、漏过未列出的已配置feed。185307e改为配置列表驱动初始化，mirror仅种子，离线不联网和最终origin/pin规则保持；5项加2项先红后绿，完整40项通过并提交，未部署/未再构建。

新四包仍未合格，单次追加授权耗尽后停止。0新VM/业务apply/重启/外层部署；原E3同boot、九任务/根/点/配置/独立文件与设备节点验前验后精确保持，OOM0。资源13样本最低宿主18.71GiB、SSD31.75GiB；零区间空间验证仅在新8MiB临时文件，旧镜像未操作。F2/F3、LightHost/Incus、完整A与M5.3/M5.4未完成，见[独立结果与下轮具体目标](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/f1-sdk-extra2/README.md)。


## 2026-12-04 F1第三次授权追加轮：初始化通过，Unbound host工具停止

185307e的40项/预检与标准部署通过，唯一extra3实际完成base/packages canonical浅获取及精确pin修复，进入依赖编译。Unbound dnstap缺少protoc/protoc-c，首次并行与同Build ID内置串行重试均失败；无新四包资格。98ab9d3增加当前profile第三份显式补丁，复用原生protobuf-c/host→protobuf/host链和延后条件语法，功能及目标依赖保持。固定配方GNU make红绿、完整44项、真实SDK元数据/启闭同配置图4项通过；修复已提交但未部署，未实际编译host工具或重跑SDK。

追加单轮已用尽，实际构建退出，F2/F3未启动。原E3同boot、九任务/根/点/配置/独立文件/节点及实际根/基础FS UUID精确保持，OOM0；0新VM/业务apply/重启/外层部署。74样本最低18.55GiB/31.03GiB，采样覆盖边界明列；未清理旧镜像或共享缓存。见[独立结果及下一轮具体门禁](storage-production-20261130/M5/consumer-continuity/e3-maintenance-20261204/f1-sdk-extra3/README.md)。M5.3/M5.4、LightHost/Incus与完整A均不标完成。
