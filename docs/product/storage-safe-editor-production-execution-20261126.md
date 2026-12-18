# 安全硬盘调整生产实施记录

基线：`4c725dd` 原型；实施计划见 [DS01–DS05](storage-safe-editor-production-milestones-20261126.md)。当前分支 `af/3d0a-disk-ui-impl`；目标为 `root@192.168.30.7` 虚拟机。生产候选版本已部署到目标机；前端 `b406a36`，后端 `74aa927`，热插拔协议 v3。DS01–DS05 已通过本轮约定验收。

## 阶段状态

| 阶段 | 当前结果 | 有效证据 |
| --- | --- | --- |
| DS01 | 阶段自检通过 | [后端测试](ui-design/storage-editor-production-20261126/DS01/backend-test.txt)、[VM 真卸载](ui-design/storage-editor-production-20261126/DS01/vm-prepare.json) |
| DS02 | 阶段自检通过 | [后端测试](ui-design/storage-editor-production-20261126/DS02/backend-test.txt)、[VM 零写入预览](ui-design/storage-editor-production-20261126/DS02/vm-preview.json) |
| DS03 | 第 3 次优化后通过 VM 普通 EXT4 合成执行；归属实测仍在 DS05 | [VM 完整执行](ui-design/storage-editor-production-20261126/DS03/vm-apply.json)、[后端回归](ui-design/storage-editor-production-20261126/DS03/backend-test.txt)；历史： 首轮失败：`ui-design/storage-editor-production-20261126/DS03/round-0.stderr`（历史产物，已清理）：测试辅助程序动态链接无法在 OpenWrt 运行，保护检查拒绝执行；已修复，保留失败证据 |
| DS04 | 浏览器 16 组、123 项 Web 测试、类型检查与生产构建通过（1 次优化） | [浏览器记录](ui-design/storage-editor-production-20261126/DS04/review.json) |
| DS05 | 第三次优化后通过；真实业务、页面、回归与受控重启均完成 | [真实业务](ui-design/storage-editor-production-20261126/DS05/round3/live.json)、[最终页面](ui-design/storage-editor-production-20261126/DS05/views-final/views.json) |

## DS01 已验证内容

- 后端返回签名、短时有效且绑定原身份和布局的准备结果；单独预览确认正常卸载，失败不能进入可编辑状态。
- `/proc` 检查进程文件句柄、工作目录、映射文件和其他挂载命名空间；权限 / 读取失败视为未知。范围校验复用 writeguard，保留系统、swap、holders、归属和应用保护。检查会在写入前重复，不声称能永久排除主机上任意特权软件的并发写入。
- 系统盘要求显式独立范围；原始 GPT 与所有内核分区数量、位置和 PARTUUID 交叉核对。已有整盘 EXT4 继续保留文件挂载，不能视为空盘编辑。
- 推荐目录接回 NAS 生命周期的同一命名规则；安装信息只有明确 ENOENT 才视为 LightHost 未安装，其他读取错误独立展示失败。
- 专用登记镜像 `/dev/loop38` 的卸载前后 GPT、EXT4 UUID、fstab 和测试文件校验和一致。验证后仍未挂载，未自动撤销卸载。此镜像结果不是物理硬件证据。

## DS02 已验证内容

- 普通同盘计划采用有限逻辑操作（delete / create / format），指定整数字节 / 扇区；未来分区使用逻辑范围而非伪造 inventory ID。
- 删除依赖、实际保留范围、最低容量、对齐、越界、重叠、重复目标、预计编号、目录冲突及准备状态均在写入前检查；原独立请求的同盘冲突限制未移除。
- 应用 / 主机用途规划只传逻辑容量给现有归属模块；实际节点尚不存在时不进行所有者交接。缺能力、未安装、未接收均拒绝，不扩充 Incus 内部卷操作。
- 专用登记镜像 `/dev/loop39` 的旧 64 MiB 分区可预览删除后新建 32 MiB 和 16 MiB，预检后原 GPT / UUID / 文件 / fstab 不变。两个新分区都明确依赖删除，编号为预计 1 / 2。

## 当前限制与后续验证

- 调整仅开放已验证 GPT 和经保守探测的空白盘；MBR、未知签名 / 未识别元数据不自动转换。已有整盘 EXT4 的保留挂载不受此限制。
- 无法检查所有进程使用信息、归属不明或热插拔保护版本不匹配时拒绝执行；不自动停止应用，不强制或懒卸载。
- DS03 多分区真实写入已通过，DS04 原型对照与请求检查已通过。DS05 已完成候选版本部署、五用例覆盖、重启与相关回归；归属交接的新增组合仍禁用并登记，不以领域单测代替实测。
- 物理硬盘、断电、热拔插等后测仍按原计划保留。

## DS04 已验证内容

- 生产 Vue 组件对明确标记的 API 模拟完成 16 组 Playwright 检查；无页面异常。该结果不代替真实后端验收。
- 完整准备 / 删除 / 多分区 / 统一核对流程，未确认前只有已授权卸载，无提前布局写入；返回、连续三次静默刷新、重新挂载失效、系统保护、能力缺失和未安装 LightHost 检查通过。
- 1440 / 390 / 360 明暗主题与冻结原型成对截图、抽屉几何、单一对话框、焦点和滚动恢复通过。首页沿用原 DiskItem，默认三块、展开其余、居中轻弹窗及旧格式化入口交接通过。
- 123 项 Web 测试、相关全部 storage / RAID / NAS / SMART / service / server Go 测试、vue-tsc 与生产 Vite 构建通过。构建产物位于 SSD，设计源文件保持冻结。

## 待补充支持登记

| 范围 | 当前处理 | 后续归属与完成条件 |
| --- | --- | --- |
| 新建 LightHost 管理卷并同时交接主机存储的组合用途 | 显示未接入原因并禁用；未安装时跳过新建 LightHost 选择 | LightHost 管理卷接收模块提供生产交接，再做组合故障停止与实际卷验收 |
| 普通文件区内新建 / 独立新建 LightHost 管理卷 | 原型保留，生产新增路径禁用 | 管理卷模块接入，不能以通用卷直接修改 Incus 所有卷 |
| 沙箱卷、MBR 调整、未知文件系统 / 元数据转换 | 明确未支持，不视为空盘 | 对应模块实现、保护与迁移验证后开放 |
| 物理盘掉电、热拔插、各控制器分区重读 | 本轮不计通过 | 业务完整后使用已确认物理测试盘验收 |

## DS05 真实验收与优化记录

只编辑本轮新建登记的 128 MiB 文件镜像；保留成功样本供人工复查。失败样本通过正式 Loop 的解除 / 删除 API 清理，任务历史保留；没有按复用的 loop 盘符删除来源。

| 轮次 | 实际发现 | 处理与证据 |
| --- | --- | --- |
| 初检 | 部署脚本沿用 TCP 3038，而 VM 使用私有 HTTP socket | 已自动恢复旧前后端与保护组件；[部署初检](ui-design/storage-editor-production-20261126/DS05/deploy.txt) |
| 优化 1 | 正式构建把 BigInt 指数转换成 Math.pow，打开创建表单渲染失败；HTTP LAN 无 randomUUID | 改用整数乘法和 getRandomValues，增加正式 es2015 变换回归测试；此时无布局写入；[失败记录](ui-design/storage-editor-production-20261126/DS05/round-1-live.json) |
| 优化 2 | 预持有的 O_EXCL 句柄与 mke2fs 自身检查冲突 | 真实任务完成分区后在格式化前拒绝，没有继续挂载，明确部分完成；[失败任务](ui-design/storage-editor-production-20261126/DS05/round-2-live.json) |
| 优化 3 | 修复锁的归属，并隔离 LuCI 主题对语义 header / 标题的全局样式 | mke2fs 自身使用独占打开，维持单个 -F，不以 -FF 跳过忙设备检查；真实多分区、旧区格式化、重排、轻量挂载均成功；[最终业务](ui-design/storage-editor-production-20261126/DS05/round3/live.json) |

原生独占行为核对 [e2fsprogs v1.47.0 mke2fs](https://github.com/tytso/e2fsprogs/blob/v1.47.0/misc/mke2fs.c) 与 [unix_io](https://github.com/tytso/e2fsprogs/blob/v1.47.0/lib/ext2fs/unix_io.c)。另以真实挂载命名空间验证：活动 namespace 拒绝、无进程的保留 namespace 拒绝，mke2fs 通过固定描述符仍拒绝忙文件系统且 UUID 不变，释放 namespace 后才通过空闲检查。见 [内核实测](ui-design/storage-editor-production-20261126/DS05/namespace-native-mkfs.json)。

### 五类用例矩阵

| 场景 | 结果 / 边界 | 验证依据 |
| --- | --- | --- |
| 系统盘独立普通范围 | 实机整盘调整拒绝；系统 / 引导保护与限定独立范围、保留原始 GPT 用隔离领域夹具验证。VM 系统盘缺可靠硬件身份，不越过保护强做布局写入 | DS01 / DS02 系统范围测试、DS05 实际拒绝；运行中物理系统盘的分区重读留待后测 |
| 旧盘重新分配 | 真卸载 → 删除方案 → 新建替换 → 一次确认任务；邻分区起止扇区、PARTUUID、EXT4 UUID 与文件 SHA256 保持 | DS05 round3：替换第一分区，保留第二分区 |
| 卸载后自动 / 手动挂载 | 后端推荐目录、手动 /mnt 目录均真挂载；移动端暗色轻量弹窗完成卸载 / 重挂 | UUID、原文件 SHA256、实际挂载及正式任务 |
| 空白盘创建分区 | 实际 LuCI 页面安排 32 MiB + 16 MiB，确认前 0 次布局写入，最终 1 个任务；全部表变更、全部格式化后才挂载 | 最终确认截图：`ui-design/storage-editor-production-20261126/DS05/round3/actual-blank-final-review.png`（历史产物，已清理）、任务完整步骤；该业务截图发生在最终主题隔离前，视觉以 views-final 为准 |
| 已格式化未挂载 | 保留文件挂载，UUID / GPT / 文件不变；另验证主动格式化未挂载旧分区，旧 UUID 禁用、新 UUID 配置且邻分区保持 | 正式 EXT4 与 editor API、读回及文件哈希 |

额外通过：真实打开文件阻止准备；取消预检 GPT / UUID 不变且保持卸载；重挂后旧 ready 拒绝；相同 key 返回原任务。领域故障注入覆盖删除、节点、格式化、配置失败与未知状态，DS05 第二次优化还提供真实部分失败的停止证据，不承诺存储操作自动回滚。

### 页面与交付检查

- 桌面 / 手机明暗色最终页面 16 组、32 张截图，无页面异常，无越权写请求；首页原 DiskItem / 默认三块 / 展开、居中轻弹窗、四工作区、池与卷、原 RAID 详情、任务及 SMART 正常。最终目录为 [views-final](ui-design/storage-editor-production-20261126/DS05/views-final/views.json)，较早 views 只保留自动只读检查历史，视觉已由最终检查替代。
- 125 项相关 Web 测试、完整 storage / guard / RAID / NAS / SMART / service / server 回归通过；生产类型检查和构建通过。ops 测试覆盖新旧部署调用、前后端 / guard / hook 的成套安装与失败恢复、web-only 边界。
- 正式 Docker / LightHost / Loop / RAID 只读契约返回通过。此项不宣称已验证新增 Incus 业务；通用页面仍不可直接管理其内部卷。
- 后端、前端和守护脚本部署哈希均已核实；部署回退与磁盘失败停止分别记录，磁盘修改不执行自动回滚。

### 受控重启结果与复查入口

首次延迟命令因 VM 未提供 nohup 而没有执行，没有误记成功。改用系统原生 reboot 后，boot ID 已变化；镜像自动关联，所有本轮最终 UUID / 目录、文件 SHA256 与 fstab 原始哈希一致；14 个已完成任务逐一深比较一致，没有重放或改写。前后端、共享运行时、guard / hook 文件哈希重启后仍匹配。见 [新启动记录](ui-design/storage-editor-production-20261126/DS05/reboot-observed.json)、[业务与任务核对](ui-design/storage-editor-production-20261126/DS05/round3/live.json)、[安装产物](ui-design/storage-editor-production-20261126/DS05/post-boot-artifacts.json)。

- 正式测试入口：http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage
- 确认原型仍保留在 5180；没有改写上游 worktree 或已确认首页原型。
- 成功样本名称：DS05 safe editor VM acceptance，登记 ID `069d57fd2e426a4fd674db33d14ed2c8`；在“更多 → 文件虚拟磁盘（Loop）”查看。重启前为 `/dev/loop47`，重启后按登记身份重新发现，不能按旧盘符操作。
- 成功样本保留两个 16 MiB EXT4 分区，目录 `/mnt/qs-ds05-069d57fd-one-manual`、`/mnt/qs-ds05-069d57fd-two`。初始 32 MiB / 16 MiB 经本轮受控格式化 / 删除重排成为这个实际结果。
- 本轮失败空白样本已通过正式 API 清理，失败任务历史仍保留。namespace 内核夹具没有写用户磁盘，不修改其他既有测试样本。
- 现有系统盘的根、引导保护已拒绝验证；VM 不具备可靠硬件身份，未尝试越过保护。物理盘分区重读、控制器、热拔插、断电等仍待业务完成后的独立硬件验收，不计作本轮实测通过。

## 首页分组标题补正

用户后续反馈并已复现：系统根目录、已挂载磁盘、RAID设备三个 h3 被 LuCI 附加内边距 / 背景，实际52px高并右缩20px，未达到原型24px、零额外缩进。此前页面验收遗漏这个尺寸检查。本次仅隔离生产标题样式，设备归属 / 排序和存储业务不变；实际桌面 / 手机明暗色12个标题对照通过，前端已部署，后端不重启。见 [专项记录与截图](ui-design/storage-home-groups-20261126/acceptance.md)。
