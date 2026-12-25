# M04 Spec 复审：34eb0d2

固定比较：`ed1cb40...34eb0d2`，结合 `26967dd...34eb0d2`；未操作 VM。

- **P1，投影边界修复仍不完整。** Q5 要求“写准入、身份、所有权、并发和权限在后端执行”（`storage-milestones-20261122.md:38`）；交互契约要求“阵列成员或状态变化会使删除确认失效”（`raid-existing-business-integration.md:30`）。`raidexec/delete.go:59` 的卸载验证只确认挂载消失，仍由 `scope.go:177` 整体投影可变 MD。反例：确认 raid1/2 成员后，卸载期间外部将配置成员数改为 3，UUID、实际成员与容量不变且 idle；`accept` 及随后 `before(false)` 均成功，继续允许 Stop/清元数据。`filesystem.go:157` 的最终持久化验证也缺同类限制。应统一限定既有 MD 的静态布局和文件系统变化。

本机临时 overlay 测试 `TestReviewUnmountMustNotApproveConcurrentArrayCountChange` 已复现失败（`/tmp/quickstart-m04-review-spec-34eb0d2/overlay.json`）。修复涉及的四个 Go 包及 RAID Web 九项回归均通过；先前成员布局、确认失效及删除名称修正已核对。本次无其他明确 P1/P2；未将待执行的 VM 验收列为已完成。
