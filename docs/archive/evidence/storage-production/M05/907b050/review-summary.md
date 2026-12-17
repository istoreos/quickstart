# 907b050 首次整体验收两轴结果

## Standards

# M05 Standards 最终限定审阅：907b050

**PASS：固定生产代码未发现剩余明确 P1/P2。**

整体范围 `5869d49...907b050`，延续 `13f31c8` 初审与 `cb172be` 修正闭环；本次重点增量 `cb172be...907b050`。依据 Q1–Q7、开发方案、M05 实施记录及既定 smell baseline，未发现需报告的 possible smell。

`backend/modules/storage/inventory/thin_status.go:40` 将原生已知 `ignore_discard` 作为真实状态保留容量事实；`lvm/capacity.go:62` 在现有唯一分配检查中拒绝该状态，不自动改策略或把禁用回收当读取失败，符合 Q2/Q4/Q5。

生产范围维持固定用途模板、共享持久任务/主机锁和所属模块准入；未新增通用 DAG、自动回滚或裸命令 API。新重启/持块命令属于 root-only 实验 CLI；临时启动 fixture 与产品服务区分，证据不宣称 M10 恢复视图完成。

本机 SSD + Go 1.26.11：inventory、lvm、purpose、lvmguard 包测试通过。未操作 VM、未修改生产代码；真实 VM 证据由父任务审定。本结论仅属 Standards 轴，不代替 Spec 或父任务对 M05 整体验收的最终判定。


## Spec

# M05 首次整体验收 Spec 审阅：907b050

固定范围 `5869d49...907b050`；前序四项问题保持闭环。本轮 **无明确 P1，剩余 1 项 P2，尚不能给完整 M05 PASS**。

- **P2，M05-04 的异常处理出口仍未闭环。** `storage-milestones-20261122.md:175` 要求“暂停不合格分配并提供真实处理出口”；`storage-scenarios-and-implementation.md:124` 明确不能只提示清理/扩容，需定位恢复点管理者，或明确当前布局不能在线扩容并引导备份迁移。`StoragePoolDetails.vue:17` 只有“先检查…归属模块中的恢复点”，系统池没有对应可用入口；`lvm/capacity.go:63` 还指向尚不存在的“存储维护”。进入系统池元数据低水位、VG 无余量或 ignore 状态后，用户只能看到拒绝，无法区分可删除的未使用卷、待归属模块处理的恢复点、当前不支持的池扩展与备份迁移路径。应补资源对应的真实处理指引/可用入口并明确限制；不要求提前实现 M06/M07/M10，也不要求自动修复或扩池。

其余 M05-01–05、Q1–7 与持续 RAID 契约未发现明确遗漏或错误。已独立核对原始记录：snapshot 持块262→trim266→删snapshot133；ignore261→passdown133及保留文件hash；签名管理卷LV/FS均128MiB、4Kn卷均64MiB且仍未接入；重启bootID改变，40项事实、登记、原配置与历史终态一致。这些是目标VM证据，未外推物理硬盘、应用接入或生产恢复点能力。

本机经RTK＋SSD wrapper／Go1.26.11复跑storage、raid与service全包通过；Web布局/RAID15项通过。未操作VM，未修改生产代码。


Standards 0项明确P1/P2；Spec 1项P2，最严重为压力处理出口缺失。首次整体验收未达成，进入第1轮优化（上限3轮）。
另全量基线发现终态可见早于本进程释放租约的短窗口，导致连续提交偶发STORAGE_BUSY，已纳入同轮修正。
