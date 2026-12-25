# 沙箱 ext_overlay 与 LVM 卷：一手资料核对

日期：2026-11-29；2026-11-30 补查定制启动 wrapper。用途：支持沙箱产品方案评审。范围：公开官方文档和源码；没有访问测试机、运行存储操作或修改生产/原型代码。测试机与本项目源码的实际行为由主任务另行只读核对，不能从本文件的通用资料推断某固件已接入全部能力。

## 结论与对象

技术上可以把系统管理的独立 LVM thin LV 作为沙箱读写层的承载设备；“选择未格式化卷”是准入状态，实际使用前仍需由沙箱模块初始化 EXT4，再挂载文件系统并建立 upper/work。未格式化块设备不能直接充当 OverlayFS 目录。通用卷、文件系统、沙箱引用、正在运行分别记录，不把“创建了卷”解释为“沙箱已经生效”。此处是基于以下资料作出的架构判断，并不是目标固件已经支持 LV 创建沙箱的声明。

## 1. OverlayFS 能证明什么

| 官方事实 | 对产品的影响 |
| --- | --- |
| lower 是目录树，可以来自无需可写的文件系统；upper 需要支持 xattr、有效 d_type 等能力。upper 和 work 必须位于同一文件系统，work 初始为空。 | 使用独立 EXT4 LV 承载 upper/work 是合理实现方向；“未格式化卷直接变沙箱”应明确包含初始化步骤。 |
| 对同一 upper/work 的共享或重叠访问不被允许，直接修改活动层的内容有一致性风险。 | 沙箱承载卷由沙箱模块独占，通用挂载/删除/格式化入口不能继续操作其 upper/work；恢复不能在线覆盖正在运行的沙箱。 |
| copy-up 只把发生变化的对象写入 upper；lower 仍参与最终视图。index/metacopy 对 lower 来源有额外关系和限制。 | 仅快照 upper 所在 LV 不等于完整独立系统镜像；恢复点需关联下层系统/固件版本，升级后不能无条件套用旧 upper。 |

来源：[Linux Kernel OverlayFS 文档](https://docs.kernel.org/6.6/filesystems/overlayfs.html)。这些是机制要求，不代表目标固件启用了文档中每项可选特性。

不能把用户所说的“原 2G 空间只读”直接当作设备属性。应以实际 `/proc/mounts` 为准，分别标明 ROM、原 `/overlay`、新增 `/ext_overlay`、最终 `/` 的 lower/upper。若原 `/overlay/upper` 仍是可写文件系统且被用作 lower，新沙箱通常接收根视图的新变化，也不等于原块设备已强制只读。外部挂载、bind mount、tmpfs、运行内存并不会因为 upper 在 LV 上就全部进入该 LV 的快照；这是对 OverlayFS 范围的推论，需结合实际挂载树验证。

## 2. iStoreOS 沙箱与原生 extroot 不能混用

iStoreOS 官方介绍沙箱是软件安装与配置变化的可回退环境，并提到回写非沙箱环境；这是功能定位，不能据此推断任意 LV 接入、热切换或快照恢复已经实现。[iStoreOS 官方 Wiki](https://github.com/istoreos/istoreos/wiki)

公开 `istoreos-24.10` 的 `/usr/sbin/sandbox` 脚本可以明确确认：

- `status` 以根 overlay 使用 `/ext_overlay/upper` 判断沙箱环境。
- `exit` 在原 `/overlay/upper/etc/config` 中禁用 fstab 里目标为 `/overlay` 的沙箱登记。
- `reset`、`commit` 分别写 `.reset`、`.commit` 标记并同步；此脚本本身没有执行块级快照恢复、文件合并或清空逻辑。

来源：[iStoreOS sandbox 脚本](https://raw.githubusercontent.com/istoreos/istoreos/istoreos-24.10/package/base-files/files/usr/sbin/sandbox)。产品按钮必须区分“请求/安排完成”和“重启后已生效”；仅看此入口脚本仍不能推断最终完成，实际处理器已在下文的定制启动 wrapper 找到。

**处理器位于 base-files 的 `/usr/sbin/mount_root` shell wrapper，不能只查 fstools 的 `/sbin/mount_root` ELF。** 官方 wrapper 已确认以下行为：

- `prepare_ext_overlay` 优先处理 `.reset`：删除外部 `upper`，清除 reset/commit 标记，再准备目录。
- `.commit` 先将 opaque/whiteout 对应删除应用到原 `/overlay`，再 `cp -a` 合并文件；复制成功才删除外部原 `upper`，但复制失败也移除 `.commit`。
- `mount_extroot` 将原 overlay 的配置绑定到 `/etc/config` 供 `block extroot` 读取；随后把外部挂载移至 `/ext_overlay`，根视图 lower 为 `/overlay/upper:/`，upper/work 位于外部卷。
- 原 overlay 仍会检查/扩容文件系统并写启动标记，不能承诺它物理只读。

来源：[iStoreOS 定制 mount_root](https://raw.githubusercontent.com/istoreos/istoreos/istoreos-24.10/package/base-files/files/usr/sbin/mount_root)。因此，回写是会改变原系统的非事务合并；失败可能留下部分删除/复制，标记消失也不证明成功。只快照 ext_overlay 卷不能撤回已改变的原 overlay。重置、回写、退出与 LVM 恢复必须是不同操作。

启动实现需区分不同源码归属：`package/system/fstools/patches` 目录只有 [NTFS helper 补丁](https://raw.githubusercontent.com/istoreos/istoreos/istoreos-24.10/package/system/fstools/patches/100-use-ntfs-helper.patch)，[Makefile](https://raw.githubusercontent.com/istoreos/istoreos/istoreos-24.10/package/system/fstools/Makefile) 固定的上游 `408c2cc48e6694446c89da7f8121b399063e1067` 的 [overlay.c](https://raw.githubusercontent.com/openwrt/fstools/408c2cc48e6694446c89da7f8121b399063e1067/libfstools/overlay.c)、[block.c](https://raw.githubusercontent.com/openwrt/fstools/408c2cc48e6694446c89da7f8121b399063e1067/block.c)、[extroot.c](https://raw.githubusercontent.com/openwrt/fstools/408c2cc48e6694446c89da7f8121b399063e1067/libfstools/extroot.c) 也没有上述定制标记处理，但这只说明标准 ELF 的源码不能代替 iStoreOS wrapper。测试机实际 PATH 优先级和 ROM 文件匹配由主任务另有只读证据，不以公开分支直接替代已部署文件。

## 3. 开机能否激活 LV，要检查实际链路

OpenWrt 的 `mount_root` 在 preinit 阶段参与根挂载，extroot 路径会读取配置、寻找块设备、核对文件系统/来源并尝试切换；失败返回后由启动路径继续处理原系统。源码没有给任意新增存储栈提供无条件可用保证。定制 wrapper 的外部卷不就绪路径可沿用原 overlay，但不能据此承诺所有启动/回写故障都恢复到完整原状态；回写失败可能已改变原数据。[mount_root.c](https://lxr.openwrt.org/source/fstools/mount_root.c)、[block.c 的 mount_extroot](https://lxr.openwrt.org/source/fstools/block.c)、[libfstools/extroot.c](https://lxr.openwrt.org/source/fstools/libfstools/extroot.c)

[iStoreOS 公开 80_mount_root](https://raw.githubusercontent.com/istoreos/istoreos/istoreos-24.10/package/base-files/files/lib/preinit/80_mount_root) 在 `preinit_main` 调用 `mount_root start`。因此 LV 若承载根读写层，所需驱动、LVM 用户态与依赖必须在那之前可用，不能依赖“进入该 LV 沙箱之后才能读取”的软件或配置。这是启动依赖推论，不是说目标机缺少它们。即便发现已有 preinit LVM 激活脚本，也还应验证 thin-pool 驱动、实际目标 LV 冷启动激活、设备延迟/缺失/损坏时回到原系统的结果；普通 `/mnt` 开机挂载成功不能替代这个验证。

## 4. thin snapshot 与一致性

- thin LV 的快照通过共享块保存时间点，后续写入继续消耗池数据及元数据；池满可导致 I/O 排队或错误，同池其他卷可能同时受影响。沙箱是系统读写层时，容量预留、元数据监测和快照保留策略属于基本运行条件。
- 内核 thin 接口要求对活动 origin 正确暂停后创建快照；不要绕过 LVM 直接发送底层 `create_snap` 消息。建议采用经过验证的 LVM 操作，而非在前端拼底层命令。

来源：[Linux Kernel thin provisioning 文档](https://docs.kernel.org/admin-guide/device-mapper/thin-provisioning.html)。同池恢复点依赖同一存储及元数据，不能作为独立硬盘备份，这是从共享依赖得出的产品边界。

`fsfreeze` 手册指出 DM/LVM 快照一般有相应的文件系统同步/冻结配合；`dmsetup suspend` 的选项和实际调用也影响同步行为。因此“没有 fsfreeze 命令”不等于“内核/LVM 没有冻结能力”，也不能反过来保证任意版本、任意 overlay 组合都已达到应用一致性。[fsfreeze(8)](https://man7.org/linux/man-pages/man8/fsfreeze.8.html)、[dmsetup(8)](https://man7.org/linux/man-pages/man8/dmsetup.8.html)

产品应分别标注“块/文件系统时间点”和“应用已停写并核对”。数据库及跨目录任务还可能有内存缓冲或跨卷事务；不能仅因 LVM 命令成功就写“所有应用数据一致”。对承载活动根 upper 的卷，贸然外部 freeze 还可能阻塞正在执行的管理进程或其依赖，应先验证调用链；第一版可优先支持经停写核对的维护路径，不承诺无中断一致性。

## 5. 恢复与身份边界

[LVM lvmthin 手册](https://man7.org/linux/man-pages/man7/lvmthin.7.html) 明确：thin 快照合并会改变 origin 内容并删除对应快照；打开/挂载中的卷不能立即合并，可能延迟到下次激活。产品不能把“提交 merge 已受理”显示为“恢复已完成”。对根读写层，建议在重启前安排恢复，启动挂载前执行、读回核实，再确认最终 root upper 的实际来源；失败保留原状态及结果，不承诺自动回滚。也可以设计离线克隆切换，但那是另一种需单独验证的恢复协议，不是无风险替代。

块级快照保存文件系统内容，因此快照/克隆可能保留同样 EXT4 UUID，这是基于块快照定义的推论。执行和恢复应绑定 VG/LV 稳定身份、origin/快照关系及实际设备，不能仅凭目录、别名或 FS UUID。合法未挂载恢复点不应被普通全局 UUID 重复检查误判为损坏；同时不能让多个同 UUID 候选参与自动挂载。是否为独立克隆更改文件系统 UUID 是另一项离线操作，不能擅自改恢复点身份。

## 6. 建议纳入原型与后续验收的必要内容

以下是产品建议，非竞品已实现能力：

1. 未格式化、无引用的系统管理 LV 上显示「用于系统沙箱」；确认内容写明“将初始化 EXT4，并由系统管理挂载及根读写层；不是普通文件目录”。不改卷的通用类型；接入后显示沙箱引用。
2. 依次展示校验、初始化、登记、等待重启、启动核对、使用中。未重启或未核对时不声称沙箱已切换。已有 EXT4/未知签名/应用占用分别走保留或阻断路径，不能按空卷直接格式化。
3. 沙箱管理集中展示承载卷、实际运行来源、容量/池风险、恢复点，以及退出/重置/回写的独立含义。后两项与块快照恢复不同，默认收进维护并明确作用范围；回写还应特别说明原系统会被改变，外部卷恢复点不能撤销这部分影响。
4. 恢复点需关联基础固件/原 overlay 版本或来源证据，不能只存日期；固件变更、原 overlay 回写后旧恢复点资格应重新判断。记录不在快照内的挂载及应用数据范围。
5. 验收最少覆盖首次启动、原沙箱迁移、冷启动激活、池缺失/空间满、创建点一致性、恢复时离线约束、重复 UUID、请求受理未知、重启前后分别核对、退出保留及重置/回写失败后的可见结果。实际测试应使用授权的临时卷和可恢复的 VM 副本；本次资料研究没有执行这些操作。
