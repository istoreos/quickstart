# C2c 独立故障门禁

配置保护限定追加轮227a80a8已通过，保留24772/24780的正常v4根、文件、UUID、两点与结果；不再写其数据。不复用旧部分根/恢复/解除/外层VM。

任务树及可测目标：

1. arm后配置变化：在新COW VM 24872/24880，以已核实的正常v4工件启动；专用测试观察器仅在原维护已armed、同boot/原根/预期任务/DMI/NVMe核实后修改自己的fstab测试字节。真实新boot应在首次unlink前拒绝，原任务failed且reset rejected，无writing/progress；原root文件/UUID/两点/独立数据保持，不能自动启用或重放。
2. 实际部分删除中断：再用新测试固件/空白资源；生产guard不加故障API，测试固件仅在durable writing、实际部分文件已删且仍有文件时停止/杀死原进程，正常卸载已存在Stage；不能挂载部分根。原任务、原卷、点与独立数据保持。
3. 下一次普通启动：部分根不挂载、不继续删除、原任务失败历史不改；原LV完整只读摘要在前后保持，未知/换键不能直接开启。

每个故障门禁失败最多3轮；不宣称自动回滚，不格式化或fsck写修复，不以测试观察器改产品语义。原型、领域、不可变工件、VM与部署/浏览器分账；生产reset入口持续关闭，C3另验。

## arm后变更结果：限定15项通过

正常v4生产guard/ROM沿用7d471297…，新专属VM为24872/24880，原通过VM24772保持。测试工具只监听精确任务及根绑定的inotify，原意图armed后在旧boot将固定注释追加到自身Root fstab（不改基础配置），并同步保存原armed意图和前后摘要。实际boot eddd9580…由不可变guard拒绝，原任务1d7ada53…failed，reset rejected，无writing/progress；实际base运行，未知状态仅核对原维护，RootStore完整原字节保留，不新造开启结果。两点原登记/原生thin ID/origin、独立挂载与文件保持，原4GiB根仅从未挂载设备制成私有400只读副本，用debugfs无写选项核实原文件/硬链接/链接/改后配置与marker，不挂载、不修复。

三轮记录分别保留：R1缺nohup，apply0；改用已核实start-stop-daemon后R2只受理一次，结果断言错把RootStore预期成boot-failed；R3只读同原结果14项通过，末尾串口断言失败。未追加第四次作用或重跑，而是继续只读同启动内核日志补证，确认ROOT_RESET_MOUNT_CONFIG_CHANGED和base fallback，合计15项。原mount_root的inlog写/dev/kmsg，串口受console loglevel影响；原错误断言文件未覆盖，见race-summary.json、race-r3-kernel-reason-readonly.json。测试结果读取器已改用原当前内核日志，未再跑全链或重新受理。

生产backend/guard未改，独立Go观察器经SSD缓存构建，只放在本测试VM/tmp，不随产品打包。实际部分删除进程中断、随后普通启动不重放及C3仍未通过；下一门禁另用新固件/新VM。

## 部分删除故障进行中

仅测试固件的完整mount_root包装纳入七文件manifest，生产guard字节仍为6dada79a…；正常产品构建不包含故障flag或接口。新test固件冷启动/部署/开启和4096上层自有文件准备分别留证。R1因原NVMe序列的3空格填充校验遗漏，在调用guard前返回，原任务failed/reset rejected且无progress，未删文件；R1数据/两点与镜像关机保留，不复用该根。

R2修正为观测到的完整20字节序列；当前根的不可变性由同一statfs类型73717368核实，不用mountinfo行数猜测。新工件16bed542…、新VM24972/24980及独立r2键/回执正在准备。未取得writing加实际部分已删/保留证据前，不计真实中断通过；后续普通启动、C3及完整A继续未通过。

R2准备存储池时layout/apply明确返回STORAGE_BUSY，原键95575140…只读查询not-found、NVMe无文件系统/UUID/分区且无RootStore/维护意图。第三轮保留该原键，在同新VM中重新核对签名目标；已完成原池/两卷及基础数据准备并只受理一次开启。忙拒绝不是受理不明；其它网络/HTTP异常仍只查询原键。尚未运行第二次重置，仍等待新的实际根与4096文件准备。

## 实际部分删除与后续启动：12项 + 11项通过

新测试固件16bed542…中，生产guard字节未改；只有离线mount_root测试包装与其manifest hash不同，未部署给普通设备。第三轮新R2 VM仅一次原任务f0e11a3d…，预扫描4118对象，先同步外部writing，再以已知4096叶子的不同存在状态确认实际部分删除；SIGSTOP后再次核实写入阶段、精确root dm UUID/Stage/不可变根与已删/保留两个叶子，落证据并sync后SIGKILL原guard，正常卸载已存在Stage后base fallback。

原外部writing/manifest/原任务、点与thin ID/origin保留，原RootStore完整不改；原任务failed，reset仍writing（未伪造prepared或自动改成完成），实际base/unknown暂停修改。未挂载4GiB原根，以私有400完整只读副本和debugfs无写选项核实f003904已删、f004032内容仍在，marker/原UUID保持，独立两目录/文件保持，共12项。此为进程中断及文件实际部分删除，非模拟错误，非物理断电。

之后仅一次普通测试reboot，11项通过：仍base、原卷没有任何挂载、失败原任务/意图/两点/登记/中断证据字节不变，原4GiB卷完整SHA与只读副本相同，无继续删除/Root启用/重置重放；三个新计划（enable/resume/reset）均拒绝且控制/任务列表不变。原卷不修复、不格式化、不覆盖，未执行fsck写修复。后续仅保留并核对原失败任务，没有增加失败卷恢复按钮。

R1固件与关机VM、R2存储忙拒绝与原键not-found/空盘证据、R3完整结果分开保留。见partial-summary.json、partial-outcome-r3、partial-later-outcome-r1、partial-new-plan-refusals.json。生产A前端/回执/schema/浏览器仍待C3，Docker/Incus重置后连续性、F4d/完整A/M5、物理断电/盘/ARM/外层未验证；两份canonical控制同时丢失/损坏不在本实测范围，不扩大保证。
