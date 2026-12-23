# 系统挂载与 Quickstart 解耦

## 目标

系统的 `10-mount` 和更早运行的 `09-blockmount`/`blockmount.sh` 不调用
Quickstart 命令。Quickstart 只发布临时跳过名单和受管 VG UUID 名单；
系统脚本读取这些文件，执行原生挂载。Quickstart 不安装或覆盖系统脚本。
Quickstart 内部保留 `storage-guard` 或其他独立进程不影响本目标。

完成时应看到三个结果：普通磁盘照常自动挂载，Quickstart 管理的 dm/loop
不被系统抢挂，其他程序的 dm/loop 仍可自动挂载。本目录已提供不调用
Quickstart 的 v3 参考脚本；正式固件仍需集成和验收。

## 里程碑 1：两条系统挂载入口不调用 Quickstart

**业务目标：** `10-mount` 和 `09-blockmount` 读取同一临时跳过名单；
磁盘编辑期间跳过列出的设备，其他普通磁盘继续走原生挂载。
`10-mount` 保留事件栅栏应答。系统脚本及其挂载调用链不执行
`/usr/sbin/quickstart` 或旧的 `quickstart-storage-guard`。

**任务：**

- [x] Quickstart 已原子发布跳过名单，并在任务完成及启动恢复时清理。
- [x] Quickstart 仓库更新两条参考脚本、固件补丁，并测试
  `port_mount=0/1`。固件开发者仍需将补丁集成到系统包。

**通过测试：** 虚拟机上未列名的普通磁盘仍自动挂载；列名磁盘的
`add/remove` 被两条入口跳过，相似名称不被误跳过；新事件栅栏应答后
名单清除；停止 Quickstart 后，未列名磁盘仍能由系统挂载。
运行记录中没有系统挂载路径启动 Quickstart。

## 里程碑 2：dm/loop 不抢挂，也不影响第三方

**业务目标：** 系统按稳定归属判断设备，而不是持久保存 `dm-N` 或
`loopN`。受管 VG 的 LV，以及只读、autoclear、带
`quickstart-guest-<ID>` 标签的访客 loop，由 Quickstart 自己处理；
外部 LVM、其他 dm 和外部 loop 保留系统自动挂载。

**任务：**

- [x] Quickstart 已发布两份 VG UUID 名单，供系统判断受管 LVM。
- [x] 参考系统 helper 让两条入口使用同一判断；它读取 loop 状态并固定
  映射身份，`10-mount` 保持短小。固件开发者仍需按目标架构编译安装。
- [x] 参考实现的 dm/loop `remove` 采用简单规则：设备所有者在销毁前
  卸载，系统不凭可能复用的 `dm-N`/`loopN` 名称卸载。

**通过测试：** 在虚拟机创建一个受管 VG、一个外部 VG、一个访客 loop
和一个外部 loop；触发 `add` 后，受管 VG 与访客 loop 不被系统挂载，
外部 VG 与外部 loop 保持自动挂载。开启 `port_mount` 后结果一致。
重用 dm/loop 编号并延迟送达旧 `remove`，新设备的挂载点不变。

## 里程碑 3：Quickstart 与固件一起验收

**业务目标：** 只有固件真正装好上述系统规则，Quickstart 才放行
磁盘编辑；固件升级或服务停止后，系统挂载仍可独立工作。

**任务：**

- [x] Quickstart 已识别未来的 v3 系统脚本标记，不在该分支执行 guard
  就绪探测；旧固件仍使用 v2 兼容路径。
- [x] Quickstart 的 v3 就绪检查覆盖 `10-mount`、端口挂载路径和
  系统 helper；仅修改版本注释不放行。
- [ ] 固件包安装经里程碑 1、2 测试的脚本；Quickstart 包不覆盖它们。

**通过测试：** 只更新 `10-mount`、漏装端口挂载规则或系统判断组件时，
Quickstart 拒绝磁盘编辑；完整安装后可以编辑。虚拟机冷启动并重复
前两个里程碑的关键挂载测试。暂时停止 Quickstart 服务或移开其二进制时，
普通磁盘及第三方 dm/loop 仍按系统规则挂载，系统挂载路径没有
Quickstart 子进程。

以上三关通过后，才声明“系统挂载路径不依赖 Quickstart”。不要求
删除 Quickstart 内部的 `storage-guard` 命令，也不要求升级根沙箱 ROM。

## 本轮验证范围

参考实现已在 `192.168.30.7` 手动安装并验证：普通磁盘挂载/移除、
精确跳过名单、受管 dm 跳过、外部 dm/loop 自动挂载、访客 loop 跳过、
`port_mount=1`、dm 编号复用后的延迟 `remove`，以及 Quickstart 二进制
暂不可用时外部设备继续挂载。冷启动后脚本和 helper 仍就绪。
测试用 fstab 条目、loop、dm 映射及临时镜像已经清理。
**尚未完成的是将参考补丁和 helper 纳入正式固件包并测试正式镜像。**
