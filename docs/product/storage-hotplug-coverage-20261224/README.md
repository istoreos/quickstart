# iStoreOS 25 格式化路径与 dm/loop 归属覆盖

## 本轮目标和任务树

- [x] 旧 `ordinary-ext4` 的检查、分区、清零、格式化、挂载交接处于同一 tmpfs 遮盖；失败时解除遮盖。
- [x] 用途布局和 LVM 建池/卷格式化使用同一遮盖，沿用各自原有签名计划与物理来源核验。
- [x] 旧 NAS 格式化和 RAID 创建等入口执行时遮盖 block 热插拔；遮盖栅栏父设备从已确认的库存对象取得。
- [x] 恢复点/镜像继续核实固件级 dm/loop 策略；受管 VG UUID 投影保留，不恢复临时设备名单。
- [x] Go 全量回归、iStoreOS 25 可丢弃 loop/RAID/LVM 测试和 APK 安装模拟。
- [x] 将补丁应用到 iStoreOS 25 独立源码副本，构建 `istoreos-files` APK。
- [x] 在 iStoreOS 25 SDK 中构建带 v4 `10-mount` 的真实 `block-mount` APK。
- [ ] 在可销毁的冷启动固件及 Incus 实例上验证恢复点/镜像实际操作（当前 Quickstart 核心存储版暂缓）。

## 当前 Quickstart 发布边界

本版只把 Quickstart 的分区编辑、格式化、普通系统 LVM 池/卷和 RAID 流程纳入上线验收。
完整固件冷启动及 Incus 恢复点/镜像实际操作按本次范围决定暂缓。Quickstart r8
APK 不依赖 Incus 包，也不安装固件拥有的 `09-blockmount`、`10-mount` 或
`block-hotplug-policy`。正常启动时遮盖恢复不检查这些固件策略文件；写盘流程
仅要求现有 `/etc/hotplug.d/block` 目录及挂载能力。

在 iStoreOS 25.12.6 测试机上，临时换用提供的 iStoreOS 25 源码中原样的
`09-blockmount`、`10-mount`，服务重启正常；`ordinary-ext4`、系统 LVM 建池/建卷
及删除、RAID 创建及删除均在可丢弃 loop 上通过。测试的 fstab 条目、镜像、VG、
RAID、tmpfs 遮盖均清理，原有 VG 仍为 3+14 个 LV；已恢复测试机原策略脚本。
在默认脚本下，恢复策略就绪检查按预期失败。没有运行中的 Incus 守护进程时，
恢复状态 API 显示 LightHost 来源 0 个、系统 LVM 来源 3 个；后者的创建操作
均因缺少固件归属策略被阻止。因此，**不应把所有恢复点/镜像功能描述为
“没有 Incus 就自动消失”**。它们不能计入本版已验收功能，但不阻止上述核心存储操作。

系统卷登记丢失或损坏时，Quickstart 不依据盘上的 VG 名称或标签重新授予
写入归属，也不猜测通用卷的自动挂载路径；已有 VG UUID 投影保留时不得被
空登记覆盖。登记与投影同时丢失时，已识别的 LVM 结构仅供只读核对。

## 验收结果

2026-12-24，iStoreOS 25.12.6 x86_64，`192.168.9.211`：

- `go test ./...`、前端 291 项测试与三架构二进制/前端构建通过。Quickstart
  r8 候选 APK SHA-256：`6503f08884bf5cc6e2b7cd8063443b5f78e904ac9d129f7ffd96a6f620e0cd41`；
  设备后端 SHA-256：`71a618e2ec46dc4ecabd72ad3324a5dc3111bd0a0da362346acb567569f28630`。
  SDK 构建批次：`/builders/projects/lighthost/releases/quickstart-hotplug-coverage-25.12.6-x86_64-20261224-r8/`。
  APK 模拟事务仅升级 Quickstart r7 → r8，没有更新 zlib/libubox。
- 旧 `ordinary-ext4` 路由在登记的 512 MiB loop 上完成 GPT、EXT4 与挂载。
  任务 `ed44e44a5d9c8e129b2057440cc8b9425c959d93250400cb5979e0d7bff12b9b` 成功；
  脚本修正后复测任务 `18381995b860a56b9c430940ad4435af28abefea706b141d6d3193952d48149c`
  成功；r8 复测任务 `054b0438fad6f6e2eab367bb52ef39fb2664e084cb41f1f2bbfe9d9f6a62f8d4`
  成功；遮盖、镜像、登记、测试挂载和对应 fstab 条目均已清理。
- LVM 路由在独立 1 GiB loop 上创建池与格式化卷，再删除卷和池；四个任务均成功。
  r8 四个任务也均成功。原有两个 VG 的 UUID 与 3+14 个 LV 数量前后相同，
  测试 VG、镜像和登记已清理。
- RAID 旧入口在两块登记的 512 MiB loop 上创建 RAID1 `/dev/md1`，核实成员后删除。
  `/proc/mdstat` 恢复为无阵列；测试镜像和登记已清理。创建路径实际只建立阵列，阵列分区的
  格式化仍由签名分区编辑器执行。r8 上重新完成了相同流程。
- 将仓库中的固件参考 `block-hotplug-policy.c` 用 iStoreOS 25 SDK 的 musl 工具链编译后，
  在测试机备份原有 `09-blockmount` 和 `10-mount` 并安装 v4 参考脚本与 helper。
  helper SHA-256：`5cd8057f531e2f7f55fc95194278e36ccbf2a745c907f44400c45036abecf921`。
  Quickstart 的 `hotplug.Native.Ready` 检查通过；受管 dm 在 block 与 port 两条路径均被跳过，
  不存在的 dm 被拒绝；带只读、自动清理标志及受管标签的独立 loop 被跳过。
  服务重启后再次检查通过，遮盖未残留。

测试机原脚本备份位于 `/root/quickstart-hotplug-backup-r7/`。测试机当前运行上述
固件策略覆盖文件。开发机 `istorework-os` 提交
`6e7dfe2a4fa0659d44c093d652a25a5af417af81` 的工作副本已复制到构建机
`/builders/projects/lighthost/work/quickstart-hotplug-firmware-25.12.6-20261224-r1/source/`；
开发机原树仅有复制前就存在的 `target/linux/generic/config-6.12` 和
`target/linux/x86/image/64.mk` 两处改动，未在原树应用补丁。副本中的
`fstools`、`istoreos-files` 已应用参考补丁，C helper 已纳入 `istoreos-files`
构建。SDK 构建的 `istoreos-files-1.0-r68077.apk` SHA-256 为
`110134e1aced2fe83be348a53d965d5d277493be32e6760f34c7d60252414eb2`；
`block-mount-2026.05.23~16718b6e-r1.apk` SHA-256 为
`9c513de397adf94b72b074a1822e5108f170c2127e9ef80d74dde3390e340aff`；
其中真实 `block` 程序与 v4 `10-mount` 一同打包，后者与测试机脚本哈希一致。
包内 helper SHA-256 为 `3acf7723303d83e93fa3a5292976d6affb939b3bebd185890cefeaa179c99cc3`；
已替换测试机上先前手工编出的 helper，原件另行备份。受管 dm 的 block/port
判定、带标签的只读自动清理 loop 判定、外部 loop 对系统原生 block/port
脚本的委派，以及 Quickstart 服务重启后的就绪检查均通过。
两份固件 APK 的安装模拟只会替换 `block-mount`、升级 `istoreos-files`，没有 zlib/libubox
事务；`istoreos-files` 包的 SDK 构建版本为 `r68077`，测试机当前为 `r11`，
因此没有把整包安装到运行中的设备。源码补丁、原树状态、构建日志及 APK 保存于
`/builders/projects/lighthost/releases/quickstart-hotplug-firmware-25.12.6-x86_64-20261224-r1/`。

为通过 SDK 的真实包构建，先补齐缺失的 `ncursesw`、`blkid` 构建依赖，
再为 `fstools` 和 `block-mount` 声明它们实际链接的 `libubox`、`libubus`。
这没有升级测试机上的系统库。正式源码副本尚未形成完整固件镜像；恢复点与镜像
在未集成策略的默认固件上继续拒绝写操作。测试机的 Incus 守护进程尚未初始化，
也没有可销毁的 VM；冷启动与实际镜像操作尚未验收，不标记恢复功能验收完成。
当前 Quickstart 核心存储候选包的验收不以这两项为门禁。

提交前复核又修正了旧 `ordinary-ext4` 多目标计划的事件栅栏：同一次 tmpfs 遮盖
现在按计划涉及的每个父设备，在写入前后分别等待热插拔事件完成。该改动已通过
`go test ./...`，并在 iStoreOS 25 测试机的两个临时 loop 上实测遮盖、双设备
事件栅栏与解除；镜像、loop、遮盖日志均已清理。尚未运行旧 ordinary API 的
完整双盘格式化任务。改动发生在上述 r8 APK 安装测试之后，因此 r8 只证明此前
的单盘、LVM 和 RAID 路径；正式 APK 必须从包含此修正的干净提交重新构建，
不能直接发布 r8。

同次复核也让旧 RAID 创建、增盘等多目标请求对全部已签名目标建立栅栏，
而非仅第一个目标。两块成员盘的请求回归测试已通过；此前 r8 上的 RAID
实机测试只覆盖单父设备栅栏版本。

## 2026-12-25 遮盖恢复复核

- 每次 tmpfs 遮盖使用随机令牌派生的挂载源；恢复时同时核对挂载源与已记录的挂载 ID。
  因此，即使进程在写入挂载 ID 前退出，也不会把别的 tmpfs 当作自己的遮盖卸载。
  旧版日志仅在已有匹配挂载 ID 时继续支持恢复。
- 多设备写入计划把所有父设备写入同一恢复日志。正常结束、初始化失败以及进程异常
  退出后的恢复，均在解除遮盖前对已开始栅栏的所有父设备逐一发送并等待事件。
  栅栏失败与卸载失败都会返回给调用方；单盘与多盘共用同一个协调接口。
- 修改后的 `go test ./...`、前端 291 项测试和 `vue-tsc --noEmit` 全部通过；
  固件根目录暂存脚本 7 项测试通过。在 iStoreOS 25.12.6 测试机上，用两个临时
  loop 验证了多设备日志、遮盖和恢复；另用带存活写入子进程的异常退出验证 watcher
  自动恢复。原 `10-mount` 哈希不变，遮盖挂载、日志、loop 和镜像均已清理。

上述实机测试使用当前源码编译的临时探针；r8 APK 不包含本节改动。
将这些改动作为正式包发布前，仍须从新的提交重新构建 APK。

## 固件源码副本与构建

源码副本位于上述 `/builders/projects/lighthost/work/quickstart-hotplug-firmware-25.12.6-20261224-r1/source/`。
当时从本仓库应用的 `hotplug-policy.patch` 现已移除；以下是历史构建记录，
不作为当前固件集成步骤。C 文件当时复制到
`source/package/istoreos-files/block-hotplug-policy.c`。以
`/builders/projects/lighthost/work/istoreos25-apk-x86_64-20261220-01/sdk` 为
`TOPDIR`，在依赖 `libncursesw`、`libblkid`、`libubox` 已进入 SDK staging 后执行：

```sh
source=/builders/projects/lighthost/work/quickstart-hotplug-firmware-25.12.6-20261224-r1/source
sdk=/builders/projects/lighthost/work/istoreos25-apk-x86_64-20261220-01/sdk
make -C "$source/package/istoreos-files" TOPDIR="$sdk" COMMITCOUNT=68077 CONFIG_PACKAGE_istoreos-files=m compile -j1 V=sc
CCACHE_DISABLE=1 make -C "$source/package/system/fstools" TOPDIR="$sdk" CONFIG_PACKAGE_block-mount=m compile -j1 V=sc
```

构建机的 `/builders` 余量约 17 GiB，本轮没有启动整套固件镜像构建。

## 代码边界

遮盖只保护同步写盘任务。`ordinary-filesystem` 纯挂载、LVM 纯读/挂载以及 RAID 删除
不需要以可能消失的目标设备作为栅栏。恢复点和镜像的持久 dm/loop 归属由固件 helper
根据稳定 VG UUID 和访客 loop 标签判断。旧 NAS 入口仍有独立的存储命令与模型；
它们已接入遮盖，但完整几何/占用核验仍需迁移到签名编辑器后才能宣称与新编辑器等价。
