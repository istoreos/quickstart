# LightHost、Incus 与 Backuprepo 接收契约调查

日期：2026-11-22。用于 QuickStart M07/M10；仅只读源码、配置和版本调查，未安装、配置、格式化、挂载、停止/启动服务或重启。
本机 LightHost 源码基线 `6ce3d17abc838368bee29ea1181f6cbc45ec2f3c`，Backuprepo 源码所在 apptunnel 基线 `2fa2d89ace784273794a1a100a2d1b98d7f09efe`。
以下说明可复用的技术接缝，不表示 VM 已完成这些业务验收，也不继承其他项目历史会话的操作授权。

## 1. 当前测试 VM 事实

- LightHost 已安装：`/usr/share/lighthost/release` 为 `10.3.0-r88`，opkg 包版本 `0.3.0-r88`。
- Incus client 为 `6.0.6-lighthost.3`，`incus version` 返回 server unreachable；未见正在运行的 incusd/lighthost 进程及控制 socket。
- `lighthost.@lighthost[0]`：`enabled=0`、`data_dir` 为空、`storage_pool=default`；备份仓库未配置。
- 可执行文件或 init 脚本存在只能证明已安装，不能将 LightHost 接收能力显示成 ready。
- 未在 VM 标准 `/usr/bin`/`/usr/sbin` 列表发现 backuprepo/restic/kopia 可执行文件；这不是对所有可能安装目录的全盘搜索。

`lighthost-ready` 实际读取 `GET /apps/lighthost/api/v1/readyz`，并要求控制/priv socket、Incus client 和 `lighthost-lan` bridge 存在。
该脚本是健康检查，不是安装/初始化接口；本次没有调用服务启动动作。

## 2. LightHost 已有 HTTP 契约

正式前缀为 `/apps/lighthost/api/v1`。路由见
[router.go](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/httpapi/router.go:37)。

| 接口 | 现有作用与输入 | QuickStart 接入注意 |
| --- | --- | --- |
| `GET /setup` | 返回 state/mode、dataRoot、检查项、releaseId、nextAction | 读取已配置目录的实际资格；并非可用目标选择器 |
| `POST /setup/actions` | JSON `kind="verify", dataRoot, confirmNoFormat=true`；`Idempotency-Key` 长度 8–128；成功返回 202 operationRef | 只验证当前 dataRoot，不创建分区/PV/VG/thin-pool，不迁移 data_dir |
| `GET /operations`、`GET /operations/{id}` | 所有者任务记录 | 接收后关联真实 operation ID，不能把 HTTP 202 当初始化完成 |
| `GET /volumes`、`POST /volumes`、`POST /volumes/{id}/actions` | 所有者自有卷生命周期 | 使用所有者接口，不由通用页面直接 lvremove/lvextend Incus 卷 |
| `GET /environments/{id}/protection-points`、`POST` 同路径、`POST /protection-points/{id}/actions` | 所有者快照/备份及恢复操作 | 需要 environment ID、覆盖和一致性语义，不能直接用宿主 LV ID 冒充 |
| `GET /backup-repositories`、`GET/POST /backup-policies` | LightHost 自有仓库和策略 | LightHost 仓库格式与 Backuprepo 通用目录备份不是同一个协议 |

请求/错误及 operationRef 见
[onboarding.go](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/httpapi/onboarding.go:13)、
[storage.go](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/httpapi/storage.go:13)。
`Submit` 只接受 verify，且请求目录必须等于当前观察目录；worker 再次核对目录和 blocking checks 后只写 verified checkpoint。
证据：[onboarding/model.go](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/internal/onboarding/model.go:132)。

认证由 LightHost 自己的 ubus session validator 与 HTTP 中间件处理；不能直接转用 QuickStart 的响应 envelope 或假设两个服务使用相同鉴权字段。
证据：[ubusauth/validator.go](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/ubusauth/validator.go:29)。

## 3. 管理文件位置：没有发现与已确认产品语义的冲突

现有代码检查的是实际承载文件系统，并不要求管理目录本身必须是挂载点：

1. `systemonboarding.Probe` 对 dataRoot 执行 mountinfo 最长前缀匹配。
2. 准入条件是 dataRoot 位于 `/mnt/` 下、找到挂载点、实际文件系统为 ext4。
3. `findMount` 接受 `path == mount` 或挂载点的子目录；没有禁止 EXT4-on-LV，也没有检查必须是普通物理分区。
4. init 脚本允许 `/mnt/*/lighthost` 或其子目录，`prepare_data` 创建 control/cache/backups/support/vm-media 和 managed marker。

证据：[probe.go:28](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/systemonboarding/probe.go:28)、
[最长前缀匹配](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/systemonboarding/probe.go:90)、
[lighthost.init:108](/projects/workspace-linkease-ubuntu/linkease-github/lighthost-packages/lighthost/files/lighthost.init:108)。

因此，已有普通文件区的独立目录、另留 EXT4 管理区、系统管理卷上的 EXT4 均可以沿已确认语义接入，
前提是最终路径符合 owner 的目录规则并经过真实挂载/写权限/容量/开机资格验证。
配置 `data_dir` 后通过正常启动链让控制进程从 controlDB 路径派生 dataRoot，再调用 setup verify；缺少通用 handoff API 是技术接入缺口，不应自动升级为产品语义问题。

当前 owner 另要求 `.lighthost-managed`、至少 768 MiB 可用空间、`dataRoot/current` 指向包含 `usr/bin/incus` 的完整 runtime、LAN bridge 就绪。
768 MiB 是当前 owner 代码门槛，不能据此推断安装完整 runtime 的最终容量；QuickStart 原型 16 GiB 同样不能直接作为生产资格。
证据：[资格检查](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/systemonboarding/probe.go:38)、
[runtime 检查](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/systemonboarding/probe.go:114)。

### 启动守卫仍要补齐

当前 `start_service` 在 `prepare_data` 前没有核对预期 FS UUID/mountinfo；路径模式合法并不证明目标已挂载。
若仅在启动后调用 GET /setup，已经可能在空挂载目录创建管理文件。
M07 需要将 QuickStart 的身份/挂载守卫接到正常启动、整机启动和热插拔路径，再启动 owner；不能只做网页上的一次检查。
证据：[start_service](/projects/workspace-linkease-ubuntu/linkease-github/lighthost-packages/lighthost/files/lighthost.init:182)、
[prepare_data](/projects/workspace-linkease-ubuntu/linkease-github/lighthost-packages/lighthost/files/lighthost.init:115)。

## 4. Incus 池创建可委托给所有者

Incus 6.0 分支官方文档支持用 `incus storage create <pool> lvm source=/dev/<selected-device>` 创建池，
并支持显式指定专属 `lvm.vg_name`；默认 LVM 驱动使用 thin-pool。
由 Incus 创建和管理专属 VG 符合所有权边界，QuickStart 无需先对该来源执行自己的 vgcreate/lvcreate。
[6.0 池管理文档](https://raw.githubusercontent.com/lxc/incus/stable-6.0/doc/howto/storage_pools.md)、
[6.0 LVM 驱动文档](https://raw.githubusercontent.com/lxc/incus/stable-6.0/doc/reference/storage_lvm.md)。

建议固定步骤：锁内核对选定来源→明确影响确认→委托 Incus 创建专属池→读取 driver/source/VG/UUID 事实→配置 LightHost 的 storage_pool→验证接收。
管理文件目标与主机池是两个配置输入，前者可以放在系统管理卷/已有 EXT4 目录，后者由 Incus 独占 VG。
不能 force_reuse 系统应用 VG，不能在 Incus VG 内创建系统管理卷。
这是实现建议，并非已经在当前 VM 跑通；当前 Incus server 未运行，必须先通过正常 runtime/启动准备。
LightHost 当前 adapter 从 `LIGHTHOST_STORAGE_POOL` 独立读取池名，并从 Incus 查询池 driver 和真实空间。
证据：[main.go:638](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/cmd/lighthost/main.go:638)、
[InspectStorage](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/incusruntime/storage.go:10)。

仓库中还有设备特定的 `scripts/storage/s10-m2-lvm-layout.sh`，包含硬编码 NVMe/分区/固件/确认范围及清空操作，
不能直接作为本测试 VM 或通用用户的生产接收器；可参考其分区与 UUID 验证思路，但不能运行其现有 prepare。

## 5. Backuprepo 已有能力与 M10 尚需的源视图

实际 Go 模块位于 `sdkapptunnel/apptunnel/backuprepo`；`sdkapptunnel/backuprepo-web` 是另一个前端。

- `application.Runtime.Backup` 接受受宿主授权的 `FileSource`，或旧 CLI 的 `SourceDir`，以及 Roots、SourceID、排除范围、SourceDescriptor 和进度回调。
- `capture.DirectoryFileSource` 仅要求 Stat/Open/ListDirEntries；适合由 owner 提供稳定只读视图作为 source adapter。
- `application.Runtime.Restore` 接受 revision、路径/目录标志和受控 Writer，可恢复到独立位置。
- 现有 CLI 有 `repo probe/init/attach`、`backup run`、`revision`、`restore`、`check`；可用显式 source 和独立目标进行真实备份/恢复验证。
- repository 内已有 writer lease、revision read protection/lease 等，并发写入和 GC 保护可复用。

证据：[BackupRequest/Backup](/projects/workspace-linkease-ubuntu/linkease-github/sdkapptunnel/apptunnel/backuprepo/application/runtime.go:84)、
[FileSource](/projects/workspace-linkease-ubuntu/linkease-github/sdkapptunnel/apptunnel/backuprepo/capture/source.go:55)、
[Restore](/projects/workspace-linkease-ubuntu/linkease-github/sdkapptunnel/apptunnel/backuprepo/application/runtime.go:459)、
[CLI 命令目录](/projects/workspace-linkease-ubuntu/linkease-github/sdkapptunnel/apptunnel/backuprepo/cli/command_catalog.go:80)。

上述 repo lease **不是** 宿主 LVM/Incus 源视图租约。本次对 capture/application 和 LightHost 存储/保护适配的定向搜索，
未发现可供 QuickStart 直接调用的通用“freeze→创建快照→只读挂载→发租约→释放/过期/崩溃回收”接收接口。
LightHost 当前快照路径会按所有者规则停止/核对源，再委托 Incus，而不是通用宿主目录 freeze 服务。
证据：[protection.go:119](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/incusruntime/protection.go:119)、
[停止与事实复核](/projects/workspace-linkease-ubuntu/linkease-github/linkease-lighthost/backend/adapters/incusruntime/protection.go:186)。

M10 可复用 backup/restore 引擎，但源视图 owner 仍要明确负责：包含/排除范围、应用一致性、租约续期、终于解冻、过期回收及重启核对。
普通文件只读目录备份与受管理卷快照备份应分开表达；对 VM 必须识别来宾文件系统，不能把 raw VM 块设备直接当目录。
不要为了完成 M10 在 QuickStart 重新实现 Backuprepo 格式或声称已有 repo lease 解决源视图回收。

## 6. 是否需要产品语义决策

本次没有发现必须推翻已确认管理文件目标或 VG 隔离语义的冲突。
已有普通文件区独立目录与 EXT4-on-LV 未被 owner 检查禁止；配置/启动/委托 Incus 可作为技术接入路线。
如果实施时要开放当前不支持的强制 VG 接管、跨应用 VG 共用、任意在线迁移已初始化 data_dir 或 VM 原始盘目录浏览，才属于新的产品语义，不能据此调查自行开放。
当前确定的缺口属于实现与验收工作：正常 runtime 准备、启动身份守卫、稳定结果交接、只读源视图租约和 VM 上的实际业务测试。
