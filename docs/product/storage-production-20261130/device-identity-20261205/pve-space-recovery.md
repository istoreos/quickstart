# PVE 存储池耗尽与恢复（2026-12-05）

> 用户随后要求重启核实：已仅一次正常来宾reboot，观察新boot c32b39b6…；原RAID自动挂载、双盘在线，原文件/UUID/配置/14任务摘要保持，三处文件系统的小文件fsync/O_DIRECT读回通过，宿主失败计数未增加、新来宾日志无IO错误、SSD SMART通过。见[独立重启核对账](pve-io-reboot/README.md)。下方同boot证据为重启前历史，不用于当前计划。

> 最新续清理：用户随后删除多台VM，local-lvm降至62.30%、可用约57.77GiB。再次检查后清除两个无配置引用且已有较新版本保留的旧安装介质（实际占用3159334912字节），并按14天保留期清除345.6MiB旧归档journal。根目录现约33GiB可用；本轮不删除现有VM、薄卷或快照，也不停止来宾。下方92.50%为首次恢复时的历史值。

用户提供宿主机 root@192.168.30.26，并授权检查及释放不足空间。实际宿主 linkease-n100；guo-test 为 VM 201，来宾 192.168.30.7。

## 诊断与实际修复

初始 `pvesm status`：local-lvm 总计 141.23 GiB，使用率 100%，可用 0；`dmsetup status pve-data-tpool` 为 `out_of_data_space ... error_if_no_space`。内核记录先 queue IO、后 error IO；VM 的 QMP 状态为 `io-error`，scsi1 有 3 次失败写入。卷组 pve 仍有 16 GiB 未分配，thin metadata 仅 4.38%，不是元数据空间耗尽。

宿主根文件系统另有约 30 GiB 空闲、inode 使用约 2%。根目录 ISO 约 13 GiB、备份约 668 MiB，但不在 local-lvm 内；删除它们不会直接释放 thin pool。本次不删除这些文件，也不删除任何 VM、快照或薄卷。原有快照不能因较旧便认定无用。

先在宿主 `/root/storage-space-recovery-20261205` 保存 VG 元数据、storage.cfg、201.conf 及容量基线（目录权限受 umask 077 保护）。执行 `lvextend -L +12G pve/data`：数据池从 141.23 GiB 增至 153.23 GiB，VG 保留 4 GiB。随后核实 pool 回到 `rw`，再执行 `qm resume 201`；不是重启、停止/启动或恢复快照。没有运行 thin repair、fsck 写修复、清盘或 RAID 重建。

恢复后 RAID 正常完成剩余同步，最终池使用率 92.50%，约剩 11.49 GiB。内核明确记录切回 write mode 与数据设备增长。宿主根文件系统空间基本不变。该操作解决本次空间耗尽，但余量仍偏低，不代表可以恢复大容量并发测试。

## 原现场只读复核

执行 [readonly attempt 2](raid-readonly-2/review.json)，保留原失败账不覆盖：

- 同一 boot `f3429b87-f81b-4f98-92fa-38b52981b6de`，证明此前是暂停，非已重启来宾。
- MD UUID `12ed7cdc-2251-8a41-fcbf-79274e250261`，成员 `/dev/sdb1`、`/dev/sdc1`；RAID1 `[UU]`、sync_action idle、degraded 0。
- EXT4 UUID `f58f148d-7ae3-48c2-9056-c53257cefe63`，挂载 `/mnt/data_md1`，原文件内容 `qs-native-raid1`，SHA256 `b3bf34cd7e5cd6d19c990adeef313bdc150253e617d0176042acae05037e25ad`。
- 原五条任务仍为 succeeded；此轮存储 apply 0、RAID 删除请求 0、来宾重启 0。
- sda1、sda3、sdd 的原 UUID 保持；来宾 OOM 记录 0，未发现 I/O/EXT4 错误日志。历史宿主失败写计数保留，不将它清零伪装成未发生故障。
- 原测试同步限速 48000 KiB/s 保留，不在容量仍紧张时提高上限。

## 后续资源边界

本轮 16 GiB RAID1 全盘初始化确实耗尽宿主 thin 数据池；仅监控来宾内存和同步速率不足以防止该故障。后续实写先读宿主池实际可用量，并按最坏分配量与快照写时复制留余量；不以稀疏文件的逻辑大小或来宾 df 代替。没有足够余量则停止新大容量测试。优先小容量专用夹具、重阶段串行，不能在生产逻辑中跳过 RAID 初始化。当前只做了保全核验，RAID 删除闭环、LVM 与其他剩余门禁仍未通过。

## 用户删除VM后的第二次清理

2026-12-05约09:30UTC核实：用户已删除VM100/101/102/204/205/301/311/321/401等原VM，剩余103、104、201、202、203。pvesm local-lvm可用60572475KiB，已用100097220KiB，62.30%；相较上次恢复终态约释放45.8GiB。现有薄卷/状态卷均对应剩余VM或已登记快照，没有因VM停止就把它认定为垃圾。

本轮由代理实际删除：

- `/var/lib/vz/template/iso/istoreos-24.10.4-2025120511-x86-64-squashfs-combined-efi.img`，保留24.10.5安装镜像。
- `/var/lib/vz/template/iso/roceos-gui-installer-netbootfix-v8.iso`，保留v21安装镜像。

删除前核实本节点全部VM配置（含快照/备份配置文本）无文件名引用、fuser无占用、保留的新安装介质存在；先记录SHA256与实际分配大小至宿主`/root/storage-space-cleanup-20261205/removed-installers.json`，再删除。两文件实际释放3159334912字节（约2.94GiB）。HAOS的raw与qcow2虽同版本，但真实qemu-img compare内容不一致，未按重复文件删除；istorenextd两个ISO的SHA256也不同，均保留。

`journalctl --vacuum-time=14d`释放345.6MiB，余16MiB；近期空间故障记录保留。APT缓存仅3.5MiB，apt-get clean被另一个apt-get进程持锁拒绝，本轮未强制解锁/终止包管理器，也不计缓存释放。根文件系统从约35GiB已用降至约32GiB，可用从30GiB增至33GiB，使用49%。这些宿主文件清理不计入thin pool的释放量。

来宾30.7保持同boot、原RAID `[UU]`，系统根/数据盘挂载保持；QMP running。运行中的VM201磁盘未开启discard；检查本机PVE实现，discard变化不能热应用，需要完整停机再启动，而非来宾内部reboot。本轮没有改pending启动参数、停机、热拔插、直接discard在用薄卷或给文件系统写零。额外的来宾空闲块回收可在后续安排停机启用discard后通过正常fstrim实施；当前约57.8GiB池余量已解除容量紧迫性，不为回收而打断原业务现场。
