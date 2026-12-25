# F4c / C1 本地安全基础门禁

有限任务树及C2接缝见[重置生产映射](../../../storage-sandbox-reset-production-20261201.md)。本目录只有本地域/文件夹具、故障、race、旧业务回归及一次已有VM只读不变核对，不是重置生产功能通过。未生成或部署v3固件，未将清理原语接入Native.Prepare或开放reset plans/apply/按钮；新VM、真实离线根、实际重置和A浏览器仍待C2/C3。

## 已实现与可测边界

- private FD原语只清理所属模块交入的upper/work内容，保留两个顶层目录及外部marker/文件。扫描深度64/对象65536上限；每项按实际挂载实例核实，不跟随symlink。writing外部持久化回调失败不unlink；中断、换项、同步/读回未知不回报prepared，发生的部分删除不回滚/重放。实际绑定、根/FS/marker、host lease与headroom检查仍由C2唯一不可变调用方负责，普通HTTP/卷接口没有这个能力。
- 复用MaintenanceIntent/可信CAS，新增可选reset状态；旧意图无该字段、旧点Runtime JSON与v1/v2协议保持。Base与管理Runtime绑定、写入boot、原Root/Task和计划manifest不能改变；prepared须同步/空目录核实，完整成功须原任务与同LV/FS/实际boot响应共同成立。未完成不能用新key绕过；失败/中断不成为成功证明。
- 纯resetBootDecision区分armed原请求、同boot prepared和完整成功历史。v1/v2不能执行，未知/未受理/同boot/错root/task/目标/缺绑定/终态失败拒绝；prepared不再清理，后续未核实boot阻止启用部分根。新v3仅为类型能力声明，尚无可运行工件或Native调用。
- 旧恢复点的只读Runtime采样移动到sandboxboot并保留alias/字段/原校验；不为历史点补证明。共用固定基础upper/ROM运行时核实：backend/guard/service/Web与真实启动链接必须匹配；不跟随不可信链接，遮蔽/opaque/redirect/metacopy/whiteout或不一致拒绝，普通GET不采样这些内容。FIFO/设备节点先O_PATH类型核实再读取，不会被资格检查打开执行或阻塞。
- 物理COW预算复用原rootCopyBudget，改名为只读RootWriteHeadroom，保留原读回/水位/预留和故障测试；不授予任何写权限。C2初期使用整卷容量作保守写预算，尚未将它当真实重置准入通过。

## 门禁结果与原失败账

1. tree-r1在开发容器缺STATX_MNT_ID时全程拒绝，删除计数0。最小原生探针同时比较statx两种flags、fdinfo和mountinfo，确认statx mask4095、mntId0，fdinfo393实际存在。增加来自同一已固定O_PATH描述符、经procfs类型核实的内核fdinfo等价证据，不按设备号近似，也不修改通用appmount策略。tree-r2 race通过，包含保留目录/marker/独立文件、symlink/hardlink、取消、跨挂载、范围限制、256项后部分失败与同步未知。真实VM挂载边界仍待C2。
2. runtime-sharing-r1与base-runtime-r1两包race通过；覆盖可信两层、缺失/不匹配、symlink/FIFO/可写父目录、overlay元数据、ROM及upper启动链接。最终增加真正有效Runtime输入的取消断言，不能让无效输入提前返回冒充取消通过。
3. intent-r1的foreign-base负例误用了夹具原有e…摘要，未实际改变输入；修正为不同值后intent-r2五包race通过。绑定、跳步、写入boot、manifest/计数、未完整结果、原成功任务、失败/中断、历史重放与旧JSON分别核实。
4. c1-domain-r1六包中旧固件测试仍将3号版本当作未知，因明确引入v3失败；更新未知版本为4，并单独验证v1/v2能力保持及v3继承恢复能力、独立重置能力。c1-domain-r2六包race通过。
5. c1-backend-full-r1通过完整storage/RAID/server/backend/guard/lab/service/NAS回归。最后仅为树audit编码加入深度，并补真实取消断言；c1-final-targeted-r1再次通过两包相关race。前端源码未变，未重复计数F4b-2的173项/生产浏览器；C1没有新原型/浏览器通过。

命令JSON与原日志分别保留，各失败门禁最多两轮。临时文件测试只在所属测试目录；未操作任何LV/分区/根文件系统。已有专属维护VM的c1-vm-unchanged-readonly核对同boot6670c250…、F4b-2安装版本、原任务/历史/配置及普通挂载数据保持，storage apply/reboot均0。其余VM/物理盘/外层未触及。

## 下一步

C2接原不可变Prepare及真实新boot，不在运行系统删除upper、不用假pointId/旧NAS flags。还须核实原根实际无挂载、无外部占用、无待冻结/未知删除、物理headroom、基础摘要和基础管理Runtime；错误后原任务和点保留且不直接启用部分根。新专用VM覆盖开启后变化的独立挂载配置，数据与配置范围分开核实；不能靠仅开启前同视图夹具规避。C3接已确认A的独立reset确认及原键/真实结果对账。F4d和完整A/M5继续独立记账。


## C2 接入与独立真实门禁（进行中）

C1以上为95ada4bf时点记录。当前源码已将清理原语接入唯一不可变Prepare，backend只做资格、持久原任务和实际新boot对账。维护parameters.reset绑定Base/Runtime；arm只保存外部意图，不改RootStore。原请求、writing/prepared及失败/中断会阻止重放或部分根启用；完成后的普通启动不清理，后来回落基础也不重绑原开启归属。未进入C3，生产网页仍用F4b-2包，重置按钮没有接入。

本地workflow-fault-r1、七包final-domain-race-r1、完整backend-full-r1通过。源码复核新加两项有效RED：原生清单把本模块Stage挂载也登记为mount使用方；只允许经设备/挂载实例/marker/FD核实的唯一Stage，其他mount/app依旧拒绝，owned-stage-green-race-r1通过。预根检查在owner创建前拒绝时，原请求仍为requested；新基础boot只核实其未进入writing并记为rejected/原任务失败，不改原卷，pre-root-rejection-green-race-r1四包通过。RED是预部署故障断言，不算真实重置成功。

v3三份离线工件分别保留。r1在源码复核发现Stage冲突后未启动；r2空白VM冷启动11项通过、零存储apply，因最终对账修正需更新完整guard依赖而正常关机保留。r3是当前最终源码候选；其新COW VM再通过11项只读冷启动。原GPT/基础/引导和所有ROM外字节保持；新固件没有修改旧v1/v2工件或既有沙箱。一次启动预检早于工件读回完成而拒绝，未启动VM/写磁盘，记录保留并将输入校验前移。

当前专属VM端口24672/24680、DMI QS-M4-RESET-20261201，唯一NVMe实际序列QS-M4-RESET-ROOT（原始字段补4空格）。仅使用新8GiB空盘及新COW基础。部署r1在组可写/www/luci-static被可信检查拒绝，未安装；同boot核实固定root-owned父目录并只清除组写位（4处，配置哈希保持），部署r2通过backend/guard/Web/asset与健康核实。该修正仅为专属空白测试夹具，不加入生产自动chmod逻辑。

C2真实开启、独立卷前后配置变化、两点、重置和后续启动仍在进行；API fixture、原任务、文件/UUID及配置证据写入c2子目录。已有F4b-2普通EXT4数据卷、F3恢复/清理与中断VM、外层和物理盘均未触及。本地、工件、冷启动、部署和真实重置各自记账，不能合并为完成。


## C2 真实根重置与独立配置边界（2026-12-01）

最终源码/候选为c2/source-pin.json、candidate-artifacts-r4.json；v3工件FW c3a7446d199b4b744c0ffd38f5a31a1dae3e1bfb9d65864d0c4f8a1605266d82。新VM为m4-reset-native-r3-20261201，PID16281、端口24672/24680、DMI QS-M4-RESET-20261201；只接新COW基础和新8GiB空盘。r4工件六项读回、冷启动11项、部署及真实开启15项分别通过。原r2夹具的预检失败、Runtime只读诊断及正常关机保留证据均在c2；从未覆盖其原Root/两个点。

第二轮reset-live-r2只apply一次，原键f4c-native-root-reset-20261201-r2；响应主动丢弃后仅查询该键。原任务35aff70d367d4bec363783be9435de52dcfb8968b06601640af8b1866b0280a4成功，实际新boot c1461b34-b665-4946-9b89-85cbb1ab54e0。不可变owner先写writing，清理28/28个对象、同步和空目录读回后prepared；manifest13999dae6ab16f2e700021426dbc8d99a97acf6d7bc8f18ca5f80edc12ea11ce。稳定原开启fdc219ea…、LV KRCqyf-bWY5-53aF-S52I-ElO0-BIAM-fsZwlp、EXT4 88eb1a6f-2af1-443d-81c6-82d9d50d9e07、upper/work顶层inode和marker保持。旧沙箱改动、硬链接及指向独立数据的符号链接清除，基础文件和被whiteout删除的文件重新可见；原A/B登记、freeze/base/runtime、所有LV UUID/thin ID/origin及开启历史字节保持。

reset-outcome-r2最初在第10项后停止：OpenWrt block info对LVM别名返回空，而非UUID变化。只读对照独立别名/内核major:minor、sysfs DEVNAME和两个块节点rdev，确认同一来源；改为内核节点读取后，reset-outcome-r2-readonly的14项通过。没有再次apply/reboot。两个独立卷文件的SHA、inode、links、640/0:0及EXT4 UUID均保持；未挂载新卷只复制所属128MiB到SSD、用debugfs默认只读cat/stat核实，未挂载、格式化或fsck写修复。

**配置验收不通过，独立记账。** 开启后已有卷目标由/mnt/f4c-before改为/mnt/f4c-after，新建卷/mnt/f4c-new，二者自动挂载都已通过真实API。根重置后fstab哈希等于原基础、不同于重置前；旧卷实际挂回/mnt/f4c-before，新卷未自动挂载，外部登记仍是after/new。数据保持不代表配置或应用仍可直接使用。未自动修复/同步/重挂载，不将此结果标为完整重置功能通过。按用户“新增需求先补原型人工确认”要求，暂停C3开放，新增保护提案见[独立配置差异提案](../../../storage-root-reset-config-proposal-20261201.md)。

首次原点GET为冷cache stale/空行，仅表示后台尚未观察；自然后台刷新后同一A 0d66ea4f…/B 9a48707f…两点fresh/available，原来源dc0973a6…，创建/恢复/删除未被阻止（只读资格，并未实际恢复）。保留首次与后续结果，不用后者覆盖冷状态，也不声称已完成生产无闪动浏览器门禁。

另一次明确的普通VM reboot作为独立测试，不是重置续作。此前新写/root/qs-f4c-after-reset，重启后boot87182460-db44-4eb3-8841-f5b7cbd26902，文件SHA/inode/links/mode保持；原重置任务/意图仍记录历史boot c146…，未重写原开启/点/卷/fstab/marker，原未挂载独立卷整128MiB摘要保持，两点重新fresh/available。later-boot-outcome-r2的10项通过；reset apply/reboot均0，测试普通重启请求单独记录1次。

本地、固件、启动、部署、VM真实重置和原型分别记账。生产Web仍为F4b-2包72c061bc…/assetc05ed90bae2a，尚未接reset；未部署外层192.168.30.7。真实部分删除进程中断/物理断电、生产C3浏览器、独立配置差异保护、Docker/Incus在根重置后的业务连续性、F4d回写及完整A/M5仍未通过。本地故障夹具不能替代这些真操作。
