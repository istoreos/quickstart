# Q3 新不可变包与根运行资格：有限实施

前置：P2/P3限定通过；Q0/Q1独立原生stop复现和Q2安全停止通过。旧consumer/rootpkg/M4根与外层不更新，在线四包升级保护不放开。

| 顺序 | 实施 | 验收目标 |
| --- | --- | --- |
| A 原生离线包 | 新SSD所有权目录，从固定原SquashFS开始；原生opkg明确offline-root，配置中无远程源；锁定四SDK IPK及其依赖 | 实际native安装成功、无force-depends/忽略错误；已知原镜像两处hold只在新构建树定向替换并记录；包状态/配置保留/40资产及所有非配置字节、native init/hook、service链接核对；未知或缺依赖停止 |
| B 不可变工件 | 复用原v5stage与manifest、薄卷检查器；只创建新2GiB空白基础FS并预制初始代次；复制实验SSH/网络配置仅存私有工件，不进代码/报告 | manifest七文件逐字节、dev/console节点；ROM必须容纳原分区，不移动/调整GPT或引导；新FS独立UUID、完整只读fsck、无旧root/恢复权威；原始镜像/所有旧卷保持 |
| C 新VM实际根 | 新专属resource，2核512MiB、空白NVMe；固定工件与内核、冷启动原生服务、API资格/组件读回；原API创建/开启新LV | 实际新boot、VG/LV/FS和upper、外部控制与原任务；不修改已通过旧VM/根，不把Loop启动后可见当启动证明 |
| D 根点与维护/独立使用方 | 原API与已确认A，独立Docker数据文件，不在根恢复范围内 | 新根点/恢复/原任务及实际启动，独立文件/使用方绑定与原生启动；维护按其既有安全协议。Incus实样/真实复制中断与完整A仍另验 |

A/B/C/D各最多三轮失败修正，通过自动下一项；失败输入/现场保留，不重复未知受理效果。新增产品语义须原型人工确认。工件构建不授予在线旧包升级能力，源码/backend/Web未变则复用已有对应回归，不重计为本轮全量测试。

## 实际结果（2026-12-03）

A第3轮原生offline opkg安装7项通过。第1轮缺来宾`/var/lock`，安装前停止；第2轮四包已正常安装，但配置断言误把原维护者默认值当定制值而停止。第3轮先核实原记录MD5/SHA256，再接受原生包的默认值更新；定制或无法核实配置在安装前拒绝，3项配置策略回归通过。仅新构建树中两处确切hold定向改为user；不使用force-depends、不跳过postinst，不访问远程feed。4包版本、全部非配置字节、40个Web资产、原生开机链接分别读回。见[a-native-r3](a-native-r3/review.json)。

B最终第3轮8项通过。第1轮ROM超过原256 MiB分区770048字节，未组成镜像；旧fakeroot inode状态还导致三个新opkg控制文件被误判，反例另留。修复为新fakeroot会话内重建原唯一console节点，打包警告失败、控制文件逐项读回；第2轮1 MiB SquashFS块使ROM为255332352字节，保持原GPT/引导。第3轮补齐下述工具入口，全部再读回。每份工件仅格式化其新建空白2 GiB基础FS，独立UUID/初始代次；未格式化任何旧FS。实验访问配置只在私有SSD工件，不进报告/仓库。见[b-artifact-r3](b-artifact-r3/review.json)。

根工具缺口由第一台新VM的真实LVM预检发现：`THIN_ESTIMATE_UNAVAILABLE`，0存储apply。既有已审计静态thin-provisioning-tools 1.0.12本来按argv0提供`thin_metadata_size`；只缺固件入口。v5离线stage增加`thin_metadata_size -> thin_check`，不复制另一业务实现、不热替换旧VM。入口冲突在写前拒绝，5项stage回归通过。原七文件manifest/schema/固件ID保持，最终ROM摘要及入口另读回；实际原生命令返回5316608字节。工具来源见[primary-source.json](primary-source.json)。

C0基础资格第3轮15项通过。第1轮私有测试helper仍绑定旧DMI，0API；第2轮组件10项通过但根资格正确关闭：原生Docker默认目录在基础FS上有另一self-bind，不能放宽根单挂载保护。第一台VM随后预检因缺估算入口停止，0存储apply。第三份工件启动另一全新VM；经原有API建立池/1 GiB通用EXT4并由Docker模块迁移、核实/切换/原生启动（3任务/3apply），原source测试文件保留。原生stop正常释放其self-bind后，根来源才核实为fresh/base/off。组件单独11项观察不算根门禁通过；最终C0只读15项见[c-base-r3](c-base-r3/review.json)。

C1只对新可信raw通用LV提交一次开启，复用原生产API，由沙箱模块初始化EXT4并请求重启。真实新boot `6ea49c89-dcd0-414c-8d90-0c975809fa7a`，原任务`f16caa313829bc47dbeb120f40ad5446c393a92e941e3ae0b6c5eb86bcd0d25a`成功；15项只读结果核实原LV/VG/FS UUID、实际upper/work、基础外控制绑定、SDK运行字节/固件、原根文件与独立容器。0手动重启/0手动服务启动。见[c-enable-r1](c-enable-r1/review.json)及[c-outcome-r1](c-outcome-r1/review.json)。

D恢复点：两个生产签名创建各一次，均filesystem一致、冻结释放；仅选A恢复一次。原任务`6f3315b01cd59a535b05bc5530bba4ed70f35d0683d6726b6fa2a3ef5be15058`完成完整读回/真实启动/自动清理；A只保留used历史，B与其他LV身份完全保持。根版本B回到A；点后写入独立卷的文件、同一容器/镜像/data-root及容器内内容/硬链接/符号链接/xattr保持。第1轮观察停在两个NVMe设备号互换的过窄断言；2项真实反例红/绿后，绑定同一boot `30f712a8-f411-4345-a1ff-18811ad9900e`只读续验16项通过，0重放/0新reboot。见[d-points-r1](d-points-r1/review.json)、[原失败](d-points-outcome-r1/review.json)及[d-points-outcome-r2](d-points-outcome-r2/review.json)。

本轮本地固件/离线包/部署限额5套共24项，加NVMe身份2项；结果在[local-checks.json](local-checks.json)及各日志。未改变Go/backend/guard/Web源码，不把旧构建/race或旧浏览器截图计为本轮新增验证。本轮尚未跑完整A浏览器，原型统计不计生产。正式旧包在线升级仍关闭；Incus新包实样、真实Docker复制中断、重置/回写在新包下的组合、完整A/外层/ARM/物理盘/断电另验。

## 本轮接缝与复验入口

- `scripts/firmware/native-package-image.py`：新所有权树、固定来源、native offline opkg、依赖与配置前置核实。
- `scripts/firmware/native-root-artifact.py`：v5接缝与原生包、fresh base、原GPT区间读回，输出仅新私有SSD目录。
- `scripts/ops/storage-gpt-batch-vm.py --milestone root-qualified`：最多3个新资源，要求上述通过证明及锁定SDK。
- `scripts/ops/storage-native-root-{base,prepare,enable,outcome,points,points-outcome,maintenance}.py`：只作用于确切DMI/磁盘/工件/boot，原API驱动；私有key/签名在`/tmp`0600文件，受理不明只查询，不自动新建任务。

历史输出目录不覆盖；重跑创建/开启/恢复/维护命令会产生真实写入，不能把它们当只读续验。只读结果续验需使用原private receipt并绑定已观察的新boot。所有原始来源、旧正常/部分根、失败现场、两个新VM和外层保留；本轮未删除缓存、未推送或发布固件。

D维护退出：一次签名apply，实际新boot `b32094de-1a6a-414c-88cb-a435f7e4fd58`；原任务`74b435ceebbaac86807e948fdf585e4afaa569d2a34c2ec73553253ad0d36240`成功。R1在新boot的认证读取遇Forbidden停止，旧session仍有条目，具体原因未归因；新测试会话后原任务可读。R2显式绑定同一boot只读12项通过，原LV/FS/点历史/配置保全，基础视图不含根内新文件，独立文件/同容器原生启动通过，0apply/0reboot。见[d-exit-r1](d-exit-r1/review.json)及[d-exit-outcome-r2](d-exit-outcome-r2/review.json)。原卷重新开启随后单独验证。

D维护重新开启：一次原签名apply，实际新boot `01c83dea-0521-46ea-bbff-b1eb1a119f45`、原任务`e3382f32e69f419c0074af2a3ef5eabfc208cb356dc36aedd8a8c964db9fee8e`成功，首轮16项通过。仍为同一原LV/EXT4/开启归属；恢复后的根文件、所有点历史、原生Docker同容器/镜像、独立文件与配置保持；无mkfs、复制根、手动reboot或服务start。见[d-reenter-r1](d-reenter-r1/review.json)。Q3新不可变工件的根开启/两点与恢复/退出/原卷重新开启及独立Docker连续性现限定通过；不授予旧包在线升级、重置/回写组合或完整A资格。
