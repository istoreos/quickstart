# cb172be 开发修正批两轴限定复核

## Standards

# M05 Standards 限定复核：cb172be

**Scoped PASS：未发现本轮明确 P1/P2。**

固定范围 `13f31c8...cb172be`，依据 Q1–Q7、开发方案、M05 实施记录及既定 smell baseline；未发现需报告的 possible smell。

- 原 P2 闭环：`web/src/storage/layoutClient.ts:32` 复用 `decodeResources`，损坏保留项不能进入核对页；池容量反例和多池矛盾关联亦覆盖。
- `backend/modules/storage/lvmguard/lock.go:19` 将配置和可信目录核对、标准 VG 锁获取集中为小接口；忙锁/替换/未知配置均返回错误。`lvm/grow_identity.go:16` 在同一锁内核对 LV/VG UUID，再执行固定扩容命令；各错误向上返回，锁由 defer 关闭，写命令 supervisor 继承锁 FD，符合 Q1–Q6。
- `purpose/workflow.go:69` 保留父盘使用者边界，整盘转换不隐藏未知子资源，子树核对包含新鲜度；discard 未知/禁用暂停分配，没有伪称物理回收。

本机 SSD + Go 1.26.11：lvmguard、lvm、purpose、inventory 包通过；Node 24：storageLayout 六项通过。未操作 VM、未修改生产代码；本机结果不替代 root-only 原生锁、重启和 discard 等待验矩阵。此结论仅覆盖本批 Standards，不代表 M05 整体通过。


## Spec

# M05 开发修正批 Spec 复核：cb172be

**Scoped PASS。此前四项 Spec 问题已闭环，未发现明确新增 P1/P2；不代表完整 M05 通过。**

固定比较 `13f31c8...cb172be`，参照 M05-01–05、Q1–7 及上轮引用的生产契约。

- 用途布局现在独立核对父盘消费者/挂载；整盘重建后拒绝未知子结构，已知子树也绑定新鲜度。原始新增父盘 holder/未知 LV 反例已从失败转为通过，保护边界符合 Q5、M05-05。
- `discards=ignore/unknown` 暂停分配，`nopassdown` 仍允许池内映射回收；详情分别显示映射回收和底层传递。符合 M05-04，未引入自动修改策略。
- 卷详情按实际父池或唯一且相符的池名解析；同 VG 多池不再借用首池指标，矛盾时保持未知。
- 扩容在标准 `V_<VG>` 独占 flock 内读取 LV/VG UUID，并把锁 FD 交给固定等待进程后执行单次 `lvextend --nolocking`。逐行对照官方 [file_locking.c](https://raw.githubusercontent.com/lvmteam/lvm2/v2_03_25/lib/locking/file_locking.c)、[lvm-flock.c](https://raw.githubusercontent.com/lvmteam/lvm2/v2_03_25/lib/misc/lvm-flock.c)，锁名、锁后 inode 核对及外部正常 LVM 排他协议一致；后端能力与执行入口均核对本机锁配置，未全局关闭 LVM 锁。

本机经 RTK＋SSD wrapper／Go 1.26.11：原始两项 overlay 反例及相关六包通过，Web 六项通过。核对已登记的 `vm-grow-identity-development.json` 与 root 锁协议日志：同名替换拒绝、UUID 读取后外部正常改名被阻塞、原 UUID 扩容、旁卷 hash 与归属登记保持；该记录明确不是新签名生产计划验收。

未操作 VM、未修改生产代码。恢复点/discard 实测与重启仍待主执行者继续，未计为已完成。


Standards 0项剩余P1/P2；Spec 0项剩余P1/P2。各轴原问题闭环；M05仍需余下VM验证与整体验收。
