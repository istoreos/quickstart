# M5.3 E2：Incus与LightHost所有者的下一有限门禁

前置E1在新rootqual5的2 CPU/1 GiB配置限定通过：正常迁移、真实部分复制/显式续作、同任务与普通启动分别记账。旧512 MiB强杀原因仍未解决，不把资源调整当修复；35个旧任务QEMU已宿主暂停保存现场，当前VM继续运行。M5.3整项未完成。

| 需求 → 已确认流程 | 生产入口/既有职责 | 现有实证/缺口 | 可测试验收目标 |
| --- | --- | --- | --- |
| 通用卷完成后可交给LightHost；管理目录与Incus主机池分开 | `lighthost/`、`lighthost/plans/`、`lighthost/apply/`；`hostapp.Native.Installation/Prerequisites`与appvolume已有接缝 | 原生Incus6.0.6和旧LightHost0.3.0已存在；缺`/etc/lighthost/runtime.env`、`/etc/init.d/lighthost-incus`及目标管理位置配套运行时，实际GET返回CanPlan=false/Ready=false/`LIGHTHOST_RUNTIME_NOT_INSTALLED` | 安装模块实装可信配套runtime和init、所有者系统用户/路径权限、目标current/state与FS UUID绑定；缺失或不可信时写前拒绝，不能只凭存在incus二进制开放能力 |
| Incus内部卷由LightHost所有者管理；通用页不格式化/删除/挂载内部卷 | `hostapp/owner.go`所有者交接/池证明/就绪查询，现有inventory/writeguard保护 | 尚无本包下真实所有者握手、池及实例验证；不能把旧mock或单纯incus CLI成功算完成 | 接入原所有者安装/运行协议，真实池归属可读；通用API对内部卷改写拒绝且0命令；原RAID、普通EXT4文件/UUID保持 |
| 失败/受理未知只核对原任务，完成态与后台刷新真实一致 | 现有签名计划/幂等key/task、所有者操作标识；确认A的管理页与返回路径 | E1只验证Docker/root相关任务，未验证新配套LightHost使用方 | 真交接、失败续作、原键查询、原操作ID、冷启动对账，同池/管理位置与内部卷各归其主；桌面/手机明暗及返回/取消/目标/稳定刷新单列验收 |

有限任务树：

1. E2-A：核对所有者源码/安装包及既有runtime协议。当前VM只读程序/配置/init/生产状态及两个所属仓库源码核对已完成，见[安装契约只读账](e2-owner-20261204/README.md)。正式所有者部署脚本不能直接接管固件已有的native路径，旧本地runtime也不满足当前完整清单；完整one-click还要求自己的固件/空间/硬件闭包，尚未安装或绕过。QuickStart不另造runtime.env、init或内部卷管理业务，不为绕过门禁伪造配套组件。
2. E2-B：复用原实现完成正式包接线及目标安装，做领域/故障/必要race和storage/RAID回归、包字节读回。仅确有生产改动才安排相应构建，Go/npm用SSD入口，资源预算先行；新增交互仍先原型人工确认。
3. E2-C：在明确可销毁的资源上验证真实主机池/内部卷/使用方与一次普通启动、局部生产浏览器；再进入M5.3其余新包重置/回写组合及M5.4完整A/部署。写入前核实目标容量、身份和工作集，尽量复用合格资源，重任务串行；不足则停止下一写入阶段，不继续叠加活跃VM。

各门禁维持用户最多三次失败优化的规则；当前E2只有只读准入，没有安装或池写入，不计为真操作通过。原型、后端、包、VM、浏览器、部署独立记账；所有旧故障镜像和原任务保留。
