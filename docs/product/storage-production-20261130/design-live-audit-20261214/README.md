# 磁盘管理设计与测试机对照及修复（2026-12-14）

## 目标和验收范围

按 [任务树](IMPLEMENTATION.md) 将选整盘、选分区、调整前准备、规划、返回和退出的用户可见路径对齐 `http://192.168.9.19:11000/storage`。实机为 `192.168.30.7`。设计示例与实机容量、型号、挂载和归属不同，按相同业务事实比较；演示稿中的“设计验证工具”不属于产品页面。

最终证据：[单分区锁定与草稿任务树](SCOPED-PARTITION-PLAN.md)、[单分区视觉与日志对照](VISUAL-JOURNAL-20261214.md)、[桌面全状态](installed-desktop/report.json)、[手机暗色全状态](installed-mobile-dark/report.json)、[空盘隔离夹具](installed-blank-fixture/report.json)、[首次成对安装](deploy/review.json)、[前端安装](deploy-r3-final/review.json)、[系统盘空闲范围修正安装](deploy-system-free/review.json)、[小空间入口修正安装](deploy-tiny-range/review.json)、[顶部布局状态 Web 安装](deploy-map-state/review.json)、[当前布局对齐 Web 安装](deploy-current-map-final/review.json)、[视觉与日志修正 Web 安装](deploy-visual-journal-final/review.json)、[实机写入验收](native-write/README.md)、[设计服务最新核对](design-current-map-alignment/report.json)。只读对照脚本为 [真实场景对照](../../../../scripts/ops/storage-current-audit.cjs)和[空盘夹具](../../../../scripts/ops/storage-design-blank-fixture.cjs)；实写脚本仅放行预期的单次签名应用请求。最终通过的浏览器报告 `blocked` 和 `errors` 均为空。

## 场景对照

| 场景 | 设计基线 | 原实机差异 | 最终修复和证据 |
| --- | --- | --- | --- |
| 选择整盘 | 展示身份、容量、分区地图及整盘任务 | 主结构已接近；真实数据不同 | 保留实机数据，桌面整盘：`installed-desktop/live-01-disk.png`（历史产物，已清理）与设计整盘：`installed-desktop/design-01-disk.png`（历史产物，已清理）按业务结构对齐；随后真实 sda 通过整盘入口释放原分区并重排为两个分区，[应用报告](native-write/replan-apply.json)。 |
| 已有分区的整盘准备 | “先逐个卸载文件系统”、数量摘要、逐项卡片；完成后返回进度 | 普通 EXT4 被错误标作模块所有者，且准备内容与设计布局不同 | 后端准备项与前端清单对应；`sda1/sda3` 待卸载，`sda2` 已就绪。设计：`installed-desktop/design-02-whole-adjust.png`（历史产物，已清理）、实机：`installed-desktop/live-02-whole-adjust.png`（历史产物，已清理）。 |
| 整盘进入某分区卸载 | 点击“去卸载”进入同一编辑页的分区范围，返回整盘规划 | 原来进入独立卸载子页 | 复用签名卸载组件在分区检查段呈现；进入：`installed-desktop/live-02a-whole-to-part.png`（历史产物，已清理）、返回：`installed-desktop/live-02b-return-whole.png`（历史产物，已清理）。 |
| 已挂载普通分区 | 同页勾选中断确认，再按“卸载并检查”；保留同盘其他分区 | 原先误要求从所属模块释放，无法调整 | 新接口返回 `needs-unmount` 和签名预检；确认后按钮可用。设计：`installed-desktop/design-04-part-adjust.png`（历史产物，已清理）、实机：`installed-desktop/live-04-part-adjust.png`（历史产物，已清理）、勾选：`installed-desktop/live-04a-unmount-confirm.png`（历史产物，已清理）。随后通过真实界面卸载并按原目录重新挂载 sda1，两个原任务均成功，[任务回读](native-write/mount-unmount-task-reconciliation.json)。 |
| 未挂载普通分区 | 检查所选范围后进入安排分区 | 原先同样误要求所属模块释放 | 后端返回 `ready`；实机 `sda2` 显示“检查并开始调整”。证据：`installed-desktop/live-06-other-adjust.png`（历史产物，已清理）。 |
| 从分区调整返回 | “返回硬盘列表”，关闭编辑页 | 原来写“返回分区信息”并重开详情 | 统一关闭到列表，去掉无用的详情来源恢复状态；返回状态：`installed-desktop/live-04c-return.png`（历史产物，已清理）。 |
| 真正空盘 | “初始化并创建分区”，自动检查后生成可调整草稿；退出需确认 | GPT 空盘曾只写“创建分区”，规划控件也不同 | 调整文案、自动检查、数量步进器、预览卡片和“核对方案”；设计规划：`installed-desktop/design-08a-empty-ready.png`（历史产物，已清理）、夹具规划：`installed-blank-fixture/1440-light-blank-plan.png`（历史产物，已清理）、退出确认：`installed-blank-fixture/1440-light-blank-exit.png`（历史产物，已清理）。获准将测试数据盘 sda 准备为空白 GPT 后，真实界面成功新建 sda1 并格式化 EXT4，[实机报告](native-write/blank-apply.json)。 |
| 受管及系统分区、系统盘空闲空间 | 受管结构转向归属模块；sda1–sda3 等系统分区不可调整，系统盘上独立的未分配范围可以单独建分区及格式化；整盘重排不可用 | 实机 LVM 指向系统池；演示稿系统分区曾露出次级调整入口，首次发布又误把 `sda-free` 一并锁定 | 设计页按资源范围区分保护，`sda-free` 能自动生成新建分区草稿并进入核对，sda1–sda3 仍锁定；产品整盘卡片同样放行可用空闲范围，仍禁止整盘重排。[设计浏览器核对](design-published-free-scope/report.json)、[产品 Web 安装](deploy-system-free/review.json)。 |
| 空间过小的未分配范围 | 对齐后不足 16 MiB 时保留原状，只展示状态和原因，不提供分区、格式化、用途或维护菜单 | 小范围详情仍显示创建分区和其他存储用途入口，容易误导用户进入危险流程 | 设计页 0.004 GiB 隔离场景与足量空间并列核对：小范围无操作入口，足量空间仍可创建 EXT4 草稿；产品页使用同一规划器容量门槛隐藏入口。[最新设计核对](design-published-tiny-scope/report.json)、[产品 Web 安装](deploy-tiny-range/review.json)。 |
| 单独选择第三个分区 | sdd1、sdd2 在本次方案中锁定并保留；删除 sdd3 后，只在原范围新建并编辑草稿；撤销和核对保持同一边界 | 设计和产品原先主要显示“保留”，产品还在单分区模式给出与设计不同的数量快捷按钮；顶部图形布局缺少锁定与选中反馈，准备通过后还曾把草稿画进“当前布局” | 顶部布局图给前两个分区显示锁标记并禁用点击，第三个分区显示选中标记；“当前布局”固定显示真实原状，待应用变化只在下方预览；分区行和核对页保持同一状态，新草稿可编辑。设计用 sdd1–3，真实机器以 sda1–3 对应验证。[任务树与补充验收](SCOPED-PARTITION-PLAN.md)。 |
| 旧版整盘 EXT4 | 不应当成空盘 | 实机 `sdd` 是旧版整盘 EXT4，不能作空盘正向证据 | 继续走兼容旧布局与明确释放路径。证据：`installed-desktop/live-07-legacy-whole.png`（历史产物，已清理）。 |

## 接口和代码边界

`editor/inspect/` 现在对已核验范围返回 `preparation[]`，逐资源标记 `ready` 或 `needs-unmount`；`unmount` 仍是已签名的预检计划。真实机器返回的整盘准备项为两项 `needs-unmount`、一项 `ready`，所选 `sda2` 为 `ready`。系统保护、受管结构及无法核验占用仍由原有后端拒绝；前端只显示保守提示，不把准备项当写入授权。正式应用继续使用签名计划、身份/挂载复验和任务回读。

Web 改动集中在 `StorageDiskEditor` 的范围与步骤、`StorageMountFlow` 的内嵌卸载、`StoragePartitionPlanner` 的空盘呈现和 `StorageDiskOverview` 的主入口；没有复制第二套卸载提交逻辑。设计侧保护修正在 `CommittedStorageWorkbench`。前端对尚未升级后端的旧状态保留只读展示兼容，新接口的字段在解码时校验对象、枚举和卸载一致性。

## 验证结论与边界

Web 240 项单测、`vue-tsc`、Vite 构建、Go `ext4` 与 `server` 测试、生成模型检查通过。已安装桌面和手机暗色各覆盖整盘、分区、未挂载、受管、保护、旧版整盘等状态；空盘夹具覆盖桌面/手机规划、退出确认和无横向溢出。最新单分区设计场景通过 5 项流程检查，既有保护场景通过 11 项回归检查；真实候选和安装后页面各通过 4 项只读检查。最新 Web 安装通过 4 项检查且未触发存储应用请求。安装后后端、40 个 Web 文件逐一匹配候选哈希；块布局、挂载、配置、任务记录与安装前相同。

上述三个修复轮次完成后，按用户补充授权在专用虚拟机数据盘上追加实写验收：sda1 的卸载及保留文件重新挂载、sda2 的定向格式化、空白 sda 的新建 GPT 分区及 EXT4 格式化、整盘释放后重排两个分区均成功。最终 sda 为两个已挂载的约 8 GiB EXT4 分区，系统根盘 sdb 未动。[写入过程与限制](native-write/README.md)。设计服务后来又按用户纠正重新发布：系统分区仍受保护，系统盘未分配空间可单独规划。30.7 的产品 Web 资源也同步安装；该机系统盘没有足够大的真实空闲范围，因此没有在系统盘执行物理写入。物理故障注入与失败恢复未验收。
