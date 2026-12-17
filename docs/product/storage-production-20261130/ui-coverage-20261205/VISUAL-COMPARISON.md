# 原型与生产候选视觉对照

> 2026-12-06：H03交接/返回追加32项通过，12张原留图中的8张目标即时帧早于外部SPA就绪，不能作文件列表或美观证明；下方只新增QuickStart返回图。V04受限态审计36项/8图通过，桌面按钮不足44px等A差异仍未完成。


> 当前：下方候选已配套安装到30.7（backend276058fc、Web cadad997）。安装后首页/磁盘/卷/菜单236项60图通过；旧EXT4/正常回写/解除关联44项12图为明确合成状态的实装界面验证。H03目录交接未完整通过，三轮后待追加；所有截图仍待用户最终逐项视觉确认。


以 COMPARISON.md 的逐项结论为准。设计图全部来自本工作树冻结的 127.0.0.1:5181 预览，独立 memory demo；生产图使用真实 LuCI 壳。快捷表单为明确合成库存/计划的回放，沙箱为仍在线专用R3真实状态。数据量、可恢复性与容量不同，不能把原型样本写入产品。

| 功能 | 设计 | 生产候选 | 结论 |
| --- | --- | --- | --- |
| H06 快捷默认全部 · 1440-light | 原型：`design-details/1440-light-quick-all.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-light-create-all.png`（历史产物，已清理） | 固定目标/容量/目录/开机策略对应；容量值来自各自样本 |
| H09 快捷核对 · 1440-light | 原型：`design-details/1440-light-quick-review.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-light-create-review.png`（历史产物，已清理） | 确认字段对应；步骤列表已改为原型横排/自动换行；未知受理完整门禁已在extra2通过 |
| H09 快捷结果 · 1440-light | 原型：`design-details/1440-light-quick-result.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-light-create-result.png`（历史产物，已清理） | 原弹窗结果/查看分区/打开文件/完成对应；生产回放不代表VM写入 |
| S01 使用中沙箱 · 1440-light | 原型：`design-details/1440-light-sandbox-running.png`（历史产物，已清理） | 候选：`p3/native-r3/1440-light-home-running-sandbox.png`（历史产物，已清理） | 同居中弹窗/所属/EXT4/系统挂载；真实旧点已不可恢复，按实际显示禁用 |
| S03 创建点 · 1440-light | 原型：`design-details/1440-light-sandbox-point.png`（历史产物，已清理） | 候选：`p3/native-r3/1440-light-root-create-point.png`（历史产物，已清理） | 名称/根范围/独立数据排除/返回对应，真实apply未提交 |
| H06 快捷默认全部 · 1440-dark | 原型：`design-details/1440-dark-quick-all.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-dark-create-all.png`（历史产物，已清理） | 固定目标/容量/目录/开机策略对应；容量值来自各自样本 |
| H09 快捷核对 · 1440-dark | 原型：`design-details/1440-dark-quick-review.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-dark-create-review.png`（历史产物，已清理） | 确认字段对应；步骤列表已改为原型横排/自动换行；未知受理完整门禁已在extra2通过 |
| H09 快捷结果 · 1440-dark | 原型：`design-details/1440-dark-quick-result.png`（历史产物，已清理） | 候选：`extra1/quick-flow/1440-dark-create-result.png`（历史产物，已清理） | 原弹窗结果/查看分区/打开文件/完成对应；生产回放不代表VM写入 |
| S01 使用中沙箱 · 1440-dark | 原型：`design-details/1440-dark-sandbox-running.png`（历史产物，已清理） | 候选：`p3/native-r3/1440-dark-home-running-sandbox.png`（历史产物，已清理） | 同居中弹窗/所属/EXT4/系统挂载；真实旧点已不可恢复，按实际显示禁用 |
| S03 创建点 · 1440-dark | 原型：`design-details/1440-dark-sandbox-point.png`（历史产物，已清理） | 候选：`p3/native-r3/1440-dark-root-create-point.png`（历史产物，已清理） | 名称/根范围/独立数据排除/返回对应，真实apply未提交 |
| H06 快捷默认全部 · 390-light | 原型：`design-details/390-light-quick-all.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-light-create-all.png`（历史产物，已清理） | 固定目标/容量/目录/开机策略对应；容量值来自各自样本 |
| H09 快捷核对 · 390-light | 原型：`design-details/390-light-quick-review.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-light-create-review.png`（历史产物，已清理） | 确认字段对应；步骤列表已改为原型横排/自动换行；未知受理完整门禁已在extra2通过 |
| H09 快捷结果 · 390-light | 原型：`design-details/390-light-quick-result.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-light-create-result.png`（历史产物，已清理） | 原弹窗结果/查看分区/打开文件/完成对应；生产回放不代表VM写入 |
| S01 使用中沙箱 · 390-light | 原型：`design-details/390-light-sandbox-running.png`（历史产物，已清理） | 候选：`p3/native-r3/390-light-home-running-sandbox.png`（历史产物，已清理） | 同居中弹窗/所属/EXT4/系统挂载；真实旧点已不可恢复，按实际显示禁用 |
| S03 创建点 · 390-light | 原型：`design-details/390-light-sandbox-point.png`（历史产物，已清理） | 候选：`p3/native-r3/390-light-root-create-point.png`（历史产物，已清理） | 名称/根范围/独立数据排除/返回对应，真实apply未提交 |
| H06 快捷默认全部 · 390-dark | 原型：`design-details/390-dark-quick-all.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-dark-create-all.png`（历史产物，已清理） | 固定目标/容量/目录/开机策略对应；容量值来自各自样本 |
| H09 快捷核对 · 390-dark | 原型：`design-details/390-dark-quick-review.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-dark-create-review.png`（历史产物，已清理） | 确认字段对应；步骤列表已改为原型横排/自动换行；未知受理完整门禁已在extra2通过 |
| H09 快捷结果 · 390-dark | 原型：`design-details/390-dark-quick-result.png`（历史产物，已清理） | 候选：`extra1/quick-flow/390-dark-create-result.png`（历史产物，已清理） | 原弹窗结果/查看分区/打开文件/完成对应；生产回放不代表VM写入 |
| S01 使用中沙箱 · 390-dark | 原型：`design-details/390-dark-sandbox-running.png`（历史产物，已清理） | 候选：`p3/native-r3/390-dark-home-running-sandbox.png`（历史产物，已清理） | 同居中弹窗/所属/EXT4/系统挂载；真实旧点已不可恢复，按实际显示禁用 |
| S03 创建点 · 390-dark | 原型：`design-details/390-dark-sandbox-point.png`（历史产物，已清理） | 候选：`p3/native-r3/390-dark-root-create-point.png`（历史产物，已清理） | 名称/根范围/独立数据排除/返回对应，真实apply未提交 |

首页“…”基础对照见 baseline/ 的原型与当时实装截图；当前候选首页信息见 p2-web/native-home/。现存分区格式化固定目标见 extra1/quick-flow/*-format-fixed-part.png。实际通用卷/维护/退出/重置确认见 p3/native-r3/。所列自动检查不代替用户最终视觉确认；未知受理门禁已通过，仍未部署候选。


新增状态对照：

| 功能 | 候选页面证据 | 边界 |
| --- | --- | --- |
| H04 健康EXT4挂载核对 | 手机暗色：`extra2/existing-ext4-visual/390-dark-existing-ext4-mount.png`（历史产物，已清理）、桌面亮色：`extra2/existing-ext4-visual/1440-light-existing-ext4-mount.png`（历史产物，已清理） | 回放；原UUID/目录/开机策略、返回焦点，标题与44px按钮视觉已修正 |
| S02 raw卷开启确认 | 手机暗色：`p3-state-replay/r1/390-dark-raw-enable-confirm.png`（历史产物，已清理） | 合成状态，未向VM发送开启请求 |
| S03 可恢复点确认 | 手机亮色：`p3-state-replay/r1/390-light-available-point-restore-confirm.png`（历史产物，已清理） | 合成状态，未恢复或重启 |
| S05 单独清理确认 | 手机暗色：`p3-state-replay/r1/390-dark-restore-cleanup-confirm.png`（历史产物，已清理） | 合成状态，不再次恢复/重启 |
| S04 原卷重新开启 | 手机亮色：`p3-state-replay/r1/390-light-reenter-confirm.png`（历史产物，已清理） | 合成状态，保留EXT4/文件/UUID/点 |

## 本轮实装可直接查看

| 项目 | 实装截图 | 证据边界 |
| --- | --- | --- |
| 首页真实系统盘 · 手机暗色 | 实装：`installed-r1/home/390-dark-home-root-info.png`（历史产物，已清理） | native库存，系统保护、真实目录与用量 |
| 真实EXT4详情 · 手机亮色 | 实装：`installed-r1/disk/390-light-files.png`（历史产物，已清理） | native库存，维护折叠/目录复制 |
| 创建通用卷 · 手机暗色 | 实装：`installed-r1/pool/390-dark-create.png`（历史产物，已清理） | native池表单，不创建卷 |
| GPT退出 · 桌面暗色 | 实装：`installed-r1/disk/1440-dark-exit.png`（历史产物，已清理） | 实际内存草稿，未apply |
| 普通EXT4旧沙箱 · 桌面亮色 | 修复前：`installed-r1/maintenance-replay-r1/failure.png`（历史产物，已清理）、修复后实装：`installed-r1/maintenance-installed/1440-light-ordinary-ext4-legacy.png`（历史产物，已清理） | 合成ordinary-ext4状态；旧业务不改，标题/壳/44px适配 |
| 普通EXT4旧沙箱 · 手机暗色 | 实装：`installed-r1/maintenance-installed/390-dark-ordinary-ext4-legacy.png`（历史产物，已清理） | 合成状态；按钮两列，无LVM恢复点 |
| 正常回写确认 · 手机暗色 | 实装：`installed-r1/maintenance-installed/390-dark-normal-commit-review.png`（历史产物，已清理） | 合成状态与无效计划，0真实回写/重启 |
| 解除关联确认 · 手机亮色 | 实装：`installed-r1/maintenance-installed/390-light-release-confirm.png`（历史产物，已清理） | 合成停止态，无点；0真实解除 |

目录交接的文件入口首三轮原证据在installed-r1/file-entry-r1/r2/r3；未完整通过，不列入视觉已通过项。详见[分账与限制](installed-r1/README.md)。

## H03交接及V04真实受限态（2026-12-06）

| 场景 | 截图 | 验收边界 |
| --- | --- | --- |
| 文件入口往返 · 手机暗色 | 返回首页：`file-entry-extra2-20261206/browser/390-dark-files-handoff-return.png`（历史产物，已清理） | 32项实际交接/路径/返回通过；外部SPA列表或文件内容未验 |
| Docker受限 · 手机暗色 | 实际页面：`consumer-audit-20261206/browser-r2/390-dark-docker-unavailable.png`（历史产物，已清理） | 配置不可信，原预检禁用；可进入无效空表单是待修A差异 |
| LightHost受限 · 桌面亮色 | 实际页面：`consumer-audit-20261206/browser-r2/1440-light-host-unavailable.png`（历史产物，已清理） | 运行时未装，接收禁用；桌面38.39px按钮及所属设置语境仍待 |

这些受限态图不能作为正常Docker迁移或Incus接收通过。有限任务树见[使用方审计](consumer-audit-20261206/README.md)。
