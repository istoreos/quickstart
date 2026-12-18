# F4b-2 解除关联及普通 EXT4 闭环（专属 VM 限定通过）

需求和有限任务树见 [生产设计映射](../../../storage-sandbox-release-production-20261201.md)。原型没有修改；旧原型720项/72图不重复记为生产。只操作QS-M4-MAINT-20261201专属VM（24572/24580、完整NVMe序列号包括四个尾空格），旧正常恢复/清理VM、部分根R3、关机R2、外层沙箱及物理盘均保持。

## 需求 → A 流程 → 生产接口 → 验收

| 需求/A流程 | 生产复用与边界 | 真实结果 |
| --- | --- | --- |
| 退出后先处理保留点，再独立确认解除 | sandbox maintenance plans/apply增加release；复用StoppedRoot、原点登记/删除任务、LVM实际快照与host lease | 保留B时真实预检拒绝且零apply/控制和任务列表不变；之后只删除精确B一次，7项核对只该snapshot消失，A/B历史和原卷保留 |
| 解除保留EXT4、文件和UUID，不重启/挂载 | 外部MaintenanceIntent先预留，RootStore可信CAS移除；不提供格式化/挂载/复制运行时接口 | 真实手机release apply1次，原任务a4800d62…在同boot5afe1e1f…成功。原生10项证明固定控制缺失且原任务成功/结果精确绑定；LV/FS/peer、登记、点和原开启/退出历史、fstab/ROM保持 |
| 中断/未知受理不误解锁、不重放 | inventory从可信意图+原成功任务+精确结果核实已解除；单纯缺RootStore不授予普通写权限。ReconcileObserved只观察原效果，不再移除控制，不改写终态failed | 本地控制仍在/已移除/下一boot/终态失败四个切断点，任务外部预留、同键和原归属测试；真实route.abort后同tab原键查询、回执清除和A返回通过 |
| 已确认两入口与返回/取消 | 复用共用StorageSandboxMaintenance/Flow；release绑定原exitTaskId、启动和配置摘要 | 确认只读矩阵10组/16图，首页/高级×桌面/手机×明暗，零存储POST；真实解除4组/3图；解除后新启动状态10组/8图，真实自然后台轮询保留DOM/焦点/滚动，新开弹窗不因历史成功自动关闭 |
| 普通文件存储 | 原lvm/plans、layout/apply的mount-system-volume，手动/mnt和开机挂载；已有FS不进入初始化分支 | 手机普通挂载3组/3图、apply1次、任务626cddbf…，原FS UUID40407275…保留。原生9项验证原upper/root下文件及硬链接inode131091/nlink2/640/0:0、peer、配置/登记/历史；独立测试重启一次后11项验证真实boot6670c250…、基础系统及普通卷自动挂载、原任务/文件/UUID/配置保持 |

生产浏览器合计为本轮四个独立门禁 **27组/30图**；确认前与重启后两次只读矩阵均零存储POST。真实解除与普通挂载分别只apply一次；解除本身没有重启。另有四次准备性正常维护（两次重新开启、两次退出）用于分别安装/核对两种根视图，加一次独立普通卷开机挂载测试重启，共五个实际新boot；不混作解除的行为。

## 源码、候选和本地验证

- 复用statefile可信目录/字节CAS，增加有预期原值的Remove；ownership保留原登记格式。仅原完成解除的精确可信任务结果解除inventory外部reservation，失效/缺失/未完成/失败继续保护。
- release预检与最终执行核对原开启、完成退出、实际基础、无挂载/外部使用、全部点与精确删除/清理结果、实际快照不存在、fstab与待提交配置。支持可信当前基础UUID的/overlay配置，其他启动引用/未知别名拒绝；不自动修改配置。后台完成观察不包含原解除动作。
- Service点历史绑定覆盖普通删除、正常恢复后清理及独立cleanup的终态结果；对未完成、外来root/task/snapshot/point/目标、未知结果逐项拒绝。RootPoint persisted记录的格式、原freeze/base/runtime保持。
- foundation-r1、domain-fault-r1七包race通过；发现基础配置资格边界后startup-base-red-r1预期失败、domain-final-r2六包race通过；补充point-history-r1 race通过。完整storage/RAID/server/backend/guard/lab/service/NAS先R1、最终R2通过。前端最终173项、类型检查、es2015 SSD生产包通过。各自命令JSON与原日志保留；不为文档和ops脚本变化重复编译业务源码。
- 最终[candidate-artifacts-r2.json](candidate-artifacts-r2.json)：backend **4db0d1b0…**，guard **16cb09c1…**，Web index **72c061bc…**、asset **c05ed90bae2a**。基础视图和运行沙箱视图分别安装与SHA/保护文件核实。ROM/FWID **6e3bbe80…**未变；后续解除后的LV仅为普通数据，未再次启动为沙箱。部署权限/可信性检查沿用既有流程；未向外层部署。

## 失败账及修正范围

1. 删除B脚本R1因Path.open不支持opener而停止，apply0、B和原卷未改；修正本地私有文件写入后R2仅apply1次并通过。原请求标识不重复使用为新任务。
2. 解除只读浏览器R1入口禁用，实际生产正确拒绝：克隆基线含一条启用的/overlay UUID8fa0b1ff…，与实际基础aeff47af…不同且在实际块设备和fresh库存均不存在。三个归属假设及选中配置/设备证据独立保存。只在此专属VM关闭这条继承配置的enabled标志，保留UUID及每个其他字节，私有备份不进报告；不是生产自动清理能力。代码另外修正可信当前基础UUID配置的误拒绝，先RED后GREEN。R2只读矩阵通过。
3. 最终候选配对的再次重新开启已成功；outcome-r1仍对修正前fstab摘要断言而失败，其他已核实事实保持。明确使用记录中的唯一配置修正证据，只读续查同一93eea052…任务，outcome-r2通过13项，没有再次重开。两视图最终版本分别核实，退出c2730093…通过12项。
4. 原生release证据自检将consumer前缀断言收紧至实际app:sandbox。原捕获LV/FS的consumers都为空，独立consumers-review核实更强条件成立；没有重放解除。所有原失败/候选/日志保留，各门禁均未超过三轮。

## 当前结果与明确缺口

当前VM boot **6670c250-8370-4961-8d24-f2abf3e8f35f**，实际基础aeff47af…，RootStore不存在。原root LV **CmDjB1-9h6D-439C-hJSJ-X3CZ-t374-XR7oMi**、EXT4 **40407275-326d-484e-b646-161b6716ac48**在`/mnt/f4b-released-root`作为普通文件系统自动挂载，文件在原`upper/root`结构内，未搬平或重格式化。独立卷仍在`/mnt/f4a-independent`；A/B物理快照已分别明确删除，完整外部历史保留。原开启096b09f9…不重绑。完整结果以各review.json、原task/result、文件/UUID/配置SHA及mountinfo为准。

本门禁只交付正常解除、有限中断保护、普通卷挂载及实际新启动。解除终态失败后的修复/清理交互未开放；历史未完成且无可核实清理证据的点仍会阻止解除，不伪造可删除或自动丢弃。没有测试物理断电、物理盘、ARM、所有跨版本升级或外层部署。F4c重置、F4d回写、完整A/M5及自动两视图升级仍待后续独立里程碑，不代表整版完成。
