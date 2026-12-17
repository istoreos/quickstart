# Docker 路径切换与覆盖迁移实施任务树

## 目标

恢复两项丢失的业务能力：① 不复制原数据，只把 Docker data-root 切换到目标；② 复制原数据到目标，目标非空时经明确确认后保留目标旧内容并覆盖。沿用现有 UUID 身份核对、签名计划、持久任务、启动守卫和幂等恢复；旧直接写接口继续禁用。来源数据始终保留。产品设计 11000 与真实 Web 使用相同的操作语义。

## 任务树及通过标准

1. **契约与状态**：在 Docker 计划中明确 `copy`、`switch`、`replace`，旧记录默认为 `copy`；签名计划绑定模式、目标目录身份及覆盖保留位置。旧 `resume` 必须按原模式继续。
2. **后端执行**：`switch` 跳过复制并核对新根启动；`copy` 保持现有空目录流程；`replace` 先把非空目标移到同一文件系统的保留目录，再复制、校验、切换。三者都核对 UUID/挂载/目录，遇到身份变化或空间不足停止。任何模式不得自动删除旧来源或覆盖保留副本。
3. **前端与设计**：目录选择后可选“迁移当前数据”或“仅切换目录”；复制模式目标非空时明确给出“换空目录／覆盖并迁移”。确认页按模式准确描述数据去向、停机及保留位置；任务受理与完成状态区分。11000 可预览三条路径，真实 Web 使用相同文案和状态。
4. **验证**：单元测试覆盖空目标、已有 Docker 数据、无关文件、覆盖保留、来源/目标变化、容量下降、每阶段失败与继续、旧记录；Web 构建、浏览器桌面/窄屏；在专用 VM 非系统盘上验证真实切换和覆盖，逐项核对 Docker 配置、容器数据和保留副本。

最多进行三轮“实施 → 检查 → 修正”。每轮记录实际通过项与未通过项；未通过不能以只读截图或模拟响应替代真实执行结果。

## 历史行为与本次语义

| 场景 | 最老前端 / 后端 | 当前实现 |
| --- | --- | --- |
| 空目标 | 复制当前 Docker 数据 | `copy`：复制、校验、切换、启动核对 |
| 非空目标：只更换目录 | 仅改 data-root，不复制；空目标没有独立“只切换”选项 | `switch`：空目录作为全新 Docker 目录；非空目录必须识别为 Docker 数据；启动后核对目标容器清单 |
| 非空目标：覆盖迁移 | `rm -r` 清空目标后复制，旧目标内容不可恢复 | `replace`：签名计划绑定保留目录；移动原有目标内容后复制，原来源和目标旧内容均保留 |

历史对照：`git show 83c83ead:web/src/components/action-docker/index.vue` 与 `istore-backend/service/guide.go` 的 Docker 迁移分支。旧直接写接口仍返回 `DOCKER_MIGRATION_PLAN_REQUIRED`。

## 三轮实施与检查

| 轮次 | 实施及检查 | 结果 |
| --- | --- | --- |
| 1 | 后端新增模式、目标识别、保留目标旧内容的可继续执行阶段；前端与 11000 演示共享模式选择。Go 测试、TypeScript 检查、产品截图。 | 功能测试通过；窄屏截图发现单选框被通用输入样式放大。 |
| 2 | 修正单选框；在 `root@192.168.30.7` 部署完整候选版。真实执行空目标 `switch`、已有 Docker 目录 `switch`、非空目标 `replace`。核对任务成功、Docker 就绪、原目录与目标旧数据保留。 | 三条真实任务通过。原 `/mnt/data_md1p1` 被 Samba 共享整个挂载点，回切预检正确拒绝 `APP_VOLUME_TARGET_APPLICATION_BUSY`；测试期间备份并暂停该共享，完成回切及覆盖测试后恢复共享配置和服务。最终 Docker 位于 `/mnt/docker-target-sda1/docker`，旧源 `/mnt/data_md1p1/docker` 保留。 |
| 3 | 截图发现真实机无目标时仍显示模式选项；改为选定目标后显示。重建并重新发布前端，复核桌面与窄屏。 | 11000 三模式桌面及窄屏截图、真实机无目标桌面及窄屏截图通过，均无页面错误或横向溢出。Web 发布校验通过，资源版本 `0.18.0-candidate-5c2bf7075429`。 |

验证命令：SSD 缓存下 `go test ./modules/storage/dockerapp ./modules/storage ./service`、`python3 gen-storage-models.py --check`、`npm run build`、`npm test`；前端测试共 247 项通过。产品场景脚本为 `docs/product/ui-design/docker-mode-review.cjs`；真实机 API 冒烟脚本为 `scripts/ops/storage-docker-modes-vm-smoke.py`。截图位于 [evidence/docker-modes-20261216](evidence/docker-modes-20261216/)。后端及 Web 候选版部署校验已通过，后端发布回退备份为 `/root/quickstart-backups/quickstart-docker-modes-20261216`，最终 Web 发布回退备份为 `/root/quickstart-backups/quickstart-docker-modes-20261216-ui3`。
