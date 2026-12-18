# F4c 重置：已确认 A 与有限生产门禁

F4b-2已提交9a56fc1e；原LV已解除并作为普通EXT4自动挂载，保留该VM与文件作为已通过证据。F4c使用新的专用VM/空白系统LV，不复用已释放数据卷、不覆盖原恢复或部分根VM。正常A沿用“清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。”，不新增自动备份、回滚或故障恢复按钮。

| 需求 → 原型流程 | 生产入口及已有可靠实现 | 当前缺口与可测试验收 |
| --- | --- | --- |
| 首页弹窗/高级页更多维护 → 重置 → 独立最终确认 | 共用StorageSandboxMaintenance/Flow、maintenance plans/apply、host lease、稳定原开启归属 | reset尚未开放；两入口×两尺寸×明暗，精确目标、返回焦点/滚动、最终确认前零持久写入。原键未知受理只查询 |
| 从当前基础重新开始，保留原卷与点 | sandboxboot不可变Prepare/实际根观察、RootStore/marker、BaseIdentity；恢复点保留原source/origin | v2固件仅支持恢复点恢复，不能伪造pointId或使用旧NAS .reset。需要独立核实的不可变重置能力：在新boot、实际根启用前，仅清理已核实原LV的upper/work，保留顶层目录、marker、EXT4/LV UUID、点历史及物理origin |
| 独立数据和基础不被清理 | 原FD目录访问、mount ID、LVM精确身份/物理headroom、基础摘要 | 预先有界扫描；不跟随symlink/越过挂载实例，不清理独立数据/基础/控制目录，不格式化或执行fsck写修复。原点真实保留；重置后新写层不含旧系统改动，基础和peer文件仍在 |
| 部分失败/新boot对账 | 外部MaintenanceIntent及原任务、ReconcileReboot、可信任务查阅 | 删除前持久化writing，写入后同步并核实upper/work为空；进程中断/不确定/失败禁止直接启用部分根，不自动再删、回滚或重启。原失败任务保留，只核对；本轮不引入恢复失败卷的新增交互 |
| 重置后仍可管理原恢复点 | 原SystemPoints/base/runtime资格，原任务及点登记 | 原开启TaskID、原pointId/snapshot UUID/origin/freeze/base/runtime保持；仍使用当前实际boot核对。必须预先证明基础系统中的管理运行时可继续处理该协议，避免清除唯一可用管理程序 |

任务树按三个有限门禁执行，失败每项最多三轮；全部只在新专用可销毁资源写入。通过一项进入下一项；涉及新增产品恢复语义才补原型供人工确认。

1. **C1 领域与失败保护**：先实现窄FD清理原语和外部重置状态/原任务绑定；现有v1/v2能力与行为保持。拒绝无持久writing、未知/越界目录、嵌套mount、换源/换任务/待冻结、未知headroom；局部失败不伪造prepared，不自动重放。运行领域/故障/race及既有维护、恢复、普通EXT4/RAID回归。此项通过不代表已开放生产按钮。
2. **C2 不可变能力与专属VM**：新离线固件工件提供明确重置能力，保留旧只读backing及VM，分别记工件校验和真实启动。新raw LV正常开启后建立基础/当前系统改动、独立数据、两个点、文件/权限/UUID/配置/原任务证据；独立卷挂载配置须覆盖开启前与开启后变化，不能只用预先同时出现在两视图的配置夹具代替；独立正常重置一次验证一个实际新boot、同一LV/FS/原开启归属、upper旧改动清除、基础/peer/两点与历史保持。必要中断故障只用独立副本，不覆盖通过资源。
3. **C3 生产A接入与完整门禁**：前端严格解码reset/原计划与新启动结果，复用持久回执；能力不足的旧固件关闭按钮。两入口确认只读矩阵、真实手机一次确认/丢响应/原键续查、后台刷新/返回/滚动、原点后续资格分别留证；前端测试/类型/SSD生产包、后端领域/故障/storage/RAID/race、真实VM与部署分别记账后提交。

当前C1已提交95ada4bf；C2接入代码与本地故障/race通过，独立v3工件、冷启动和专用VM部署核实，限定真实重置14项与普通启动10项通过；独立配置差异保护已获本次用户确认，按[实施指针](storage-root-reset-config-proposal-20261201.md)，真实部分删除故障及C3尚未通过。重置/回写按钮尚未开放，不能将工件或本地模拟结果当作真实重置完成。F4d回写双范围与基础备份、完整A/M5、跨版本/两视图自动升级、物理断电/物理盘/ARM及外层部署继续单列，不提前扩张本门禁。


## C1 接缝与下一步约束

领域原语为sandboxboot内部clearRootUpperWork，只接受所属模块已固定的upper/work描述符；预扫描65536对象/深度64上限，实际mount ID（statx或内核fdinfo，非设备号猜测）、不跟随链接、顶层目录保留、writing持久化前零unlink、同步后空目录读回。它尚未被Native.Prepare或HTTP调用。外部MaintenanceIntent.reset保存不可变Base/Runtime绑定及requested/writing/prepared/interrupted/rejected阶段，原TaskID/RootStore归属不改；任务成功与实际同LV/FS/boot结果共同核实后才允许结束。重复用户重置须有新的最终确认与任务，未完成原任务不能换键绕过。

C2只能在不可变v3、实际新boot、原签名task awaiting-reboot、原根/标记/无挂载与无其他使用方核实后进入原Stage挂载，再清理upper/work，不能挪用CopyPoint或旧.reset marker。清理前比较SampleBaseBeforeMount和CheckBaseRuntime；重置当前管理程序会被清除，因此当前backend/guard/service/Web必须与基础upper/ROM的实际可用版本相容并有真实启动链接。Pool COW headroom复用RootWriteHeadroom，初期以整个原卷容量作保守剩余写预算，不声称预留了物理区块。写入阶段先落基础外部状态，失败后正常卸载且停止；写入/中断/拒绝或未完整受理的意图阻止后续直接根启用，prepared只允许原写入boot进入该根，已完整成功的历史允许后续正常boot且不再清理。

实际新根由原Observe/Verify核实，后台只对账原任务；源RootTaskID、全部point/snapshot/origin及freeze/base/runtime保持。完成reset后的正常恢复点投影需要单独核实，未知任务仅显示外部历史，不探测部分根。v1/v2不得被运行时升级冒充v3；C1阶段只有类型能力与纯准入判定；C2已接不可变Native调用、生产plans/apply和重启对账，正在新v3工件中做真实验收，前端仍待C3。实际结果单独留证，不能提前宣称可重置。

独立卷配置必须包含“开启后新增/修改挂载”的实际场景。若根配置清除导致使用方或挂载配置丢失，应单列事实和产品语义，不自动重建配置、不用开启前同视图夹具规避；独立数据本身禁止写入/格式化。新增恢复或配置保留交互仍先补原型供人工确认。
