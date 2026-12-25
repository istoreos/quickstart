# 单分区页面视觉与 EXT4 日志修正

## 目标与任务树

以 11000 设计页的单分区流程为基线，在真实测试机的 `sda2` 页面保留真实容量、挂载和对齐信息，同时让分区地图、分区卡片和操作按钮呈现同一层级；新建 EXT4 草稿的日志选项必须清楚显示勾选状态，并能切换。应用前不写入磁盘。

| 节点 | 对照与修复 | 验收标准 |
| --- | --- | --- |
| V1 当前布局 | 设计页以三个分区为主要视觉对象；实机首尾各有 4 MiB 保留间隙 | 两处间隙缩为细标记并汇总说明；真实分区仍完整显示，不能操作的空间不出现菜单 |
| V2 操作按钮 | 设计页“安排删除”为白底红字描边；实机被全局 `.danger` 样式染为橙底 | 业务按钮采用局部破坏性操作类，不受全局背景覆盖；选中分区不重复堆叠“保留”“已选中”文字 |
| V3 EXT4 日志 | 实机勾选框的 DOM 状态能切换，但全局 `appearance:none!important` 隐藏了勾号 | 默认勾选清楚可见；取消后显示风险提示，再勾选后恢复默认状态 |
| V4 质量与发布 | 对比设计和实机，安装后复验 | 类型检查、构建、240 项 Web 测试通过；实机只读浏览器检查通过；后端、分区、挂载和任务记录不变 |

## 对照结果

| 问题 | 旧业务页面 | 最终业务页面 |
| --- | --- | --- |
| 两端 4 MiB 间隙 | 地图各占一个带文字的块，列表各占一张卡片 | 地图保留细标记，列表改为“2 处微小对齐空间（共 8 MiB）”说明；安装后 sda2 截图：`live-visual-journal-installed-final/ready-sda2.png`（历史产物，已清理） |
| “安排删除” | 全局 `.danger` 的 `!important` 背景使按钮变橙 | 恢复设计稿的白底红字描边；同上截图 |
| EXT4 日志 | 实际默认勾选，但无可见勾号；点击后仍像空框 | 勾选截图：`live-visual-journal-installed-final/journal-sda2-checked.png`（历史产物，已清理）、取消截图：`live-visual-journal-installed-final/journal-sda2-unchecked.png`（历史产物，已清理）显示不同状态；切换和恢复由浏览器断言验证 |

真实机器的分区大小及两端对齐空间与设计示例不同；这些数据仍按实机显示。容量未知的未分配范围不会被压缩隐藏。

## 实施与复验

旧版实机浏览器脚本在微小间隙断言处失败（`0 !== 2`）；独立点击复现确认日志选项 `checked=true`、`appearance=none`，勾选与取消时都看不到勾号。修正后，[最终候选报告](live-visual-journal-candidate-final/report.json)与[安装后报告](live-visual-journal-installed-final/report.json)均通过 9 项检查，`blocked=[]`、`errors=[]`、`storageApplyCount=0`。Web 单测 240 项、`vue-tsc` 和 Vite 构建通过。[最终 Web 安装报告](deploy-visual-journal-final/review.json)逐一核对 40 个文件，后端、块布局、挂载、配置和任务记录未变。
