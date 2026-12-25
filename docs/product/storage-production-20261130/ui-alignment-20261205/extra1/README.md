# 原生 LuCI 退出确认样式：用户授权追加1轮

本轮限定：修复原退出确认样式、构建、仅Web部署30.7及只读验收。沿用原A交互和业务API，不执行存储apply/格式化/重启。此前三轮及未部署失败补丁原样保留；不得把本轮或夹具检查计作完整A/真实业务写入通过。

## 诊断闭环

快速命令：`QS_UI_OUT=<新目录> QS_UI_ASSETS=<候选资产目录> node scripts/ops/storage-ui-native-style-readonly.cjs`，真实LuCI/原生主题和完整生产CSS，只有退出确认的DOM夹具，不调用editor预检或存储写接口。原完整68项脚本在此前predeploy-r3同症状失败。本轮首个极简夹具漏了Vue SFC作用域，panel透明且组件规则未命中，该结果只记夹具失配；修正为从实际CSS发现唯一scope并保留后，style-red-scoped不足1秒精确复现：面板白色，危险按钮rgb(255,125,96)。不把未带scope的结果当产品定位结论。

按概率依次核实：原生important覆盖、SFC样式未命中、交互/主题变量覆盖。CSSOM捕获Argon `/luci-static/argon/css/cascade.css` 的 `.danger {background-color:rgb(255,125,96) !important}`，同时组件的背景/边框/文字规则全部已命中，排除scope缺失。只移除通用danger类后，四组合默认/hover/focus的背景全部恢复，12项诊断通过；但文字回到普通色，故不能把单纯移除类当完整修复。

## 实现与回归接缝

应用历史候选的局部布局修正（文字左对齐、两项操作右对齐、inert主体弱化、关闭按钮无边框），将唯一“放弃修改并返回”控制改为组件专属de-discard-draft，保持原emit/确认/返回逻辑。CSS仍使用原c-panel/c-line/c-danger主题变量；不改Argon和全局danger，也不增加全局important。其它危险操作未受本轮调整。

DOM夹具从生产SFC取出该按钮标记并保留真实编译scope，覆盖12个默认/hover/focus状态，明确仅诊断/样式回归。真实流程继续由原storage-ui-alignment-readonly.cjs的68项覆盖；稳定data-exit-discard只用于定位，断言验证实际颜色与布局，不通过类名冒充视觉通过。style-green四组合12项/4图通过，面板及危险文字分别为白/#b52c3a、暗/#f19eaa，无Argon danger规则命中。

类型和生产构建已通过，npm执行使用SSD wrapper，输出在SSD `ui-alignment-20261205-extra1/web`，未在VM编译。后端、生成模型与业务逻辑未改，本轮不重复Go/RAID测试或此前209项Web的无关运行。候选创建卷52项/8图通过；磁盘68项/20图通过。只有这两项完整候选门禁与12项样式回归均通过，原Web-only安装器才准入。

源提交ca9e8b92，只有退出确认的样式类、局部布局及对应诊断/验收脚本变化。候选门禁120项/28图通过，另12项CSS夹具/4图单独记账，不重复计数。实际安装后门禁已完成，见下表；候选与安装后结果分别保留。

## 实际安装与收尾

本次只执行1次Web安装，源ca9e8b92，资产版本`0.18.1-test20261204a-ui-a49dbe1fc5a8`。原安装器保留`/root/quickstart-backups/ui-alignment-20261205-ca9e8b92`旧Web/模板；不重启服务。40个文件安装后与浏览器验收结束后均逐一SHA读回一致，MANIFEST分别保留后端来源和当前Web来源。

| 账目 | 结果 | 证据 |
| --- | --- | --- |
| 类型/生产构建 | 通过，SSD输出 | typecheck.log / build.log |
| 最小CSS红验/单变量诊断 | 原生important精确复现；去掉通用类恢复底色 | [红验](style-red-scoped/review.json)、[单变量](class-removal-diagnostic/review.json) |
| 候选真实库存流程 | 磁盘68项/20图、创建卷52项/8图通过 | [磁盘](candidate-disk/review.json)、[卷](candidate-pool/review.json) |
| Web部署 | 4项及40文件逐一读回通过 | [安装](deploy/review.json) |
| 实际安装真实库存流程 | 磁盘68项/20图、创建卷52项/8图通过，errors/blocked空 | [磁盘](installed-disk/review.json)、[卷](installed-pool/review.json) |
| CSS夹具 | 候选/安装后各12项/4图通过，单独记账 | [候选](style-green/review.json)、[安装](installed-style/review.json) |
| 数据保护 | 同boot、同服务PID；原backend/guard/gateway/service/hook/配置/登记/任务、三处UUID及完整挂载表精确保持 | [最终收尾](final-state.json)、[原始证据](native-before.json) |

实际安装120项/28图是本轮真实库存范围，未与夹具或重复候选累计。0存储apply/格式化/重启/服务重启，浏览器串行，VM没有编译或压力测试；结束时资源记录见final-state。原型127.0.0.1:5181 /health仍为本工作树、PID4105，设计A本身未改。

人工选图核对：

| 场景 | 整改前实际安装 | 本轮实际安装 |
| --- | --- | --- |
| 手机暗色退出 | 旧橙底/右对齐：`../installed-disk-r2/390-dark-exit.png`（历史产物，已清理） | 面板底/危险文字/弱化/两项右对齐：`installed-disk/390-dark-exit.png`（历史产物，已清理） |
| 手机亮色退出 | 旧安装：`../installed-disk-r2/390-light-exit.png`（历史产物，已清理） | 本轮：`installed-disk/390-light-exit.png`（历史产物，已清理） |
| 桌面亮色退出 | 旧安装：`../installed-disk-r2/1440-light-exit.png`（历史产物，已清理） | 本轮：`installed-disk/1440-light-exit.png`（历史产物，已清理） |

症状不再复现，快速夹具及原完整真实流程均通过，生产源没有临时调试/故障开关。预防同类问题：原生LuCI壳下验证样式优先级与交互状态；组件使用局部语义类。既有正确回归接缝可直接复用，无需新增平行业务或架构层。

本轮追加门禁完成。完整A其它工作区/首页/使用方/沙箱异常与真实写入、SDK资格仍按主账范围分别验证，不由这项样式修复授予通过。
