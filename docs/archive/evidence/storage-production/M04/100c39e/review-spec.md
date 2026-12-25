# M04 Spec 正式复核：100c39e

**PASS。未发现明确 P1/P2，未发现 M04-01–06、RC1–8、Q1–7 范围内尚未覆盖的要求。**

固定生产源码 `100c39e`；本轮重点比较 `9cc318f...100c39e`，结合此前 `26967dd` 起的连续复核。此前 MD 投影边界、删除确认和配置并发问题均已闭环。

- M04-01–03／RC1–8：生产新旧入口共享原 writeflow 和同一 RAID 控制层；两 GET／七 POST、默认级别、候选来源、成员阈值、独立 Add/Recover/Remove、删除先卸载及 Autofix 影响语义保持。只读发现独立；正常协议差异与安全拒绝分别登记。
- M04-04／Q4–7：六级别 512/4Kn 生产闭环、RAID5 实际 Grow/Remove/已有成员 Recover 与逻辑区 hash、Add 成功/Grow 失败且不重 Erase 的记录支持要求；任务成功与后台初始化/同步分开。
- M04-05–06：逐项核对四类配置失败记录，均停止后续格式化；启用失败保留已保存配置并报部分完成。新增 `raid_boot_links.go` 核对真实 S/K 链接及目标，`Enable` 同时检查原 init 的 enabled 结果。真实缺成员 Autofix 失败、重接同镜像后另行预检成功，以及原 mdadm/fstab 重启组装、UUID 挂载、文件 hash 和失败任务保留均有设备记录。

本机 RTK＋SSD wrapper／Go 1.26.11 复跑启用后验、相关服务及五个核心包通过；固定版本 baseline 的 Go 无失败，Web 223 通过、1 既有跳过。审阅了 `initial/9cc318f-vm-six-level-4096-matrix.json`、`vm-config-failure-matrix.json`、`vm-autofix-missing-member.json`、`vm-reboot-verified.json` 等原始记录。未操作 VM；物理硬盘验证按用户约定后置，不属于本次通过范围。
