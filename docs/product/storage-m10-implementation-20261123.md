# M10 实施与验证（LightHost 专项排查已重新授权）

M10 尚未验收。沿用 M00–M09 的资源身份、签名计划、共享宿主锁和持久任务，不另建一套执行器。

## 2026-11-23 继续执行检查点

用户要求先提交代码，再专项排查 LightHost/Incus，重新授权最多三轮优化。起始实现和证据已提交于 `0edd842`，当时工作区干净；保留上一轮失败证据，不重放失败任务。新预算独立计数，起始检查点尚未消耗，下文记录第 1 轮的修复和通过结果。

专项任务树：核对运行版本与既有失败结果 → 建立可重复失败的 owner 恢复闭环 → 逐边界定位 stop/restore/start/权限清理 → 每轮只修正已证实原因并复测 → 恢复、克隆、删除与数据读回通过后继续 M10 剩余验收。

专项验收：实际 owner API 的恢复、克隆、删除成功；原实例和独立克隆正常运行且 sentinel 一致；原恢复点保留；QuickStart 原键查回与失败记录不改写；不直接修改 Incus LV，不改变 RAID 业务。最多三轮仍失败则暂停并提交证据。单纯环境探测不记为优化，改变修复方案并正式复测计一轮。

### 新授权排查：已确认的热插拔竞争与第 1 轮修复

旧 v4 原键查回仍失败；新增诊断基线同样在 Incus `snapshot restore` 返回 `Error: In use`，stop/start 本身成功。复用同一恢复点的原生恢复及 owner 恢复也出现成功，故不能将问题归结为恢复能力完全缺失。关键问题是成功后宿主实例挂载目录仍消失，后续 stop 已停止实例却返回 chown 路径缺失。

短时系统调用追踪确定实际卸载者为 `/sbin/block hotplug`：PID `29218<block>` 对正在运行的既有 Incus 根卷挂载执行 `umount2(..., MNT_DETACH)`，随后 `rmdir(...) = 0`。见 `M10/owner-diagnosis/root-cause/block-unmount.txt`。仅记录热插拔身份字段的诊断 hook 还确认：remove 事件 4911/4913 不含 DM_UUID，处理时 dm-39 已暴露新的 Incus LV UUID；不能按内核编号或重复的 EXT4 UUID 判断被移除的旧映射。

第 1 轮修复在 `storage/hotplug` 集中实现负向保护，不另加写入执行器、不获取宿主任务锁（热插拔可能由持锁任务触发）。DM remove 不再调用通用 block 卸载/删除目录，DM 所属模块须先卸载再删除映射；外部 DM 的空挂载目录也不再靠迟到 remove 自动清理。DM add 对系统与 Incus 已登记 VG 按完整内核 VG UUID 排除自动挂载；不属于已登记 VG 的 add 在固定当前块设备 FD、重新读取身份与归属后保留原处理，FD 继承给旧工具直至退出，防止检查后编号复用。身份或登记不可核实时推迟自动处理。普通盘、分区和 MD RAID 直接调用原 `/sbin/block hotplug`，没有修改 RAID 请求协议或业务规则。

配套 `10-mount` 和 guard 协议必须同时安装且通过权限、内容核对；正式来源及执行前均检查，缺失时仅阻止相关恢复点/备份写入，已有记录仍可查看。生产包安装归 M11 接入，不能将源码里的 hook 当作系统已安装。VM 的原文件保存在私有工具目录；仅将原 root:root 0775 的 `/etc/hotplug.d` 收紧到 0755，以满足可信父目录要求，未放宽权限检查。首次验收因此在计划前被拒绝，没有接收任务；修正安装后沿同一测试键继续核对。

实际复测键为 `m10-3d0a-api-owner-*-optimization-1`，输出目录 `M10/owner-diagnosis/optimization-1`。验证额外覆盖快照后修改独立样本、恢复原内容，以及源/克隆心跳持续推进和宿主挂载目录保留。本轮四项 owner 操作全部成功：恢复点 `01a20744-a49f-7726-9f2e-fb0874113fbc`，独立克隆 `01a20745-26c1-76a3-8282-1c9274c1776a`。原实例与克隆两份 sentinel 相同，快照后改动恢复、两边心跳推进和宿主挂载目录保留均通过；原恢复点仍 available。详见本轮 `summary.json`。本专项使用新预算中的 1 轮，阻塞已解除；M10 剩余验收继续，尚不宣称整体通过。临时 Incus 包装和诊断热插拔 hook 已从 VM 撤下；正式复测使用原生 Incus CLI。

## 接入边界

- LightHost 的恢复点通过已有 owner API 创建、恢复、克隆和删除，使用 environment/point ID 与 generation；禁止直接改 Incus LV。停止一致性依照 owner 实际结果，不声称数据库静默或跨外部卷一致。
- 系统应用卷由系统 LVM 模块处理。离线恢复要求无挂载、无消费者；在线创建只针对已登记系统 EXT4 thin 卷，使用 LVM 原生文件系统冻结和独立命令守卫，不冻结宿主/Incus 文件系统。
- 备份复用 sdkapptunnel 的 Backuprepo CLI 和仓库格式。源视图租约与引擎仓库租约分别管理，选定目录和排除范围写入 source descriptor。
- 容器恢复点可由 Incus 发布为私有不可变镜像，再导出、受限解包到私有工作区并只读挂载。此过程不修改原卷。VM 镜像必须先识别来宾文件系统；未接入识别器时明确拒绝目录读取。
- 临时视图用独占 flock 防止活跃租约被回收；子进程继承租约。回收只处理本模块登记且身份核实的资源，不按名称猜测删除。恢复写入独立空目录，不能覆盖源/仓库/其他应用目录。

## 原生开发验证

目标仍为 root@192.168.30.7。原 M07 精简 Go PID1 不处理默认 SIGPWR，正常停止超时，owner 返回 runtime_dependency_unavailable，错误恢复点保留。仅测试实例配置 `raw.lxc=lxc.signal.halt=SIGTERM` 后，5 秒正常停止成功，启动后原文件 hash 保持；源码样例补充正常信号处理，未修改外部 LightHost 仓库。

真实 owner 创建操作 `01a2060e-a293-767f-9706-62906c8b6211` 成功，恢复点 `01a2060e-a293-7e90-9c0a-e72458d9ace2` 为 available/stopped/legacy_root_config。原失败记录不改写。只发布该恢复点得到私有镜像 `1df257dd51027da7acf8d9160ce881083c9d6750f9270117f33c4b0987ebfb8f`，导出已完成；这仅是开发链路证据，不代表 M10 完成。

只读视图实际创建、数据校验、写入拒绝、活跃租约保护及释放已通过。修复同一文件系统局部只读 bind 被误判为全局只读的问题，新增混合挂载、全只读和设备只读反例。

Backuprepo Roots 接受目录，测试清单中的根目录文件被拒绝；适配器现在先核对真实目录。CLI 的源/恢复目标不能直接使用描述符符号链接作为根。源改为已固定私有父目录下的真实 `view`；恢复通过目标目录 FD 设置子进程 cwd，并使用相对根 `.`。回归验证路径被替换后仍只写入原目录，避免挂载丢失后写入同名目录。

原生备份选定 `data`、`sbin`，仓库检查通过；独立恢复 3 文件/2 目录，2556737 字节按引擎 manifest 的 BLAKE3-256 独立读回，恢复出的 Go 样例应用实际运行。详见 `M10/initial/owner-restore-development.json`。此前失败/部分恢复目录保留；不据此将应用通用运行验证标为已自动实现。

正式后端已加入所属模块恢复点计划/任务、备份与独立恢复、取消请求和租约回收。下文记录已完成的开发验证；本里程碑未验收，LightHost 恢复点使用三轮优化后仍失败，此前暂停，现按顶部新授权继续。

## 系统卷开发证据与后续验收

通过原系统 LVM 签名计划，在已登记 M05 4Kn 测试镜像的既有池 `9a43cbc1f3789cd89651620b_apps` 创建独立 128 MiB 测试卷。卷 ID `c1d2c883530ce96b400eecba`，LV UUID `VPww9X-TOAU-dWP3-31qm-zXOg-0ltu-EeI1uq`，EXT4 UUID `02b23017-1127-49a0-82e9-83453c2e8854`。仅在此新卷写入 32 MiB 样本，SHA256 `371036ccdfc733fa30542a26a4f276536147c906d1570f0becc1d6f8b868c311`；随后卸载，通过新所属模块签名任务创建只读、默认不激活的恢复点 `8febb5ecbc407ae4faec8c230d494e42`。原有卷未写入。开发证据为 `M10/initial/system-*-development.json`。

系统卷 provider 已接到生产路由。合并恢复保留原 LV UUID/EXT4 UUID，读回原 32 MiB 数据通过；删除后持块实际由 1803 降至 1287（64 KiB 数据块），未把逻辑容量当独占物理占用。系统卷只读视图、写入拒绝、活跃租约保护和释放已通过。证据为 `initial/system-restore-*-development.json`、`system-reclaim-*-round2.json`、`system-view-round2.json`。

在线路径曾先 FIFREEZE 再创建 LVM 快照，实际触发二次冻结 EBUSY；失败任务保留，解冻及卸载完成。依 [LVM 2.03.25 实现](https://github.com/lvmteam/lvm2/blob/v2_03_25/lib/activate/activate.c) 改为 LVM 自身冻结。独立守卫限定固定 snapshot argv，持有原 PV/宿主描述符；30 秒限时后杀死并等待命令组，再按内核 DM UUID 核对并恢复原映射，不加载新映射表。独立于 HTTP 生命周期，异常结果标记一致性未知。未确认冻结通过库存/启动守卫阻止其他写入；重启回收不要求先读取可能仍挂起的文件系统。普通 EXT4 不因此依赖 LVM。

实际在线创建任务 `0a9922745518b7eed2a0c83b6665e8d7e0545e9b57642af3d5a3775bdbb672b1` 成功；恢复点 `81b09f5103e989e8932b980747a42b6f` 为 available/filesystem_ext4，测试挂载已卸载。原停顿任务 `00f225ec737c75760cbe89ba60aacf928dfac883b19153bf6fde4614a60e5cac` 已核对并保留失败结果，不重放。系统卷批量来源/恢复点读取已分别只采集一次库存；工具探测的后代持管道超时有回归验证。旧 `system-freeze-*-native.json` 是已撤下的显式冻结开发探针，不能冒充现行 LVM 守卫整体验收。

正式 HTTP 路由的系统卷与 LightHost 容器备份/独立恢复均通过，分别见 `initial/api-system/summary.json`、`initial/api-lighthost/summary.json`。仓库检查与恢复文件 BLAKE3 读回分别记录；LightHost 恢复出的样例应用实际运行，见 `api-lighthost/application.json`。相同提交键返回原任务，只读 apply 拒绝。修复同一 EXT4 上不同独立目录被误判重复目标的问题，保留每个目录的签名身份并合并资源锁；独立恢复目标仍不得位于被保护系统卷。

生产 Vue 六组交互通过：逐操作能力/未知点核对、覆盖及一致性、VM 目录识别未接入、独立验证状态、手机确认抽屉/焦点、坏响应保留、接收响应丢失后沿原键查询、只读权限及引擎缺失、三宽度明暗无溢出。证据为 `initial/browser-development/review.json`；已查看手机暗色确认截图。后端新增恢复点显示缓存跨服务重启保留未知记录，缓存不能用于写入授权。相关 storage/server、race、Web 类型检查已通过，后续改动仍需最终全量重跑。

### LightHost 恢复点使用的环境修正（三轮后仍失败）

正式 owner API 创建成功，使用恢复点多次返回 runtime_dependency_unavailable；失败任务及 owner 操作编号均保留，没有原键自动重试。

1. 原精简容器缺少 `/bin/sh`，无法运行 owner 的 Docker 访问权限清理脚本；只给此测试实例补齐 VM 自带 BusyBox/musl/libgcc、sh/id/rm，原 sentinel 保持。
2. 使用恢复点后，Incus 的实例挂载路径出现缺失；只重建既有测试实例的空挂载点后正常启动，未改 Incus LV，原 sentinel 读回保持。
3. 进一步日志明确报 `Built without AppArmor support`。当前 `m07-native-r8` 测试运行包的 nesting.conf 仍含旧 AppArmor 行；上游现有 `patches/openwrt-packages/lxc/0001-drop-apparmor-profile-from-nesting-template.patch` 已删除此行。仅在 VM 此测试包应用相同一行修复，原文件备份在私有工具目录。修复前 SHA256 `7edc33aed6c760339ce953d6df733a765080feef9d7574f55f68f9523cab76e8`，修复后 `36ee1d0a846397dcd234aab6d5a4ac27a6873446f234c026f6a03722ea1f4fe1`。此差异必须计入测试版本，不能声称原 r8 包未经修改已通过；正式打包属于 M11。

第三轮环境优化的新任务键为 `m10-3d0a-api-owner-*-v4`。创建成功，使用恢复点任务 `d67651bad603976fca1f84fd978993f0e532aae7fb1bcd78bd563d3656ac8342` 仍失败，owner 原操作为 `01a20721-628a-70d6-a5a8-8e082bfd44de`，原始结果 `runtime_dependency_unavailable` / `retryable:false`。证据为 `initial/owner-api-lifecycle-v4/restore-task.json` 与 `owner-operation-failed.json`。最终根因尚未确认；不能声称移除模板行已修复整条链路。已按用户三次上限暂停 M10，不继续创建新任务键、克隆或删除。后续恢复开发需要用户重新授权继续排查与重试上限。

仍需完成 owner 使用/克隆/删除的当前复测、备份目的缺失/写满/视图失效到 M09 提醒的正式链路、取消/崩溃及服务/VM 重启回收、两轴代码审查和完整 RAID 持续回归。正式整体 PASS 前保持 M10 为实施中。首页原型 blob 仍为 `45c43229552804b032470d75a63f9ea95fc2f7c1`，只在当前 worktree 开发，上游未修改。

暂停收尾：专属 API、预览、SSH 转发已停止。停止测试实例时原运行时再次报空挂载点 chown 失败，随后仅重建此实例原有挂载目录并正常启动；没有再次执行恢复点。恢复后的两个 Incus sentinel 均为 SHA256 `618a1597d1e211efb652dd6db1f416b551e6ba31ee7760d0422109469f66309e`，Docker 内容保持，MD101/102 均为 `[UU]`。见 `initial/stop-data-check.txt`、`stop-instance-restored.txt`。原失败任务、原恢复点、备份仓库和独立恢复数据保留供后续排查。

审查补强：协议输出改为私有有界字节切片，`io.Copy` 回归先复现嵌入 Buffer 的 ReadFrom 绕过，再转绿；测试脚本明确拒绝 Python -O，并使用 shell 引用及真实 mountpoint 检查。能力理由分别报告未安装、权限不可信、脚本不匹配、检测超时/失败与协议不支持。备份引擎取消的真实子进程/管道/继承 flock 回归先失败（2 秒后仍占锁），进程组取消与限时等待后 0.2 秒内通过；该改动不改变 worker 崩溃后存活读取进程持有租约的规则。


## 继续实施：真实备份故障与清理

独立 96 MiB/4Kn 新建普通文件镜像已登记，UUID `8482252e-2233-4c8d-9e96-c0acd1b780c2`，image key `test-image:4ff4b0b973d8b12663ee2c1a48e63889`。只将新建 O_EXCL 普通文件 FD 交给 mkfs，没有格式化已有块设备。只在此文件系统填满/卸载；视图失效只卸载当次登记且核对 mount ID/设备/所属点的只读挂载。

首次故障暂停器误用本机 BusyBox 不支持的小数 `sleep 0.1`，引擎提前退出。`faults/missing`、`full`、`full-v2`、`control` 已明确标为 invalidated-harness，保留原任务，不计验收。改为整秒等待，注入前后同时核对 PID、内核 start time 与任务 running；无故障对照 `control-v2` 已实际完成备份及仓库校验，证明包装透传真实引擎，不伪造 CLI 结果。

有效原生结果：`missing-v2`、`full-v3`、`view`、`cancel` 全部通过。写满记录实际 ENOSPC/0 available blocks，并显示 `BACKUP_REPOSITORY_FULL`；各失败原键查回原任务，M09 提醒绑定签名前确认身份。取消保留 cancelled 业务结果，不新建失败提醒，也不清除之前失败。每项均核对视图记录为零、原 32 MiB A5 数据 hash 保持、原恢复点仍 available；新仓库与此前部分写入目录均保留。

故障检查揭示并修正真实清理缺陷：公共执行器此前在首个命令失败后连临时视图停用也禁止。现在普通命令继续保持失败即停；只有显式拥有者清理上下文可写入独立的清理步骤日志，写入前仍须成功持久化，原失败不清除，资源身份/宿主租约不绕过。准备视图失败的清理也保留宿主租约和清理日志，仅解除已取消的请求生命周期。测试均先红后绿，原 RAID 普通命令失败停止回归保持通过。

前端接受后台崩溃后的 unknown 备份/恢复记录，并明确显示待核实；坏响应仍拒绝替换既有记录，持块采样校验日期和数字。npm test 从固定仓库根运行。Go 全量、Web 74 项、类型检查和相关 race 已通过。持续进度见 `M10/continued-progress.json`。

M10 仍未验收。VM 来宾文件系统支持范围已作为产品语义问题询问；不能把当前 VM 禁用说明当作该项已实现。配套生产包/真实 LuCI 完整集成仍归 M11，当前测试环境含已登记的 hook/守卫与此前 r8 nesting.conf 修正。

## 冻结、崩溃及两次重启验证

现行生产 LVM 守卫原生超时验证通过，见 `freeze/timeout/summary.json`：仅对登记的 M05 4Kn 原卷执行真实内核 suspend，再注入 90 秒 lvcreate 挂起；30 秒保护终止命令并解除原卷冻结。任务真实失败、原记录保留，冻结状态 released、一致性 unknown，没有声称创建成功；32 MiB A5 原文件 hash 保持，普通卸载成功。守护程序对外错误经过脱敏，不能仅凭命令错误文本推断超时，注入边界与实际时间另有记录。

备份工作进程崩溃通过，见 `faults/crash`：在精确 PID/start time 校验后终止 API worker，实际引擎子进程仍持有继承的宿主及视图租约；flock 非阻塞尝试明确被拒绝。服务重启未删除仍在使用的视图。随后仅终止该引擎的精确进程组，保留未到期孤立记录。第一次正常 VM 重启从 `8ebe0f03-3bce-4dd0-a84b-e7d29317c6ed` 变为 `55270787-ef6a-4580-af40-4062c77e31ae`；08:50:43 观察到旧启动记录已清理，早于原到期 08:52:02。任务须显式核对才转 interrupted；确认查看仅放行后续预检，不重放任务，不能把服务重启后的原 running 记录误称为已自动确定结果。

第一次冻结崩溃验证器依赖此内核未提供的 `/proc/PID/task/PID/children`，在终止 worker 前退出，原任务实际走到超时。`freeze/crash/qualification-validity.json` 明确将该次崩溃资格作废，保留原任务。改用真实 PPID 与精确命令行、start time 核对，固定新测试键 v2，见 `scripts/review-storage-freeze-crash.py`。`freeze/crash-v2/summary.json` 通过：实际冻结中终止 worker，独立 guard 存活并保有宿主 lease，随后自行恢复精确原 DM UUID；已终止的 worker 无法执行 finally，冻结日志仍为 held，未虚报快照。

第二次正常重启为 `071581dc-91a7-43c7-bf1e-7c84cd5532ed`。启动回收将旧冻结记录保存为 boot-recovered/unknown，原数据 hash 保持；原系统和 owner 恢复点仍 available。两次重启后源实例和独立克隆运行、Docker 样本运行，三份 sentinel 保持；MD101/102 原 UUID 不变且均 `[UU]`，证据见 `boot`。没有格式化物理盘。

最终生产 Vue RAID 和恢复点各六组回归通过；重新查看手机暗色和桌面浅色截图。生产/设计构建及 Linux ARM64/ARMv7 guard 编译通过，测试 helper 单独编译通过。两轴限定复核见 [M10 专项代码复核](storage-m10-review-20261123.md)。原生故障引擎包装已恢复为原始真实引擎；临时 API、预览和隧道在收尾停止，保留原任务、仓库及恢复点供检查。

本次重新授权的优化预算使用 1/3，LightHost/Incus 专项已通过。M10 保持未验收，只剩 VM 来宾文件系统范围的产品语义决策及其实现验收：建议先支持单盘 Linux EXT4 目录备份，NTFS、加密和多盘结构明确识别后说明不支持；若要求这些结构本轮全部可备份，需要同步扩大实现与测试矩阵。`storage-milestones-20261122.md` M10-03 和生产契约 B15 要求先识别来宾文件系统，不能将统一禁用入口作为完成。


## 单盘 Linux EXT4 VM 实现与最终验收

2026-11-23 用户确认首轮只支持单盘 Linux EXT4，其他能力必须记录。实现和支持矩阵见 [VM 来宾文件系统](storage-vm-guest-filesystems.md)，后续 TODO 为 `ff79a9d4-2ce5-4b85-a913-716e6e0b2985`，未开始该后续任务。生产实现提交 `3102fec`、`aa8b00f`，设计原型与首页不改。

归属层先核对环境/恢复点及一个受管根盘，通过 Incus 创建短名、停止且禁止自启的私有 COW 副本再发布导出，避免原 VM 快照完整 DM 名称超过 127 字节。每项临时资源在写入前持久登记，清理核对 source/point/view 标签；运行或归属改变时保留，绝不强制停机。通用页面没有直接写 Incus LV。容器原 rootfs 语义独立保留；RAID 协议及业务判定未增加。

`guestfs` 模块负责有界封装/布局识别及只读挂载；拒绝外部 backing/data 引用、冲突签名、多数据文件系统、加密与未知结构。辅助分区校验实际 FAT/swap 内容与几何，BIOS 尚不支持。转换只读取导出副本，原恢复点不变；loop 只映射已核实的 EXT4 范围，RO/AUTOCLEAR、ro/noload/nosuid/nodev/noexec，保存并核对原文件 dev/inode、范围、mount ID 与 boot ID。动态 loop 节点仅在私有工作区创建，不依赖系统自动生成 `/dev/loopN`。基础 loop remove 改由所属模块清理，避免迟到事件伤及复用编号；普通物理盘、分区与 MD 保持旧路径。

测试运行时采用新建 `m10-3d0a-vm-r8` 测试组合，原 r8 未被覆盖：复制登记的 r8，再加入本地既有 QEMU 9.1.3/Incus agent 6.0.6 组件，83 项文件 SHA256 核验。原组件仅曾做 direct-QEMU 验证，本次没有冒充其原已通过 Incus 发布资格。通过设备签名 feeds 安装 prlimit 2.40.2 和 sgdisk 1.0.10；原生创建首次因缺 prlimit 失败的 owner 操作保留，补齐后仅以明确新测试键 v2 创建停止的 1 GiB GPT/EXT4 文件备份样本。临时 VM preview 开关实际影响产品策略，已按 finally 恢复为 0，正式 VM 产品入口仍关闭。catalog 测试行最终撤回，原 catalog 恢复；测试组合保留并明确标注，正式打包仍需 M11。

原生 VM v1 发布失败的任务、v2 动态 loop 节点缺失的任务保留；修正后 v3 完成真实备份、仓库校验和独立恢复，文件读回 BLAKE3 通过。只读视图真实写请求返回 EROFS，原 raw/QCOW2 SHA256 保持。取消删除挂载、镜像与私有副本；worker 崩溃后仍存活的读取进程保有继承租约，服务重启不误删。停止精确读取进程后，正常 VM 重启从 `071581dc-91a7-43c7-bf1e-7c84cd5532ed` 到 `0c198f00-4a81-411b-b49b-8caf83f2c6ae`，10:33:42Z 观察到旧视图已回收，早于原 10:35:27Z 到期。原崩溃任务经显式核对为 interrupted，业务记录同为 interrupted，没有重放。验收脚本曾误期望 unknown，已修正，该断言失误不是生产状态缺陷。

重启后原点 available、系统 32 MiB A5 SHA256 保持，源/克隆 Incus 和 Docker sentinel 保持；MD101/102 原 UUID 和两组 [UU] 保持。测试 VM 从未启动，不宣称来宾 OS 启动成功。独立恢复出的应用运行由此前容器样例证明，VM 本次仅证明目录数据恢复。真实 GPT 与整盘/MBR、EFI/swap 的单元覆盖分别记录。

最终 Go 全量、guestfs/recovery/hotplug/lease race、Web 75 项、类型、生产/设计构建、Linux ARM64/ARMv7 守卫编译通过。生产恢复点界面七组、原 RAID 六组回归通过；已查看手机暗色确认和桌面浅色只读截图。两轴限定审查各 0 项明确问题，见 [复核记录](storage-m10-review-20261123.md)。测试 API/5182 预览已停止，真实备份引擎恢复，无待触发故障或视图记录，宿主 lease 空闲；诊断用私有镜像/副本按精确身份删除，业务源、原任务、仓库、恢复数据和恢复点保留。

M10 最终 PASS，完整证据索引和限制见 [acceptance.json](../archive/evidence/storage-production/M10/acceptance.json)。重新授权的三轮优化已使用 3/3：DM 热插拔保护、VM 短名副本导出、动态 loop 私有节点；最终验收通过，没有进入第四轮。当前默认镜像处理预算 4 GiB，非 EXT4/多盘/加密/BIOS/4Kn/大镜像及未实测组合均保留清单。M11 宿主完整集成、正式包/升级和物理盘未执行。
