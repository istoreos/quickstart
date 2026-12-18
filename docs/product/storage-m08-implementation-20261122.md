# M08 SMART与MD维护（PASS）

首次任务树见storage-execution-20261122.md。整体验收优化0/3，开发期局部回归不是里程碑通过。

maintenance负责设备状态解码、持久配置/调度与有限维护工作流；execution保持单一持久任务和主机租约，inventory投影活动维护占用供统一writeguard拒绝并发修改。statefile用于有界、可信目录、私有JSON及原子CAS持久化，不接管磁盘命令。

SMART独立页面保留；首次设备编辑补入新项，温度默认值回填，空响应不再显示保存成功。关闭弹窗真正卸载组件以清理轮询。新维护页面通过稳定身份关联历史，缺工具/只读仍可读历史。

smartctl使用JSON、固定argv、传输类型扫描和被保持的块FD。退出低三位与健康/历史错误位分开，提交不等于自检通过。ATA/NVMe已定义状态、休眠、不支持、失败、未知分别展示；未取得可识别协议结果不编造通过。实际VM QEMU设备报告不支持，不能据模拟状态宣称真实物理SMART自检完成。

MD读取sync_action/sync_completed/degraded/mismatch_cnt。check并非绝对只读，repair会写冗余，不承诺文件内容自修复。单纯idle不当成功：绑定本次/dev/kmsg序号、boot id、阵列名和check/repair的done/interrupted结果；缺证据或跨重启保留待核实。

服务端每分钟处理持久计划，固定到期槽幂等键，同物理来源MD活动及250ms采样超过64MiB/s的I/O延后。该保守阈值为当前调度策略，显示延后原因，不表示设备安全速度上限。工作流持有同一主机租约至结果；进程中断后保留活动登记阻止新修改，原任务不重放。

旧smartd日历计划迁入同一服务端调度，smartd只保留温度监测；配置更新先记录pending，写入/服务失败时暂停调度，待显式重新核对保存。设备设置及计划绑定稳定身份，盘符变化时投影新路径，缺盘记录不转给替代设备。启动迁移与hotplug路径仍在联调中。

真实VM新增两个本任务专属256MiB登记镜像，构建RAID1 /dev/md125；UUID fc001faf-a704-d753-314b-657d4378f9da。实际check读到本次内核完成、零差异/零降级，文件SHA256保持417bba816d34f92a6ef4557845814a11f3d22c6d1c5ee3dfab689bccbce69dfb；证据initial/vm-check-development.json。尚未替换VM QuickStart主服务。

仍待选定UUID恢复、换盘资格、调度与重启原生闭环、正式页面/鉴权/完整回归和两轴审阅；不得标记M08完成。

原生依据：[smartctl手册退出位](https://github.com/smartmontools/smartmontools/blob/main/src/smartctl.8.in)、[7.4 NVMe JSON实现](https://raw.githubusercontent.com/smartmontools/smartmontools/RELEASE_7_4/smartmontools/nvmeprint.cpp)、[Linux MD接口](https://docs.kernel.org/admin-guide/md.html)、[目标6.6内核完成/中断输出](https://raw.githubusercontent.com/torvalds/linux/v6.6/drivers/md/md.c)。

## 首批开发审阅修正（未整体验收）

6899535规格3项P2、规范3项P2，去重5个主题，报告保留。MD普通读取idle改为unknown；没有本次序号/boot证据不清除未知占用。SMART补offline收集状态、本次动作、历史基线/见过运行与boot关联，ATA status=0且没有日志不当已成功（也可能从未运行）。热插拔配置走同一迁移事务；保存前统一限制状态容量，拒绝第33个活动记录且保留旧状态可读。
手动abort没有完整执行链，已从准入移除并直接不支持；仅展示设备实际中止结果，不宣传已实现远程取消。后续如提供手动中止需有独立确认、持久请求和正在运行任务中的执行链，不能绕过主机锁。增加未知跟踪显式核对结束：须真实当前idle、身份确认和主机租约，仅结束跟踪而不改原任务为成功。
真实repair已完成，零差异/零降级，文件hash保持。仍需配置迁移及未知窗口原生反例、剩余M08范围和最终审阅；优化仍0/3。

## 选定UUID与换盘开发阶段（未验收）

raidmetadata负责已验证1.2元数据解析、完整成员组和替换资格，raidrestore负责只读发现/签名确认/选择性组装与配置；raidexec继续原Recover/Add写顺序，新增盘在原清空之前复用扇区资格，已有成员分支仍交原mdadm规则处理。事件落后是已有成员重建警告，事件超前/异阵列/角色冲突拒绝；新“选定UUID组装”要求完整一致成员，不混用这两种规则。
选定恢复本次以只读方式组装，保存系统开机配置后由原mdadm服务启动，后续可能可写；确认页明确说明，不承诺跨开机永久只读。仅upsert选定UUID，不执行全局restart/Autofix，部分配置失败保留已组装阵列。
原生首试遇到目标mdadm/devtmpfs已知new_array节点竞争：mdadm创建空md100后报告失败，没有组装成员/写配置；失败任务原样保留。复用M04已有空内核位置预留实现，后续选择其他空闲位置，不删原节点、不重复格式化。

512及4Kn原生check/选定UUID恢复通过；注入配置保存失败时只读阵列和文件保留，随后显式新预检仅补配置，未重放组装。
首次开发重启已按系统mdadm配置恢复两阵列，Docker与Incus原样例仍运行、文件hash保持，配置/任务/维护记录hash一致。验证器因/mnt为易失目录未准备其专属校验挂载点而失败，原记录保留；核对来源后仅准备该测试目录，在同一次boot b41f4c46-8358-4a21-8fa1-9375040fc034只读续验通过，见boot-development/continuation-summary.json。后续最终版本仍需完整重启验收。
新成员容量核对改读取内核component_size与所有现有成员实际offset，避免把原Add/Recover限制为单一元数据版本或假定成员offset相同。已有成员1.2补事件/角色核对；已知更老驱动保留原Recover非清空分支，并明确其新增详情不可用。新选定UUID组装能力仍仅限已核实的完整clean 1.2布局，不借此改变旧Autofix。

真实正式Vue联调暴露旧RAID成功编码兼容缺陷：GET和Create响应可省略success=0，未挂载child可省略mountPoint。已在共享控制器按原wire含义解码；不改后端既有字段/路径/业务顺序。新增真实VM响应回归及Go编码断言，错误/null/缺结果仍拒绝，既有记录保留。首次截图未滚动到维护区域已登记为验证器证据问题，后续补对应可见区域。
繁忙判定同时使用吞吐及busy/weighted毫秒占比，避免把低吞吐但持续繁忙的设备误当空闲；数据/属性JSON先压缩再按24KiB条目预算保存，正常pretty-print不再导致历史缺失。接近历史容量上限时在设备命令前拒绝新维护，不静默删除旧任务。

585f4a9复核：规格2项P2（不支持不能证明空闲、克隆成员角色/设备UUID冲突），规范1项P2（事件/设置解码不完整）。修正为真实idle证明；活动阵列资格使用独立ReplacementFacts，登记全部已核实角色/DeviceUUID，不再用单个成员对象代替阵列事实；所有渲染事件/设备设置逐项验证，非法数组保留旧状态并报错。对应反例已加。585f4a9完整相关基线、类型和双构建通过，尚不作为本里程碑完成。

## 7489826开发验证

两轴限定复核PASS，原P2反例闭环，无明确新增P1/P2。完整相关基线42包1629项后端通过，Web240通过/1原有跳过；类型检查、生产构建及ARM64/ARMv7守卫编译通过。

原生中断窗口：真实MD已接受check并在运行，fixture刻意不向生产维护状态提交返回结果，随后核对PID命令行并杀死该worker。普通Refresh保留unknown和占用；明确核对原任务失败、设备真实idle后才结束未知跟踪，无命令重放、无推断成功。证据native/crash-window.json。

服务端定时：无浏览器参与，专属阵列direct读取负载使到期计划留下I/O延后；停止负载后由分钟循环执行唯一任务7383c076354914b8cd5b2a3b18de4d86e09b0dc599600cabd151d432cd128abf，取得本次内核完成证据。保存LastTask/下次槽后停用测试计划。早期验证器把I/O误写成IO的断言失败保留，修正验证器后通过，生产繁忙保护未放宽。

实际VM只读页面在390暗色/1600亮色验证维护结果、成员元数据与只读禁用；截图已查看，零POST。另8组生产Vue模拟API交互验证身份/影响确认、取消、非法历史保留、计划停用、响应丢失按原键查询、权限/工具限制、选定UUID手机抽屉、SMART首次/再次配置与失败保留输入、弹窗反复卸载后无残余轮询/滚动锁；6组原RAID页面回归通过。模拟交互不当作真实设备写入或完整LuCI重新登录证据。

最终原生RAID连续回归与整机重启尚待完成，M08仍未验收。

## 最终验收

首次整体验收PASS，优化0/3。原六级别生产facade创建/挂载文件校验/删除通过，原RAID5成员Add/Grow/Remove/已有成员Recover各阶段hash一致。最终真实boot 392660fc-9bd7-407d-91b5-ab478dcddcca按系统配置组装两个阵列，维护/任务/配置hash保持，Docker/Incus样例保留，未重放任务。验收范围、原生与模拟证据、硬件/完整LuCI边界见[acceptance.json](../archive/evidence/storage-production/M08/7489826/acceptance.json)。本文件前面各节为开发阶段记录，保留失败及修正过程，不以局部通过替代整体验收。M08测试计划已停用，专属S97服务停止/禁用，S08仅重连登记镜像供后续启动测试。
