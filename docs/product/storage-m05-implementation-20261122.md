# M05 系统应用存储实施记录

状态：实施中。M05 尚未通过，不能将计划或原生实验算作生产功能完成。

## 固定接口与所有权

`storage/lvm` 对外提供只读预检、应用签名计划、描述现有操作三个入口；复用 execution 的持久任务、主机锁和失败不重放语义。
原生执行适配与测试适配经过同一组固定用例，不接受浏览器传入命令、VG/LV 路径或任意步骤图。
用途布局是一个固定复合操作；按所选整盘/分区/真实未分配区计算范围，统一核对后执行。
普通文件区仍为普通 EXT4；主机区与系统应用区分属不同 VG，M07 接收模块就绪前不伪称交接完成。

系统应用所有权需同时核对：root 持久登记、源身份及范围、PV UUID、VG UUID、pool LV UUID、创建标记。
名称前缀或既有 owners.json 显示登记都不能单独授予修改权限。
卷登记还绑定 LV UUID、用途及文件系统 UUID。新建 Docker 数据卷/LightHost 管理卷先显示未接入。
Incus VG 优先识别为 Incus 所有；不通过通用 LVM 命令修改或混用该 VG。
通用格式化和 RAID 操作拒绝清空系统应用 PV、VG、pool、LV；归属模块只允许明确的创建/扩容/删除用例。

## 容量与故障规则

数据、thin 元数据、VG 物理余量、卷逻辑上限、EXT4 大小分别展示和验证。
不使用原型的 16 GiB、4 GiB 或 90% 默认值。容量策略需引用目标原生测量，并在执行前重查。
元数据检查工具的实际配置与可执行文件分别核实，不能把关闭 thin_check 当作解决依赖的方法。
监控缺失、读取失败、容量未知、池健康异常、无物理余量均给出具体原因；不填零或当作空闲。
原生块扩容成功而 EXT4 扩容失败时保存实际块容量、文件系统容量及失败阶段，不重复 lvextend。
删除要求没有挂载、应用引用、恢复点或未知依赖；删除文件不承诺立即回收，discard/trim 单独验证。
没有自动缩容、跨盘任意拼接、沙箱卷或自动清理部分完成结构。

## 目标平台证据与验证顺序

2026-11-22 初始只读检查：目标为 root@192.168.30.7，LVM 2.03.25、thin-pool target 1.23，现无 PV/VG/LV。
配置的 `/usr/sbin/thin_check` 不存在，dmeventd 也不存在。先保留这个真实缺依赖场景，再准备隔离测试依赖。
检测流程始终只读，不安装软件、不激活卷、不修改 lvm.conf。

初始原生实验进一步确认：`pvcreate` 不支持 addtag，标签落在 VG/LV；满池 error 策略需创建后通过 lvchange 设置。
LVM 会关闭继承 FD，因此固定等待进程保留 PV 句柄和写锁，命令参数仍以独立 argv 传递。
`lvs --readonly` 不含实时使用率；新增 dmsetup status --noflush 只读内核采集，并以 sysfs DM UUID 对应池。
16 MiB 元数据实验下，内核保留阈值为4 MiB；数据、元数据与隐藏备用卷均用真实计数核对。
当前不自动扩展池或修改 dmeventd 配置；事件监控缺失明确展示，分配操作必须取得新鲜的内核池健康和计数。
逻辑总上限不得超过真实池数据容量；内核状态未知/元数据余量低/数据满时暂停分配，不以未安装事件监控替代实时容量判断。

VM 专用 thin-provisioning-tools v1.0.12 从固定 tag 原始源码构建，未修改源码，Cargo.lock 保持锁定，musl静态二进制。
源码压缩包 SHA256 为55f3423c22d3a5716be88d0ae9155c95d8145cb3ee65f89ff96d2d6a9ede6ad5，
strip后工具 SHA256 为46b83be75d9665383ffd70cb96e38683a090da0cf0371c817bec702f1cd67e6e。
工具位于 /etc/quickstart/storage/m05-3d0a-tools，thin_check 链接由本任务新增，原LVM配置hash仍为c43bfce294aedff7b8e92c21307993d74a5f5434c8077de4f261111ac916fa35。
这不是正式固件依赖发布；生产能力仍按实际安装和配置检测。

## 应用卷阶段事实（尚未完成 M05）

系统卷接口新增固定创建、扩大LV并扩大EXT4、仅完成EXT4扩展、删除未使用卷、完成已创建卷初始化。
root登记先保存用途/预留/预期FS UUID，再记实际LV UUID；用途限Docker数据、LightHost管理，初始状态明确未接入。
单池最多32个应用卷以控制任务/资源记录大小，元数据估算仍保守覆盖256个thin对象；二者分别返回，不把估算上限宣传为可创建数量。
卷逻辑上限合计不超过真实数据池，其他未完成任务、未知卷/恢复点、容量漂移及VG维护余量不足均暂停新分配。
删除按实际LV UUID与VG UUID筛选，不按前缀批量删除；有挂载/消费者/持久挂载引用不能作为未使用卷删除。

EXT4容量用已核实UUID的原始superblock读取，支持未挂载卷，校验metadata_csum、几何上界；这是容量事实，不是完整文件系统健康检查。
离线扩容资格按目标resize2fs安全先决条件核对，不添加强制跳过或自动修复。
已挂载卷可使用目标已验证的在线扩容；未挂载且最近挂载后未检查的卷先提示检查，不能先扩大LV再触发可知失败。
实际过程曾先扩大LV到128MiB、EXT4因需要离线检查停在64MiB；原失败任务保留，之后新计划仅在线扩大EXT4到128MiB，文件hash不变，没有再次lvextend。

首个thin卷激活会出现单独的只读池视图（目标DM UUID后缀为-pool），并把实际thin target命名为-tpool。
库存仅在UUID、父关联和无消费者等证据一致时合并该视图，实际池路径绑定内核节点；无关只读卷继续保留保护。
对应初始拒绝、短步骤名限制及lab用途选择错误均保留为开发记录，不冒充成功验收。
已建未格式化卷通过新的明确预检完成初始化，不再创建LV。完整LightHost管理卷创建也通过原生生产签名流程。
Docker测试卷删除后，旁管理卷整个64MiB内容的SHA256保持一致。

FD故障实验使用专属64MiB已登记镜像及不写PV的假工具，假工具关闭所有继承FD后阻塞。
强杀Go worker后，固定等待进程仍持有来源FD和写锁，loop detach保持延后；假工具结束后两者释放，测试别名清理。
这项证据验证进程/锁生命周期，不是实际PV写入或物理断电验收。

证据分别位于M05/initial中的signed-volume、filesystem-only、sibling-hash与supervisor记录，以及development-volumes基线。
以上为应用卷阶段记录；后续用途布局及页面进度见下节。M05尚未整体验收。

[EXT4 superblock格式](https://docs.kernel.org/filesystems/ext4/super.html)与
[e2fsprogs v1.47.0 resize先决条件](https://github.com/tytso/e2fsprogs/blob/v1.47.0/resize/main.c)用于核对未挂载容量和离线扩容资格。

验证按顺序进行：

1. 缺依赖能力及 EXT4/RAID 独立性；所有权与通用旧入口拒绝反例。
2. 在专属登记镜像上验证原生命令、持有 FD/私有别名、PV 扫描限制与 UUID 核对。
3. 生产固定计划的创建、卷创建/删除/扩容、文件 hash 和部分失败；组合用例旁分区保护。
4. 数据满、元数据压力、VG 余量不足、监控失败、discard 和整机重启。
5. 生产手机/桌面交互、RAID/普通 EXT4 回归、固定提交两轴审阅及完整自检。

上面是验收顺序，不是已通过结果。实际证据写入 M05 独立目录，保留开发失败与正式验收的区别。

## 参考依据

[LVM thin 原生手册](https://man7.org/linux/man-pages/man7/lvmthin.7.html)用于核对 pool、元数据检查与空间回收语义；
[Incus LVM 驱动契约](https://linuxcontainers.org/incus/docs/main/reference/storage_lvm/)用于核对 VG 归属，避免混用 Incus 控制的 VG。
运行时参数必须以目标 2.03.25 实际帮助与报告再验证，不能照抄其他发行版的服务配置。

## 用途布局与生产入口开发验证（尚未完成 M05）

`storage/purpose` 是固定复合用例，复用 M03 分区/EXT4 provider 与 M05 池创建用例，
只持有外层任务的租约，不嵌套提交。布局顺序固定为文件、主机、应用；先完成全部分区和 LVM 类型标记，
然后准备应用池，最后普通 EXT4 格式化、挂载、UUID 开机配置。主机接收方仍由 M07 门控。
保留已有文件走原普通 EXT4 挂载，不需要 LVM 或改写分区。

布局仅开放 512/4096 逻辑扇区、16 TiB 内、标准128-entry GPT。整盘可明确重建GPT；
合格分区在其原范围内替换为多个同级分区，未分配区只新增条目，不移动或缩小旁分区。
每个 GPT 改动核对主备CRC、原始条目与已批准的单个变化；类型标记只允许修改type GUID。
内核 PARTUUID/范围/块大小均需核实。首部签名清理绑定已物化的分区FD及父GPT，不是全盘安全擦除。
外来/Incus/LVM/MD结构仍由统一guard拒绝，不为组合用途额外授权强制清除。
应用及挂载引用另有脱敏稳定摘要，重新分区后原UUID节点消失也不能漏掉后来新增的配置引用。
按设备名保存的所选范围挂载配置需先改为唯一UUID；不让分区号复用把原配置挂到新PV。

独立生产路由使用同一 `execution.Manager`，只分派普通EXT4、system-lvm及purpose-layout三种固定计划，
保留原普通EXT4及全部RAID请求协议。生产Vue已接用途选择、池/应用卷操作与统一核对；
外来结构只读、未知容量不填零、隐藏tdata/tmeta/pmspare收进内部详情；不引用design代码。
系统卷详情显示用途、未接入/部分完成、LV/FS容量、内核计数、元数据及VG余量。

真实VM已完成整盘512与4Kn组合、分区内512组合；旁分区条目及完整范围hash相同。
4Kn分区内故障在分区完成、签名清理前注入，保留新分区，不继续建池/格式化；
开发脚本最初误查任务汇总错误而非步骤错误，原失败输出保留；只读复核与同键回查通过，没有重放。
生产手机页面通过隔离loop-only HTTP harness创建真实Docker卷，完成签名确认/持久任务/未接入投影；
主机用途预检返回范围与接收方未就绪原因，应用置灰。harness授权不冒充真实LuCI登录，生产权限另有服务测试。

满池实验在新建256MiB登记镜像的专属测试卷进行，原生填充会销毁这只新测试卷的EXT4，未碰物理盘/应用数据。
实际满池准入返回THIN_DATA_FULL，整卷discard后映射数降到0；满池后仍观察到I/O错误或out_of_data_space，
实验用明确的lvchange refresh恢复本测试池，以继续测试；产品没有自动刷新/修复/回滚。
2624个隔离内核thin ID使16MiB元数据达到内核4MiB低水位，生产预检返回THIN_METADATA_LOW，
随后只删除本实验创建的IDs。消耗该测试池VG余量后真实预检返回LVM_VG_RESERVE_LOW。
实际命令失败的监控故障适配保留旧值为stale，并拒绝分配；最初适配错误复用了另一reader的Manager，
修正测试接线后验证通过，原输出保留。开发故障和正式生产命令分别标记。

证据：`M05/initial/vm-purpose-*`、`vm-thin-pressure-development*.json`、
`M05/live-layout-development-{1,2}`、`M05/development-purpose-layout`。
该批基线通过，仍需恢复点持块/discard不通、完整重启、最终回归及固定提交审阅；M05未通过，整体验收优化次数仍0/3。

## 13f31c8 固定开发批审阅与修正进度（尚未整体验收）

两轴审阅分别见M05/13f31c8/review-standards.md与review-spec.md：Standards 1项P2；Spec 2项P1、2项P2。
确认的缺陷是保留资源解码、多池卷关联、discard资格、整盘转换掩盖新使用者、LV扩容最后按名称定位。
已补保留资源完整解码与反例、精确pool父关联及矛盾时未知、ignore/unknown discard暂停分配而nopassdown继续可回收映射、
整盘转换后的父盘消费者/挂载与未知子资源拒绝，并将子树新鲜度纳入静态核对。
这些是整体验收前的开发审阅，不提前标M05通过，优化轮次仍0/3。

目标LVM2.03.25的lvextend不支持--select，未直接照搬lvremove的selector。
新增深模块lvmguard实现该版本的本机VG文件锁协议；能力逐项核对locking_type=1/use_lvmlockd=0及可信root锁目录。
扩容在V_<VG>同一flock内读取LV/VG UUID，再由继承此锁FD的固定等待进程执行--nolocking的固定lvextend。
仅在本模块已持有标准VG锁的这一用例使用nolocking；没有关闭系统LVM锁配置，也不接受共享VG或未知锁方式。
失败保留已创建的意图，不跳过UUID核对；正常外部LVM命令仍遵守同一VG锁。

真实VM原生适配反例：同名替换后两只测试卷均保持64MiB且拒绝扩容；UUID读取之后尝试正常外部lvrename被VG锁阻塞，
随后原UUID测试卷准确增长到68MiB。两只临时卷均删除，root归属登记原样，旁真实Docker64MiB整卷hash保持。
该证据是原生适配器验证，不冒充新的生产签名卷扩容验收；VM也执行了root-only VG锁协议测试。

依据为[LVM2 v2_03_25 file_locking.c](https://raw.githubusercontent.com/lvmteam/lvm2/v2_03_25/lib/locking/file_locking.c)、
[lvm-flock.c](https://raw.githubusercontent.com/lvmteam/lvm2/v2_03_25/lib/misc/lvm-flock.c)和
[命令语法](https://raw.githubusercontent.com/lvmteam/lvm2/v2_03_25/tools/command-lines.in)。

## 回收与持块实测、限定复核（尚未完成 M05）

cb172be 两轴限定复核均无剩余P1/P2，报告及分轴汇总保留在对应证据目录。
随后真实签名计划把LightHost管理卷的LV与EXT4从64MiB扩大到128MiB，状态仍未接入；不是仅原生适配器验证。
ARM64/ARMv7为编译检查，不冒充目标平台运行测试。

恢复点/回收实验只作用于purpose-layout-512镜像中的新Docker测试卷，不开放产品恢复点创建或备份能力。
真实inactive thin snapshot把删除文件并syncfs/FITRIM后的映射保留在266个数据块（快照前262），
删除该快照后按实际采样降到133块；删除准入明确返回LVM_FOREIGN_OR_SNAPSHOT。
ignore策略下FITRIM返回“不支持”，仍保留261块；分配预检返回THIN_DISCARD_DISABLED。
恢复passdown后降到133块，保留文件SHA256为819fe332063b8604341e72421b94ff4198d2ed70083876cf140203dd608caaa8。
这证明真实持块及回收，不声称应用一致性或已完成M10的只读恢复视图生命周期。

目标内核在ignore时实际输出ignore_discard，已补采集器识别及反例，明确显示禁用回收而保留真实容量；
不能把已知禁用状态降格成笼统读取失败。原生LVM改策略需先停用卷和池，已是同策略时不再发送会退出5的重复设置。
实验处理停用后的挂载目录变化，写文件及FITRIM前核对真实文件系统设备，openat/目录FD防止落到宿主目录。
开发失败输出全部保留；最终完整证据为initial/vm-retention-discard-full-verified.json。

默认thin快照保持inactive；曾尝试额外直接读取其设备节点而得到不存在，未把它说成可用恢复视图。
该临时快照按实际UUID清理后重新进行inactive持块/回收完整实验；只读视图的激活与归属租约仍由M10完整实施。
M05仍须真实重启和最终整体验收；以上均为开发核实，整体验收优化轮次0/3。

## 整机重启与4Kn应用卷验证（尚待最终整体验收）

VM实际boot ID从8a577815-d688-4422-87cf-6f276d6fb0bf变为a4cb4476-5eaa-4fd6-84b5-2b5b3b141c63。
临时S09只重连32只已登记镜像并保留512/4096扇区，不激活VG、不挂载、不重放任务。
原生S11fstab恢复普通UUID挂载，原生S15lvm2激活LVM；40项来源/归属/块与FS容量事实一致，登记原样。
普通文件SHA256为9cab829e4eb6e3d25e640e8e373c0706aa300b312fac80453a0cc9d55e4844af，LVM保留文件hash同前。
两个任务日志目录的终态集合完全一致，原LVM/MD配置hash不变；临时hook及rc.d链接已移除，测试镜像和工具保留。
读取保留文件仅临时只读noload挂载已核实UUID的本任务卷，并核对文件系统设备句柄，不属于生产恢复点视图功能。
重启后另外在4Kn来源的系统池完成真实签名Docker卷创建，仍显示未接入；不是只验证4Kn分区和空池。
证据为initial/vm-reboot-*.json、vm-signed-4k-volume.json。尚需最终固定提交检查与整体验收后才将M05标为通过。

## 首次整体验收与优化1/3

907b050整体验收未达成：Spec发现压力拒绝后的路径仍不具体；Standards无剩余明确问题。
补充空间与迁移指引，明确当前池/元数据不能在线扩展；提供本池真实卷与使用者详情按钮、独立备份覆盖说明及选择另一块存储的实际规划入口。
Docker数据目录与外部绑定目录、LightHost管理文件与主机磁盘分别覆盖，不把同池恢复点当独立备份。
系统恢复点管理未接入时明确说明，不链接虚构维护/清理能力；原池在迁移验证前保留。

全量基线暴露终态发布与同进程host租约释放之间的短窗口，连续提交偶发忙。
执行器现在在同一互斥段持久保存终态并释放租约，随后本地读取者才可见；跨进程仍使用同一flock串行。
没有改磁盘命令顺序或放宽资格。新增32次成功/失败终态后立即提交回归，执行器和LVM重复8轮通过；待完整优化验收。

## 最终验收通过（优化1/3）

1e00a2f经完整相关基线、race、类型检查、生产/设计构建和正式浏览器验证通过；两轴限定复核无剩余P1/P2。
[汇总与验收映射](../archive/evidence/storage-production/M05/1e00a2f/summary.json)保留各项范围与限制，开发失败证据原样保留。
M05通过；系统池与用途布局已接入生产模块，应用真正交接与启动守卫仍在M06/M07，物理介质测试延后。
