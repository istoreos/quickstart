# iStoreOS 24.10 系统挂载参考实现

固件开发者将 `hotplug-skip.patch` 应用到系统所属的 `block-mount` 和
`istoreos-files` 源码，并将 `block-hotplug-policy.c` 编译安装为
`/usr/libexec/block-hotplug-policy`。它是**固件组件**，不由 Quickstart
编译、打包或安装。参考 C 文件可用目标平台工具链编译：

```sh
${TARGET_CC} -std=c11 -O2 -Wall -Wextra -o block-hotplug-policy block-hotplug-policy.c
```

`10-mount` 和 `09-blockmount` 先读取 Quickstart 原子发布的临时
`/run/quickstart/storage-hotplug-skip.list`；普通磁盘走系统原生路径。
`10-mount` 还应答编辑任务的 `change` 事件栅栏。对于 dm/loop，
两个入口调用同一系统 helper：它固定设备句柄、判断 Quickstart 管理的
VG UUID 或访客 loop 标签/标志；受管设备跳过，外部设备调用原生挂载。
dm/loop `remove` 不按可能复用的设备编号卸载，由设备所有者先卸载再销毁。

Quickstart 只检查已安装的两条脚本及 helper 是否符合 v3 契约，
不执行任何 Quickstart 热插拔命令。此目录是参考实现；上线仍需在
固件源码中集成并按 [HOTPLUG_DECOUPLING.md](HOTPLUG_DECOUPLING.md)
完成虚拟机和冷启动测试。Quickstart 自身不修改系统脚本。
