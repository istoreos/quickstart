# M04 Standards 复审：9cc318f

固定 diff：`34eb0d2...9cc318f`，结合 `26967dd...9cc318f`。依据里程碑 Q1–Q7 与既定 smell baseline；不包含未提交证据，不操作 VM、不修改生产代码。

未发现剩余明确 P1/P2，也未发现本轮需要报告的维护性 smell。

- 原 P2 已闭环：`ext4/fstab_store.go:60` 对事务实际读取的 original 调用共享 `validateFstabMounts`；`ext4/system.go:280` 的后验同时拒绝其他 enabled UUID 占用目标。原“前置检查之后、事务读取之前提交冲突项”反例已进入正式回归并通过，符合 Q2/Q4/Q5/Q7。
- `raidexec/scope.go:147` 默认约束每个既有可变 MD 的静态布局与文件系统，仅显式 Grow/Format 放宽相应属性；卸载时并发变更阵列成员数的反例被拒绝。`raid/writeflow/service.go:197` 保留 Remove 的错误 cause，符合 Q4。

本机 SSD + Go 1.26.11：`go test ./modules/storage/ext4 ./modules/storage/raidexec -run 'Fstab|UnmountTransition|Layout|KnownNativeTransition' -count=1` 通过。此结论仅属 Standards 轴，不代替 Spec、真实矩阵与整体里程碑验收。
