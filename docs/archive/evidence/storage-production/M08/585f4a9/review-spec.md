# Spec（固定585f4a9）

上轮3项P2主路径已闭环；剩2项P2：

1. acknowledge.go的idleProof把unsupported直接当空闲。SMART未知接收后丢失透传，仍不能证明固件任务已停，不能解除占用（Q4/Q5）。
2. replacement.go只检查角色编号范围，未和当前成员角色/DeviceUUID比对；缺role1时复制活跃role0的克隆可错误eligible（M08-05）。

未改文件/操作VM；待跑矩阵不计缺陷，不代表M08验收。
