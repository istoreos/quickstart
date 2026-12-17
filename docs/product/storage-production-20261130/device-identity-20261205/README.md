# 双身份路径：有限实施与验收

> 最新追加轮（2026-12-05，已获用户授权）：[R4实际续验](lvm-reboot-r4/review.json)13项、3真实任务及3次原键重复通过。只在当前boot对原卷完成128→256MiB LV/在线EXT4扩容，保留原UUID/文件/硬链接后正常卸载、删除，并停用该UUID开机挂载项；本轮0重启、0新建卷、0格式化。[最终只读结果](lvm-reboot-r4/final-state.json)确认原PV/VG/池登记保持、卷登记清空、原LV/FS在库存和native LVS均消失、目标未挂载；fstab只有该UUID的enabled 1→0，其它项保持。系统/引导/sdd UUID、网络/Docker配置、所有旧任务字节保持，宿主无新增失败计数、新boot无IO/EXT4/OOM错误。无序列号GPT/RAID/LVM核心闭环及普通启动后新写入已通过；Docker/Incus/根与真实硬件序列号VM仍另验。下方三轮停止/待追加均为历史，原账不覆盖。

> 最新续验（2026-12-05）：原RAID创建现场已经过重启核实，原五任务与文件/UUID保持；仅新预检删除，真实卸载/停阵列/清除成员和原键重复通过。LVM原生工具补齐、系统池与通用卷生命周期通过，在线EXT4扩容实写定位到descriptor挂载名识别问题，e63c23b3已共享修复并实证原卷“仅扩文件系统”续作，11项/5任务通过。第一次LVM普通重启已重证原池/LV归属，但暴露通用卷启动挂载缺口；be85f2b0已补所属模块boot入口、复用原核验并停用待删卷UUID挂载记录，本地全后端及相关race通过，真实第二次启动已自动挂载原卷，池/UUID/文件/配置/任务保持及旧计划拒绝通过；第3轮脚本作用域错误发生在新实写前，已按三轮上限停止。脚本修复与2项控制器回归通过，待追加一次当前boot扩容/卸载/删除续验。下方最初未完成记录为历史，不覆盖失败账。

> 最新boot：按用户要求仅一次正常重启30.7后，当前boot为c32b39b6-bba2-4e52-b2ee-7f2b0f2c5c16。原RAID自动挂载、双成员健康，原文件/UUID/配置/14任务摘要保持；三处小文件落盘/直接读回与启动后无新增IO错误核对通过。此为IO恢复与普通启动限定证据，不计LVM/使用方全部完成。后续操作须重新预检，不直接复用固定旧boot的脚本/计划。见[10项真实核对](pve-io-reboot/README.md)。

> 最新恢复核实：用户提供PVE宿主30.26后，确认local-lvm数据池100%耗尽，VM201实际处于io-error暂停。已用VG未分配空间扩池12GiB、保留4GiB备用，再resume原VM，无重启/删除快照。只读续查原boot、五原任务、MD/EXT4 UUID和文件保持，RAID同步已完成、双成员在线。用户随后删除多台VM，池降至62.30%、约余57.77GiB；代理再清除无引用且有新版保留的旧安装介质及14天以前归档日志，根目录约余33GiB，未打断来宾。后续实写仍需容量预算，RAID删除与LVM仍未通过。见[宿主诊断、修复及资源边界](pve-space-recovery.md)，此条取代下方失联原因未知/等待平台地址的历史状态。

用户已明确要求同时支持有/无硬件序列号，差异小、共享业务，先在30.7验无序列号。沿用已确认A版的预检→核对→最终提交、来源变化停止与原任务查询；不新增忽略门禁或自动重放交互。

| 里程碑 | 任务树与可测验收 | 进度 |
| --- | --- | --- |
| I1 身份内聚 | 库存统一解析：WWN/serial优先；无硬件标识的原生disk用boot_id/diskseq/设备号，容量/扇区事实完整才准入；不把普通loop或重复硬件标识降级；父盘→分区→文件系统共用；YAML先补可选字段再生成models | 已通过：库存继承、缺失/重复/可重映射拒绝、模型确定性 |
| I2 业务共用与重启 | 原writeguard/签名/lease/FD钉住/任务流程共用；两种身份的确认后变化与拒绝测试；有序列号行为不退化；无序列号旧计划重启失效；已登记LVM只有原PV/VG/池UUID、标签、唯一性与范围完整时才重新核对当前来源，不改登记、不重放原任务；完整后端/storage/RAID/race通过 | 本地与VM匿名盘已通过：普通启动身份更新、LVM归属重证/自动挂载，以及R4新实写闭环；真硬件VM另验 |
| I3 30.7优先真操作 | 配套手工部署；sdc的GPT 4MiB多分区、格式化/真实卸载/删除/重建；sdb+sdc原RAID生命周期；再做LVM/通用卷，保留原任务/文件/UUID/配置阶段证据。资源重阶段串行；系统/引导/sdd运行时本轮保留 | 通过：GPT、RAID、LVM同boot及普通启动后新实写闭环；原生范围及失败历史分账 |

每门禁最多3轮优化，通过自动进入下一项。身份失效无自动回滚/修复/重放。硬件序列号优先且重复时拒绝，匿名设备身份只在当前boot有效；容量、拓扑、受保护范围、挂载、应用占用与所有者策略仍由原领域模块核验。盘符不作为跨启动身份。已接受任务仍返回原键；新操作重新核对当前事实。

本轮不修改Incus内部卷、不重建RAID协议、不做UI视觉对齐、不跑SDK。根沙箱旧ROM缺不可变协议仍保持关闭，身份支持不赋予固件能力。真实写入资源授权沿用用户明确允许30.7非系统盘可销毁并重复格式化；优先sdc空盘，后用sdb，不碰sda128保留引导范围。


I1/I2本地结果：原生实例红例已复现，新增统一内核实例编码及库存投影；仅3个可选HTTP身份字段，原硬件字段/请求协议保持。硬件身份在内核事实可得时同样绑定boot/diskseq。原生anonymous disk以boot+diskseq+设备号为签名身份，普通loop/virtual后端不降级，重复WWN/序列号保持拒绝。物理来源的容量、扇区、分区范围仍绑定原签名计划。LVM重启来源对比仅在既有完整UUID、标签和唯一性核实链中调用，另补全局重复PV UUID拒绝；不改登记与历史任务。59接口/206schema、生成确定性、完整后端与storage/RAID/server race已通过。I3状态见下方实际执行结果，不用本地回归替代VM证据。


## I3 30.7实际执行结果

配套手工产物e30f3bc0已部署，backend SHA256 7a2671fd3f13a3b2702c197baffb437355aef462b0e9e01ac57b4b72a489353f，guard SHA256 d1ebf5752a5a51e020d4c95d58cb04da389a440ad990e1d50d4c0a4d1b69ccd7；5项部署读回通过。Web保持75e3a3eb，未运行SDK。两块真实SCSI盘的SERIAL/WWN保持空，身份来自同boot的内核diskseq/设备号，不是伪造序列号或另开模拟设备。

I3a GPT首轮[gpt-r1/review.json](gpt-r1/review.json)10项、5条实际任务通过：sdc上32MiB/64MiB两个4MiB对齐GPT分区格式化；挂载A后删除并重新格式化B；A的文件、硬链接inode及UUID保持；实际卸载后删除两个分区。所有原键重复POST/查询保持原终态任务文件摘要。系统/引导/sdd运行时UUID、网络/Docker配置与原任务字节保持，无系统重启。

I3b RAID首轮[raid-r1/review.json](raid-r1/review.json)未完成。已通过原业务依次卸载原sdb、显式清空并临时格式化/挂载、实际卸载、删除临时GPT分区，原sdb UUID挂载记录由原生产流程停用。随后经原RAID协议、原票据/原键创建RAID1成功：/dev/md1，MD UUID 12ed7cdc-2251-8a41-fcbf-79274e250261，EXT4 UUID f58f148d-7ae3-48c2-9056-c53257cefe63，真实挂载/mnt/data_md1；成员为/dev/sdc1和/dev/sdb1。文件读回与原键幂等通过。此次sdb原LH_S4_BACKUP内容已按用户明确授权进入清空流程，不声称原文件仍保留，不承诺自动回滚。

同步使用正常初始化，测试期间将无其他阵列的VM的speed_limit_max从原值临时降到48000KiB/s，并每10秒检查内存余量至少768MiB，没有并发重任务。最后显式完整采样MemAvailable约1.59GiB、load1.06；后续检查继续通过到失联前。最后进度31409280/33501184，约94%，SSH255中断；删除预检/请求尚未发出，未主动删除阵列，实际现场待恢复后只读核实；限速原值存私有运行日志，尚未恢复。

2026-12-05T07:38:24Z的[连通性证据](raid-r1/connectivity.json)：22端口超时，80端口返回No route to host；ping由192.168.30.1网关返回Destination Host Unreachable。随后[只读续查](raid-readonly-1/review.json)仍因SSH不可达停止，没有发出任何写请求。当前OOM、VM是否暂停/停止/重启、宿主存储余量和I/O错误均无法从来宾读取；不能把失联直接归因为内存不足，也不能宣称无资源问题。

I3c LVM未开始。VM缺少lvm/pvs/vgs/lvs、dmsetup和thin工具，已准备复用保留的真实OpenWrt native工具及匹配kernel模块的安装脚本，**尚未执行**，没有用假的capability或模拟工具代替。根沙箱旧ROM资格、Docker/Incus配套运行时、其他匿名使用方的完整跨启动持续性、有序列号VM真操作仍另验；本地双模式回归不代表这些已通过。

## 恢复后续作

先从虚拟化平台控制台核实VM电源/暂停状态、宿主磁盘空间和I/O日志，已向用户请求平台管理地址/VM标识或控制台结果。此信息用于诊断失联，不再要求为测试配置序列号。不会自动重启、重复创建或清盘。

恢复连通后先运行`python3 scripts/ops/storage-api-identity-observe.py --attempt 2`只读核对boot、当前backend、原任务、MD UUID/成员/同步/资源。若boot已变化，旧计划应失效，只读取原任务；在核实原阵列和环境后才重新预检尚未执行的删除步骤。继续将保持更低的同步负载，必要时先核实宿主容量，再进行后续完整同步。不可为让测试通过而跳过初始化或用未验证阵列替换现场。原失败账不覆盖。

工具脚本`storage-api-identity-tools.py`与LVM phase已准备、Python语法检查通过但未运行，不能作为LVM验收结果。有序列号路径已保持原WWN/serial优先与重复拒绝，本地完整领域/race通过；后续使用带真实序列号的新独立夹具补VM对照，不改已保留的旧成功/故障VM。


## 分工与资源复核

| 层 | 共用逻辑 | 唯一必要差异 |
| --- | --- | --- |
| deviceidentity / inventory | 当前内核事实、唯一性/完整性、父子继承；原生物理来源限制 | 有WWN/serial继续优先；没有时使用boot实例key，返回scope/bootId/diskSequence三个可选字段 |
| writeguard / execution / FD provider | 原保护、签名、过期/变化复核、lease、FD钉住、幂等、故障与原任务查询 | 无第二套执行或协议分支；完整Identity进入原有指纹 |
| ownership / inventory / poolFacts | 原PV/VG/池UUID、标签、唯一性、几何、范围 | 已登记匿名来源可在完整证明中再核对当前boot实例；原硬件key不降级，不重写登记 |
| GPT / EXT4 / LVM / RAID领域 | 原预检、最终确认、真实操作、阶段与结果 | 本轮不复制领域流程；无新RAID请求格式 |

另补真实库存采样接缝的硬件优先测试：WWN优先serial、硬件身份同时带当前内核实例；缺diskseq的旧内核仍保留原硬件行为，已通过。该补充仅测试变化，不改变已部署e30f3bc0生产字节。硬件VM真操作仍未计通过。

本轮整盘16GiB RAID1的总同步写入量对身份功能验收偏大。48MiB/s限速和来宾内存余量不能替代宿主datastore空间/暂停原因证据。后续先核实宿主空间和I/O状态，恢复原现场只读核验；若仍需新功能夹具，应选容量受控的专用小盘/既有受管理镜像并限制总写入量，不在产品中跳过正常初始化，也不把宿主访问权限变成产品身份准入要求。此项是测试设计改进，失联真实原因仍未知。

内核依据：Linux 6.6在介质变化事件中递增diskseq，见[原生内核实现](https://github.com/torvalds/linux/blob/v6.6/block/disk-events.c#L195)。产品仍要求当前内核实际采样和原有FD/布局核验，不能由HTTP提交者提供一个字符串来取得写权限。

## 恢复后本轮结果（2026-12-05）

| 需求 → 已确认流程 | 原生产入口 / 共用实现 | 实际验收与状态 |
| --- | --- | --- |
| 匿名盘身份支持，有硬件身份仍优先 | YAML三个可选字段 → 已生成models；inventory/deviceidentity → 原writeguard/FD/lease/执行器 | 既有双模式完整/故障回归保持；本轮完整后端与storage/RAID/server race再次通过。无第二套GPT/LVM/RAID业务；真硬件序列号VM对照仍待 |
| 原RAID完成正常同步，确认后删除 | 原raid/prepare与legacy raid/delete；原键查询，不重建协议 | [只读重启观察3](raid-readonly-3/review.json)、[实际删除1](raid-resume-r1/review.json)、[只读收尾2](raid-resume-r2/review.json)：原UUID/双成员/文件/五旧任务保持；新删除任务成功，原键重复保持；实际卸载、停阵列、清除两个成员。第一收尾脚本漏可选字段报错，修正后未再次提交删除 |
| 未格式化通用卷 → 格式化 → 挂载 → 扩容 → 卸载/删除 | 原lvm/plans与layout/apply；原system pool、volume namespace、ext4/挂载实现 | [原生工具4项](lvm-tools/review.json)后，R1实际池/卷/格式化/挂载成功；在线FS增长失败。e63c23b3共享修复后，[R2 11项/5任务](lvm-r2/review.json)仅扩FS续作、重挂、卸载和删除通过；不重放lvextend/格式化 |
| 自动挂载、普通重启后不重放旧计划/任务 | QuickStart自有START19 boot入口，storage/lvm原所属模块；原UUID、标签、几何、全局租约；热插拔保护保持 | be85f2b0配套部署后，R2实际正常启动已自动挂载同一128MiB卷；[R3四项](lvm-reboot-r3/review.json)身份更新、归属、文件/硬链接、fstab/任务保持、旧计划INVALID_CONFIRMATION拒绝通过；原任务仍仅查询。R3随后脚本NameError，未发出新的扩容/删除。用户授权[R4](lvm-reboot-r4/review.json)后，原卷新预检扩容/卸载/删除及幂等通过，未再次重启 |
| 删除通用卷后停用该UUID开机挂载 | Native.DeleteVolume调用原EXT4 EnsureNoAutoMount，再按原UUID删除LV；失败保留阶段 | be85f2b0已实现并通过本地全量/相关race；R4真实删除与UUID enabled=0、该LV/FS消失均通过。历史已删除测试卷cbdaca50…的旧enabled项没有自动追溯改写 |
| Docker / Incus / 根沙箱与UI | 原所属模块API，普通页不接管内部对象 | [本boot只读边界](current-boundaries.json)：Docker因/etc/config 0775拒绝；LightHost配套runtime未安装；sandbox返回SANDBOX_ROOT_FILESYSTEM_UNKNOWN。无使用方迁移或根开启实写；不将inventory单一sandbox工具ready当作根能力就绪。UI仍后置，SDK跳过 |

本轮两次配套手工部署各5项通过：[在线扩容候选](online-grow-deploy/review.json)、[启动候选](volume-boot-deploy/review.json)。当前backend/guard来自be85f2b0，SHA分别40164799c2fd03c128aeddccae00b18f69de097767f92d8bee8fba6a5fc5388e、2b45491fd5d89bb6e89977cfef0be06623edd0f038e70a6fef0a8e5d8401fac6；构建版本带dirty标记，后端生产源码已提交，未提交部分为测试/证据。Web75e3a3eb、gateway55b0d71保持。MANIFEST现同时核实backend与guard实际摘要，修正上一部署仅更新backend摘要的记录缺口；旧部署账不覆盖。未更新不可变根固件或赋予旧ROM新资格。

本轮启动门禁三轮分账：R1在HTTP500时过早退出，后续只读确定通用卷自动挂载确有缺口；补be85f2b0后R2真实启动自动挂载成功，但观察器未等待HTTP监听（连接拒绝）；R3只续查R2启动，四项通过，因重构遗漏局部operation函数停止。总共两次正常来宾reboot；R3重启0、存储apply0，没有补mount或激活来伪装自动挂载。该脚本错误已补2项控制器回归（含重现旧NameError的红例），不代表原生最后三项已通过。

[最终只读保全](lvm-reboot-r3/retained-state.json)：当前boot b343c440-695c-4e00-8bde-789d1a87aaa3；PV/VG/池登记字节未变；原卷DJudvq-JR2A-yHXE-8R2P-gM1v-SPFI-CtHrXT，EXT4 UUID14b924c0-83e8-46b0-a043-2eddd8ff7617，LV/FS均134217728字节，自动挂载/mnt/qs-native-identity-reboot；文件SHA256与13:2硬链接inode保持。所有启动前任务、fstab、网络/Docker配置、系统/引导/sdd UUID保持；新boot无IO/EXT4/OOM错误。宿主running，失败计数仍保留此前scsi1=3且未增加，thin池余量约57.7GiB。阵列已删除、sdc上系统池及该卷保留，sda/sdd未格式化或重分区。

本地证据：在线修复完整后端：`backend-online-grow-tests.log`（历史产物，已清理）、相关race：`online-grow-race-tests.log`（历史产物，已清理）、启动修复完整后端：`backend-volume-boot-tests.log`（历史产物，已清理）、相关race：`volume-boot-race-tests.log`（历史产物，已清理）、控制器2项：`reboot-controller-tests.log`（历史产物，已清理）。首次boot测试夹具漏接别名回调所致的本地失败日志独立保留，修正后最终全量/race通过。Go构建/测试走SSD、离线Go1.26.11、GOMAXPROCS=2/-p=2，原生重阶段串行，不再全盘镜像同步；不把本地测试或原型统计记为VM正向写入通过。

历史追加方案（已执行通过）：获准追加后仅执行`python3 scripts/ops/storage-api-identity-reboot.py --round 4`。使用R2保存的原卷、boot与原回执，当前boot重新预检128→256MiB在线扩容，再原生卸载/删除，核实UUID挂载项停用及保护对象/历史任务保持；不会再次reboot、创建或格式化卷。输出新账lvm-reboot-r4，前三轮原账保持。当时等待来自用户三轮上限；用户已授权，本轮已通过，不再等待同一批准。

## R4授权追加轮收尾

本轮执行现有修复脚本，无新生产代码/模型/Web部署，不重跑全量构建。开始前只读核实30.7原boot b343c440…、be85f2b0运行字节、原128MiB卷的文件SHA256和13:2 inode、来宾MemAvailable约1.61GiB；PVE VM201 running，thin pool rw、约57.71GiB可用。保持重阶段串行，避免全盘初始化或并发压力。

实际3任务均成功：fresh-grow-after-reboot、unmount-reboot-volume、delete-reboot-volume；各原键重复POST保持原任务ID/终态/任务文件字节。扩容核对LV/FS均268435456字节、原UUID、文件与硬链接保持；之后才卸载与删除。旧签名计划仍在新boot被INVALID_CONFIRMATION拒绝，未产生该键的新任务；没有自动接受或重放旧操作。

最终原池62ba0d9f7879a3a1ed089a08保留ready，PV/VG/池UUID与来源登记逐字段相同；volume登记为空，已删卷DJudvq…与EXT4 14b924c0…在实际LVS和库存均不存在，原目标未挂载。fstab仅`quickstart_storage_14b924c083e846b0a0432eddd8ff7617.enabled`由1变0，其余项保持。测试文件在确认删除前已证明保持，确认删除后不声称仍保留。

此项结论仅覆盖无序列号原生GPT/EXT4/RAID/通用LVM及普通启动，不把它计作Docker迁移、Incus归属、根沙箱恢复/维护或真硬件序列号VM通过。后续按原有限任务推进使用方与固件资格；配置/归属未知仍停止。没有格式化系统/引导/sdd，没有为当前验收重建阵列、改写历史失败任务或清零宿主历史失败计数。
