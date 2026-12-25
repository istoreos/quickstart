# 磁盘管理设计与测试机截图对照（2026-12-15）

环境：设计页 `:11000/storage`，测试机 `192.168.30.7` 的 quickstart web。两边均使用 Chromium、1440×900、中文。截图在本目录，浏览器操作可用 `scripts/ops/storage-depth-visual-audit.cjs` 复现。测试机资产和历史任务与设计样例不同，因此按信息层级、位置、文案和操作入口对照，不比较样例数值。

| 场景 | 设计 | 测试机 | 结论 |
| --- | --- | --- | --- |
| 任务记录列表 | 截图：`design-tasks.png`（历史产物，已清理） | 截图：`real-tasks.png`（历史产物，已清理） | 已对齐白色工作区、状态筛选、任务卡片、标题与时间位置；真实历史有 96 条。 |
| 任务执行结果展开 | 截图：`design-task-detail.png`（历史产物，已清理） | 截图：`real-task-detail.png`（历史产物，已清理） | 已改为先看一句结果摘要；任务 ID、步骤和原始错误收在“技术详情”。 |
| 需核对任务 | 设计列表的筛选模式 | 截图：`real-task-attention.png`（历史产物，已清理） | 下一步说明只在列表顶部出现一次，不再每张卡片重复。 |
| 硬盘详情 | 截图：`design-disk-detail.png`（历史产物，已清理） | 截图：`real-disk-detail.png`（历史产物，已清理） | 结构一致；设备及空间数据不同。 |
| 分区详情及调整 | 详情：`design-partition-detail.png`（历史产物，已清理） · 调整：`design-partition-editor.png`（历史产物，已清理） | 详情：`real-partition-detail.png`（历史产物，已清理） · 调整：`real-partition-editor.png`（历史产物，已清理） | 已逐层拍摄；真实目标未挂载，设计目标已挂载，所以预检提示随状态变化。 |
| 存储池列表 | 截图：`design-pools.png`（历史产物，已清理） | 截图：`real-pools.png`（历史产物，已清理） | 卡片、卷列表及“更多”入口一致；卷数量不同。 |
| 容量与空间 | 截图：`design-pool-capacity.png`（历史产物，已清理） | 截图：`real-pool-capacity.png`（历史产物，已清理） | 已替换原始指标页，显示总量、后端核实的可新建卷容量、实际占用、创建入口及扩容说明。 |
| 存储池技术信息 | 截图：`design-pool-technical.png`（历史产物，已清理） | 截图：`real-pool-technical.png`（历史产物，已清理） | 已单独提供简洁技术信息，原始指标二次展开。 |
| 卷详情 | 截图：`design-volume-detail.png`（历史产物，已清理） | 截图：`real-volume-detail.png`（历史产物，已清理） | 详情层级和操作入口一致；测试卷未挂载。 |
| 卷恢复点及管理 | 概览：`design-volume-recovery.png`（历史产物，已清理） · 管理：`design-recovery-manage.png`（历史产物，已清理） | 概览：`real-volume-recovery.png`（历史产物，已清理） · 管理：`real-recovery-manage.png`（历史产物，已清理） | 结构一致；测试机缺少内核卷快照能力，创建入口按能力禁用，并明确显示原因。 |
| 卷技术信息 | 截图：`design-volume-technical.png`（历史产物，已清理） | 截图：`real-volume-technical.png`（历史产物，已清理） | 信息层级一致，显示真实卷状态。 |
| RAID 列表 | 截图：`design-raid.png`（历史产物，已清理） | 截图：`real-raid.png`（历史产物，已清理） | 测试机无阵列，空状态已核对；已有阵列卡片未在这台机器上验证。 |
| RAID 创建第一步 | 截图：`design-raid-create.png`（历史产物，已清理） | 截图：`real-raid-create.png`（历史产物，已清理） | 已由右侧抽屉改为居中的两步对话框。测试机只有两块候选盘，默认 RAID 5 需要三块，未提交创建。 |

本轮仅发布前端：测试机资源版本 `storage-depth-align-20261215h`，部署校验通过。执行 `npm run build`（经 SSD 缓存入口）和完整浏览器截图流程均通过；浏览器流程还验证了技术信息返回容量页。容量页使用现有接口的 `systemVolumeAvailableBytes`，没有推算或伪造可分配量；本轮无需修改后端接口。后续如需验证 RAID 已有阵列详情或恢复点创建成功态，须提供对应真实设备能力或测试数据。
