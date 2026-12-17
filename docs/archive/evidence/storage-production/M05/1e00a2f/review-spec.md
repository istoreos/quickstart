# M05 优化 1 Spec 限定复核：1e00a2f

**Scoped PASS。原 P2 已闭环，未发现本批新增的明确 P1/P2。** 固定比较 `907b050...1e00a2f`；完整自检及浏览器复核仍由主执行者汇总。

`StoragePoolDetails.vue` 明确池/元数据在线扩展及回收策略修改尚不支持，分别说明未使用卷删除、恢复点管理未接入、独立备份与迁移顺序；Docker 外部绑定目录及 LightHost 主机/管理文件的覆盖限制清楚。相关卷按钮实际更新详情，另选存储实际关闭抽屉并进入硬盘工作区，首页链接进入现有应用入口；后端错误不再指向虚构维护页。符合 `storage-milestones-20261122.md:175`（M05-04）及 `storage-scenarios-and-implementation.md:124` 的可信出口要求，没有把后续接入能力说成已实现。

共享任务完成时在同一 `Manager.mu` 内持久保存终态并释放本 worker 租约，再让本地 Get/List/Submit 观察结果；终态保存失败仍设置 degraded，不能据此开放新写入。panic、失败、最终读取失败及正常完成均保留原有状态/响应协议，未发现 RAID 成功回放、部分失败或不重放语义回归，符合 Q4/Q6。

本机经 RTK＋SSD wrapper／Go1.26.11：execution 全包 race 重复2次通过（含32项连续成功/失败任务）；storage、lvm、raidexec、writeflow 通过；Web布局/RAID15项通过。未操作VM、未改生产代码，不代替本轮完整验收。
