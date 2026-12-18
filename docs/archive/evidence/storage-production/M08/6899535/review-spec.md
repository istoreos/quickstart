# Spec（固定d601851...6899535）

限定结论：3项P2。

1. MD未知接收窗口无cursor，Refresh回退Read把idle当completed，违背M08-03/Q4。
2. SMART Poll不关联本次动作/历史，offline收集仍运行时可把旧self-test成功当本次完成，违背M08-01。
3. 首次升级hotplug先重写旧-s为注释而未ConfigureLegacy，后续不再迁移，违背M08-04。

未修改文件/操作VM，不含尚未开发M08-05/06，不代表M08整体验收。
