> 后续C3：已仅Web部署b8bf88d3到30.7并完成声明范围复验，见[C3部署及分账](../consumer-c3-20261206/README.md)。下文“尚未部署”为候选通过时点；真实正向及跨模块缺口仍保留。

# C2 LightHost 所属边界：通用页候选通过，所属设置仍有缺口

已按确认的A收敛QuickStart通用入口：展示管理目录、UUID、主机池归属和原记录，进入既有ownerURL；返回后读取库存与实际状态。通用页不再承担管理位置选择/主机池初始化表单；hostClient、原后端plans/apply、签名和任务协议保持，旧卷/引用/记录未删除或迁移。原pending v1保留并只查原任务。

| 要求 | 实现/证据 | 当前结论 |
| --- | --- | --- |
| 受限态真实显示 | 实际LIGHTHOST_RUNTIME_NOT_INSTALLED，可读提示与折叠诊断 | 原生受限态通过，不伪造runtime |
| 通用页→所属模块 | 原ownerURL=/apps/lighthost/，noopener新窗口，返回重新读取；无通用页写控件 | 所属边界通过；浏览器目的页拦截，不算实际设置/接收 |
| 原交接/配置变化 | 显示原目录、UUID/阶段；不另起交接、不覆盖或重新初始化 | 合成状态通过，不算真实恢复 |
| 原Incus池 | 原池名/VG UUID只读展示，不提供内部卷修改 | 合成状态通过，不算原生Incus接收 |
| 未知受理/刷新 | 原键持久查询、重开保留；状态读取失败保留事实并取消就绪表述 | 合成状态通过 |
| 所属设置选择位置 | 实际LightHost SetupPanel仅展示并验证已配置dataRoot，Submit拒绝与当前观察不同的路径 | **尚未实现原型中的合格目录选择、原交接恢复和资源/返回上下文接收；需在LightHost自身接入** |

## 验收与来源

首轮[r1/browser](r1/browser/review.json)四组合108项/24图通过，errors/blocked为空，所有存储POST禁止，0安装/Incus写入/重启。Web218项、类型及SSD生产构建通过。选看：手机实际受限态：`r1/browser/390-dark-native-unavailable.png`（历史产物，已清理）、已有池只读回放：`r1/browser/390-light-existing-incus-owner.png`（历史产物，已清理）；已人工查看。

[原生入口](native-owner.json)单独GET200，只证明HTML壳存在，不证明页面已接收存储。[所属源码](owner-source.json)核实干净6ce3d17abc838368bee29ea1181f6cbc45ec2f3c，未修改其它仓库。SetupPanel与onboarding/model.go的精确文件摘要已登记；所属storage页面是主机数据保护与托管数据卷，不能当作管理目录选择页。

[前后保全](preservation/after.json)通过：同两机boot、原30任务、配置/UUID/完整挂载、服务及40个Web保持；监控语义仅排除sampledAt。尚未部署；正式位置选择、无目录引导、所属原任务恢复、LightHost/Incus接收及原生运行时安装仍未支持/未验，不能宣称完整A或C2所属设置完成。C3可只安装已通过的QuickStart边界与Docker UI，不把它算作上述跨模块缺口完成。
