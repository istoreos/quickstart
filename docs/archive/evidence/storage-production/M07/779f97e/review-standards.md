# M07 Standards 开发审阅：779f97e

固定范围 `0aa2ddd...779f97e`，仅提交 779f97e；依据 Q1–Q7、用户清楚简洁可靠要求、code-review smell baseline 与 codebase-design。未追随后续未提交修正，未操作 VM、未修改实现。

## 硬违反

1. **P1 · Q4/Q5：批准范围与实际清空范围脱节。** `hostapp/native.go:324` 只比较身份/盘符/新鲜度，`:331` 重新按当前范围准入，`:342` 只核对块类型/rdev。Submit 后、Prepare 期间保持 PARTUUID/盘符但更改空分区范围，新的容量/Extent/GPT 均不与原批准值比较，`:347` 会把新范围交给 Incus 清空。必须在实际接收前核对原范围承诺，并保持来源句柄生命周期；已有当前准入不能替代原计划约束。

2. **P2 · Q2/Q4/Q7：组合路径绕过所有者完成核对。** `hostapp/layout.go:79` 在 Start+CheckPool 后直接 active；独立 workflow 则必须 Verify。真实 LayoutStep 反例：先完成管理接收，再令 OwnerReady=false、Verify 故障；仍返回 nil 并保存 active，调用序列 `pool configure start check-pool`。这是明确业务分歧，也体现 possible Duplicated Code 判断；应复用同一交接完成逻辑。

3. **P2 · Q4/Q6：preparing 重启后继续不可达。** `guard.go:23` 阻止 preparing 的 Incus 启动，`service.go:224` 却在 `:242` Start 之前请求 Incus CreatePool。重启使 daemon 停止后，resume 再次先创建，失败且永远执行不到 Start。真实 Service 注入停机所有者的恢复反例停于创建步骤，启动步骤 not-run。

两项工作流反例均通过 SSD 临时 Go overlay 执行后 FAIL：`/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/review-m07-layout-g6s5na9z/overlay.json`，测试前缀 `TestReviewLayout`、`TestReviewPreparing`。

现有 hostapp/dockerapp/purpose/storage race 测试、appvolume 编译及七项前端客户端测试通过；appvolume 为真实共用深模块，RAID 协议未改。Standards 共 1 项 P1、2 项 P2；开发审阅不代表 M07 整体验收。
