# M07 Standards 限定复核：def293d

固定范围 `0aa2ddd...def293d`，重点 `779f97e...def293d`；沿用 Q1–Q7、code-review smell baseline 与 codebase-design。未操作 VM、未修改实现；不评价审阅期间新增的未提交修正。

## 先前闭环

原三项已有实质修正：保存并重核原 erase 指纹/usage/来源几何，创建前再查；source/host lease 由等待进程保持；组合路径复用唯一 workflow，SID 只进内存闭包；Incus 使用独立 preparing 准入并可在创建前启动，未知部分创建不盲目清空。相关来源变化、组合失败、所有者操作 checkpoint/重试键和进程死亡生命周期回归通过。

## 剩余硬违反

**P2 · Q2/Q4/Q5/Q7：已有 ready 状态的快捷分支跳过最终 UUID/目录证明。**

`backend/modules/storage/hostapp/owner.go:139` 在无 OperationID 且 `/setup` 返回 ready 时直接成功；有操作 ID 的 succeeded 分支则调用 `OwnerReady`，后者会执行 `n.Check`。Start 后若同路径变成另一 UUID 的 EXT4，所有者只返回路径、类型和容量，快捷分支仍可使 workflow 保存 active、任务成功。

本机 Unix socket 反例：先取得原 Binding，再把 inventory UUID 改为 replacement；`CheckProof` 明确拒绝，但真实 `Native.Verify` 对同路径 EXT4 ready 返回 nil。`TestReviewReadyOwnerCannotBypassChangedBinding` FAIL；应统一经过最终绑定/所有者核对。

反例及固定源码 overlay：`/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/review-m07-ready-hl4xpvk8/fixed-overlay.json`。overlay 将审阅期间变动的 native.go/owner.go 固定为 def293d；来源/组合/操作记录/FD 生命周期定向 race 回归通过，反例仍失败。

未发现其他已证实 P1/P2 或需单列的 possible smell。Standards 共 1 项 P2；不代表 M07 整体验收。
