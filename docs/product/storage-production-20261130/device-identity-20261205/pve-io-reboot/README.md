# 30.7 正常重启后 IO 核对

用户明确要求重启30.7并确认此前IO错误是否仍存在。本次仅一次来宾`sync; reboot`，没有PVE stop/start、快照恢复、格式化、fsck写修复或业务任务重放。

结果：[review.json](review.json) 为 `passed-normal-reboot-and-small-io`，10项核对通过。保留实际执行的[检查脚本](reboot-check.py)，固定原boot且输出目录不可覆盖，不能直接重复执行；它不包含认证信息。宿主[健康读回](host-health.txt)另存。

| 核对项 | 真实结果 |
| --- | --- |
| 启动 | 原boot f3429b87-f81b-4f98-92fa-38b52981b6de → 新boot c32b39b6-bba2-4e52-b2ee-7f2b0f2c5c16；QMP running |
| 存储池 | local-lvm约62.30%、可用57.77GiB，thin pool rw；无新增out-of-data-space记录 |
| 原RAID | 自动识别/挂载md1，RAID1 `[UU]`、idle、degraded 0；原MD/EXT4 UUID保持 |
| 保全 | 原RAID文件SHA256、系统/引导/sdd UUID、fstab/network/dockerd/mdadm配置摘要、全部14条原任务文件摘要和backend版本保持 |
| 实际小文件IO | /overlay、/mnt/vio5-0、/mnt/data_md1分别随机写1MiB并fsync，以O_DIRECT读回写至另一个1MiB文件，再fsync、比对SHA256/cmp；每处2MiB写入，全部成功且自有临时文件已清理 |
| PVE错误计数 | QEMU进程未重建，scsi1历史失败写入仍为3；重启前、启动后、测试后均未增加；其它读/写/flush失败计数0 |
| 来宾日志 | 新boot dmesg无I/O、Buffer I/O、EXT4错误、日志中止或因错误转只读记录 |
| 宿主SSD | SMART PASSED，critical_warning 0、media_errors 0、error_log_entries 0，温度45℃ |

结论限定为本次正常启动和少量文件IO没有复现错误，不代替长时间压力/全盘表面测试，也不证明所有存储业务验收通过。既有证据支持此前故障来自宿主thin pool数据空间耗尽，而非本次发现SSD介质错误。

普通重启后匿名盘的boot实例身份应重新生成，原有签名计划不可继续使用。后续真操作必须基于当前boot重新采样/预检，只查询原任务保留结果；不要直接重跑固定旧boot的GPT/RAID/LVM脚本，或重新创建原阵列。RAID删除闭环、LVM与其它使用方仍分账。

本次为来宾内部reboot，没有使未配置的Discard生效；未增添pending启动参数，也没有直接对在用薄卷发discard。
