# 系统挂载与 Quickstart 解耦

以下是恢复点与镜像功能需要主动创建 dm/loop 映射时的可选固件策略。
分区编辑、16 MiB 清零、分区和格式化已经由 Quickstart 的临时 tmpfs
遮盖保护，保留默认固件脚本即可，不需要应用此补丁。

## 目标与边界

固件自己的 `10-mount` 和 `09-blockmount` 不调用 Quickstart。普通物理磁盘走
系统挂载程序；dm/loop 走固件的 `block-hotplug-policy`，按受管 VG UUID 与
访客 loop 标志判断归属。Quickstart 仍发布受管 VG UUID，这是稳定卷归属，
不是格式化期间的设备名跳过名单。

Quickstart 编辑分区时，用只读 tmpfs 暂时遮盖 `/etc/hotplug.d/block`，
排空此前的 block 事件后执行分区、格式化及挂载交接。结束时排空事件并
解除遮盖；异常退出由独立 watcher 或下次启动恢复。固件热插拔脚本不再
读取格式化设备名单，也不应答旧的格式化事件栅栏。

## 固件集成验收

1. 在固件源码应用 [hotplug-policy.patch](hotplug-policy.patch)，将
   [block-hotplug-policy.c](block-hotplug-policy.c) 复制到
   `package/istoreos-files/block-hotplug-policy.c`，构建 `istoreos-files`
   与 `block-mount` 包。
2. 检查 `10-mount`、`09-blockmount` 和 helper 均由 root 拥有，且脚本
   不执行 Quickstart。Quickstart 的恢复功能只接受具有完整策略且
   不读取临时设备名单的 v4 脚本及 helper。
3. 在可销毁设备上验证普通磁盘、第三方 dm/loop 正常自动挂载；受管 VG
   和访客 loop 不被系统抢挂。开启 `port_mount` 后重复测试。
4. 编辑测试盘时验证所有 block 脚本被遮盖；正常完成、写入失败、进程
   被杀、服务重启之后，目录中的原脚本均可见且挂载路径恢复。

本目录是固件参考实现。Quickstart APK 不覆盖固件脚本。
