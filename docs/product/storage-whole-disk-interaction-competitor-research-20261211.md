# 整盘重规划交互：竞品研究与 Quickstart 建议

日期：2026-12-11。本文聚焦已有分区磁盘的整盘重规划，回答如何让用户直观完成“保留哪些分区、释放哪些空间、再创建一个或多个分区”。资料只采用厂商官方文档、官方手册或官方源码；建议是对 Quickstart 的产品推断，不代表参考厂商对本项目的背书，也不扩大现有后端能力。

## 1. 当前问题

当前原型可以完成任务，但把一个用户目标拆成了过多底层判断：

1. 用户先在长列表里逐个选择“保留/删除”；同一分区的名称、容量、格式、处理方式和结果说明重复占据大段空间。
2. 删除选择与空间再分配分居上下两段，必须滚动后才能看到结果。
3. 已经释放出 682.67 GiB，下一段却默认显示“新建分区数量 0”，形成“空间已经释放、但没有下一步”的断点。
4. “方案中待删除”“尚未应用”等系统状态多次重复，但缺少一句直接描述最终结果的人话摘要。
5. 卸载、删除、格式化、挂载被过早暴露成用户需要编排的步骤。它们是系统执行顺序，不应成为普通用户的主要决策对象。

核心问题不是能力过多，而是页面以“操作清单”为主语；用户真正关心的是“调整后硬盘会变成什么样”。

## 2. 成熟产品采用的交互模式

### 2.1 Windows 磁盘管理：从未分配空间进入，默认使用全部容量

Windows 磁盘管理在整盘图中直接区分分区与未分配空间。初始化新磁盘后，用户在未分配空间上进入 New Simple Volume 向导；容量默认使用整块可用空间，用户只有需要保留空间给其他卷时才输入较小值，文件系统通常默认 NTFS。

可借鉴：

- 操作入口属于具体空间，而不是先进入一个抽象的整盘任务。
- 最常见选择采用完整容量作为默认值，减少“0 个分区/0 容量”的空状态。
- 新建、扩容、缩小等是上下文操作，不把所有能力同时铺开。

不照搬：Windows 的操作大多按单个卷即时执行，不适合 Quickstart 需要一次核对多项破坏性变更的整盘方案。

来源：

- [Microsoft：Overview of Disk Management](https://learn.microsoft.com/windows-server/storage/disk-management/overview-of-disk-management)
- [Microsoft：Initialize New Disks](https://learn.microsoft.com/windows-server/storage/disk-management/initialize-new-disks)
- [Microsoft：Extend a basic or dynamic volume](https://learn.microsoft.com/windows-server/storage/disk-management/extend-a-basic-volume)

### 2.2 macOS Disk Utility：磁盘图本身就是选择和编辑界面

Disk Utility 在分区图中选择分区，通过加减按钮创建或删除；用户可以输入容量，也可以拖动控制点调整。已有数据量与剩余空间直接表达在图形中。删除后先点 Apply，再阅读 Partition Device 对话框中的影响并确认。

可借鉴：

- 不另做一张逐分区表单；点击图形分区即选择对象。
- 选择、增删、调整容量与预览保持在同一视觉上下文。
- 图形变化先表达“将来的结果”，危险操作在 Apply 时统一确认。

不照搬：饼图适合桌面圆盘界面，但不利于精确表达连续地址、相邻空闲区和小分区；Quickstart 应继续使用线性分区条。

来源：

- [Apple：Partition a physical disk in Disk Utility on Mac](https://support.apple.com/guide/disk-utility/partition-a-physical-disk-dskutl14027/mac)
- [Apple：Disk Utility User Guide](https://support.apple.com/guide/disk-utility/welcome/mac)

### 2.3 GNOME Disks：先选物理设备，再围绕所选区域显示局部工具

GNOME 的官方帮助说明，用户先从左侧选择物理设备，右侧给出该设备卷和分区的视觉分解及相关工具。格式化流程只要求选择文件系统类型、名称，随后进入确认；危险提示聚焦“当前选中了哪块设备”。

可借鉴：

- 整盘图负责建立全局位置感；详细信息只服务于当前选中区域。
- 高级属性按局部任务展开，不在整盘规划首屏持续展示。
- 危险提示应强调目标身份，而不是堆叠通用警告。

不照搬：GNOME Disks 更偏单项操作工具，不提供完整的多操作未来状态编辑器。

来源：

- [GNOME Help：Manage volumes and partitions](https://help.gnome.org/gnome-help/disk-partitions.html)
- [GNOME Help：Wipe everything off a removable disk](https://help.gnome.org/gnome-help/disk-format.html)
- [GNOME Help：Adjust the size of a filesystem](https://help.gnome.org/gnome-help/disk-resize.html)

### 2.4 Cockpit Storage：一个任务对话框完成创建、格式化和挂载

Cockpit 官方源码的创建分区对话框把名称、挂载点、文件系统、容量滑块、加密等放在同一任务中，主操作直接区分“Create and mount”和“Create only”。当设备正在被文件系统、LVM、RAID、Stratis 或 Btrfs 使用时，阻塞信息会列出占用对象和位置。

可借鉴：

- 普通路径默认完成“创建并挂载”，避免创建后再让用户寻找挂载入口。
- 文件系统、挂载点等与新分区绑定，在选中新分区后局部编辑。
- 能自动处理的挂载步骤由系统执行；不能处理的占用才作为明确阻塞项。

不照搬：把全部字段同时放进主页面会重新造成拥挤；Quickstart 应默认 EXT4 和自动挂载，只在展开项中显示其他文件系统、EXT4 日志和高级挂载选项。

来源：

- [Cockpit 官方源码：format-dialog.jsx](https://github.com/cockpit-project/cockpit/blob/main/pkg/storaged/block/format-dialog.jsx)
- [Cockpit 官方源码：dialog.jsx](https://github.com/cockpit-project/cockpit/blob/main/pkg/storaged/dialog.jsx)
- [Cockpit Docs：storaged](https://docs.cockpit-project.org/cockpit-guide/latest/guide/feature-storaged.html)
- [Red Hat：Managing partitions using the web console](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/8/html/managing_file_systems/managing-partitions-using-the-web-console_managing-file-systems)

### 2.5 Synology Storage Manager：首次使用走推荐路径，复杂参数后置

Synology 首次进入 Storage Manager 时用向导串联存储池和卷；创建卷时选择容量与文件系统，最终 Apply。容量支持 Max 快捷选择；官方说明单卷与多卷的用途，但推荐文件系统和常用路径有明确默认值。旧版 DSM 还明确区分 Quick 与 Custom：Quick 为初学者自动优化容量与性能，Custom 才开放 RAID 类型和容量等高级选择。

可借鉴：

- 普通用户先得到一个推荐结果，只有主动调整时才进入自定义。
- “全部容量”是显式快捷动作；创建多个对象属于可选需求。
- 引导围绕使用结果，而不是要求普通用户先理解所有技术层次。

不照搬：Quickstart 的普通 EXT4 分区不应被强迫经过“池 → 卷”模型；Synology 的 RAID、SHR 和 Btrfs 能力不能映射为现有能力承诺。

来源：

- [Synology：Storage Manager Quick Start Guide](https://kb.synology.com/en-global/DSM/tutorial/Quick_Start_Storage_Manager_admin)
- [Synology：Create a Volume](https://kb.synology.com/en-us/DSM/help/DSM/StorageManager/volume_create_volume?version=7)
- [Synology DSM 6：Create a Volume（Quick / Custom）](https://kb.synology.com/en-au/DSM/help/DSM/StorageManager/volume_create_volume?version=6)

### 2.6 KDE Partition Manager / GParted：编辑未来状态，统一应用，应用前可撤销

KDE Partition Manager 的磁盘图可直接选中分区；界面同时维护未来布局和待执行操作。调整后图形立即显示应用后的结果，但磁盘尚未改变，用户可以逐项 Undo、Clear 或退出。Apply 才统一执行并确认。GParted 同样把未分配空间同时显示在图形区和列表区，并按顺序应用待执行操作；需要卸载的限制由操作资格处理。

可借鉴：

- 规划阶段只编辑未来状态，任何点击都不立刻破坏数据。
- 主界面持续显示“调整后会怎样”，而不是以长任务列表代替预览。
- 应用前可撤销；应用时显示顺序和进度。

不照搬：专业分区工具把待执行操作、技术日志和全部命令常驻显示，这对 Quickstart 普通用户过重。首页只需一句结果摘要，逐项任务放到最终确认或执行详情。

来源：

- [KDE Partition Manager：Using KDE Partition Manager](https://docs.kde.org/stable_kf6/en/partitionmanager/partitionmanager/usermanual.html)
- [KDE Partition Manager：Resizing a Partition](https://docs.kde.org/stable_kf6/en/partitionmanager/partitionmanager/howto-resizepartition.html)
- [KDE Partition Manager：Command Reference](https://docs.kde.org/stable_kf6/en/partitionmanager/partitionmanager/reference.html)
- [GParted Manual](https://gparted.org/display-doc.php?name=help-manual)

## 3. 建议采用的组合模型

没有一个竞品可以原样照搬。适合 Quickstart 的组合是：

1. **macOS / KDE：**线性磁盘图既是选择面，也是未来状态预览。
2. **Windows / Synology：**默认给出“使用全部可用空间创建 1 个分区”的推荐结果。
3. **Cockpit：**创建后默认格式化并挂载，技术选项渐进展开。
4. **KDE / GParted：**所有破坏性变化先成为可撤销方案，最终一次应用。

产品原则应从“安排操作”改成“设计结果”：

- 用户只回答保留什么、空出的空间分成几块、是否接受最终结果。
- 系统负责计算连续空间、对齐、卸载顺序、格式化、挂载和持久化配置。
- 系统无法安全自动处理的所有者或占用，才升级为用户必须处理的阻塞项。

## 4. 推荐的一屏规划交互

### 4.1 首屏只提供三个意图

进入“重新规划整块硬盘”后，在当前布局图下提供：

- **使用未分配空间**：不碰已有分区；有空闲区时默认推荐。
- **释放部分分区并重新分配**：点击现有分区选择释放；对应当前 SDD 场景。
- **清空并重新规划整盘**：危险快捷方案，需要单独确认，不作为默认状态。

这三个意图互斥。选定后仍在同一页编辑，不进入新的长向导。

### 4.2 直接在分区条上选择保留或释放

线性分区条保留现有视觉风格：

- 默认所有原分区均为绿色“保留”。
- 选择“释放部分分区”后，点击分区即可在“保留 / 释放”之间切换。
- 待释放分区使用红色斜纹或浅红底，并直接标记“将删除”；无需再为每个分区铺一组按钮和解释。
- 系统区、LightHost/应用管理区等不可直接修改的区域显示锁，并在点击后说明所有者和释放入口。
- 分区格式、挂载点、已用空间等详细信息由点击后的轻量浮层或折叠区显示。

### 4.3 删除选择与新建方案放在同一视口

一旦选择释放分区，系统立即把相邻释放区与原未分配区合并为可规划范围。每个连续范围紧邻显示一个紧凑控制：

- 默认：`创建 1 个普通分区 · 使用全部 682.67 GiB`。
- 快捷数量：`1`、`2`、`3`、`自定义`；不允许默认停在 0。
- 数量大于 1 时才显示相邻容量滑块；拖动边界并实时显示容量。
- `按用途规划`作为次级入口，才展开应用存储、LightHost 主机存储等用途数量。
- 选择某个新分区后再展开名称、格式、挂载点；默认 EXT4、自动挂载，其他文件系统与 EXT4 日志开关进入高级选项。

原有对齐与连续区限制保持不变，但由系统计算，不要求用户理解扇区或 4 MiB 对齐。

### 4.4 同时保留“当前布局”和“调整后布局”

建议用两条紧凑线性图，而不是一条图加长列表：

```text
当前     [ sdd1 341.33 ][ sdd2 341.33 ][ sdd3 341.34 ]
调整后   [ sdd1 保留   ][ 新分区 682.67 · EXT4       ]
```

页面底部固定一句摘要：

> 保留 sdd1；释放 sdd2、sdd3；创建 1 个 682.67 GiB EXT4 分区并挂载。

旁边只保留“撤销更改”和“核对并应用”。专业用户需要的任务序列进入“查看执行详情”。

### 4.5 最终确认只回答风险，不重复配置

确认页展示：

- 明确的硬盘身份、总容量和调整后布局。
- 会删除的分区及数据量；会保留的分区。
- 将自动卸载和恢复挂载的路径。
- 阻塞项、服务影响和不可逆边界。

不要再次展示可编辑的分区数量、容量和格式；需要修改时返回规划页。只有“清空整盘”这种高风险预设需要再次输入硬盘名称或完成等价的强确认。

## 5. SDD 案例的目标交互

当前案例希望保留 sdd1，释放 sdd2 和 sdd3，并利用 682.67 GiB：

1. 用户选择“释放部分分区并重新分配”。
2. 在顶部图中点击 sdd2、sdd3；二者立即变为“将释放”。
3. 下方自动出现推荐结果：`创建 1 个普通分区 · 682.67 GiB · EXT4`。
4. 调整后图立即显示 `[sdd1 保留][新分区 682.67]`。
5. 若用户要两个分区，只需点 `2`，再拖动中间边界；无需先把数量从 0 增加。
6. 点击“核对并应用”，确认页说明将删除 sdd2/sdd3、创建并挂载新分区；确认后系统执行。

普通路径应在一个页面、一次最终确认内完成，不再要求用户在两个相距较远的区域理解同一方案。

## 6. 安全与业务正确性不能因简化而下降

交互简化不等于减少后端保护。应用前仍应按顺序执行：

1. 重新读取磁盘与挂载状态，验证方案没有过期。
2. 检查文件占用、系统区和管理所有者。
3. 自动卸载受影响文件系统；任何必要卸载失败时，在改分区表前停止。
4. 再次验证目标磁盘身份、连续空间和对齐。
5. 删除、创建和格式化分区。
6. 挂载新分区，恢复保留分区的原挂载，并写入 OpenWrt 持久化配置。
7. 逐项反馈成功、失败和可恢复动作。

规划阶段不实际卸载，也不修改磁盘。用户不需要先手工卸载全部文件系统；只有自动卸载失败、文件系统仍繁忙或区域由其他模块管理时，页面才给出具体对象和下一步。

## 7. 验收标准

- 初始进入整盘规划不会默认选中任何删除操作。
- 当前 SDD 案例在不滚动或少量滚动的同一视口内可完成：选择 sdd2/sdd3、看到 682.67 GiB 推荐方案、预览最终布局。
- 释放空间后默认创建 1 个普通 EXT4 分区，不出现“分区数量 0”的断点。
- 用户可在 1、2、3 个分区间切换；两个及以上分区可拖动相邻边界，结果持续满足对齐要求。
- 非连续释放空间不会被错误合并；每个连续范围独立规划。
- 系统/应用/LightHost 等管理区域不可直接删除，并能定位正确管理入口。
- 最终确认清楚区分保留、删除、新建、卸载和恢复挂载；返回修改不会丢失方案。
- 应用前任何占用或卸载失败均不会进入删除分区阶段。
- 单分区详情中的格式化、卸载、删除、挂载流程保持原有局部能力，不被整盘规划替代。
