# M06 开发阶段 Spec 审阅：ecfb402

固定范围 `b11bda8...ecfb402`。无已证实 P1；发现 3 项 P2，尚不代表首次整体验收。

1. **P2，离线未知运行时被当作已核实空清单。** `dockerapp/native.go:127` 在 daemon 已停时推断 overlay2，容器数/ID 保持0/nil；`planner.go:76` 因而允许迁移。旧目录已有一个停止容器时，复制切换后实际启动读取到1个容器，`workflow.go:153` 永久比较失败，继续仍复用原0清单。违反 M06-02 的阶段继续及 Q4“未知与零分开”（`storage-milestones-20261122.md:185,37`）。复现：创建容器后停止daemon，再迁移；应取得真实清单或在写入前明确拒绝。
2. **P2，复制前空间变化没有充分核对。** M06-04 要求“目标空间…变化时拒绝继续旧计划”（同文:187）。`workflow.go:99` 停服务后直接进入Copy，`native_copy.go:39` 仅拒绝小于4MiB。预检128MiB非稀疏数据、目标原有充足空间，Stop期间占用至剩32MiB，仍会启动实际复制并可能ENOSPC。应在已停源和绑定目标FD下核对实际剩余传输需要，拒绝时不复制。
3. **P2，创建目录仍存在overlay回落窗口。** M06-03要求“不在overlay新建数据”（同文:186）。`native_mount.go:139` 关闭刚核实的父目录FD后，按可变绝对路径创建目标目录；期间卸载/替换挂载点，会先在overlay/替代目录创建docker，再由最终Check拒绝。建议冻结在父目录核实后卸载，验证overlay目录条目不变；应从保持打开的可信父FD相对创建。

前两项本机流程overlay反例已复现失败，位置 `/tmp/quickstart-m06-spec-ecfb402/overlay.json`。正常 dockerapp/appmount/execution race、storage/raid/service回归与Web13项通过。旧迁移写入口明确拒绝，RAID未见业务漂移。未经证实的guard启动竞态已撤回：正常procd停止生命周期下未证实该窗口，不能用root手工绕开procd扩大结论。

未操作VM、未修改实现；六类重启、正式浏览器及其余原生故障证据仍由主执行者继续，不将公开待测清单本身列为缺陷。
