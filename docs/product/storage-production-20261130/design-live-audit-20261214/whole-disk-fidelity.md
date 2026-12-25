# 整盘布局交互对齐（2026-12-14）

## 目标与任务树

目标：测试机的“重新规划整块硬盘”在进入、保留、释放、新建和核对各状态，与 11000 设计页的布局、反馈和安全约束一致。真实磁盘容量、分区数、已用空间和旧签名必须使用实际检测结果。

1. 对照：桌面与手机宽度分别截图硬盘列表、硬盘操作入口、准备、规划、选中、释放、新建和核对。
2. 修复：规划定位、无可用范围时的控件、预览及现有分区卡片、新建草稿选中、核对步骤。
3. 检查：类型检查、构建、存储单元测试、只读浏览器回归；部署后复查相同流程。

## 对照表

| 场景 | 设计要求 | 原实现差异 | 修复及验收 |
| --- | --- | --- | --- |
| 进入整盘规划 | 定位到“安排分区”，说明原分区默认保留 | 留在准备区；标题、说明和状态文字不一致 | 定位规划区，标题与状态按设计显示；设计：`./whole-fidelity-evidence/desktop-design-plan.png`（历史产物，已清理） / 实现：`./whole-fidelity-evidence/desktop-live-plan.png`（历史产物，已清理） |
| 尚未释放空间 | 给出“释放空间”指引；不显示新建控件 | 显示 0 MiB 和新建数量控件 | 无连续范围时隐藏模式与数量，保留预览和现有分区入口 |
| 预览与现有分区 | 灰底预览卡；绿色保留分区；分区为边框卡片，含状态标签 | 预览裸露，保留分区为灰色；分区列表是平铺行，状态标签脱离卡片 | 卡片、色彩、选中边框及标签对齐；零碎对齐空间以窄虚线显示 |
| 释放分区 | 预览显示“未分配”，原分区显示斜纹“将释放”，可撤销 | 预览写“应用后释放”并保持选中；释放按钮折行 | 释放后预览不保持误导性的选中态，释放按钮保持单行；设计：`./whole-fidelity-evidence/desktop-design-released.png`（历史产物，已清理） / 实现：`./whole-fidelity-evidence/desktop-live-released.png`（历史产物，已清理） |
| 新建草稿 | 新分区在预览中选中，可调容量；保留和释放状态持续可见 | 创建后预览未选中 | 草稿选中态与列表同步；设计：`./whole-fidelity-evidence/desktop-design-draft.png`（历史产物，已清理） / 实现：`./whole-fidelity-evidence/desktop-live-draft.png`（历史产物，已清理） |
| 最终核对 | 纵向三步卡片说明复查、删除、新建格式化挂载 | 三步压成一行，信息难读 | 纵向步骤卡片列出实际删除对象和新建操作；设计：`./whole-fidelity-evidence/desktop-design-review.png`（历史产物，已清理） / 实现：`./whole-fidelity-evidence/desktop-live-review.png`（历史产物，已清理） |
| 手机宽度 | 规划、释放入口和核对步骤可读、可操作 | 整盘状态标签换行，布局偏离设计 | 390px 截图复查；规划设计：`./whole-fidelity-evidence/mobile-design-plan.png`（历史产物，已清理） / 规划实现：`./whole-fidelity-evidence/mobile-live-plan.png`（历史产物，已清理），核对设计：`./whole-fidelity-evidence/mobile-design-review.png`（历史产物，已清理） / 核对实现：`./whole-fidelity-evidence/mobile-live-review.png`（历史产物，已清理） |
| 硬盘列表和入口 | 分区图使用真实信息；由硬盘操作进入整盘规划 | 需与真实机器数据区别看待 | 截图确认入口存在，16 GiB、4 分区为真实数据；列表：`./whole-fidelity-evidence/desktop-live-overview.png`（历史产物，已清理） / 入口：`./whole-fidelity-evidence/desktop-live-detail.png`（历史产物，已清理） |

## 检查结论

- 浏览器脚本 `scripts/ops/storage-whole-fidelity-live.cjs` 在 1440px 和 390px 下完成上述交互路径，校验无空间时控件隐藏、卡片样式、释放与新建选中状态、核对三步；没有浏览器异常和写入请求，磁盘应用次数为 0。
- `storageWholeDiskPlanning`、`storageEditor`、`storageEXT4` 共 39 项单元测试通过；Vue 类型检查及 Vite 构建通过。
- 发布记录见 [deploy-whole-fidelity/review.json](./deploy-whole-fidelity/review.json)：Web-only 安装通过，40 个资源文件读回一致；后端、保护脚本、磁盘布局、挂载和配置保持不变。部署后的桌面与手机浏览器回归再次通过。
- 本轮使用现有预检、方案和应用接口；差异由前端状态展示造成，接口定义无需修改。
