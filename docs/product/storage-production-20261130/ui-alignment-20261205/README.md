# A版生产UI交互对照与整改

> 最新：用户授权追加1轮已通过，修复Argon全局danger important覆盖；ca9e8b92已仅Web部署30.7。实际安装磁盘68项/20图、创建卷52项/8图通过，另12项CSS夹具单独通过；40文件与原保护证据读回一致、0存储apply/重启。原型5181仍运行。下方“停止/待追加”为历史；[本轮诊断、实现、安装及对照](extra1/README.md)。本项完成不等于全部A完成。

2026-12-05，用户要求先提交既有代码，再在127.0.0.1:5181启动原型、对齐生产磁盘管理。开始时工作区干净，原生验收已提交87f5e9a5。原型健康检查owner为本工作树docs/product/ui-design，mode=vue-design-built，PID4105，监听仅127.0.0.1:5181；未停止5180或其它预览。原型入口`/storage?tab=disks&review=pools&identity-scene=a&presentation=1`。

## 有限任务与验收

| 里程碑 | 需求 → 原型 → 生产接缝 | 验收目标与状态 |
| --- | --- | --- |
| U1 整盘/分区/文件识别与返回 | StorageDiskFlow/Overview/ResourceOverviewPrototype → 生产index.vue、StorageDiskOverview、StorageResourceOverview及StorageDiskList | 整盘独立身份/容量/型号/分区行；文件使用条与真实目录；单一底栏主操作；选中整盘/分区反馈、逐级返回/焦点/滚动；desktop480px/mobile全宽。当前安装68项/20图通过（本轮含样式及关闭边界） |
| U2 规划退出与来源保持 | 原型底部两项退出确认/取消保留草稿 → 原StorageDiskEditor、editor/inspect/plans | 普通GPT与重建GPT共用底部确认、inert背景、取消恢复焦点/草稿、放弃回到来源；仅原只读预检、无apply。当前安装68项/20图通过（本轮含样式及关闭边界） |
| U3 其它工作区与后续部署 | A池/卷、RAID、任务及首页轻弹窗 → 各既有组件/原API | 存储池创建卷对齐、52项/8图通过；其它工作区差异分账。用户授权追加后当前安装120项/28图通过，另12项CSS夹具单独通过，不把本轮替代完整A、真实写入或根沙箱资格 |

每个门禁最多3轮，出现新增产品语义先补设计人工确认。此次修正只对齐已确认设计，不增加业务协议、忽略继续或自动写入。后端、RAID请求及系统/根/Incus保护保持原领域实现。

## 已复现差异及实现

[基线8图](baseline/review.json)使用当前真实30.7与冻结原型，分别desktop1440/mobile390：

- 原生产整盘点击后仍显示“分区与空间详情 / 系统保护”，缺硬盘概览身份、实际分区行的FS/挂载/用量；新增独立整盘投影，不把整盘/分区/FS混成一个详情。
- 原生产440px详情，原型480px；主操作在滚动内容中、底栏仅关闭。磁盘流程统一480px/mobile全宽，原卷/沙箱/全局抽屉维持其既有流程。
- 原生产分区只有容量dl/更多操作，缺细使用条、可复制目录、折叠维护；对齐已确认资源详情层次，未知用量保持未知，受保护区保留查看但没有写主操作。
- 原生产整盘没有aria-pressed/整盘已选中，分区缺已选中反馈；已统一地图与身份选择，整盘未分配两处入口共用wholeUnallocated，外来/受管结构不当空盘。
- 原生产子详情返回即关整个侧栏，退出规划回列表；现保存原资源、焦点与滚动，只恢复原详情；设备消失时保留stale并停写。
- 普通GPT退出确认过去位于滚动体，而重建GPT才用底部确认；现共用底部两项确认，取消继续编辑且恢复触发按钮/滚动，不写布局、不重新挂载。

原型使用示例容量/序列号；30.7使用真实匿名盘。LuCI全局未设密码提示、设备数量和后端拒绝原因不是视觉差异而伪造/隐藏。只读资格未知时继续显示真实受限原因。

## 本轮分账

R1发现受保护区缺挂载目录，同时验收脚本错误要求系统区具备普通文件用量条；补显示真实挂载并修正断言。R2整盘/文件/退出确认通过，取消退出后原footer按钮已销毁，焦点没有恢复；按实际重建DOM的稳定入口恢复。R3完成桌面1440/手机390、明暗四组合56项/20图，errors/blocked均空；原配置、任务、UUID及挂载表前后完全一致。前两轮失败图/报告原样保留。

前端测试209项通过；生产类型和构建通过。新增wholeUnallocated/FS父块投影回归用于防止把已有文件系统、受管子结构或受保护设备误当空盘。Go/后端未变，本轮不重复其测试；npm构建/检查全部通过SSD入口，构建输出显式位于SSD工作目录。候选以Playwright替换Web资产、连接原LuCI/真实API，不冒充已部署；允许原editor只读预检，所有存储apply/旧写接口均被拦截。设计、候选、安装后验收分别记账。

## 存储池创建卷补充（U3）

[原型/生产基线8图](secondary-baseline/review.json)确认原池抽屉440px/mobile全宽已一致，但选填提示、容量标题、滑块触控高度、挂载单选与字段间距仍偏离A。限定在原StorageVolumeOperation修正样式，复用原volumeBytes/operationIssue及stage；只把挂载选项的fieldset与说明区域分层，不改格式化、挂载、使用方语义。维护操作同步为原型的折叠行，复制目录取消LuCI代码块底色。

U3 R1图中容量标题已同行，但测试错误要求computed display必须是inline-flex（flex子项在浏览器会blockify为flex）；改为验证标题文本与数值的实际同一基线及间距。R2四组合52项/8图通过，人工复核发现旧全局label margin仍撑大表单，补局部margin与独立挂载fieldset后，R3四组合52项/8图通过，类型及生产构建通过。自动挂载目录没有后端预检事实时，保持“统一核对时显示后端生成的实际目录”，不显示原型演示路径。

## 完成范围与剩余对照

| 入口/需求 | 原型 → 生产/API | 本轮结论 |
| --- | --- | --- |
| 磁盘地图、整盘、分区/FS/范围 | StorageDiskFlow/Overview/ResourceOverviewPrototype → index、DiskList/DiskOverview/ResourceOverview → inventory | 已改并在真实匿名盘只读验证；完整空盘新入口只有共享投影单测，本机未清空盘造样本 |
| GPT准备/规划/退出 | StorageDiskManagerPrototype → 原StorageDiskEditor/PartitionPlanner → editor/inspect/plans | 原预检与规划共用，退出/取消/返回已验；本轮不重做格式化或apply |
| 创建通用卷 | StoragePoolsRefinement/VolumeMountFieldsPrototype → 原StorageVolumeOperation → lvm/plans、原任务入口 | 局部对齐及四组合候选检查；不提交待执行、不创建真实卷 |
| 池和已有卷/RAID | StoragePoolsRefinement/RaidWorkspacePrototype → 原StoragePools/RAIDWorkspace及各所属API | 池空卷与创建表单有真实基线；当前30.7没有已有卷/RAID，不伪造成功卡片，也不以历史验证代替本轮完整对照 |
| 根沙箱/维护、Docker/LightHost | 已确认沙箱/使用方原型 → 原StorageSandboxFlow/各Handoff领域客户端 | 生产模块和后端本轮未修改。30.7旧ROM/配置/runtime限制仍真实显示，正向整套UI另用既有专用VM证据及后续对照 |
| 首页轻弹窗、未知受理/部分失败/重启 | 已确认首页/任务/失败原型 → 原首页、PendingSubmission/Task及root API | 本轮未重复，仍是完整A后续专项，不计已通过 |

本轮交付不能表述为“全部A UI人工验收完成”；已有数据状态、权限/能力拒绝与原型样本不同应继续按实际显示，未核实/外来结构没有直接清空主操作，整盘普通调整仍进入原安全预检。后续按首页轻弹窗→已有卷/使用方→根恢复点/维护及任务异常分组对照，每组不超过三轮；新增产品语义继续先回原型确认。

## 复验入口

原型启动（已实际运行；不改变默认5180）：

```sh
rtk proxy env QUICKSTART_UI_DESIGN_HOST=127.0.0.1 QUICKSTART_UI_DESIGN_PORT=5181 bash scripts/ui-design.sh start
rtk proxy curl --fail --silent http://127.0.0.1:5181/health
```

生产入口`http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage`。浏览器脚本从/tmp私有会话文件读取认证，不在报告、命令参数或代码中保存认证值；缺会话时停止。先核对当前boot及只读资源事实，不能跨boot重放这里的预检/任务。

```sh
# 已安装Web；输出目录须不存在。两个脚本串行执行。
rtk proxy env QS_UI_OUT=<新磁盘证据目录> node scripts/ops/storage-ui-alignment-readonly.cjs
rtk proxy env QS_UI_OUT=<新池证据目录> node scripts/ops/storage-ui-pool-readonly.cjs
```

候选只多传QS_UI_ASSETS=<SSD生产构建/luci-static/quickstart>，不安装或伪造API。两个脚本拒绝存储写请求；磁盘脚本只允许既有editor预检，在内存安排删除后放弃，明确不点击应用。自然轮询逐组合等待，四上下文串行，不对VM做并发压力测试。预览、候选和安装后结果各自保存，不能合并成业务写入通过数。

最终源提交e7e1439c；U3最终构建后重新运行完整磁盘矩阵（predeploy-r1），56项/20图通过。U3 R3另52项/8图通过；该最终构建两项门禁共108项/28图，不与此前迭代重复累计。生产构建、类型检查通过；业务投影单测包括在209项Web测试中。

## 安装后关闭边界补核

第一次Web安装deploy由原安装器完成，40文件/模板版本/服务健康和原保护证据通过；installed-disk-r1旧矩阵56项/20图通过，但该矩阵未覆盖退出确认出现后的外部再次点击。人工源流程复核发现原型requestClose在exitOpen时只cancelExit，生产原路径会直接emit close。新增实际安装红验installed-exit-red精确复现：第11项后点击遮罩即退出，草稿丢失，errors/blocked仍空且apply为0。

修复仅让原StorageDiskEditor.requestClose在移除/退出确认中先取消对应确认，不关闭编辑器；显式“放弃修改并返回”仍是唯一放弃入口。扩展原四组合矩阵：桌面真实遮罩点击、手机关闭按钮，以及Escape均保留草稿/焦点，增加为64项（20图），并在最终候选/安装后分别核对。此补核属于安装门禁第2轮，第一轮结果与缺口保留，不把旧56项当完整通过。

补充修复源462395a8；predeploy-r2最终候选64项/20图通过，类型/生产构建通过。只修正关闭确认顺序，未改变方案、预检或写协议。初版e7e1439c的证据与第一套Web备份保留；最终以462395a8及安装后扩展矩阵为准。

安装第2轮功能检查：installed-disk-r2 64项/20图及installed-pool-r1 52项/8图全部通过，原保护证据保持。人工查看手机暗色退出图时发现LuCI原生footer/button样式污染：确认段文字右对齐、danger出现橙色底、inert主体未弱化；A原型为左对齐文字、右侧两项按钮、透明/面板危险按钮及弱化背景。安装门禁第3轮仅补diskEditor.css的本侧栏作用域，不改布局、签名、业务操作或前两轮代码。新增四组合真实计算样式断言，最终磁盘矩阵68项/20图；失败历史不重写。

## 上一轮收尾状态（按用户三轮上限停止，后由追加轮完成）

- **已部署代码**：e7e1439c + 462395a8。仅Web两次原安装器部署，各40文件逐项读回及4项保护检查通过；最新资产版本`0.18.1-test20261204a-ui-379ec513f5f9`。本轮后端/guard未改，旧Web/模板备份分别保留在`/root/quickstart-backups/ui-alignment-20261205-e7e1439c`及`...-462395a8`。
- **已安装验收**：[磁盘64项/20图](installed-disk-r2/review.json)、[创建卷52项/8图](installed-pool-r1/review.json)通过，无页面错误/被拦截写请求。116项/28图仅指这组安装后的功能范围，不包含所有A场景。
- **样式候选未部署**：[第3轮](predeploy-r3/review.json)在desktop light第11项后新增外观断言失败；失败图：`predeploy-r3/failure.png`（历史产物，已清理）中标题/说明左对齐、两按钮右对齐、主体弱化、关闭按钮无边框已生效，危险按钮仍橙底，具体原生覆盖规则待定位。新CSS候选未通过，deploy-r3未创建，不在30.7安装。
- **原型**：127.0.0.1:5181 PID4105仍运行，/health核实本工作树归属；未替换5180。
- **数据保护**：[最终只读收尾](final-state.json)确认同boot，初始backend/guard/配置/登记/30原任务摘要、三处FS UUID及完整挂载表精确保持；0存储apply/格式化/重启/服务重启。Web资产和模板是已授权的本轮安装变更。

按最初“每个里程碑未通过最多优化三次；三次仍失败再询问”约束，已请求追加1轮仅定位原生危险按钮样式并重验，未自行续跑。不能把当前安装的功能通过等同视觉全部通过，也不将未部署候选当现网结果。

人工对照（真实数据与示例数据不同）：

| 场景 | A原型 | 旧生产 | 当前安装 |
| --- | --- | --- | --- |
| 手机整盘概览 | 设计：`baseline/design-390-disk-detail.png`（历史产物，已清理） | 整改前：`baseline/live-390-disk-detail.png`（历史产物，已清理） | 整改后：`installed-disk-r2/390-light-whole-disk.png`（历史产物，已清理） |
| 手机创建卷 | 设计：`secondary-baseline/design-390-create.png`（历史产物，已清理） | 整改前：`secondary-baseline/live-390-create.png`（历史产物，已清理） | 整改后：`installed-pool-r1/390-light-create.png`（历史产物，已清理） |

“创建卷”自动目录文字保留后端未返回的实际状态、输入保持手机16px以避免缩放；不把设计演示目录当实际目录。未来完整A剩余入口仍见上表单独范围。

未通过的局部样式尝试保留在[candidate-native-style.patch](candidate-native-style.patch)及SSD候选构建，生产源码已恢复当前通过功能验收的462395a8版本；只有测试、证据与停止门禁配置继续提交。后续若批准追加，先应用该独立补丁并捕获实际原生覆盖规则，再进行一次修复/构建/只读验收，不把本轮失败改写成通过。
