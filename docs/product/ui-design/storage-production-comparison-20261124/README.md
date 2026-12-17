# 实机与 A 版截图对照

完整判断、整改顺序和待人工确认的 F01～F07 见 [产品评审](../../storage-production-ui-review-20261124.md)。采集版本、公开库存摘要、页面文字/控件及只读请求边界见 [review.json](review.json)。

实机为 `95d93c3`，A 版为 `1d63827`。截图采用同一 Chromium、浅色主题；桌面 1440×1000、手机 390×844。实机 4 块非 Loop 硬盘＋38 Loop，A 为 6 盘内存示例；不同数据的高度、控件数量和像素差不作优劣评分。A 的普通场景无异常，实机当前有 3 项异常；提醒数量差异不代表真实问题已解决。

## 硬盘页直接对照

| 实机 | A 版 |
| --- | --- |
| 实机桌面：`production-disks-1440.png`（历史产物，已清理） | A桌面：`design-disks-1440.png`（历史产物，已清理） |
| 实机手机：`production-disks-390.png`（历史产物，已清理） | A手机：`design-disks-390.png`（历史产物，已清理） |

## 四工作区与基础抽屉

| 场景 | 实机桌面 | A 桌面 | 实机手机 | A 手机 |
| --- | --- | --- | --- | --- |
| 硬盘与分区 | 查看：`production-disks-1440.png`（历史产物，已清理） | 查看：`design-disks-1440.png`（历史产物，已清理） | 查看：`production-disks-390.png`（历史产物，已清理） | 查看：`design-disks-390.png`（历史产物，已清理） |
| 存储池与卷 | 查看：`production-pools-1440.png`（历史产物，已清理） | 查看：`design-pools-1440.png`（历史产物，已清理） | 查看：`production-pools-390.png`（历史产物，已清理） | 查看：`design-pools-390.png`（历史产物，已清理） |
| RAID | 查看：`production-raid-1440.png`（历史产物，已清理） | 查看：`design-raid-1440.png`（历史产物，已清理） | 查看：`production-raid-390.png`（历史产物，已清理） | 查看：`design-raid-390.png`（历史产物，已清理） |
| 任务记录 | 查看：`production-jobs-1440.png`（历史产物，已清理） | 查看：`design-jobs-1440.png`（历史产物，已清理） | 查看：`production-jobs-390.png`（历史产物，已清理） | 查看：`design-jobs-390.png`（历史产物，已清理） |
| 文件详情 | 查看：`production-file-detail-1440.png`（历史产物，已清理） | 查看：`design-file-detail-1440.png`（历史产物，已清理） | 查看：`production-file-detail-390.png`（历史产物，已清理） | 查看：`design-file-detail-390.png`（历史产物，已清理） |
| 更多 | 查看：`production-more-1440.png`（历史产物，已清理） | 查看：`design-more-1440.png`（历史产物，已清理） | 查看：`production-more-390.png`（历史产物，已清理） | 查看：`design-more-390.png`（历史产物，已清理） |
| 能力与诊断 | 查看：`production-diagnostics-1440.png`（历史产物，已清理） | 查看：`design-diagnostics-1440.png`（历史产物，已清理） | 查看：`production-diagnostics-390.png`（历史产物，已清理） | 查看：`design-diagnostics-390.png`（历史产物，已清理） |
| 异常入口 | 提醒抽屉：`production-alerts-1440.png`（历史产物，已清理） | 需要关注：`design-attention-1440.png`（历史产物，已清理） | 提醒抽屉：`production-alerts-390.png`（历史产物，已清理） | 需要关注：`design-attention-390.png`（历史产物，已清理） |

## 实机更完整的流程与技术信息

这些截图用于人工评审，不代表已决定把完整表单直接放进 A。

| 场景 | 桌面 | 手机 |
| --- | --- | --- |
| 所有池，包括默认范围外的结构 | 查看：`production-pools-all-1440.png`（历史产物，已清理） | 查看：`production-pools-all-390.png`（历史产物，已清理） |
| 系统池概况 | 查看：`production-system-pool-overview-1440.png`（历史产物，已清理） | 查看：`production-system-pool-overview-390.png`（历史产物，已清理） |
| 系统池技术信息 | 查看：`production-system-pool-technical-1440.png`（历史产物，已清理） | 查看：`production-system-pool-technical-390.png`（历史产物，已清理） |
| 文件维护 | 查看：`production-file-maintenance-1440.png`（历史产物，已清理） | 查看：`production-file-maintenance-390.png`（历史产物，已清理） |
| 文件技术信息 | 查看：`production-file-technical-1440.png`（历史产物，已清理） | 查看：`production-file-technical-390.png`（历史产物，已清理） |
| Docker 交接/迁移 | 查看：`production-docker-handoff-1440.png`（历史产物，已清理） | 查看：`production-docker-handoff-390.png`（历史产物，已清理） |
| LightHost 交接 | 查看：`production-lighthost-handoff-1440.png`（历史产物，已清理） | 查看：`production-lighthost-handoff-390.png`（历史产物，已清理） |
| 全部恢复点与备份 | 查看：`production-recovery-and-backup-1440.png`（历史产物，已清理） | 查看：`production-recovery-and-backup-390.png`（历史产物，已清理） |
| RAID 详情 | 查看：`production-raid-detail-1440.png`（历史产物，已清理） | 查看：`production-raid-detail-390.png`（历史产物，已清理） |
| 展开任务详情 | 查看：`production-task-expanded-1440.png`（历史产物，已清理） | 查看：`production-task-expanded-390.png`（历史产物，已清理） |
| 历史提醒 | 查看：`production-alert-history-1440.png`（历史产物，已清理） | 查看：`production-alert-history-390.png`（历史产物，已清理） |
| 通知设置与投递记录 | 查看：`production-notifications-1440.png`（历史产物，已清理） | 查看：`production-notifications-390.png`（历史产物，已清理） |
| Loop 管理 | 查看：`production-loops-1440.png`（历史产物，已清理） | 查看：`production-loops-390.png`（历史产物，已清理） |
| Loop 创建表单 | 查看：`production-loop-create-1440.png`（历史产物，已清理） | 查看：`production-loop-create-390.png`（历史产物，已清理） |
| Loop 关联表单 | 查看：`production-loop-import-1440.png`（历史产物，已清理） | 查看：`production-loop-import-390.png`（历史产物，已清理） |
| 完整库存 | 查看：`production-inventory-1440.png`（历史产物，已清理） | 查看：`production-inventory-390.png`（历史产物，已清理） |

保存通知、登记测试通知、迁移核对/执行、备份/恢复、任务确认和磁盘修改均未点击。原 RAID 详情接口虽然使用 POST，仍按原协议作为只读查询，不纳入写入。
