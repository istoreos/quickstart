# M07 限定 Spec 复核

固定 baseline `0aa2ddd`、HEAD `0ca9142`；仅复核 `4525da8` 最后 P1 与本次改动的直接回归。

**Scoped PASS：无剩余明确 P1/P2。**

- M07-01、Q4/Q5 的来源范围守卫问题闭环：`hostapp/source.go:41` 从当前库存重跑唯一 `CaptureSource`，重新核实物理资格、fresh ranges、空白、共享准入及原指纹/usage；`hostapp/native.go:486` 绑定内核起点、长度和状态，`:436` 在持块 FD 后再次核对。原 GPT 不变但内核映射偏移的反例现被拒绝。
- M07-02 的管理卷可用容量按 EXT4 与祖先 thin-pool 物理余量取较小值（`appvolume/native.go:69`）；仅影响目标，沿已核实 ancestry，未知池指标直接拒绝，未发现跨所有者写或 Docker 来源行为变化。

SSD wrapper + Go 1.26.11：`go test -race` hostapp/appvolume/lvm/dockerapp 通过；appvolume 无独立测试。未操作 VM、未改实现。本报告不代表 M07 整体验收通过，剩余启动矩阵、页面及最终构建由主任务继续。
