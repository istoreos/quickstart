# F3h 追加一轮只读续验

用户授权“提交代码。再追加 1 轮只读续验”，沿用 R3 既有专属 VM 和原任务，不再制造中断。此前 9 项真实部分写入保护证据与失败结论不覆盖。

| 范围 | 本轮证据 | 结果 |
| --- | --- | --- |
| 独立卷/只读源点、原配置、禁止开启、原键查询 | [verified/review.json](verified/review.json) | 12 项通过；与此前 9 项合并的 outcome 仅表示原生保护，不表示 UI 通过 |
| 严格生产中断页面 | [review.json](../root-interrupt-ui-readonly-extra1/review.json) | 失败：恢复点行超时，API 空列表持续 checking |
| 八场景只读诊断 | [review.json](../root-interrupt-ui-readonly-extra1-diagnostic/review.json) | 10 组其他检查、16 图；16 个显示缺口，整体失败，零存储 POST |
| 唯一一次 backend 重启 | [review.json](../root-interrupt-backend-restart-extra1-verified/review.json) | 8 项通过；原任务不重放、同 boot、部分根始终未挂载 |

独立卷 FS UUID `63c9afb6-ac8d-4e0f-aea0-eaa752121725`，哨兵 SHA256 `ed1263f7f0bc672ed668e56d6cc87062acc5db9f87b3d41a280e38789fc470b4`，权限 640、属主 0:0 保留。原 fstab 条目存在于 A 快照的根视图，当前基础系统没有该条目；未修复配置或声称基础系统自动挂载通过。只读挂载是独立数据卷与已激活、块级只读 A，均 ro,noload；绝不挂载部分写入的原根。临时节点和视图全部释放。

本目录最初两次夹具前置失败保留：缺少 blockdev、block info 不识别自建别名。均在挂载前失败，改为 sysfs 只读属性及精确设备 UUID 验证。不是恢复重试。后端重启前 pidof 命中同一二进制的 startdhns 和 serve 两实例，原 [restart0 记录](../root-interrupt-backend-restart-extra1/review.json) 保留；只按 procd 精确 serve 命令验证后执行一次 restart，PID10417→31135。

本轮仅修改验收脚本与记录：两份 Python AST、Node 语法、10 份新增 JSON 解析、链接与 git diff --check 通过；41 个待提交文件对当前/旧私有会话及 AgentFlow 授权值扫描零匹配。未改生产代码，未执行新的 npm/Go 构建或领域回归，不重复计算此前通过项。

显示根因与下一步边界见[里程碑 F3h](../../../../storage-production-milestones-20261130.md)。当前生产 monitor、来源与点读取复用 currentRoot 的当前激活 boot 条件，写保护正确，基础系统中的原点只读展示被阻断。需单独修复只读投影，不能放宽写资格或挂载部分根。本轮没有修改/部署生产代码，没有恢复/清理 apply、重启 VM、格式化、fsck 写修复、删除点或覆盖镜像。后续禁止重跑已受理恢复；下一修复轮应保留同一 VM/原任务进行只读验收。
