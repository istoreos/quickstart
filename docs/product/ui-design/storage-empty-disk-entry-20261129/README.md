# 整盘未分配：人工检查入口

状态：首轮自检通过，等待人工确认。仅更新 5180 内存原型；没有部署生产或对测试机执行存储操作。

[目标、任务树与验收标准](../../storage-empty-disk-entry-execution-20261129.md) · [完整验证清单](verification.json)

## 体验入口

- [已是 GPT 的整盘未分配](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdd-free)：直接打开整盘概览，底部“创建分区”。
- [无分区表空盘](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-empty)：底部“初始化并创建分区”。
- [空 MBR](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-empty-mbr)：保留当前 MBR 标示，规划 GPT 时不虚构删除原文件。
- [已有未格式化分区](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-raw)：返回硬盘概览，底部“管理分区”；不能误认为新盘。
- [已有文件的 MBR](http://192.168.98.2:5180/storage?review=pools&presentation=1&detail-case=gpt-mbr)：保持此前明确清空流程。

`presentation=1` 隐藏设计工具；去掉后可以切换其他状态样本。

## 人工走查

1. 在 A 版列表点击 SDD 整段未分配区域：整张硬盘卡片选中，显示“整盘已选中”，没有 free 分区的勾选框或伪分区名称。
2. 概览保留设备名、总容量、型号与序列尾号，只展示一段整盘未分配容量，不再重复显示可选资源列表。
3. 底部“创建分区”直接进入现有规划器；默认 1 个普通分区，可以增加数量、调整容量、用途和名称，不经过“选择要操作的空间”。
4. 无表/空 MBR 的“初始化并创建分区”只自动完成模拟检查和草稿，不实际写表；核对时仍是原分区表，确认应用后才改变。
5. 放弃草稿返回整盘概览，主按钮恢复焦点；关闭抽屉仍选中整盘。创建完成则显示真实新分区，保持未挂载，可继续主动挂载。
6. 点击 SDB 的 32 GiB 空闲范围，只选中该范围；挂载文件与 LightHost 邻区保留。SDA 系统区继续受保护。
7. 系统/受管/未知/损坏结构不进入新盘初始化；“没有挂载”不能触发空盘模式。

## 验收结果

| 检查 | 结果 |
| --- | --- |
| 新入口专项，1440/390 明暗主题 | [344 项 / 32 图通过](round-1/review.json) |
| 空盘分类、准入、取消与应用模型 | [21 组通过](round-1/model.json) |
| 原 GPT/部分空闲/归属回归 | [308 项 / 32 图通过](adjust-regression/review.json) |
| 原 MBR 安全流程回归 | [356 项 / 44 图通过](gpt-regression/review.json) |
| 原 GPT 执行模型 | [33 组通过](gpt-model/model.json) |
| 首页旧式快捷弹窗 | [164 项 / 20 图通过](home-regression/review.json) |
| 类型与预览构建 | 类型检查：`tsc.log`（历史产物，已清理）、构建：`build.log`（历史产物，已清理）通过，有既有 Sass 弃用提示 |

首轮通过，优化重试 0 次。最终验收集合 1172 项浏览器检查、128 张截图、54 组模型检查；无失败、页面错误或外部/CGI 请求。旧回归脚本按已认可的空盘新入口及“管理分区”文字更新，历史验收目录未覆盖。

抽查代表截图，覆盖桌面/手机、明暗主题；没有逐张人工检查全部截图。另测量了桌面与手机抽屉边界、滚动宽度和内边距，未发现横向溢出；额外截图不计入 128 张。

- 整盘概览与主按钮：手机亮色：`round-1/GPT-whole-overview-390-light.png`（历史产物，已清理）
- 整盘概览：手机暗色：`round-1/GPT-whole-overview-390-dark.png`（历史产物，已清理）
- 初始化入口：手机稳定截图：`round-1/empty-stable-390.png`（历史产物，已清理）
- 复用数量和容量规划器：`round-1/GPT-direct-planner-390-dark.png`（历史产物，已清理）
- 空 MBR 核对文案：`round-1/gpt-empty-mbr-review-1440-light.png`（历史产物，已清理）

## 边界

没有新增真实分区表/文件系统检测、写盘或格式化能力；所有检查结论和执行仍是模拟。真实后端必须保留身份、签名、所有占用、主备 GPT 元数据和最终读回校验。RAID 原业务协议不变；首页仍使用既有轻量弹窗。`StorageHomeSummaryPrototype.vue` 保持原 blob。
