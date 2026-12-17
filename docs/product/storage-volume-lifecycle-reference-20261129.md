# 卷、文件系统与挂载：生命周期参考复核

日期：2026-11-29。仅调研官方资料和提出产品建议，未修改 UI、后端或测试机。用于评审“应用存储可创建多个通用卷，创建后可立即使用，也可稍后格式化/挂载”的方案。

## 官方事实

| 来源 | 已核实事实 | 本项目的取舍（建议，不是已实现） |
| --- | --- | --- |
| [RHEL 7 Web Console 存储章节](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/7/html/managing_systems_using_the_rhel_7_web_console/managing-storage-devices-in-the-web-console_system-management-using-the-rhel-7-web-console)，6.4.4–6.4.5、6.5.3–6.5.4 | 创建 LV 与格式化文件系统分为独立步骤；创建 thin LV 后仍需格式化。格式化会清空卷内数据。格式化表单另外设置挂载路径和 Mount at boot；默认挂载方式不保证下次启动挂载。此为明确版本的历史界面说明，不能称为最新 Cockpit UI。 | 将“块卷已创建”“文件系统存在”“当前已挂载”“开机挂载已配置”作为独立事实。可以提供合并的快捷流程，但逐项记录结果；不因一个步骤成功就宣传全部可用。 |
| [mount 官方手册](https://man7.org/linux/man-pages/man8/mount.8.html) | mount 将设备上的文件系统附接到目录树；挂载点是访问已有文件系统的路径。 | 有已识别 EXT4 的卷首选“挂载并保留文件”，绝不能为了挂载再次运行格式化。未知签名/UUID不可信不当作空白。 |
| [Synology 存储管理快速入门](https://kb.synology.com/en-global/DSM/tutorial/Quick_Start_Storage_Manager_admin)、[创建卷](https://kb.synology.com/index.php/en-us/DSM/help/DSM/StorageManager/volume_create_volume?version=7)、[创建共享文件夹](https://kb.synology.com/en-global/DSM/help/DSM/AdminCenter/file_share_create?version=7) | 创建池后创建卷，流程选择文件系统；卷是供保存数据的空间，共享文件夹是后续使用入口。知识库直接打开仅有动态页面壳，本次采用其官方检索正文摘要，不声称复核了完整交互画面。 | 借鉴“完成后明确告诉用户如何访问文件”，不把 DSM 的成品卷语义等同 Linux 未格式化 LV，也不移植 Btrfs/SHR 能力。 |
| [Incus LVM 驱动](https://linuxcontainers.org/incus/docs/main/reference/storage_lvm/) | LVM 是存储管理框架而非文件系统；VG 可以分配多个逻辑卷。Incus 假定完全控制其 VG，非 Incus 管理的文件系统实体不应混入。默认使用 thin-pool。 | “应用存储（系统管理）”与“LightHost 主机存储（Incus 管理）”分开；不能因都叫 LVM 而混用 VG 或通用增删 Incus 卷。 |
| [Docker daemon 数据目录](https://docs.docker.com/engine/daemon/#daemon-data-directory)、[Docker volumes](https://docs.docker.com/engine/storage/volumes/) | Docker 的数据目录通过 data-root 配置；Docker named volume 是另一种由 Docker 管理的容器持久化对象。新版 containerd image store 的部分数据由 containerd 独立保存，data-root 不涵盖全部数据。 | “Docker 数据目录”可以是某个 LV 的显示别名，但 Docker 是否使用它必须由实际目录/配置/引用核实。改卷名不等于迁移。每个 daemon 的目录应独立；不把所有 Docker 相关文件都承诺在此卷中。 |

## 建议的最小对象模型

- 应用存储池（系统管理 LVM）可以分配多个通用 LV。
- LV 的文件系统状态独立：未格式化、EXT4、其他已有文件系统、未知/读取失败。
- 已有文件系统的挂载状态独立：未挂载、已挂载、只读、挂载失败、未知。挂载目录与开机策略分别显示。
- 使用关系独立：普通文件可直接使用；Docker、沙箱是后续消费/绑定行为，不是卷的技术类型。沙箱的目录契约尚未验证，不能由竞品资料推导为已支持。
- 名称仅为显示别名；身份以卷 UUID、文件系统 UUID 和可信来源链核实，目录以实际挂载信息核实。应用使用中时相关格式化/卸载/删除须受引用保护。

## 建议的产品路径

1. 默认“创建并使用”：一次核对 LV 创建、EXT4 格式化、挂载目录和开机策略，不预选 Docker/沙箱。该默认是产品建议，需人工确认后实施。
2. 高级项支持“仅创建卷，稍后设置”，结果为未格式化；或创建 EXT4 但暂不挂载，结果为 EXT4/未挂载。暂不挂载不是失败，也不是未接入应用。
3. 主操作随状态变化：未格式化→格式化并挂载；EXT4未挂载→挂载并保留文件；已挂载→打开目录。扩容、恢复点、格式化重建和删除放到次要位置。
4. 完成页直接呈现卷名、容量、文件系统、目录和“打开目录/返回卷列表”；部分完成只报告已完成阶段，下一步指向未完成阶段，不重复创建或格式化。
5. 卷列表显示名称、容量、文件系统/状态、挂载目录、实际使用方。不能只显示“Docker 数据目录”而没有访问路径，也不能以“扩容不可用”替代新卷的使用入口。

## 本项目不能跳过的真实接入边界

现有生产 LVM 创建接口仍以 docker/lighthost-management 用途登记并执行初始化；`lvm/volume_workflow.go` 的现有工作流组合创建 LV 与 EXT4 初始化，`appvolume/proof.go` 对系统 LV 仍核对专用 purpose 及消费者引用。原型通用卷仅内存记录，尚未完成通用 LV 创建、可选格式化/挂载及通用卷应用绑定的生产契约。上面的生命周期需要另行实现与验收，不能只改名称或跳过用途校验。

普通分区上的 EXT4 继续独立使用，不因新增应用存储而被强制迁入 LVM。RAID 业务协议和系统/启动保护保持已有规则。非破坏挂载、首次初始化、已有数据重新格式化必须使用不同确认文案；已用卷重格式化必须先释放消费者、成功卸载并最终核对。

原型评审建议：正常示例应能在内存中完整走完创建→格式化→挂载→打开目录，验证下一步逻辑；后端接入缺口放在设计说明/验收记录，不应用每个正常示例都禁用主操作来替代流程设计。真实能力缺失、身份不可靠、在用或故障场景仍需禁用并直接解释。该建议不表示可绕过生产准入。
