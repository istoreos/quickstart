# OpenWrt 普通文件系统挂载、卸载的身份依据

日期：2026-11-26。针对测试机 `/dev/sdc` 存在 EXT4 UUID、但 QEMU 未提供可信硬件序列号，QuickStart 返回 `EXT4_IDENTITY_REQUIRED` 的问题。此记录只读调研，没有实际挂载、卸载或修改配置。

## 核对版本

- 测试机 `block-mount` 包版本由本轮主任务读取为 `2024.07.14~408c2cc4-r1`。其上游提交完整 ID 为 [`408c2cc48e6694446c89da7f8121b399063e1067`](https://github.com/openwrt/fstools/tree/408c2cc48e6694446c89da7f8121b399063e1067)。本文优先分析该版本；包版本对应上游基线，不表示已经核对 iStoreOS 的全部下游补丁。
- 官方 LuCI 使用本次解析的 `openwrt-24.10` 分支快照 [`aa4865e8e6472d6ba68e541688065fc2235bbd83`](https://github.com/openwrt/luci/tree/aa4865e8e6472d6ba68e541688065fc2235bbd83)，用于核对标准挂载页面；不宣称这是测试机安装的精确 LuCI 源码版本。
- 当前 fstools master 另固定为 [`5e371ecfa7f6289db816b6ce07da5a039fb0a5c8`](https://github.com/openwrt/fstools/tree/5e371ecfa7f6289db816b6ce07da5a039fb0a5c8)，仅作补充对照，不用可变分支链接代替版本证据。

## 标准源码的实际行为

1. **硬件序列号不是普通挂载的必需条件。** 该版本的探测结构包含设备节点、文件系统类型、UUID、label、版本，不含 serial/WWN；`find_block()` 匹配挂载配置中的 UUID、label、目标或设备节点，`mount_device()` 使用这些探测信息与配置决定挂载。标准逻辑没有“缺硬件序列号即禁止 EXT4 挂载”的门槛。[探测结构](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/probe.h#L19-L27)、[配置匹配](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L390-L411)、[挂载入口](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L1080-L1194)。
2. **持久配置优先使用文件系统 UUID。** `block detect` 输出配置时，有 UUID 就写 UUID，否则写设备节点；无已有挂载时默认目录为 `/mnt/<设备名>`。这不是 QuickStart/NAS 按连接位置命名的规则。[配置生成](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L712-L731)。LuCI 也提供 UUID、label、device 三类配置字段。[LuCI 字段](https://github.com/openwrt/luci/blob/aa4865e8e6472d6ba68e541688065fc2235bbd83/modules/luci-mod-system/htdocs/luci-static/resources/view/system/mounts.js#L255-L291)。
3. **卸载针对当前挂载位置。** fstools 的 `find_mount_point()` 读取 `/proc/self/mountinfo`，通过设备路径或块设备的 major/minor 匹配挂载记录；这条路径不要求硬件序列号。官方 LuCI 的卸载按钮传入当前挂载目录，调用 `/bin/umount`，没有传 `-l` 或 `-f`；部分系统挂载点不显示卸载按钮。[挂载识别](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L622-L709)、[LuCI 卸载](https://github.com/openwrt/luci/blob/aa4865e8e6472d6ba68e541688065fc2235bbd83/modules/luci-mod-system/htdocs/luci-static/resources/view/system/mounts.js#L90-L95)、[系统位置过滤](https://github.com/openwrt/luci/blob/aa4865e8e6472d6ba68e541688065fc2235bbd83/modules/luci-mod-system/htdocs/luci-static/resources/view/system/mounts.js#L201-L217)。
4. **不能把 `block umount` 等同于 LuCI 的正常卸载。** 该 fstools 版本 `umount_device()` 明确调用 `umount2(mp, MNT_DETACH)`；命令本身遍历所发现的文件系统，不是 QuickStart 单目标安全卸载协议。当前 master 的默认系统调用仍为 `MNT_DETACH`，并新增卸载 helper 分支。[旧版卸载与命令遍历](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L1196-L1233)、[遍历入口](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L1737-L1765)、[master 对照](https://github.com/openwrt/fstools/blob/5e371ecfa7f6289db816b6ce07da5a039fb0a5c8/block.c#L1491-L1538)。
5. **标准匹配代码不是 UUID 唯一性证明。** `find_block_info()` 在 UUID 搜索中返回首个匹配项，没有在该函数中计数并拒绝重复 UUID；因此不能据标准代码声称 UUID 自动保证全机唯一或不会误选克隆盘。[对应源码](https://github.com/openwrt/fstools/blob/408c2cc48e6694446c89da7f8121b399063e1067/block.c#L600-L620)。

## 对 QuickStart 的结论与建议

以下为基于源码的工程建议，并非 OpenWrt 原有保证或已实施结果。

当前报错来自 QuickStart 自己的可信身份准入：`ext4/planner.go` 将文件系统 `Identity.Reliable` 作为挂载/卸载条件，执行阶段又检查父盘可信身份，通用 writeguard 也有相应限制。它比上述标准挂载/卸载路径更严格。仅把预检的一处判断删掉，会在后续执行复核中继续失败。

建议把两类操作的身份需求分开：普通保留文件挂载/卸载以实际文件系统、唯一 UUID、当前节点及挂载记录复核为依据，硬件序列号作为补充；格式化、分区调整等破坏性操作继续使用原有严格来源身份保护。QuickStart 仍应保留系统依赖、应用/Incus/RAID 归属、重复 UUID、多重/子挂载、忙占用、状态变化、签名计划与执行前复核，不能照搬上游的首个 UUID 匹配或懒卸载。

若采用上述方向，必须同时修改资格投影、预检、签名绑定、执行复核与实际节点校验，并用无序列号但 UUID 唯一、克隆 UUID、同路径换盘、原挂载变化和卸载失败用例验收。此调研没有授权或执行这些策略变更。


后续用户已确认上述普通挂卸载方向；生产实现及独立验收见[文件系统身份实施](storage-uuid-mount-implementation-20261126.md)。上文“没有授权或执行”记录调研当时状态，不代表后续仍未实施。
