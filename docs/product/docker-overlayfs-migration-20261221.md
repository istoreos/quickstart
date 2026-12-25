# iStoreOS 25 Docker overlayfs 迁移兼容

## 问题与历史原因

`root@192.168.9.211` 的 Docker 29.6.1 报告 `Driver=overlayfs`、`LiveRestoreEnabled=false`、`DriverStatus=[[driver-type io.containerd.snapshotter.v1]]`，当前 `data-root` 为 `/overlay/upper/opt/docker`。旧预检只接受 `overlay2`，因此返回 `DOCKER_RUNTIME_UNSUPPORTED`；未创建迁移记录，也未停止 Docker。

最早代码可用 `git show 1449e5cf:backend/service/guide.go` 和 `git show 1449e5cf:backend/modules/guidestorage/dockertransfer/builders.go` 回溯。旧流程检查目标文件系统，使用 `cp -a` 复制整个 Docker 目录，执行 `uci set dockerd.globals.data_root`、`uci commit`、`dockerd restart`；没有读取驱动、containerd 根目录、容器清单，也没有复制校验或分阶段恢复。因此旧流程未报这个错误，不等于在 Docker 29 上核实过完整数据迁移。Docker 官方说明：containerd 快照存储可能位于独立目录，单改 `data-root` 不会迁移那部分数据：<https://docs.docker.com/engine/storage/containerd/>。

## 改动与边界

- `overlay2` 仍支持；`overlayfs` 仅在 Docker 报告 containerd snapshotter、运行中的 containerd 使用 Docker 自身的生成配置，且生成配置中的数据根目录恰为 `data-root/containerd/daemon` 时支持。目录和生成配置的身份不明、路径在外部或配置导入其他 TOML 时，暂停迁移。
- 将快照存储类型和 containerd 根目录纳入签名计划与迁移前复查；启动后再次核对新 `data-root` 下的 containerd 根目录。`live-restore` 仍须关闭。
- “只切换路径”仅识别与当前驱动相同的既有 Docker 数据布局；旧 `overlay2` 目录不会被当作 `overlayfs` 目录直接接入。复制模式仍保留来源，停 Docker 后用 rsync 保留权限、硬链接、ACL、xattr、设备文件并校验；外部 bind mount 仍不在 data-root 迁移范围内。

## 验收

- 故障回归：新增测试先复现 `overlayfs` 预检被 `DOCKER_RUNTIME_UNSUPPORTED` 拒绝；修复后测试覆盖受管目录通过、外部目录/身份缺失拒绝、启动后的新根目录核对，以及两种镜像存储布局的区分。
- `/var/cache/build-cache/run.sh -- go test ./...` 全部通过；`git diff --check` 通过。候选后端 SHA-256：`3b9da06be28ee7d9563b624137414ed320bb13d483161eca718dd91a588e76ba`。
- 候选 `0.19.0-rc-docker-overlayfs-20261221-01` 已安装到测试机，部署备份 `/root/quickstart-backups/0.19.0-rc-docker-overlayfs-20261221-01`。健康和资源哈希核对通过，系统启动 ID 未变。
- 独立短时 root 会话调用真实存储 API：状态为 `canPlan=true`，识别 `overlayfs`、containerd snapshotter 和 `/overlay/upper/opt/docker/containerd/daemon`；针对 `/mnt/nvme0n1-4/docker` 的 `copy` 计划成功，目标为空，所需空间约 17 MiB，8 个步骤。
- 本次未提交 `docker/apply/`，未停止 Docker、复制数据或切换目录；实机最终迁移效果须由用户在 Web UI 确认执行后核对。

## 2 GiB 系统分区的落盘核对补强

目标机的 `/overlay` 为 1.9 GiB EXT4，当前 `data-root`、containerd、镜像元数据、默认卷、容器元数据、BuildKit、网络及插件目录均位于该分区；`/mnt/nvme0n1-4` 为独立 31.2 GiB EXT4。实机当前没有镜像、容器、命名卷和构建缓存，Docker 尚未迁移。

后端现于计划前和提交时通过已绑定 UUID 的目录重新核对 Docker 托管存储目录，拒绝符号链接、不能可信打开的目录以及指向其他文件系统的嵌套挂载。Docker 重新启动后先核对 `data-root` 和 containerd 配置，再逐项核对 `buildkit`、`containers`、`image`、`network`、`plugins`、`runtimes`、`swarm`、`volumes` 与容器快照目录的实际设备；未通过不把任务记为成功。已登记的接入状态在后续读取时再次核对，防止后续目录漂移仍显示“已接入”。停止 Docker 后的复制仍拒绝嵌套挂载，并以校验模式对比来源与目标。

此保证覆盖 Docker 托管的默认持久化数据。容器的主机 bind mount、插件卷或自定义 `local` 卷可指向 `data-root` 外的路径，改 Docker 根目录不会重写这些应用引用；不能把它们表述为已迁移。当前目标机没有容器或卷，因此没有这类待迁移引用。Docker 官方区分托管卷与主机 bind mount：<https://docs.docker.com/engine/storage/bind-mounts/>。

第二版候选 `0.19.0-rc-docker-store-proof-20261221-02` 已部署到 `192.168.9.211`，后端 SHA-256 为 `3472f1e8f9c2ef4a587a73a4a755aecb519abc85b3d90de2dcc323c0404a5d2a`，备份在 `/root/quickstart-backups/0.19.0-rc-docker-store-proof-20261221-02`。Go 全量测试、部署健康与哈希检查通过。实机只读 API 再次确认 `canPlan=true`，目标 `/mnt/nvme0n1-4/docker` 的复制计划成功、目标为空、所需空间约 17 MiB；该时点 Docker 仍位于旧根目录，没有创建迁移记录或改动目标数据。

## 按现有数据推荐迁移方式

目标：当前 Docker 没有镜像、容器、卷、构建缓存、插件、自定义网络和 Swarm 状态时，默认选“仅修改目录”；发现数据或无法核实状态时，默认选“迁移当前数据”。“保留目标旧数据，再覆盖迁移”始终只由用户显式选择。用户手动选择后，后台状态刷新不会覆盖选择。

任务树与验收标准：

1. 后端核实 Docker 的各类托管数据与 Swarm 状态。任何检查失败或返回格式异常时标记为未知，不将其当成空目录。验收：空、非空、缺项和异常输出的测试通过。
2. 对空目标选择“仅修改目录”时，预检要求源数据状态已核实；若计划时为空、执行前变为非空或未知，停止在 Docker 停机前。验收：回归测试断言未调用停止或切换。
3. 页面按已核实状态设置默认值，区分“仅修改目录”和“迁移当前数据”，在确认页说明旧数据是否会出现在新目录。验收：前端推荐、签名计划一致性及流程测试通过。
4. 发布到测试机，只读核对 Quickstart、Docker 根目录和推荐依据，不重复执行迁移。

第一次自检发现组件测试模拟 API 未提供新增的推荐函数，已补齐；第二次自检发现 TypeScript 空值检查，已修正。最终 `go test ./modules/storage/... -count=1`、前端 261 项测试、正式构建与 `git diff --check` 通过。

候选 `0.19.0-rc-docker-default-20261221-03` 已部署到 `192.168.9.211`；备份在 `/root/quickstart-backups/0.19.0-rc-docker-default-20261221-03`，后端 SHA-256 `cec453ddf6719791fd7023d92399d3bcf9283c049b1defaff21ac7167d6aa1a0`，网页入口 SHA-256 `82623530145d5b7273e550191d04ddbc85a0148c4437bd9a061aa769f3056c89`。独立短时 root 会话调用真实 Docker 状态 API：`ready=true`、`phase=active`、`workloadKnown=true`、`workloadEmpty=true`、`containers=0`，实际根目录为 `/mnt/nvme0n1-4/docker`。Docker CLI 同时报告镜像、容器、卷、构建缓存均为 0，插件与自定义网络为空，Swarm 为 inactive。此次没有提交新的迁移任务。

最终文案核对发现“目标已有 Docker 数据”时仍提到“空目标”，已更正并通过网页正式构建与 261 项前端测试。网页补丁候选 `0.19.0-rc-docker-default-20261221-04` 已安装，备份 `/root/quickstart-backups/0.19.0-rc-docker-default-20261221-04`；后端哈希保持不变，网页入口 SHA-256 为 `630dcfbcb9aa2931f54984da57ca910378f4088f30494bbb40225b38136a2226`。部署后核对版本模板、哈希和实际 Docker 根目录通过。
