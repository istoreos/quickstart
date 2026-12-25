# M4f 根恢复点：基础内容身份与后续快照门禁

F0 基础摘要、F1a 运行时预检、F1b 真实创建及只读内容已有独立通过结果。最新授权追加第 2 轮 worker 丢失通过，随后同池业务与真实 origin/tpool 阻塞取消通过；范围见末尾记录和开发账本。生产恢复点、删除、离线恢复或维护仍未开放。M4e 首次开启/续作及父镜像保持，points 同一 boot 的根文件/UUID/属性已重新核实。

`BaseIdentity` 将固件审计身份、实际基础 EXT4 UUID 与固定 `/overlay/upper` 的内容摘要绑定，明确排除外部权威控制的 `etc/quickstart/storage`、`etc/quickstart/sandbox` 子树。内容、权限/UID/GID、inode flags、硬链接关系、扩展属性与特殊节点身份参与；访问时间不参与。原始内容、文件名及单文件摘要不会输出。已读节点在结束前再次核对身份/ctime，变化、覆盖挂载、跨设备、读取失败、取消及大小/数量/深度边界均拒绝。该摘要用于后续创建前后与离线恢复前比较，不宣称把正在变化的基础文件系统做成了事务快照。

沿用 [Linux 6.6 ioctl 实现](https://github.com/torvalds/linux/blob/v6.6/fs/ioctl.c#L665) 的 FS_IOC_GETFLAGS；该调用把 flags 写到 unsigned int。具体 flags 包括 immutable/append、verity、casefold 等，见 [Linux UAPI](https://github.com/torvalds/linux/blob/v6.6/include/uapi/linux/fs.h#L216)。当前按保守完整 flags 纳入摘要，不把 inode 物理编号当内容版本。

复用边界：后续只扩展现有 recovery/SystemPoints、原生 LVM 冻结监督与窄 namespace；通用 protected、Incus 与 RAID 均不放开。原 guard 已由 LVM 自行冻结/恢复映射，不能额外 FIFREEZE。必须先把其配置/归档/监督和控制路径从被冻结的根中隔离并完成故障解除验收；尚不能据普通应用卷 guard 可用宣称根在线快照可用。

本地证据：base-red、base-concurrent-red 分别证明缺接缝及“已读文件在读后续文件时改变”的回归会失败；base-final-race、base-backend-full 为当前领域/race 与完整 storage/RAID 回归。三种 guard 目标构建分别记录，只有 amd64 拟在专属 VM 真运行，ARM 仅编译。

专属 VM：[base-fence-r1](base-fence-r1/review.json) 的 8 项检查及 6 次真实采样通过，必要控制写入不影响摘要，基础内容/权限变化改变摘要，删除自有测试文件后恢复原身份；没有遗留测试文件。原根哨兵、任务与启动身份保持。

F1a 仅覆盖执行器前提：[runtime-native-r1](runtime-native-r1/review.json) 的 4 项只读检查通过，追加 `/var/run` 与 `/dev` 的实际 tmpfs 核实后，[最新候选](runtime-native-final/review.json) 4 项也通过，分别保留，不累计为更多功能覆盖。使用 `/rom/lib/libc.so` 显式加载 ROM LVM 和 ROM 库，私有 tmpfs 配置禁用备份、归档、设备文件、hints、syslog，保留原生同一 inode 的锁目录。没有修改宿主 LVM 配置，没有执行 lvcreate。诊断 guard 只放私有 tmpfs，生产安装路径未替换。

root-supervisor-red 证明旧 reap-before-resume 不满足根卷专用取消协议；首轮 race 检查捕获的是测试回调读取 exec.Cmd.ProcessState 的竞争，已移除这种不安全观察，保留原失败报告。root-runtime-final-race 包含真实 exec.Cmd 的完成依赖清理释放测试、取消时及等待后双重解除、正常/失败/启动失败和清理错误传播。该测试模拟等待依赖解除，不冒称已复现内核 D 状态或完成实际根冻结故障验收。根专用监督器尚未接到任何写入口，通用卷监督协议不变。

F1a 只是执行器前提，不能代替后续真实根快照、安全故障解除及同池业务验收；具体已完成与剩余范围按下述 2026-12-01 记录理解。

2026-12-01 生产开发：新增 `RootRecoverySession`，复用 PV/LV 固定与严格命令，不向通用 API 开放格式化、扩容、卸载、根删除或合并。`SystemPoints` 复用持久记录/历史/原点核实，根记录位于基础控制区 `root-points.json`，独立 guard 先核对外部意图，再由密封 memfd 运行；主机锁与 PV 固定描述符继承，LVM 输出只在解除后回传。只读视图保留 UUID，局部根资格区别已登记且实际只读的点，通用 DUPLICATE_UUID 标记不改变。

- [真实创建第 2 轮](create-native-r2/review.json)：9 项通过；第一次仅因缺 nohup 未启动 worker，改为自身 Setsid 启动后通过。
- [只读内容第 2 轮](read-native-r2/review.json)：9 项通过；内核只读/noload 视图中原文件、UUID、权限和属主保持，创建后的新文件不在点内，临时视图及映射已解除。第一次 debugfs 缺失和重复 UUID 清理失败如实保留，未重建点或修复文件系统。
- [worker 丢失 R1](worker-loss-native-r1/review.json)、[R2](worker-loss-native-r2/review.json)：未发送终止信号，worker 均正常完成，因此现有三个点都有明确成功记录；不重放这些创建。R2 确认内核不提供 `/proc/tid/children`。
- [R3](worker-loss-native-r3/review.json)：在认证前置 SSH 255 失败，未启动新 worker，未发送信号。后续只读 SSH 横幅交换超时；外层 boot 保持、无新 RootStore，QEMU 仍 running，观测到外层可用内存约 150 MiB、根剩余约 385 MiB。未捕获已核实的因果关系，不把资源压力当作确定根因。未强停 QEMU、未覆盖镜像、未自动清理父镜像或证据。

最终本地 `f1b-final-race.log`、`f1b-final-backend-full.log` 通过。当前范围不含签名 HTTP/生产浏览器恢复点验收、worker 丢失成功验收、冻结窗口故障解除完整性、同池生产生命周期、跨重启/离线恢复、退出/重置/回写、ARM 真运行或外层部署。后续须先恢复可观测性并完成剩余安全门禁，再开放 A 流程。

授权追加第 1 轮：恢复本地转发后 SSH 可用，同一 boot、原文件/属性、FS UUID 和三个成功点均重新核实。历史横幅超时未在本轮复现，原因未确定。唯一一次 native 尝试在 blocks 来源前置失败，未有新意图/guard/终止信号；事后来源已 fresh，不能代替失败时证据。补了启动失败先保存结果以及来源 LastError 透传，相关 race 通过，未再次运行门禁。证据见 [worker-loss-extra1](worker-loss-extra1/postmortem.json)。当前连接已恢复，但 worker 丢失验收依旧未通过；后续还需核实观察器负载与来源失败的关系，不能将其猜测写成结论。

末次 HTTP 状态读取发生 RemoteDisconnected，随后 SSH 只读命令也超时；不能将此前 SSH 恢复或 sources=fresh 记为当前连接健康。前置已核实 boot/UUID/哨兵/属性，worker 失败后一次成功 SSH 取得原三个记录及哨兵哈希；最后时刻内核根状态和新 blkid 未核实。postmortem 标注成功观测来源与后续核实限制。

以上连接限制是追加第 1 轮的历史结论。追加第 2 轮恢复转发后 SSH/HTTP 与同一 boot、文件/属性、FS UUID 均已核实。旧全进程扫描对比未重现 blocks 超时，不宣称已确定历史根因；lab 观察器改为持久意图通知后才开始扫描。

- [worker-loss-extra2/native](worker-loss-extra2/native/review.json)：9 项通过，确实只终止已固定 worker、密封 guard 存活并结束；仅核对原意图后接纳快照 UUID，一致性仍 unknown/unverified。
- [coexist-native-r1](coexist-native-r1/review.json)：25 项/3 个签名任务通过，新通用卷完整挂卸载、文件/UUID/配置保留，根点和控制不变。
- [root-cancel-native-r1](root-cancel-native-r1/review.json)：9 项，真实原根 O_DIRECT I/O D 状态、SIGKILL 后先解除再回收及最终再次解除，约 69ms。
- [pool-cancel-native-r1](pool-cancel-native-r1/review.json)：红灯，原 origin-only 清理不能解除已暂停 tpool，10 秒精确 UUID 救援后回收。根专用 canonical owner/实际根/唯一 tpool 核实与按依赖解除后，[第 2 轮](pool-cancel-native-r2/review.json) 9 项通过，约 365ms，无救援，通用协议不变。
- [create-after-pool-native-r1](create-after-pool-native-r1/review.json)：10 项，配套候选安装和实际 guard 正常创建通过；现在 4 个 available、1 个 unverified，所有旧记录保持。不计作签名根点 HTTP 或浏览器通过。

根和池故障夹具均仅编入 test binary，固定 DMI/boot/LV/FS 与 tmpfs 路径；只暂停映射并读，不改文件系统或 LVM 元数据，默认本地测试跳过。它们覆盖实际内核阻塞与生产监督器，但未逐一注入 LVM 所有内部 ioctl 组合、断电或内核故障，不声称自动回滚。f1c-domain-race、f1c-backend-full 通过；旧成功用例 30ms 超时的首轮失败以转录单独保留。已校验 SHA 与无进程引用，回收 10 个旧自有 tmpfs 二进制，报告和镜像不删，清单见 fixture-cleanup-*.json。

下一项 F2 接批量能力观察与 A 创建/列表/删除、签名任务和真实未知受理。离线恢复、退出/重置/回写、多架构真运行、物理盘与外层部署仍未支持或未验证；原型、领域、VM 与部署分别记账。

F2a 已接只读 GET sandbox/points/：按需后台在 host lease 下共享库存和一次基础摘要，显示缓存与根意图分开，GET 不采样、不解除、不接纳、不创建任务；错误/取消/过期保留行且停用资格。待冻结先读外部记录即停止文件系统探测。独立 read ACL 只覆盖精确 GET，所有写入仍关闭。

[五点批量读](list-batch-native-r1/review.json) 5 项通过，约 9.73 秒，根点登记不变。[HTTP 第 3 轮](status-native-r3/review.json) 16 项/9 次读通过，最长 1.774 秒，所有行、原控制/点、两组文件和属性保持。前两轮各因 2.197/2.115 秒整链路预算失败保留；分层及 Server-Timing 证明已观察的后台取样期间认证+后端 2–57ms，历史约 2 秒波动未确定根因，不能宣称所有冷链路性能已修复。f2a-domain-race-final 与 f2a-backend-full-final 分别记账；普通服务、只读 ACL、JSON 拒绝契约保持，Web 未变，生产浏览器根点流程未验收。

下一项 F2b 为签名创建、原点核对和启动对账；安全删除与 A 页面随后接入。当前仅显示 API 开放，不能用此状态缓存授权实际操作。

F2b 最新状态：专属 plans/apply 已开放签名 create/inspect，仅限原根/原启动。名称选填默认“系统改动恢复点”，48 字；复用原签名/任务/maintain/native owner，通用恢复点端点不能接根，删除/恢复/克隆仍拒绝。后台先解除孤立冻结再观察原任务为 interrupted，不推断成功或重放。A 主按钮仍关闭，尚未记作生产浏览器通过。

- [signed-native-r2](signed-native-r2/review.json) 19 项/2 个任务：丢弃响应体后通过原键找回、一次创建、显式幂等返回原任务；核对旧未知点不重建或提升。R1 夹具 ASCII 转义导致 HMAC 表达不同、任务未受理，修正客户端表达后通过；生产签名校验未放宽。
- [backend-restart-native-r2](backend-restart-native-r2/review.json) 13 项：仅终止已证明的 backend，独立 guard 存活，procd 重启，原任务 interrupted；显式确认后仅 inspect 原点为 unverified。R1 路径别名夹具未发送信号、正常生成的点保留；改 canonical inode/权限证明后通过。
- [boot-native-r1](boot-native-r1/review.json) 10 项：一次真实正常 reboot，boot **bc9395fd-18f2-4b83-8a4b-f853efda90ea**，实际 LV 根/UUID/任务历史/文件和独立挂载保持，八点登记字节不变（6 available、2 unknown/unverified）。旧固定 boot c314b144... 的故障夹具不适用于新启动，不能删除结果后直接重跑。

最终候选 backend 2d97d0db...，Web 未变；领域/race、完整回归及外层/父镜像分别记账。下一项 F2c 是安全删除，再接 F2d A 页面；离线恢复和维护未支持，不能把创建/观察/重启通过当作恢复已验收。


F2c 最新：根 owner 签名 delete 与独立密封 guard 已接通，创建身份及 snapshot UUID 不可重绑，删除意图单独绑定原任务；未知结果只能 inspect。新鲜库存/根归属核实是判断缺失的前提，来源错误不等于已删。通用 protected、RAID、Incus 和普通 EXT4 路径保持。

- [delete-native-r1](delete-native-r1/review.json)：18 项/2 任务，另建专用点，取消、基础内容变化、精确删除、未知响应按键找回和显式幂等通过；八旧点、原根/UUID/文件保持，自有基础测试文件已移除。
- [delete-backend-loss-native-r1](delete-backend-loss-native-r1/review.json)：真实 backend kill、独立 guard 存活与原任务 interrupted/未知结果已捕获；显式确认遇观察租约 STORAGE_BUSY，首轮失败保留。
- [delete-backend-loss-native-r2](delete-backend-loss-native-r2/review.json)：14 项，创建/删除 POST 均为零；续查原任务，显式确认后仅 inspect 核实缺失为 deleted/done，原中断任务历史保持 failed。两个新专用点已删除，全部十条历史保留；原八点不变。

f2c-domain-race-final、f2c-backend-full-final 分别记账；仅 points 子 VM 配套候选 backend ded910f5... 部署通过，Web 未变。下一项 F2d 接 A 版生产页面；根恢复/维护/新一轮重启与完整 A 仍未验收。


F2d 最新：共用生产根点页面已按 A 接创建名称/默认值、五行/更多、删除确认与历史。前端保存并验证原 task/boot/source/point 的回执，未知受理只查询原键；任务成功还要等新鲜列表核实实际结果，后台不清空表单与行。

[browser-a-r1](browser-a-r1/review.json) 因删除返回焦点失败，零存储 POST；稳定点 ID 焦点/滚动修复后，[browser-a-r2](browser-a-r2/review.json) **13 组/25 图通过**。八个首页/侧栏、桌面/手机、明/暗取消场景均零存储 POST；随后手机实际创建一次 7163d45f...，丢失响应、刷新并按原键找回 aec4e2cf...，实际记录确认后仅删除这个新点一次。旧十条历史、原根/UUID/开启任务、两份文件及模式保持；现在十一条历史，三个本轮专用点已删，原八点未改。未知一致性点只读展示，未接新的人工核对产品流程。

144 项前端、类型/SSD 生产构建、相关后端 race 与完整 storage/RAID/旧业务通过，候选仅部署 points 当前根：backend 575fd0f7...、asset 22539a94649b。原型 /health 已核实归属；生产截图不代替原型记录，生产写入不代替重启/离线恢复/维护验收。F3 下一项为版本化不可变预根恢复入口与独立副本门禁；所有恢复/维护写动作继续关闭。


F3a 限定前提：新增未挂载根的只读基础身份采样，复用现有实际摘要与 Prepare 的卸载/消费者检查。领域/race 第二轮及完整回归通过；[boot-base-readonly-native-r1](boot-base-readonly-native-r1/review.json) 7 项证明运行 OverlayFS 不能冒充不可变预根、原运行态摘要 ec1c059d... 与十一条历史/文件保持。新诊断二进制仅在 tmpfs，未部署此阶段代码；**实际预根正向采样、恢复合并与维护仍未通过**。

外层 `/` 普通可用空间已报 0（f3a-resource-readonly），不继续在该根新增镜像/写验收，也不自动删除历史资源。下一步只读复制通过父链到开发容器 SSD 的新私有 VM，保留原 points 实例、父镜像及所有证据；恢复相关前提分别验收。


F3b 原生行为调查（不是恢复功能通过）：外层普通可用空间为 0 后，未清理或覆盖任何旧资源；只读复制已关闭的 shared-resume 父链，在开发 SSD 新建 2 核/512 MiB 专属 COW VM（DMI QS-M4-RESTORE-20261201）。源文件传输前后及副本逐一 SHA 相等，新副本才修改 backing 路径。KVM 使用已有 sudo 权限，没有改设备权限。启动 R1 实际成功但夹具读 root-owned PID 文件失败；[R2](local-vm-start-r2/review.json) 只读核实已有 VM/PID/FD/实际根与文件，不重启。原 points VM 不切换；新副本启动后 RootStore 的当前 boot 对账是预期必要控制写入。

- [原生合并 R1](merge-behavior-native-r1/review.json)：仅在新建 256 MiB 独立测试盘创建 PV/VG，因 lvcreate 不支持 --errorwhenfull 停止；未建文件系统或快照。
- [R2](merge-behavior-native-r2/review.json)：BusyBox tr 对 [:space:] 的处理导致夹具 UUID 严格比较失败，未创建池或执行合并。只读十六进制证据确认空格后，用 awk 提取字段，未放宽真实 UUID 比较。
- [R3](merge-behavior-native-r3/review.json)：**8 项调查检查通过，A 恢复方案验收明确为 false**。实际 LVM 2.03.25 在两个同源只读点中合并所选 point_one 后，根式测试 origin 的 LV UUID/EXT4 UUID/文件/640 保持，所选点被消耗；point_two 的数据/UUID/只读属性仍在，但 origin 与 origin_uuid 清空，原生第二次 merge --test 拒绝。测试根仅为 /dev/sdb 上新建的 16 MiB origin，未合并实际根、原恢复点或改普通 EXT4。原根控制/开启任务/文件和属性全程保持。

因此不能直接复用 lvconvert --merge 实现 A“其它点仍可恢复”。后续保留 A 语义，研究离线恢复同一原卷内容且保留其它点关系的窄执行器；未写生产恢复引擎、未开放恢复按钮。实际预根正向采样、恢复/中断/断电及所有维护仍未验收。原生夹具和新盘保留作为证据，不自动删除。

新增产品边界须先做原型并人工确认：恢复中断时只查原任务、基础系统启动且保留原卷/点；恢复内容已核实但所选点清理失败时，区分两个实际结果，清理确认不得再恢复或重启。原型与生产/VM 验收继续分账。


2026-12-01 用户已确认新增恢复中断/清理部分失败交互，原型合入作为生产依据；正常 A 不变。F3c 私有内容原语不开放路径或 Session/HTTP 方法：同一原卷只写不同 64 KiB 块，先计算差异物理预算，外部持久 writing 成功后才写，同步并全量读回后才 verified；每 4 MiB 或 1 秒重新核对池/意图，池余量不等于实际预留空间。任何短写、I/O/同步/来源变化/校验/持久化错误保留 writing，不能把实际复制完但回执未存当成成功。

[content-copy-native-r1](content-copy-native-r1/review.json) **9 项限定检查通过**：同一新 /dev/sdb 上另建 16 MiB copy_origin_r1，先后从 A/B 两个只读点恢复，实际各写 512/384 KiB、全量读回 16 MiB；全部点和原卷 LV UUID/thin_id/origin 元数据完全不变，EXT4 UUID、文件内容/640/0:0/硬链接保持。来源两点全盘摘要未变。一次错误在写 64 KiB 后注入，外部记录 writing，未挂载/重放部分恢复卷。原实际根控制/登记/开启任务/哨兵和属性保持；没有删除所选点，清理归后续单独门禁。

这验证与 production 相同的私有 Go 内容原语及真实 thin COW，**不是生产根恢复、实际预根正向或故障重启通过**。仅 test binary 的固定 DMI/boot/PV/VG/独立卷夹具可调用；生产根 owner 尚未接。新盘和部分写入卷保留，禁止把它当作成功可挂载卷。

本地新容量用例首轮把字符串容量误写为数值指针，修正夹具后 f3c-domain-r2 与 f3c-domain-final-race 通过。完整回归前两次因执行命令的不存在包路径失败，均保留原日志（f3c-backend-full-r1/r2），没有业务测试断言失败；逐项核对现有 cmd/backend 与 cmd/storage-lvm-lab 后，f3c-backend-full-r3 通过全部 storage/RAID/server/backend/guard/lab/service/NAS。前端只有已确认原型合入，没有生产 UI 改动，不重复计数 720/72。下一项 F3d 先实现并核实版本化不可变预根入口与外部恢复意图门禁，再接生产签名任务。


F3e 实际 v2 启动与恢复：新固件仅基于无 RootStore 的 base-original.raw 创建新包/新 COW/新空白 8 GiB NVMe，当前 points 与本地小盘 VM 不改。新 VM DMI QS-M4-RESTORE-V2-20261201、SSH 24372、Web 24380；固件 ID 6e3bbe80776f3b197fbc566a3fa5255fe5c76cdc3a345a4d0530e8a160fae39f。冷启动 R1 因夹具期待未被设备完整保留的长序列号停止；只读核实实际完整串 QS-M4-RESTORE-V2-ROO 后，R2 绑定该精确值，11 项通过。没有接受前缀或伪造后端来源身份。

配套 425992f8 候选仅部署新 v2 VM，backend 3e28e460...、A web 22539a94649b，ROM/runtime guard 字节完全相同，安装/运行读回通过。真实 API 三任务创建系统池、4 GiB raw 根卷和 128 MiB raw 数据卷；一次 enable apply 07c92eed...，真实新 boot 5d37530f... 的 LV 根开启 15 项通过。Root LV syuK1e-E38R-fQkE-FldB-7P34-5vYv-p5A9O2 / FS f535d239-e012-42f5-9c50-a857fba6bc1f；哨兵/640/0:0、完整 EXT4 和外部控制绑定核实。

独立数据卷初始化首轮收到明确 STORAGE_BUSY；原键只读查无任务、恢复意图不存在后，第 2 轮各操作只提交一次，实际初始化与 A/B 两个点创建成功。点 A 2b6f704b4e99bcdc696f3a0f108acc5c、B 6d3f46e827a8f0fa800b7f80c833178d；独立数据 /mnt/f3-v2-independent，不属于根恢复。两点均 available/filesystem。没有重放任何已受理的初始化、创建或恢复。

[原生恢复 R1](restore-v2-native-r1/review.json) 在 test binary 对完整点登记使用过窄的严格 JSON 解码时失败；原任务/意图不存在、boot/version-c 与点登记 SHA 保持，零恢复/重启。[R2](restore-v2-native-outcome-r2/review.json) **16 项通过**：实际 signed Manager 原任务 64658be8... 只发一次真实 reboot，boot 5efdaab6-f8b8-4164-86fb-cf98aca3edf5；ROM 未挂载根时执行真实基础前后身份核实，复制 655,360 字节、同步并完整读回 4,294,967,296 字节。启动后实际根为原 LV/FS，内容 version-a，B/C 独有文件不存在；所有 LV UUID/thin_id/origin_uuid、两个只读点及其登记完全保持，独立数据/权限与旧开启任务 SHA 不变。原生整体约两分钟后根挂载，不能承诺瞬时重启。

外部意图为 copied，原恢复任务仍 awaiting-reboot，尚未做后端恢复完成对账或删除所选 A；此为 **原生内容恢复与实际根限定通过，不是生产 restore HTTP/浏览器、完整任务闭环或清理通过**。点 A/B、镜像和证据继续保留。下一项 F3f 复用原 Manager 的 ReconcileReboot、SystemPoints/根删除 guard 做实际结果对账和一次所选点清理；清理失败仅新增显式清理任务，不再复制或重启，其他沙箱修改暂停。


#### F3f 原任务对账与清理（2026-12-01）

新 v2 专属 VM 当前仍为恢复后的 boot 5efdaab6-f8b8-4164-86fb-cf98aca3edf5，根 LV syuK1e... / FS f535d239...，独立数据保持。原恢复 64658be8... 保留 failed（实际根 verified、仅 cleanup pending 的故障结果）；明确清理 a961c85d... succeeded，仅 A 2b6f704b... snapshot 实际消失并保留 used/done 历史，B 6d3f46e8... available、UUID/origin/thin ID 保持。当前外部 root-restore phase done，所有复制进度/摘要不变。

- `restore-cleanup-unavailable-native-r1/`：拒绝结果与只读诊断，未写任务/点；漏传卷登记路径已修。
- `restore-cleanup-unavailable-native-r2/`：原任务三次对账、原根核实和清理能力缺失通过，没有恢复/清理 apply 或重启。
- `restore-cleanup-live-r1/`：唯一真实清理已成功，丢弃响应后查询原键；脚本对动态步骤计数误判，原失败留存，禁止重跑此目录。
- `restore-cleanup-live-r2/`：10 项只读续验，apply 零；`restore-cleanup-backend-restart-r1/`：后端重启及再次10项只读验证。
- 部署 `f3f-deploy-r1.log`，backend 4142d183...，Web asset 22539a94649b，ROM未改。领域/race final 与 backend full final 通过；不包括生产恢复 API/自动清理正向/真实复制中断/浏览器，见里程碑 F3g。

不要重跑已受理的 native restore、初始化、点创建或清理脚本；后续仅新专用点/原键查询和明确门禁。无需也没有覆盖旧 VM、ROM、原始镜像、外层沙箱或物理盘。


#### F3g-1 正常签名恢复与自动清理（2026-12-01）

`root-restore-http-r1/` 新建本轮点 C、基础变化拒绝、取消无写和一次生产 apply；`root-restore-http-outcome-r1/` 13项实际结果通过。原任务 ca98c612... succeeded，C 96b8c379... 物理移除且 used/done 历史保留，旧 A 历史/B 关联与独立数据均保持。当前 v2 VM boot **3d5160d8-891b-4d56-b3b0-7dcc24f8320e**，同一原 LV/EXT4 UUID。当前候选 m4g-root-restore-api-r1-20261201/backend20b332e7...，旧 Web22539a94649b，ROM/FWID不变。

不要重跑已受理的 root-restore-live 或最初 native 脚本。正常API已验证，不代表生产前端、实际复制中断或维护通过；下一项F3g-2。外层、旧VM和父镜像保留。


#### F3g-2 正常 A 页面（2026-12-01）

150项前端测试、类型/SSD生产包及后端领域/race/完整回归通过。`root-restore-ui-review-r1/` 返回焦点失败留证；`root-restore-ui-review-r2/` 两入口×两尺寸×明暗的10组/16图通过，无存储POST。`root-restore-ui-live-r1/` 手机亮色真实恢复5组/3图通过，仅D fecbb74f...被用并清理，原任务70a90a11... succeeded；丢弃响应/重连/新认证后原键续查，restore apply1次。

当前v2 VM boot **f932dad9-2afb-47d2-97db-28c032ff7bde**；共4条点历史：A/C/D used，B available（其旧管理运行时的恢复能力尚未核实，不得选择它做实际恢复）。同一原LV/FS UUID、独立数据与旧历史保持。候选m4g-root-restore-a-ui-r3-20261201/backend815910a6...，Webdacc6d7a8243，ROM6e3...不变。所有原型/本地异常保护不计作实际中断/清理UI通过。

禁止重跑已受理手机脚本，不重复创建D或重新提交恢复。下一项收紧历史管理运行时资格并验证清理异常，实际写入中断和维护仍未验收。


#### F3g-3/4 管理资格与清理异常（2026-12-01）

runtime证明只在可信的新点创建前后核实时保存，不给旧点补证明。B的只读原生核实和恢复预检拒绝分别留证legacy-runtime-readonly-r2/runtime-legacy-eligibility-r1；B/E保留内部available身份但产品投影unknown，不能恢复。资格拒绝曾发现Web ZIP权限0775/0664，精确共享父目录修正及新资产树规范化已验收runtime-permissions-r2，不放宽运行时信任。152项前端、类型/SSD生产包以及既有领域/race/后端完整回归分开留证。

清理故障准备R1点E无runtime证明，零restore；R2点E2虽实际正常恢复/自动清理成功，但未命中占用故障，失败记录不冒充异常通过。只读设备夹具R1/R2失败、R3通过：精确activation-skip处理、kernel UUID/dev节点、ro,noload且释放后原点inactive。准备R3点E3真正命中占用，cleanup-readonly-fault-outcome-r2 11项通过。之后blocked-review-r2和ready-review-r1分别10组16图，手机cleanup-ui-live-r1 5组3图，所有原型数量不混入生产。只读消费者解除、夹具精确移除和后端重启见各独立目录；移除R1在零修改时遇不存在的K09，R2通过。

当前专属v2 VM实际boot **352f4ed3-d962-4c88-82dc-b13812590891**，原根LV syuK1e.../FS f535d239...保持。7条历史：A/C/D/E2/E3 used，B6d3f46e8...与E37e04b7f...保留未核实；E3d960ea41...精确snapshot已清理。原E3恢复9b9b9a5c...failed且根verified永久保留，独立cleanup619924c7...succeeded，intent done。运行backend **e7e00f22...**、Web **7d7ef26f9617/indexbc8365f9...**，ROM/FWID6e3...仍原值。测试init、启动链接、外部夹具和/tmp ready均已移除，无只读挂载/node残留。不要重跑这些已受理创建/恢复/清理脚本。下一实际中断用另一个独立VM，不损坏本通过根。


#### F3h真实部分写入（完整门禁未通过，三轮后停止）

新中断资源与上述通过VM分开。测试ROM只包装mount_root，生产guard526a9dfd...与API保持；不提供生产故障开关。R1包因未包含页缓存上界而未启动；R2包/冷启动/真实开启/两个点与大差异准备通过，但BusyBox不支持小数sleep，原请求0be673d0...最终正常恢复、自动清理A并保留B，不算中断通过。R2独立VM已正常关机且两镜像无活动所有者，完整保留在SSD m4-interrupt-r2-20261201，禁止覆盖。

整数timer的实际ROM壳/命令回归先红后绿，R3新包FWID**1af6d1b1d9714a65ac6c5795867911c0e61e34df4fb1ad88c208c1a5337064db**；独立目录m4-interrupt-r3-20261201，QEMU **PID3172**，SSH24472/HTTP24480，DMI QS-M4-INTERRUPT-20261201、完整NVMe序列号QS-M4-INTERRUPT-ROOT。旧R2退出后才使用这两个端口，主通过VM仍24372/24380。

R3当前实际boot **37bc072c-9083-406b-8650-87143d56055e**，实际基础系统运行，部分根不得挂载、fsck写修复或开启。rootLV **qEAfwG-NLmn-dsa0-YPGT-Un9r-7IkJ-BZnioe**、FS **087f828d-f0e7-4cff-bed6-e4ec51b1f7ab**，pool **51959777d34cb03df8c6c7c9**。原开启 **2be3c2a9...**成功保留；原恢复 **716c333af765e4a0302014d3374c0b7d68948fa0ce479ce1cb324d2b3a264123**失败且restore interrupted/cleanup not-started。A **19573fb7a9311b677418bf1065f004fe**、B **22a259a09a3763705d5e879facdafa25**及其原只读快照/UUID/origin保留。独立peerLV **1ZgVlf-3dHE-gKa7-JID3-qBLA-YCZF-LSjyoh**存在但当前未挂载。

root-interrupt-http-outcome-r3已通过9项真实partial/base-fallback/身份保护检查，原写入意图副本及kernel-write/全内存上界证明在同目录。随后独立文件路径未挂载导致完整断言失败；仅只读诊断确认原开启任务、基础anchor、ROM与LVM身份，没有声称独立文件已丢失或已核实保持。按三轮上限已停止后续修改/重跑。未运行中断浏览器、余下拒绝/查询和后端重启；等待批准只读续验，不重发原恢复/创建/格式化，不处理或覆盖部分根。

获批只读续验已完成，见 [root-interrupt-readonly-extra1/README.md](root-interrupt-readonly-extra1/README.md)：独立文件/UUID/原配置、enable/resume 拒绝和原任务查询 12 项通过；一次 backend 重启 8 项通过，serve PID31135，boot/原任务/原点与部分根保护不变。生产严格浏览器失败，诊断矩阵 10 组其他检查/16 图保留 16 个点显示缺口，不算浏览器通过。当前 API 无法在基础系统中只读显示保留的原点；本轮没有生产修复或部署。原任务716c333a...、A/B及独立数据继续保留，部分根禁止挂载/修复/开启；下一步需批准单独修复与只读复验，不重发恢复。

后续用户已批准显示修复，本轮 [interrupted-display-fix-extra1](interrupted-display-fix-extra1/README.md)限定通过：外部原登记绑定只读投影替代显示入口的激活根要求，写资格不变；领域/race/完整旧业务、152项前端/类型/生产构建通过。仅 R3 部署 backendabdf8791...，Web/guard/ROM不变，同一 boot、原任务与控制文件保持。部署后10项及严格浏览器10组16图通过，零恢复/清理POST/VM重启/部分根挂载。F3h限定通过；物理断电、维护/完整A/M5未验证，下一项维护使用独立资源，不动当前中断根。
