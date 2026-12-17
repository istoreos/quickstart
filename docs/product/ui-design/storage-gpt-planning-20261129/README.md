> 后续入口优化：已核实整盘未分配不再先选择唯一范围；整盘概览底部直接创建/初始化并创建。部分空闲和已有分区的安全流程保持。当前人工入口见 [整盘未分配优化](../storage-empty-disk-entry-20261129/README.md)，下文保留当时验收过程。

# GPT 初始化与重建：人工检查

状态：3 轮内完成自检，待人工确认。仅内存原型；未修改/部署生产后端或连接测试机执行存储操作。

[目标、任务树与验收](../../storage-gpt-planning-execution-20261129.md) · [验证清单](verification.json)

## 打开 5180

- [普通 MBR 数据盘](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-mbr)
- [已核实空盘](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-empty)
- [包含扩展/逻辑分区](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-extended)
- [整盘 EXT4，并非空盘](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-whole-ext4)

样本默认选中具体分区。点击底部“返回硬盘概览” → 展开“设备识别信息”，可见当前分区表和独立 GPT 入口。也可“调整分区” → 展开“整盘调整与设备信息”。去掉 presentation=1，通过“详情与调整场景”选择系统盘、混合、损坏、未知和受管存储样本。

## 建议人工走一遍

1. 普通 MBR：看清两个旧分区及其文件系统 → 重新规划为 GPT → 底部查看卸载确认 → 勾选后卸载并检查。
2. 检查后仍显示旧分区，分别点击“安排删除”。未全部安排删除前，不能规划 GPT。
3. 底部“规划 GPT 分区” → 默认一个普通分区 → 用 ＋ 设两个 → 拖动边界或容量滑块；高级设置可填分区名称。
4. 核对方案：删除旧分区 → 重建 GPT → 新建并格式化。输入 sdd 并勾选风险确认后才执行。
5. 新分区保持未挂载，结果可单独/批量进入挂载。若放弃草稿，旧 MBR 与原分区仍保留，已完成卸载不自动重挂。
6. 空盘入口没有“原文件将丢失”的虚构提示；确认建立 GPT 后才改变实际分区表。
7. 扩展/逻辑、混合、损坏、未知、系统盘、整盘 EXT4、LightHost 管理区域均阻止重建并说明原因。
8. `&editor-case=unmount-failed`：卸载失败不能删除或规划；`&editor-case=gpt-failed`：应用时 GPT 步骤失败，后续不执行，实际结果仍是 MBR，原分区可能已删除，不自动回滚。

## 结果与证据

| 检查 | 结果 |
| --- | --- |
| 最终专项浏览器 | [356 项 / 44 图通过](round-3/review.json)，1440/390、明暗主题 |
| 最终模型 | [33 组通过](round-3/model.json) |
| GPT 原有范围回归 | [308 项 / 32 图通过](adjust-regression-final/review.json) |
| 首页快捷弹窗回归 | [164 项 / 20 图通过](home-regression/review.json) |
| 原退出确认回归 | [184 项 / 16 图通过](exit-regression/review.json) |
| 类型与构建 | 类型检查：`tsc.log`（历史产物，已清理）、预览构建：`build.log`（历史产物，已清理）通过；有既有 Sass 弃用提示 |

最终验收集合共 1012 项浏览器检查、112 张截图；各报告错误与外部请求均为 0。首页和通用退出回归在最后一次仅 GPT 相关的底部调整前完成；最后版本另完成全套 GPT 专项和普通 GPT 范围回归，未无故重复无关检查。

第 1 轮定位尾部箭头失败中止，保留 [记录](round-1/review.json)。第 2 轮 [记录](round-2/review.json)保留 4 项折叠维护区的错误断言，及手机准备步骤缺少底部下一步的人工发现；均在第 3 轮处理。

人工抽查代表截图，覆盖桌面/手机、明暗主题的准备、删除草稿、GPT 规划、核对与结果、卸载失败和复杂结构阻断；没有逐张审阅全部 112 张截图。以下为代表图：

- 手机：明确下一步：`round-3/MBR-prepare-390-light.png`（历史产物，已清理）
- 手机：旧分区待删除，实际仍为 MBR：`round-3/MBR-explicit-deletions-390-light.png`（历史产物，已清理）
- 桌面暗色：容量规划：`round-3/GPT-pending-plan-1440-dark.png`（历史产物，已清理）
- 统一核对风险与执行顺序：`round-3/MBR-final-review-390-light.png`（历史产物，已清理）
- 失败保留实际结果：`round-3/failed-GPT-partial-result-390-dark.png`（历史产物，已清理）

## 未实现为生产能力

空盘/主分区检测结论、卸载、分区表写入、格式化、任务与读回均为模拟。首尾各 4 MiB 是原型预算，真实后端须按扇区、逻辑/物理块大小、GPT 主备元数据和内核能力重新计算，不直接照搬。

保留数据 MBR→GPT、扩展/逻辑分区写入、混合/损坏恢复、启动迁移与安全擦除已记录延期；不会因本轮设计隐藏而遗忘。RAID 按原业务处理，不通过本流程释放或改表。
