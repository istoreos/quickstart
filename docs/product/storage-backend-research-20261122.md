# 存储生产后端调查

日期：2026-11-22。基线：当前 worktree `af/3d0a-disk-ui-impl`，`ae57186b79ccb3d039fa3bf9f1f473772165c2a3`。
本次仅阅读本地生产源码和已有产品文档，没有执行构建、测试、设备命令或远程操作。
结论是代码级调查，不能替代目标 iStoreOS 工具版本、内核、启动链与可丢弃磁盘故障验收。
本文件不宣称设计原型已接入生产。实施约束仍以[生产契约](storage-production-contract-20261122.md)、
[差距评审](storage-gap-analysis-20261122.md)和[RAID 接入约定](raid-existing-business-integration.md)为准。

## 1. 可复用的生产接缝

现有实现已有 `modules/<领域>/routes + 子包 service + service/适配器 + models` 分层，
新工作台无需重做磁盘命令、RAID 和 SMART 后端；但新库存、写准入、任务记录不能靠旧响应简单拼装。
路由模块由服务器注册，最终进入统一鉴权边界；NAS 和 RAID 后端使用界面无关的服务接口。
证据：[服务器组装](../../backend/server/routers.go#L11)、[NAS 接口](../../backend/modules/nas/routes.go#L12)、
[RAID 接口](../../backend/modules/raid/routes.go#L12)、[SMART 接口](../../backend/modules/smart/routes.go#L12)。

下列路径均省略生产前缀 `/cgi-bin/luci/istore`；结尾斜杠应沿用路由实际声明，不统一改写。

| 范围 | 实际生产接口与输入 | 可复用与限制 |
| --- | --- | --- |
| 磁盘摘要 | `GET /nas/disk/status/` | 旧投影兼容保留；不是全物理库存 |
| 整盘初始化 | `POST /nas/disk/init/`，`name,path` | 有真实 Erase、建分区、EXT4、挂载；不能当只读规划 |
| 尾部空间初始化 | `POST /nas/disk/initrest/`，`name,path` | 仅处理最后一个 Free Space；不支持任意范围组合布局 |
| 格式化 | `POST /nas/disk/partition/format`，`path` | 格式化后挂载并写 fstab；不是独立 mkfs 原语 |
| 保留文件挂载 | `POST /nas/disk/partition/mount`，`uuid,path,mountPoint` | 不经 mkfs，可复用；仍需补共享目标和挂载点准入 |
| 挂载点生成 | `POST /nas/disk/mountpoint/` | 仅生成名称，不等于挂载就绪 |
| RAID | `GET /raid/list/`、`GET /raid/create/list/`；`POST /raid/create/`、`add/`、`remove/`、`recover/`、`delete/`、`detail/`、`autofix/` | 协议沿用；请求成功和内核同步完成需分开 |
| SMART | `GET /smart/list/`、`log/`、`config/`；`POST /smart/config/`、`test/`、`test/result/`、`attribute/result/`、`extend/result/` | 属性、测试结果和计划已有生产实现；先修状态解释再接新详情 |

接口证据：[NAS 路由](../../backend/modules/nas/routes.go#L29)、[请求模型](../../backend/models/nas_disk_partition_mount_request.go#L4)、
[初始化模型](../../backend/models/nas_disk_init_disk_request.go#L4)、[格式化模型](../../backend/models/nas_disk_partition_format_request.go#L4)、
[RAID 路由](../../backend/modules/raid/routes.go#L24)、[SMART 路由](../../backend/modules/smart/routes.go#L23)。

RAID 创建输入是 `level,devicePaths`；成员操作是 `path,memberPath`。
后端恢复模型另有可选 `checkRaidPartition`，删除模型另有可选 `mountPath`；不能因为产品表格简写而删除已有字段。
创建结束会继续调用 NAS 格式化/挂载；移除是 fail/remove 成员，不是阵列缩容。
证据：[RAID facade](../../backend/service/raid.go#L13)、[恢复请求](../../backend/models/raid_recover_request.go#L4)、
[删除请求](../../backend/models/raid_delete_request.go#L4)、[移除实现](../../backend/modules/raid/writecommands/commands.go#L82)。

## 2. 全量事实与写准入仍需建设

1. **旧库存不可直接充当工作台全量拓扑。** `diskinventory` 已读取 lsblk 的序列号、块容量、FSSIZE、使用量等，
   但序列号被拼入 DisplayName，没有结构化贯穿根模型；仅遍历一层 children，未建立 PV/VG/LV/holders 图。
   `diskstatus` 进一步过滤小分区、kernel、`/rom`、已识别 RAID 成员。
   扩展原始采集并新建完整库存投影，再派生旧 API 与首页摘要；不能逆推已被过滤的资源。
   证据：[lsblk 投影](../../backend/modules/nas/diskinventory/service.go#L17)、
   [解析与序列号](../../backend/modules/nas/diskinventory/service.go#L70)、
   [分区过滤](../../backend/modules/nas/diskstatus/service.go#L165)、[盘过滤](../../backend/modules/nas/diskstatus/service.go#L214)。
2. **块设备容量被用作文件系统容量。** `BuildPartitionInfo` 使用 SizeInt 作为 Total 和使用率分母，未使用已读 Fssize；
   Free Space 摘要是盘容量减分区容量的估算，不带真实范围。
   生产查询需分开 block/fs/used/available/VG free/thin metadata，未知保留 null；写参数必须来自真实扇区范围。
   `partedinfo` 已有 includeFree 接缝，但输出仍过滤 `/rom`，且部分 store 方法只返回字符串、不能表达读取失败。
   证据：[容量投影](../../backend/modules/nas/diskstatus/service.go#L135)、
   [Free Space 摘要](../../backend/modules/nas/diskstatus/service.go#L184)、
   [parted 读取](../../backend/modules/nas/partedinfo/service.go#L14)。
3. **已有部分校验，不等于安全准入已经完成。** Create 会先查全部成员、拒绝重复路径和已识别成员，全部卸载成功才开始清盘；
   Init 检查 name/path 匹配；Mount 以 UUID+path 查找后再读一次。这些应保留。
   但操作快照没有稳定物理身份、root/overlay/swap/holders/应用所有权全量信息，Add 直接 Erase，Recover 非复用成员分支也 Erase。
   应在旧、新入口共用的服务内补 ValidateTarget，而不是只给新前端加置灰。
   证据：[Create](../../backend/modules/raid/writeflow/service.go#L77)、[Add/Recover](../../backend/modules/raid/writeflow/service.go#L161)、
   [操作快照](../../backend/modules/nas/disklifecycle/types.go#L29)、[挂载复核](../../backend/modules/nas/disklifecycle/service.go#L54)、
   [初始化匹配](../../backend/modules/nas/disklifecycle/service.go#L163)。
4. **命名空间和 shell quoting 不替代设备资格。** `ValidDevicePath` 的注释已明确破坏性调用还必须匹配库存；
   Unmount 只专门拒绝 `/overlay`，不能代表已经检查所有系统和应用依赖。挂载点当前仅检查绝对路径与长度。
   证据：[ValidDevicePath](../../backend/utils/device_path.go#L8)、
   [Unmount](../../backend/modules/nas/diskcommands/service.go#L59)、[挂载参数](../../backend/modules/nas/disklifecycle/service.go#L54)。

### 当前已包含的 VirtIO 与系统盘保护

基线已包含 `be11864`。现有外置盘规则保留 TRAN 非空判断，并对 type=disk、vendor=QEMU、
model=QEMU HARDDISK、subsystems 精确包含 virtio 的设备补充识别；不能把 TRAN 缺失一律当外置盘。
沙箱候选排除整块系统盘，格式化前及重读后都会检查系统盘；系统盘标记、分区标记或
`/`、`/rom`、`/overlay`、`/boot` 挂载点任一命中，连同盘普通数据分区也拒绝。
这些防护必须保留并纳入新准入回归，但它们目前属于 sandbox 服务，不能推断普通格式化、RAID Add/Recover 等入口已共享同样防护。
证据：[QEMU 识别](../../backend/modules/nas/diskinventory/service.go#L85)、
[外置投影](../../backend/modules/nas/diskstatus/service.go#L116)、[沙箱候选](../../backend/modules/nas/sandbox/service.go#L63)、
[格式化防护](../../backend/modules/nas/sandbox/service.go#L105)、[整盘判断](../../backend/modules/nas/sandbox/service.go#L168)。

已有局部测试覆盖 USB/QEMU 系统盘、分区标记、各系统挂载点、同盘数据分区，以及 QEMU/VirtIO 精确匹配和反例。
`git show be11864` 的提交说明记录过后端测试与目标机候选验证；本调查没有复跑或重新登录目标机，
该历史记录不能代替新写准入与集成任务的验收。
证据：[系统盘回归测试](../../backend/modules/nas/sandbox/service_test.go#L116)、
[VirtIO 回归测试](../../backend/modules/nas/sandbox/service_test.go#L165)。

## 3. 接真实写入前的结果缺陷

| 优先项 | 代码事实 | 实施与验证要求 |
| --- | --- | --- |
| P0 Grow 错误丢失 | `Store.Grow` 无 error，适配器忽略 BatchOutputCmd 结果，Add 随后返回 nil | 拆分成员已加入、增长失败等阶段事实；禁止失败重试再次 Erase。证据：[接口与 Add](../../backend/modules/raid/writeflow/service.go#L48)、[Grow 适配器](../../backend/service/raid_write_usecase.go#L97) |
| P0 多命令失败可能被覆盖 | 通用执行器把多条命令以换行送进 bash，未设置失败即停、未逐条检查；Erase 为 dd→parted，fstab commit→block mount | 由实现及 bash 语义推断：首步失败、末步成功可能返回成功；需要无设备故障注入验证，存储命令先逐步执行并记录，再评估共享执行器兼容性。证据：[执行器](../../backend/utils/batch_command.go#L18)、[Erase](../../backend/modules/nas/diskcommands/service.go#L77)、[fstab 提交](../../backend/modules/nas/diskcommands/service.go#L143) |
| P0 发现与恢复混用 | AutoFix 清空数组配置、添加发现结果并重启；Commit/Enable/Restart 无 error；Generate 在 Scan 前就清旧配置 | 增只读发现；先构造验证候选，按 UUID 确认再恢复，配置/重启错误必须上抛；旧 autofix 仍需有影响确认。证据：[配置服务](../../backend/modules/raid/mdadmconfig/service.go#L32)、[适配器](../../backend/service/raid_mdadm_config_usecase.go#L49) |
| P0 新建初始化策略 | BuildCreateCommand 统一含 `--assume-clean`；Erase 只清头部 32 MiB 后建 GPT | 核查历史原因和目标 mdadm，正常初始化与专项恢复分开验证；头部清零不能证明全盘成员一致，也不能叫安全擦除。证据：[创建命令](../../backend/modules/raid/writecommands/commands.go#L55)、[Erase](../../backend/modules/nas/diskcommands/service.go#L77) |
| P0 布局刷新靠固定等待 | NAS 部分流程等待 2/3 ms，格式化另等 3 s；RAID 分区与创建后各等 1 s | 用有期限的实际设备/布局/UUID 读取核对替代等待作为成功条件，扇区和分区表重读失败需停止。证据：[NAS 初始化](../../backend/modules/nas/disklifecycle/service.go#L180)、[尾部空间](../../backend/modules/nas/disklifecycle/service.go#L250)、[RAID 等待](../../backend/service/raid_write_usecase.go#L50) |
| P1 SMART 状态混淆 | StartTest 将任意命令 error 文本表达为正在运行并返回 nil；健康非 PASSED 一律 warning | 解释真实退出状态、保留输出，区分不支持/休眠/失败/未知/运行/完成；开始测试不等于通过。证据：[SMART 命令](../../backend/modules/smart/commands/service.go#L26)、[健康映射](../../backend/modules/nas/diskstatus/service.go#L236) |
| 单独决议 JBOD | NormalizeLevel 接受 linear、不接受 jbod | 不由 mock 或新展示暗中转换；固定旧请求契约并单独回归修复。证据：[NormalizeLevel](../../backend/modules/raid/writecommands/commands.go#L11)、[已知契约](raid-existing-business-integration.md) |

上述为已读链路的具体缺陷或待核实事项，不表示所有命令调用都存在同样风险。
本次没有在真实磁盘验证，也没有修改公共命令执行器。

## 4. 任务、权限与并发

HTTP 总边界已有服务端 RootAuthorizer、同源检查、JSON 写入要求、1 MiB 请求上限；这些应继续复用。
当前边界对所有请求要求 Read 和 Write 同时满足；“只读账号查看库存和历史”还需要独立调整全局授权门禁并回归其他路由，
不能仅在新模块增加只读判定后就宣称支持，也不能直接全局放开 GET（既有入口仍需逐项审计）。
证据：[服务器边界](../../backend/server/security.go#L18)、[路由组装](../../backend/server/routers.go#L29)。

UnixRouterInit 与 TCP 边界分开，目前只注册 LCD、DHNS，不注册 NAS/RAID/SMART；Unix listener 设置目录 0750、socket 0600，
不套用 secureHTTP。新存储接口继续只进入既有 TCP 路由；若未来增加本地 socket 写入口，应单独核实调用者信任与权限，
仍调用同一准入/锁/任务服务，不能将 Unix 路由当成绕过资格检查的后门。
本次仅核对路由组装和 socket 权限设置，没有完成 LCD/DHNS handler 或部署文件权限的全量审计。
证据：[Unix 路由](../../backend/server/routers.go#L32)、[listener](../../backend/cmd/backend/backend-main.go#L30)。

已读 `disklifecycle`/`writeflow` 调用链直接同步运行命令，没有 planId、请求摘要幂等键、稳定 ID 和资源祖先锁，
也没有每一步持久化 intent/outcome 或服务重启后核对 MD/LVM/FS 的适配器。
命令中有的使用请求 context，有的旧 facade 转成 Background；因此不能推断浏览器断线后所有操作都会一致停止或继续。
新小型存储执行器应独立于 HTTP 生命周期，提供有界步骤、结果查询与重启核对，不能根据超时直接重放写入。
证据：[disklifecycle](../../backend/modules/nas/disklifecycle/service.go#L40)、
[writeflow](../../backend/modules/raid/writeflow/service.go#L69)、[旧命令 facade](../../backend/service/nas.go#L39)、
[批命令 context](../../backend/utils/batch_command.go#L18)。

已有两处任务参考，均不能直接认定为存储任务引擎：

- `app/installjob`：按包名 flock，子进程继承锁、脱离进程组，记录单次安装退出码；可借鉴锁和结果原子替换。
  默认根是 `/var/run/quickstart-installs`，不应据此保证整机重启持久；也没有磁盘拓扑锁与每步恢复核对。
  证据：[安装任务](../../backend/modules/app/installjob/jobs.go#L27)、[子进程结果](../../backend/modules/app/installjob/jobs.go#L101)、
  [默认位置](../../backend/service/app.go#L87)。
- 网络 `TaskTransactionJournal`：有 `/etc` 下版本化记录、512 条限制、请求摘要、相同 key 重放/冲突、重启标为 recovery_required。
  但记录含 LAN 语义，恢复动作固定 restore_task_snapshot，文件锁函数仅进程内 mutex；超过限制直接删最旧记录，未区分未完成任务。
  可借鉴实现思路，不应直接把网络回滚或驱逐策略用于存储；存储须保留未完成事实并按设备真实状态恢复。
  证据：[记录和 Begin](../../backend/service/task_transaction.go#L16)、
  [重启恢复](../../backend/service/task_transaction.go#L149)、[锁](../../backend/service/task_transaction.go#L202)。

RAID 库存已有 MDStat/MDDetail 和重建文本接缝，但未表达结构化 sync_action/sync_completed、维护记录与任务日志。
后续内核重建跟踪应附在阵列 UUID 上，不能把 HTTP add/create 返回看作同步结束。
证据：[RAID 库存](../../backend/modules/raid/inventory/service.go#L29)。

## 5. LVM、应用所有权与启动守卫

在 `backend/**/*.go` 对 `incus/lighthost/thin-pool/lvcreate/vgcreate/resize2fs/lvs/vgs/pvs` 定向搜索，
未发现生产 LVM/thin/Incus 存储管理实现；这是一项限定范围的搜索结果，不推断外部 LightHost 模块没有能力。
当前生产 API 是 NAS/RAID/SMART 与 Docker 路径迁移，不能直接开放原型内的池、薄卷、恢复点、任意组合用途写操作。
代码入口可复核：[NAS](../../backend/modules/nas/routes.go#L12)、[RAID](../../backend/modules/raid/routes.go#L12)、
[SMART](../../backend/modules/smart/routes.go#L12)、[Docker 适配器](../../backend/service/guide_docker_transfer_write.go#L11)。

Docker 已有 data-root 读取、分区候选、findmnt 验证、复制、UCI 更新与 dockerd restart。
但 Transfer 服务本身是 validate→copy→update/restart，没有以服务端持久任务保证 stop→copy→verify→switch→start 的闭环；
候选验证会先创建目录，不能直接复用为“完全只读预检”。
新建 Docker 数据卷与迁移现有 data-root 必须分开，不能因创建成功就自动改 Docker。
证据：[迁移服务](../../backend/service/guide_docker_transfer_usecase.go#L52)、
[路径验证](../../backend/service/guide.go#L413)、[复制](../../backend/service/guide.go#L482)、
[更新命令](../../backend/modules/guidestorage/dockertransfer/builders.go#L21)。

已有 NAS automount 只按未挂载/UUID/fstab 决定补挂载配置；不是按 MD→LVM→指定 FS UUID→应用的启动守卫。
新系统 VG 与 Incus VG 应由各所有者 provider 管理，工作台仅聚合事实与委托操作；未知所有者默认禁写。
沙箱旧格式化接口不能证明沙箱 LVM 启动恢复已支持。
证据：[自动挂载](../../backend/modules/nas/automount/service.go#L37)、
[旧沙箱入口](../../backend/modules/nas/routes.go#L68)、[所有权与守卫实施要求](storage-production-contract-20261122.md)。

## 6. 已有测试与下一步验证

现有测试可保留为旧行为回归基础：

| 测试范围 | 已读测试证据 | 仍需补的关键验证 |
| --- | --- | --- |
| NAS 生命周期 | [路径匹配](../../backend/modules/nas/disklifecycle/service_test.go#L22)、[挂载/格式化/初始化/尾部空间](../../backend/modules/nas/disklifecycle/service_test.go#L178) | 稳定身份替换、系统/应用占用、真实扇区、mkfs 成功挂载失败、重读延迟 |
| RAID 写入 | [全部成员预检](../../backend/modules/raid/writeflow/service_test.go#L34)、[Add/Remove/Recover](../../backend/modules/raid/writeflow/service_test.go#L307) | Grow 失败、祖先锁冲突、断线/重启核对、原盘与新盘不同资格 |
| mdadm 配置 | [Generate/AutoFix](../../backend/modules/raid/mdadmconfig/service_test.go#L76) | 空/无效/冲突 UUID、扫描失败不清旧配置、Commit/Restart 失败 |
| SMART | [旧消息契约](../../backend/modules/smart/commands/service_test.go#L32)、[非法设备拒绝](../../backend/modules/smart/commands/service_test.go#L121) | 退出码语义；旧消息测试需随独立缺陷修复更新，不能把错误消息固化成正确产品行为 |
| 路由/安全 | [RAID 方法/鉴权/响应](../../backend/modules/raid/routes_test.go#L112)、[HTTP 鉴权/CSRF](../../backend/server/security_test.go#L18) | 新接口权限、结构化错误、兼容路径和旧请求字段 |

这些主要为 fake reader/store 的服务/路由测试，本次没有运行，不能表述为“生产磁盘验证通过”。
实施时先补无设备单元与协议测试，再用可丢弃 QEMU 磁盘验证 H1–H8，最后按已确认可销毁范围做目标 iStoreOS 验收。
首次只读接入可先交付完整库存、分项能力、过期状态与 SMART/RAID 详情；写操作必须等对应准入、任务结果和故障门槛完成才开放。
验收分组见[生产契约 H1–H8](storage-production-contract-20261122.md)。
