# Docker 迁移向导恢复旧版入口

后续已恢复非空目标的两种迁移语义；本页“非空目标只允许换空目录”的记录属于此前版本。最新实现与验收见 [Docker 路径切换与覆盖迁移实施任务树](docker-migration-modes-implementation-20261216.md)。

历史前端以 `83c83ead:web/src/components/action-docker/index.vue` 为基准。旧窗口打开即显示“Docker迁移向导”、当前 Docker 根目录、目标路径下拉框、可自定义路径以及“确定／取消”。可选路径是已挂载且大于 8 GiB 的数据分区下的 `/docker` 目录；没有可选分区时显示提示和一个“确定”按钮。

| 场景 | 历史交互 | 本次实现 |
| --- | --- | --- |
| 打开首页“数据迁移” | 直接选择迁移位置 | 恢复原窗口的标题、说明、当前路径、目标路径和按钮布局 |
| 有可用数据分区 | 下拉选择 `/挂载点/docker`，可填写自定义目录 | 恢复相同路径选择；仅展示通过当前存储身份核对的 EXT4 分区 |
| 没有可用目标 | 提示先挂载大于 8 GiB 的分区，单个“确定”关闭 | 恢复相同分支，并指出需在磁盘管理准备、挂载数据分区 |
| 点击“确定” | 直接调用迁移，可能覆盖非空目标 | 先生成后端签名计划，展示原位置、目标位置和容量；用户核对后提交任务 |
| 非空目标 | 曾可选择清空目标后覆盖迁移 | 提示选择新的空目录；当前后端拒绝覆盖，前端不提供失效的覆盖选项 |

旧 `/guide/docker/transfer` 当前明确返回 `DOCKER_MIGRATION_PLAN_REQUIRED`；直接回退旧组件会留下无法成功的按钮。本次保留当前 `/storage/v1/docker/plans/`、`/apply/` 接口及其执行安全检查，首页入口使用旧版交互；存储页原有的 Docker 详细管理入口仍可使用。任务受理后显示“迁移任务已开始”和任务记录入口，不把异步受理误报为迁移成功。

## 验证

- SSD 缓存环境下执行 `web` 的 `npm run build`：通过。
- 11000 产品页和真实机均通过 `docs/product/ui-design/action-modal-panel-review.cjs` 桌面、窄屏与弹层遮挡检查。
- 在测试机非系统分区 `/dev/sda1` 临时建立 16 GiB EXT4 目标并挂载，浏览器验证目标下拉选择和后端迁移计划预检，得到原目录 `/mnt/data_md1p1/docker`、目标 `/mnt/docker-classic-smoke/docker`、所需 2.57 GiB、可用 14.81 GiB。没有提交执行迁移。随后卸载并清除该分区的文件系统主签名；`blkid` 和 `lsblk` 均恢复为无文件系统、无挂载。再次验证无目标提示。
- 截图：设计无目标：`evidence/docker-classic-20261216/design-empty.png`（历史产物，已清理）、真实机选择目标：`evidence/docker-classic-20261216/live-target.png`（历史产物，已清理）、真实机计划核对：`evidence/docker-classic-20261216/live-review.png`（历史产物，已清理）、真实机无目标：`evidence/docker-classic-20261216/live-empty.png`（历史产物，已清理）、真实机窄屏：`evidence/docker-classic-20261216/live-mobile.png`（历史产物，已清理）。
- Web 资源发布到 `root@192.168.30.7`，资源版本 `0.18.0-candidate-d8f1105c530d`；标准部署校验通过。回退备份：`/root/quickstart-backups/0.18.0-0d6c40115e8f-20261216140045`。

本次只验证了迁移前的选择和计划核对，没有执行会停止 Docker 并复制数据的最终迁移任务。
