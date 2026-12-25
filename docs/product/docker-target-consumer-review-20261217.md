# Docker 目标目录与“应用占用”审查（2026-12-17）

## 规则来源

- `779f97ed`（2026-11-22）为 LightHost 交接引入 `appvolume.Proof`，按文件系统及父资源的 `app:` 引用返回 `APP_VOLUME_TARGET_APPLICATION_BUSY`。
- Docker 后续复用该通用校验，因此把“文件系统有其他应用引用”误当成“Docker 子目录不可用”。前端 `dockerTargetIssue` 曾做同样的整卷过滤。
- `e6c8cb43` 仅为 Samba 共享挂载根目录增加例外，无法修正这个抽象层次错误。旧版 `istore-backend/service/guide.go` 的 `checkDockerPath` 没有应用引用排他规则。

## 业务判断

| 目标情况 | Docker 迁移判断 |
| --- | --- |
| 文件系统上有共享、下载或其他应用目录 | 不因为整卷应用引用而拒绝；核对本次选择的 Docker 目录。 |
| 空目标目录 | “只切换路径”作为新的 Docker 目录；“迁移当前数据”复制并保留原目录。 |
| 目标已有可识别的 Docker 数据 | “只切换路径”使用该目录；用户明确选覆盖迁移时先保留目标旧内容。 |
| 目标非空且不是可识别的 Docker 数据 | 不作为现有 Docker 数据直接切换；须按覆盖迁移流程保留旧内容。 |
| 目标挂载、UUID、只读状态或来源身份不符 | 停止切换，保留原目录和任务记录。 |

目标路径存在本身不能证明 Docker 能启动，也不能证明目录是可安全复用的 Docker 数据。实际成功以原生 Docker 启动及 `docker info` 的根目录为准。`appvolume.Proof` 对 LightHost 的独占接收规则仍保留。

## 实施和核验

- Docker 的后端证明和前端候选列表都移除了按整卷 `app:` 引用的拒绝；目标目录的内容分类与挂载证明仍由 Docker 模块处理。
- 通用写入守卫对 Docker 的 `use` 模式不应用 `APPLICATION_BUSY`；`appvolume.Proof` 的独占分支明确限定为 `lighthost-management`。旧 Docker 任务若保存了过时的错误码，只显示历史校验说明。
- Go 测试覆盖 Docker 与共享、下载目录共存，以及 LightHost 仍保留独占边界。前端候选测试覆盖相同场景。
- 测试机 `192.168.30.7` 已部署；只读预检 `switch` 到保留的 `/mnt/docker-target-sda1/docker` 通过。实际 Docker 根目录仍为 `/mnt/data_md1p1/docker`，服务运行中。本轮未执行新的切换。
