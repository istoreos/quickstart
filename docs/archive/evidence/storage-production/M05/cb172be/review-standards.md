# M05 Standards 限定复核：cb172be

**Scoped PASS：未发现本轮明确 P1/P2。**

固定范围 `13f31c8...cb172be`，依据 Q1–Q7、开发方案、M05 实施记录及既定 smell baseline；未发现需报告的 possible smell。

- 原 P2 闭环：`web/src/storage/layoutClient.ts:32` 复用 `decodeResources`，损坏保留项不能进入核对页；池容量反例和多池矛盾关联亦覆盖。
- `backend/modules/storage/lvmguard/lock.go:19` 将配置和可信目录核对、标准 VG 锁获取集中为小接口；忙锁/替换/未知配置均返回错误。`lvm/grow_identity.go:16` 在同一锁内核对 LV/VG UUID，再执行固定扩容命令；各错误向上返回，锁由 defer 关闭，写命令 supervisor 继承锁 FD，符合 Q1–Q6。
- `purpose/workflow.go:69` 保留父盘使用者边界，整盘转换不隐藏未知子资源，子树核对包含新鲜度；discard 未知/禁用暂停分配，没有伪称物理回收。

本机 SSD + Go 1.26.11：lvmguard、lvm、purpose、inventory 包通过；Node 24：storageLayout 六项通过。未操作 VM、未修改生产代码；本机结果不替代 root-only 原生锁、重启和 discard 等待验矩阵。此结论仅覆盖本批 Standards，不代表 M05 整体通过。
