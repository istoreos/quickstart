# Docker 迁移目标与关闭入口

用户指出设计页没有关闭按钮，设计页和真实机均没有可选目标。原因分开核实：`ActionComponent` 使用 `type=1` 时不会提供标题栏关闭按钮；11000 的历史只读库存没有大于 8 GiB、已挂载且身份可靠的空闲 EXT4 目标；真实机 `/dev/sda1` 原为未格式化、未挂载的 16 GiB 测试分区，`md1p1` 则是当前 Docker 来源，不能再次作为目标。

修正后，窗口右上角有可操作的关闭按钮。有合格目录时，默认显示第一个目录，仍可下拉切换；目标消失时暂停提交。设计首页注入两块明确标注为设计场景的数据分区，供查看、切换和只读计划预览；`/storage` 与 `?review=current` 的历史快照不被改写，`?sample=empty` 保留无目标状态。设计页不会模拟迁移执行成功。

真实测试机上，将独立于系统根盘和 RAID 的 `/dev/sda1` 格式化为 EXT4，挂载到 `/mnt/docker-target-sda1`，并以 UUID 配置开机挂载。现在真实向导默认显示 `/mnt/docker-target-sda1/docker`。这块目标盘保留给后续 Docker 迁移测试；本轮仅做计划预检，没有停止 Docker、复制数据或切换根目录。

| 检查 | 结果 |
| --- | --- |
| `npm run build`（SSD 缓存） | 通过 |
| 11000 默认场景 | 显示关闭按钮、两个可选目录；切换第二目录后进入计划核对 |
| 11000 `?sample=empty` | 保留无目标提示和单按钮关闭 |
| 11000 `?review=current` | 保留历史库存，不显示演示目标 |
| 真实机 | 默认显示目标目录；关闭、桌面、窄屏和计划预检通过 |
| 发布 | `root@192.168.30.7` Web 资源 `0.18.0-candidate-c80a631aea10`，标准部署校验通过；回退备份 `/root/quickstart-backups/0.18.0-67eab9ad7782-20261216143003` |

浏览器脚本：[action-modal-panel-review.cjs](ui-design/action-modal-panel-review.cjs)。截图：设计默认：`evidence/docker-target-picker-20261216/design-default.png`（历史产物，已清理）、设计切换目标：`evidence/docker-target-picker-20261216/design-second-target.png`（历史产物，已清理）、设计预检：`evidence/docker-target-picker-20261216/design-review.png`（历史产物，已清理）、设计无目标：`evidence/docker-target-picker-20261216/design-empty.png`（历史产物，已清理）、真实机默认：`evidence/docker-target-picker-20261216/live-default.png`（历史产物，已清理）、真实机预检：`evidence/docker-target-picker-20261216/live-review.png`（历史产物，已清理）、真实机窄屏：`evidence/docker-target-picker-20261216/live-mobile.png`（历史产物，已清理）。
