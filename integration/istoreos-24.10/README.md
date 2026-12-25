# iStoreOS 24.10/25 热插拔策略参考文件

本目录保留恢复点与镜像功能的 dm/loop 归属策略参考文件，以及测试和旧部署
脚本仍使用的 `10-mount`、`09-blockmount` 样例。它不是当前 Quickstart 核心存储
功能的固件集成步骤。分区编辑与格式化使用临时 tmpfs 遮盖，在默认系统脚本上
即可工作。

旧的 `hotplug-policy.patch` 固件打补丁方案已移除。本目录中的 C 文件和脚本
仅保留为现有恢复功能契约的参考与测试样例；不要将它们当作当前版本的固件
安装方案。单独验证 C 文件时可使用目标平台工具链：

```sh
${TARGET_CC} -std=c11 -O2 -Wall -Wextra -o block-hotplug-policy block-hotplug-policy.c
```

`10-mount` 和 `09-blockmount` 不再读取格式化设备名单；普通磁盘走系统
原生路径。Quickstart 在分区编辑期间以只读 tmpfs 暂时遮盖整个
`/etc/hotplug.d/block`，并在恢复脚本前排空事件。对于 dm/loop，
两个入口调用同一系统 helper：它固定设备句柄、判断 Quickstart 管理的
VG UUID 或访客 loop 标签/标志；受管设备跳过，外部设备调用原生挂载。
dm/loop `remove` 不按可能复用的设备编号卸载，由设备所有者先卸载再销毁。

Quickstart 的恢复点与镜像操作目前仍检查已安装的两条脚本及 helper 是否符合
v4 归属策略；默认固件未提供这些组件时，相关写操作会被阻止。若继续交付这些
功能，需要先确定不改动系统挂载业务逻辑的替代保护方案，并完成虚拟机与冷启动
测试。Quickstart 当前不安装或修改系统脚本。
