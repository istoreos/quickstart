# 根恢复异常交互：已确认原型与实施指针

2026-12-01 用户已明确回复“确认，继续实施”，确认下述中断及清理部分失败边界。A 正常流程不变；原型确认不代表生产恢复已支持。用户原要求“实际新增且有价值的需求，先补回原型供人工确认”，本次人工确认已取得，可以继续生产实现。

原型分支：`poc/storage-root-restore-failure-20261201`；提交 **4dbde2b0**。代码、完整逐轮失败/通过记录、截图、类型/生产构建隔离检查均在此提交。可用 `git show 4dbde2b0:docs/product/ui-design/storage-restore-failure-20261201/README.md` 读取。确认后已合入原型作为生产实施依据；原始评审提交和所有失败轮保留。

预览当前由独立工作树 `/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/restore-failure-prototype` 启动。在该工作树运行 `bash scripts/ui-design.sh start`；它复用现有依赖，不安装/搬迁 node_modules，构建输出位于 SSD。`http://192.168.98.2:5180/health` 必须返回该工作树的 `docs/product/ui-design` owner。不要从原任务工作树强停此预览或把端口占用当作启动成功。缓存工作树可重建，原型提交已存于持久 Git 对象。

| 已确认边界 | 可评审链接 | 行为 |
| --- | --- | --- |
| 受理未知（沿用只查原键原则） | [首页受理未知](http://192.168.98.2:5180/?sandbox-demo=1&pool-scene=sandbox-restore-unknown&presentation=1) | 显示原任务与来源，只查询，不重复恢复或开启 |
| 恢复中断（新增结果边界） | [首页恢复中断](http://192.168.98.2:5180/?sandbox-demo=1&pool-scene=sandbox-restore-interrupted&presentation=1) | 基础系统运行，原卷/恢复来源保留，禁止直接启用部分恢复卷，只核对原任务；不自动回滚 |
| 内容恢复已核实、清理失败（新增部分失败） | [首页清理未完成](http://192.168.98.2:5180/?sandbox-demo=1&pool-scene=sandbox-restore-cleanup&presentation=1) | 单独清理确认，返回不写；清理不再次恢复/重启，历史和其他点保持；完成前暂停其他沙箱修改 |

[高级页同一清理流程](http://192.168.98.2:5180/storage?tab=pools&review=pools&business=sandbox&pool-scene=sandbox-restore-cleanup&presentation=1)。正常 A 路由仍可用；去掉 presentation 可选设计样本。原型一切为内存示例，刷新相同原任务仅证明固定示例绑定，不证明生产持久化。

验收：异常流程 R3 **456 项/40 图**；原 A 流程 R1 **244 项/28 图**；实际首页入口 R2 **20 项/4 图**；合计 **720 项/72 图通过**，失败轮不累计。桌面/手机、明暗、返回/取消、焦点/滚动、原任务查询不重发、清理独立确认及其他点保持覆盖；无页面异常或设备/外部请求。实际首页入口首轮暴露设计桥落后于 F2d 导入方式，仅修正 design Vite import 替换，生产组件不改。类型检查和 SSD 生产构建/提案标记隔离通过。

技术事实分开记账：a1e523d1 的独立盘 native 调查八项通过，但原生 merge 清除兄弟点 origin，**不符合 A 保留其它点可恢复的要求**；不是根恢复通过。当前生产仍为 F2d 创建/列表/删除，F3a 仅临时只读诊断。实际预根正向采样、离线内容恢复、重启/中断对账及退出/重置/回写/解除关联均未完成或验收。下一步保持 A，验证保留兄弟点关系的离线执行路径，不直接采用 native merge。

人工确认：用户于 2026-12-01 明确回复“确认，继续实施”。继续按 [开发账本](storage-production-milestones-20261130.md) 的 F3/维护/完整 A 任务树继续，各门禁最多三轮。
