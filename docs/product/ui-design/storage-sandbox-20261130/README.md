# 一键开启沙箱：未格式化卷的交互原型

状态：自检通过，5180 已更新；用户已确认本阶段产品交互设计完成，转入[生产开发交接](../../storage-development-handoff-20261130.md)。5180 原型的所有操作只改内存，不请求测试机。

## 目标、任务与验收

1. 保留“选择存储 → 开启 → 核对并重启”的简短流程。只列出未格式化卷，从卷详情进入则固定所选卷；不让用户手填挂载路径或理解 LVM 启动细节。
2. 首页为居中弹窗，磁盘管理为右侧栏，共用同一交互；返回核对前保留选择，取消不产生格式化/关联。未格式化卷保留普通文件主操作，增加“用于系统沙箱”。
3. 模拟初始化 EXT4、系统管理挂载和重启核对，完成后显示使用中；卷显示系统沙箱引用，普通卸载/格式化/删除不能绕过。普通已挂载文件卷仅保留 Docker 可选接入，不再推荐在其目录创建系统沙箱。
4. 沙箱页提供恢复点创建/恢复；退出、重置、回写收进更多维护并独立确认。恢复需模拟重启，回写后基础版本不同的点保留查看；退出保留数据和关联，删除仍保留的恢复点后才可解除关联。
5. 自检覆盖桌面/手机、明暗、首页弹窗、卷入口、选择不混入 EXT4/Incus 卷、取消、启用、恢复点、失败续作、能力原因、返回与滚动。未通过最多优化三轮。

## 本轮范围

用户明确本阶段仅需技术可行并完成交互原型，因此现有“一键开启”的使用方式是主体；真实后端、启动控制和冻结恢复的工程接缝保留在 [技术方案](../../storage-sandbox-lvm-design-20261130.md)，不作为正常模拟场景的一整页阻断说明。不改生产沙箱接口，不运行 SSH、格式化或重启。

## 人工入口

- [首页沙箱弹窗](http://192.168.98.2:5180/?sandbox-demo=1&presentation=1)：自动打开弹窗，预置一个未格式化的示例卷。
- [磁盘管理一键开启](http://192.168.98.2:5180/storage?tab=pools&review=pools&pool=apps&pool-scene=sandbox-ready&business=sandbox&presentation=1)：选择卷后开启。
- [从卷详情进入](http://192.168.98.2:5180/storage?tab=pools&review=pools&pool=apps&pool-scene=sandbox-ready&volume=sandbox-space&presentation=1)：点击“用于系统沙箱”，无需重新选卷。
- [已开启与恢复点](http://192.168.98.2:5180/storage?tab=pools&review=pools&pool=apps&pool-scene=sandbox-running&business=sandbox&presentation=1)。
- 将 `pool-scene` 改为 `sandbox-failed` 可模拟初始化已完成但启用未完成，继续开启不重复格式化。添加 `capability=no-sandbox` 查看组件缺失场景。

所有重启、系统变更和恢复点都是模拟。示例卷为 4 GiB，不能据此判断真实机器已有 4.6 GiB 沙箱可迁移进这个卷。刷新恢复场景；生产能力与实际数据迁移需要另行开发验收。

## 验收结果

沙箱主流程首轮 244 项通过。真实首页入口补查发现当前首页直接渲染旧表单，未走旧 action 工厂，因此第一次入口检查四组视口/主题都未通过；已通过设计 Vite 适配该入口，保留生产组件不变。一轮入口修正后，真实按钮与最终首页回归通过，没有超过三轮。

| 范围 | 结果 |
| --- | --- |
| [沙箱选择、启用、恢复点与维护](round-1/review.json) | 244 项 / 28 张截图通过 |
| [首页原“开启沙箱”按钮](native-entry/review.json) | 20 项 / 4 张截图通过 |
| [最终首页磁盘快捷弹窗](home-regression/review.json) | 164 项 / 20 张截图通过 |
| [滚动与嵌套返回](scroll-regression/review.json) | 158 项 / 8 张截图通过 |
| 合计 | 586 项检查 / 60 张截图通过 |

覆盖桌面 1440×900、手机 390×780、明暗主题。无页面异常或外部/CGI 请求；类型检查：`tsc.log`（历史产物，已清理）、设计构建：`build.log`（历史产物，已清理）、git diff --check 通过，保留既有 Sass / ::v-deep 弃用提示。[源码摘要与计数](verification.json)。

代表截图：首页弹窗：`native-entry/native-home-1440-light.png`（历史产物，已清理）、手机暗色首页：`round-1/home-select-390-dark.png`（历史产物，已清理）、确认开启：`round-1/confirm-enable-1440-light.png`（历史产物，已清理）、手机沙箱和恢复点：`round-1/recovery-points-390-light.png`（历史产物，已清理）。已人工抽查层级、弹窗尺寸和手机页脚。

首页已确认微调文件 StorageHomeSummaryPrototype.vue 内容 hash 不变。所有源代码变动位于设计目录及设计 Vite 配置，未改生产沙箱 API、未操作测试机；实现阶段未部署，代码提交及本地分支合并由最终交接统一完成。
