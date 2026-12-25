# iStoreOS 24.10/25 系统挂载参考实现

本目录是会创建 dm/loop 映射的恢复功能所需的**可选固件策略参考**。
Quickstart 的分区编辑与格式化只使用临时 tmpfs 遮盖，在现装默认
`10-mount`/`09-blockmount` 上即可工作，无须应用本目录补丁。

固件开发者将 `hotplug-policy.patch` 应用到系统所属的 `block-mount` 和
`istoreos-files` 源码，并将 `block-hotplug-policy.c` 复制到
`package/istoreos-files/block-hotplug-policy.c`。补丁中的 Makefile 会用
目标平台工具链编译 helper 并将其安装为
`/usr/libexec/block-hotplug-policy`。它是**固件组件**，不由 Quickstart
编译、打包或安装。补丁还为 `fstools` 和 `block-mount` 明确声明它们
实际使用的 `libubox`/`libubus` 依赖；不改变这两个库的源码或版本。
单独验证 C 文件时也可运行：

```sh
${TARGET_CC} -std=c11 -O2 -Wall -Wextra -o block-hotplug-policy block-hotplug-policy.c
```

`10-mount` 和 `09-blockmount` 不再读取格式化设备名单；普通磁盘走系统
原生路径。Quickstart 在分区编辑期间以只读 tmpfs 暂时遮盖整个
`/etc/hotplug.d/block`，并在恢复脚本前排空事件。对于 dm/loop，
两个入口调用同一系统 helper：它固定设备句柄、判断 Quickstart 管理的
VG UUID 或访客 loop 标签/标志；受管设备跳过，外部设备调用原生挂载。
dm/loop `remove` 不按可能复用的设备编号卸载，由设备所有者先卸载再销毁。

Quickstart 只检查已安装的两条脚本及 helper 是否符合 v4 的稳定归属策略，
不执行任何 Quickstart 热插拔命令。此目录是参考实现；上线仍需在
固件源码中集成并按 [HOTPLUG_DECOUPLING.md](HOTPLUG_DECOUPLING.md)
完成虚拟机和冷启动测试。Quickstart 自身不修改系统脚本。
