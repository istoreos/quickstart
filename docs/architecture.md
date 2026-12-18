# 代码结构

Quickstart 的正式页面由 LuCI 挂载，Vue 前端调用 Go 服务。LuCI 控制器、服务启动配置和
固件打包在独立的 [LuCI 集成仓库](https://github.com/linkease/nas-packages-luci/tree/main/luci/luci-app-quickstart)
维护，本仓库提供后端与 Web 资源。

| 位置 | 职责 |
| --- | --- |
| [`backend/cmd/backend/`](../backend/cmd/backend/) | 后端命令入口和 HTTP / Unix socket 服务启动 |
| [`backend/server/`](../backend/server/) | 网络、系统、存储、应用与首页配置等路由注册 |
| [`backend/modules/lancontrol/`](../backend/modules/lancontrol/) | 局域网设备管理接口 |
| [`backend/service/`](../backend/service/) | 业务逻辑与 OpenWrt 系统服务适配 |
| [`backend/internal/`](../backend/internal/) | 内部模块，包括首页配置存储 |
| [`backend/yamls/`](../backend/yamls/) | API 描述源；实际路由还需核对注册代码 |
| [`web/src/pages/`](../web/src/pages/) | 正式页面，首页入口为 `index/index.vue` |
| [`web/src/home/`](../web/src/home/) | 首页布局、组件、应用工具和配置客户端 |
| [`web/src/plugins/router/`](../web/src/plugins/router/) | 前端路由和 LuCI 基础路径 |
| [`scripts/`](../scripts/) | 构建、发布与验证工具 |

## 首页与设备管理

首页布局和应用工具配置由路由器端保存，相关接口在
[`home_config_routes.go`](../backend/server/home_config_routes.go) 注册，前后端测试共用
[`contracts/home-config.json`](contracts/home-config.json)。修改配置时应同步检查客户端、存储和契约样例。

设备管理正式页面位于 [`web/src/pages/device/`](../web/src/pages/device/)，提供设备、分组与计划、
局域网设置三个区域。后端由 `lancontrol` 模块注册接口，并调用系统适配逻辑。
网络编辑能力取决于本机 DHCP 分配权、系统权限和可选组件状态；页面不能只根据设备角色推断可写。

网络写入按用户任务划分事务，预览、应用和恢复状态由后端维护。相关约束见
[入口与迁移决策](adr/0001-single-product-surface-and-one-time-migration.md)和
[网络事务决策](adr/0002-task-scoped-network-transactions.md)。

## 硬盘与存储

2026-12-05设备身份：`storage/deviceidentity`只编码经核实的内核实例（boot/diskseq/设备号与完整几何）；`inventory/device_identity.go`保留WWN/serial优先，将无硬件身份的原生盘投影为`scope=boot`，分区/文件系统继承。普通loop和虚拟可重映射设备不走该降级，重复硬件身份保持拒绝。原writeguard/签名/lease/FD钉住和GPT/LVM/RAID流程共用，两种模式都可绑定当前内核实例。持久LVM归属另由原PV/VG/池UUID、标签、唯一性与范围核实，`ownership.MatchesRegisteredSource`只比较已登记来源，不是准入或旧计划验证；不自动重写注册和任务。旧计划、硬件身份和持久对象归属职责分开，实际VM范围见[双身份账](product/storage-production-20261130/device-identity-20261205/README.md)。

通用卷生命周期与启动挂载由`storage/lvm`统一负责：用户选择自动挂载后安装QuickStart自有`quickstart-volumes`开机入口，使用当前PV/VG/池/LV/EXT4 UUID与原卷核验及全局写租约，仅挂载完成且明确登记的通用卷；不回放任务、不改fstab或登记、不接管Incus/根。普通服务restart不执行该boot入口。热插拔保护继续排除受管VG。`ownedfile`复用文件镜像既有的可信、精确内容、无覆盖安装逻辑。在线EXT4扩容在钉住块设备及挂载ID/设备号/UUID后调用内核resize ioctl，避免已关闭FD挂载来源被resize2fs误认为离线；离线仍走原工具与检查，不格式化。实际续作与重启验收单独记账。

`backend/yamls/storage.yaml`是新增storage/v1接口的描述源，主`quickstart.yaml`引用全部60个操作；旧NAS/RAID的地址与请求协议保留。沿用go-swagger v0.33.1，通过`backend/gen-models.py --storage`生成独立`models/storage.gen.go`，`--check`核验确定性；在SSD缓存环境执行，不重生旧NAS/RAID模型。`backend/check-storage-contract.py`核对实际注册、主文档引用及请求DTO边界，不能用路由可达代替真实业务验收。

生成模型只负责HTTP形状：storage/transport.go将请求DTO送入既有领域校验；签名计划保持原JSON参数/大整数与时间语义，RAID票据绑定的嵌套原body不重编码。成功包络使用生成模型，领域响应原值直接输出，避免第二套业务状态与签名变化。secureHTTP在无输入处理器结束后也有界消费请求体，避免LuCI上传未完成就关闭Connection: close造成重置；认证、同源、1MiB限制及ReadTimeout保持。实际部署与分层验收见[接口验收账](product/storage-production-20261130/api-contract-20261205/README.md)。

生产页面在 `web/src/pages/storage/`，交互组件、资源投影与接口客户端在
`web/src/storage/`；首页还需检查 `web/src/pages/index/` 和 `web/src/home/` 的真实入口。
`web/src/design/` 及 `web/vite.design.config.ts` 只承载独立交互预览，不能代替生产实现。

整盘识别投影由 `StorageDiskOverview` 负责，分区/文件系统/范围由原
`StorageResourceOverview` 负责；`diskLayout` 共用文件系统父块与整盘未分配识别，
不根据空地图推断可写。`pages/storage/index.vue` 只编排选中对象、逐级返回、焦点/滚动
及固定主操作，GPT仍进入原 `StorageDiskEditor` 预检/签名/任务；普通EXT4挂卸载使用
实际父块及原文件系统证明。`StorageVolumeOperation` 保持容量、文件系统准备、挂载
与使用方分离；新卷自动目录仅在后端计划返回后展示。预览/候选资产/真实安装的验收
分别见[本轮UI对照](product/storage-production-20261130/ui-alignment-20261205/README.md)。

后端 `backend/modules/storage/` 中，`inventory` 读取资源事实，`writeguard`、`ownership`
核对身份、系统保护与归属，`ext4`、`purpose`、`lvm` 处理存储领域操作，
`execution`、`statefile` 保存任务与阶段。`dockerapp`、`hostapp`、`recovery`、`freeze`
等模块负责具体使用方与维护；通用接口不能绕过它们的保护。旧系统沙箱入口位于
`backend/modules/nas/sandbox/service.go` 和 `backend/service/nas_sandbox_usecase.go`。
RAID 继续保持既有模块、业务规则和请求协议。

普通分区自动挂载目录由 `ext4.RecommendedMount` 编排库存/身份及目录校验，私有 `mountNamingSource` 只读解析已有设备或下一 GPT 分区路径；复用 `editorTable`、`GPT.nextNumber`、`plannedSource` 及既有 NAS 命名器。前端不猜设备名，推荐不预留编号或目录，也不代表写入授权；布局变化和目录占用仍由原预检/签名/执行门禁拒绝。已有整盘 EXT4 保持原设备命名，批量编辑器仍按自己的草稿集合分配编号。[职责与测试证据](product/storage-production-20261130/mount-target-busy-20261207/code-quality/README.md)。

根沙箱新增 `sandboxapp`（初始化准入、原任务续作与重启结果）和 `sandboxboot`（不可变固件核验、根挂载前接缝及实际根观察）。二者复用现有任务、lease、LVM 身份、EXT4 挂载及私有状态存储；控制关联固定在基础区，后台对账跟随后端生命周期，GET 仅观察。独立 VM 的原卷续作、真实 LV 根启动与后台对账已通过授权追加门禁；当前源码已接专属 sandbox/plans、sandbox/apply 和首页/管理页共用 A 版流程，独立生产浏览器首次开启、丢响应查询和真实 LV 根启动已验收，生产 UI 缺盘/来源返回/原卷续作及新启动也已验收；外层未部署。根恢复、清理部分失败和进程中断的限定保护已验收。退出/原卷重新开启使用独立 maintenance plans/apply 和外部意图，维护任务与稳定的原开启归属分离；窄运行时不暴露格式化/挂载/复制，实际新boot及精确根事实核实后才终结任务。停止根和未知意图仍受保护，GET只投影原点，不放宽currentRoot。停止态点删除和解除已在专属VM限定通过：解除复用独立maintenance意图、host lease及可信CAS，仅移除固定启动控制；全部精确快照与原删除/清理任务核实后才准入。inventory仅在原解除任务成功且结果绑定、控制已不存在时释放预留，缺文件本身不授予普通写权限；进程中断只观察原结果，不重放解除或改写终态失败。普通卷挂载继续走原LVM/EXT4协议，已有文件和UUID保持。重置、回写及整版范围继续见开发账本。

重置接入复用同一maintenance意图与原开启归属；backend仅资格、签名计划和新boot对账，清理只在v3不可变预根owner执行。其私有有界FD原语保留upper/work顶层与marker，先持久writing再unlink、同步与空目录读回后prepared；未知/中断不重放或直接启用部分根。基础运行时核实按真实upper/ROM叠加语义和挂载实例解析，只有已核实只读SquashFS可使用ROM权限位例外，opaque缺项禁止回退；不以运行时升级伪造旧固件能力。C2本地、工件、冷启动、专属部署、限定实际重置与普通启动分别通过；独立配置差异/未知停止保护已获确认，v4同配置正常路径与负例已限定验收；真实部分删除进程中断与随后普通启动不重放已限定通过；C3共用A入口、持久回执、配置阻止、同原卷实际重置在专属v4 VM限定通过，旧故障状态只读代理对照另记，不能等同完整A支持。

根重置采用独立维护意图与不可变预根清理者，不借用恢复点或旧NAS标记。新重置的独立挂载配置保护要求v4固件：固定fstab通过既有UCI词法校验，原始upper/base/ROM遮蔽关系和运行时实际合并文件分别核实，只将完整字节摘要绑定进签名计划/意图。差异或未知停止；预检、受理、arm与首次unlink前复核，不自动同步配置。既有v3成功证据继续可读，运行时更新不赋予旧ROM新保护。生产首页/高级管理页共用maintenance入口已在专属v4 VM限定通过，缺失能力关闭、未知受理/失败只查原任务、维护暂停时显示保留点数但不开放操作；外层未部署，见[C3账](product/storage-production-20261130/M4/maintenance-reset/c3/README.md)及[配置保护账本](product/storage-production-20261130/M4/maintenance-reset/config-protection/README.md)。

候选v5回写仍复用独立维护任务：运行backend只读核对原基础、管理组件、完整当前fstab并签名/arm，不执行复制或清理。不可变`sandboxboot`预根owner在新boot中先建立原卷外中断标记、隔离暂存，再安装非控制子树；实际基础与配置全量读回后发布独立基础代次，最后清理原upper/work。部分效果不自动回滚或重放，只查询原任务；基础已核实与原根清理未完成分别记账。v5代次必须由新工件离线预制，运行缺失不补建；旧v1-v4摘要和协议保持。正常Overlay层身份属性仅按已核实内核格式规范化，不移植旧inode句柄，顶层真实身份保持；嵌套Overlay UUID/未知语义或index/NFS导出未关闭时拒绝。新v5原生预根挂载显式禁用这些额外特性，旧版本挂载脚本不变。本地后端、前端通过；系统专用夹具授权追加轮通过后，新v5候选正常回写/独立新基础读回/同原LV根启动、后续普通boot不重放及A入口/丢响应原键续查分别限定通过；嵌套Docker层仍保留并拒绝。真实基础部分写入/基础已核实后的部分清理SIGKILL、各一次普通boot不重放及两类异常生产A只读对照已分别限定通过；失败原卷保持未挂载/未修复，原任务/点/UUID与完整原卷SHA在后续启动不变。故障只在新测试ROM对子进程注入，生产guard没有故障开关。物理断电、正式原生包、内嵌Docker层、完整A/M5与外层另验，详见[F4d账](product/storage-production-20261130/M4/maintenance-commit/README.md)。

库存另外保留内部全局沙箱任务归属，即使原 LV 缺失也不能从旧沙箱入口格式化另一来源或执行旧维护。通用同池卷操作只授权自己的 LV/文件系统；thin 池分配不遍历修改既有子卷。原生 LVM 会话通过仅供卷工作流设置的私有命名空间绑定已核实的池和卷，允许共享 PV 的元数据操作，但禁止重新初始化 PV/VG/池；根卷保护不解除。

根恢复点复用 recovery/SystemPoints 的外部意图、LVM 固定会话及独立密封 guard。根专用解除核对 canonical RootStore、实际根与唯一 tpool 依赖，按精确内核 UUID 先池后原卷；通用卷仍使用原协议。RootService 复用签名/任务引擎，绑定原根任务、启动、精确点和基础摘要，专属创建/核对/删除及正常恢复已接生产共用 A 页面。恢复通过版本化不可变预根入口，在挂载原卷前复制差异、同步和全量读回，保留其它点的 origin；不使用会破坏兄弟点关系的 thin merge。外部恢复意图不随根内容回退，实际新 boot/原 LV/FS/基础核实后才对账，只清理所选点；清理部分失败保留根已核实事实，只有独立签名清理任务可再执行，不重放恢复或重启。

新根点只在创建前后核实可信的实际运行 backend/guard/服务/Web 与开机链接一致时保存独立 runtime 证明，文件系统一致性与管理恢复能力分别表达；历史点不能借用当前安装版本补证明，保留内部 UUID 归属但禁止恢复。显示由按需后台批量核实，GET 只读保留显示快照。专属 VM 的原点创建/删除、worker丢失、正常恢复/真实启动/未知受理及独立清理分别留证；清理异常的生产浏览器、一次独立清理及后端重启已限定通过；实际根复制中断的限定隔离、退出及解除关联已分别验收；重置/系统专用v5回写及对应进程中断保护已在专属VM限定验收，不代表完整 A、使用方连续性或正式包已支持。最新范围见开发账本，外层未部署。

当前已确认设计、代码接缝、生产缺口、测试环境及下一阶段开发提示词集中在
[存储开发交接](product/storage-development-handoff-20261130.md)。其中对新卷、根沙箱和启动控制的
描述包含尚未接入的目标，实际支持范围应以当前代码与真实环境验收为准。

## 预览与验证资料

`web/src/design/` 和独立 Vite 配置提供设计预览，正式构建入口为 `web/src/main.ts`。
仍在使用的浏览器检查脚本保留在 `docs/product/ui-design/`；历史输入与验证记录放在
`docs/archive/evidence/`，其中的设备状态只代表记录时刻。


2026-12-03原生包验收补充：实际配置/UUID字节保持不证明根挂载仍可达。专属COW实证旧block-mount默认prerm经fstab stop可失去/overlay及/rom入口，随后启动的/overlay白化会使根资格安全关闭。四包lab安装器在任何来宾修改前拒绝已知危险或未知停止协议，不自动改配置/脚本或补mount；这是部署安全门禁，不是普通存储或新根功能的替代实现。新包根资格须走不可变工件/manifest/base-generation与实际启动独立验收；该条记录时未通过，后续Q3限定结果另记；P2普通迁移及P3原生Docker启动限定通过另记。详见[根资格分账](product/storage-production-20261130/M5/consumer-continuity/root-package/README.md)。

2026-12-03 Q3所属层补充：原生包通过新的offline opkg树集成到不可变工件，不在已运行旧根触发危险prerm。仅新空白基础FS预制其初始代次，原GPT/引导与全部来源保持。现有静态thin toolbox按argv0提供metadata estimator，固件stage补相对入口，冲突写前拒绝；不实现另一估算器、不修改七文件启动清单或放宽根/卷保护。实际原生Docker默认目录self-bind会使基础根来源不唯一，沙箱正确关闭；经既有Docker模块将空运行时迁到独立通用卷并核实/切换/原生stop释放该bind后，根来源才可核实，不接受识别例外。正式SDK新工件上的真实根开启、两点/选点恢复、退出/原卷重新开启及独立同容器启动分别限定通过；在线旧包升级、LightHost配套运行时/Incus实样、复制中断、新包重置/回写组合及完整A仍另验，见[Q3证据](product/storage-production-20261130/M5/consumer-continuity/root-package/q3/README.md)。
