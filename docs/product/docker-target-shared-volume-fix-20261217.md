# Docker 旧目录无法选择：原因与修复

测试机当前 Docker data-root 是 `/mnt/docker-target-sda1/docker`，上次保留的目录是 `/mnt/data_md1p1/docker`。后者所在 EXT4 文件系统容量为 8,573,157,376 字节，比旧首页选择器固定的 8 GiB 门槛少约 16 MiB；同一挂载点由 Samba 共享，前后端又把共享整个文件系统视为独占占用。这两个条件共同隐藏了候选，后端也拒绝其预检。

本次移除前端固定容量门槛，由签名计划按照 `copy`、`switch`、`replace` 的实际需求核算可用空间。Samba、ksmbd 共享文件系统根目录时，允许 Docker 使用其中独立的子目录；共享目录恰好就是 Docker 目录、其他应用占用目标或目标身份不可信时，仍拒绝。对于上次保留的原 Docker 目录，首页默认选择“只切换路径”，预检再次确认它确为 Docker 数据。

验证：`go test ./modules/storage/appvolume ./modules/storage/dockerapp ./modules/storage`、前端类型检查及 Docker 目标测试通过。测试机部署校验通过；真实 API 为 `/mnt/data_md1p1/docker` 生成 `switch` 计划，目标内容为 `docker`、所需空间 16 MiB；浏览器桌面和窄屏截图确认目录可选且默认选择“只切换路径”，核对页显示 3.95 GiB 可用。截图见 候选：`evidence/docker-target-20261217/live-docker-target.png`（历史产物，已清理）和核对页：`evidence/docker-target-20261217/live-docker-review.png`（历史产物，已清理）。本次只做预检，没有执行回切；测试机 Docker 仍从 `/mnt/docker-target-sda1/docker` 运行。
