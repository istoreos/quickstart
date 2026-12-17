# Standards（固定d601851...6899535）

限定结论：3项P2，均为Q4/Q6/Q7硬违例，无另列判断性smell。

1. abort因原任务持有flock及Busy/Active而不可达。
2. SMART Poll忽略本次动作，offline仍运行但旧self-test成功时任务误判完成。
3. Active保存未限制32，保存第33项后load拒绝全部记录。

固定源码匿名memfd overlay三个反例FAIL复现；未写repo/操作VM。非M08整体验收。
