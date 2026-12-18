# 沙箱只读核查证据

2026-11-29 至 2026-11-30 会话，在 `root@192.168.30.7` 仅执行读取、状态查询及脚本复制。

- [结构化采样](vm-readonly.json)：目标版本、根挂载树、容量、启动所需文件、PV 来源、沙箱状态；各脚本的路径与 SHA-256。
- `vm-*.txt` 是从明确路径复制的源文件，保留原版权说明；没有 source、执行其写入分支，也没有部署它们。
- `sandbox status` 只检查状态；没有调用 commit/reset/exit，没有创建/格式化/挂载/卸载/快照/重启或服务调整。
- 无 fsfreeze 命令是一次查询结果，不代表内核缺少相应能力。PV 均是 Loop 设备是此时的目标机事实，不代表所有产品设备都如此。

[产品和技术方案](../storage-sandbox-lvm-design-20261130.md) · [官方资料核对](../storage-sandbox-lvm-primary-reference-20261129.md)
