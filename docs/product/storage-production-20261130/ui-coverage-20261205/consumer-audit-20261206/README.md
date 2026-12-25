> 续进度：C1候选145项/28图通过；C2通用所属边界108项/24图通过，但真实LightHost设置选择/恢复缺口仍待所属模块，不能计完整C2。见[Docker](../consumer-c1-20261206/README.md)、[LightHost](../consumer-c2-20261206/README.md)。C3仅安装通过的QuickStart范围。下文C1/C2未开始为原审计时点。

# V04 使用方对照：先核实原生边界，再按A逐项接入

文件入口追加通过后，自动进入下一有限事项。此次仅代码/设计源对照与实际安装的受限态审计，没有产品修改或部署，也没有制造正常运行时。

## 当前实际结果

原生30.7：Docker canPlan=false/ready=false、runtime=null，原因APP_PATH_UNTRUSTED（配置目录0775）；LightHost canPlan=false/ready=false，原因LIGHTHOST_RUNTIME_NOT_INSTALLED。未改权限、安装运行时或接管Incus。

首轮browser错误等待折叠菜单里的storage-updated“可见”，实际元素已附着且读到更新时间，但菜单关闭使其不可见。保留失败结果，改用已有套件相同的更新时间/刷新状态就绪条件。第二轮browser-r2四组合36项/8图通过：原生拒绝原因、预检禁用、无最终写按钮、LightHost所属入口以及关闭/释放滚动锁。0storage POST转发。

**仅受限能力审计通过，不是完整A或迁移/接收通过。** 观察值另列：桌面按钮38.39px，手机44px，均无页面横向溢出。原生原因仍以技术代码直接展示；Docker预检禁用，但进入表单按钮仍可点，出现无法继续的空字段。已查看手机暗色截图。正常迁移确认、未知/部分结果及Incus正向仍未覆盖。

前后保全通过，两机同boot/服务及40个Web、原任务/配置/UUID/完整挂载保持；监控语义仅排除sampledAt，其他字段摘要必须匹配。

## 需求 → 已确认设计 → 原生产接缝 → 当前差异/缺口 → 验收

| 范围 | 已确认A流程 | 原入口 / API | 本轮结论 | 明确验收 |
| --- | --- | --- | --- | --- |
| Docker受限态 | 先显示当前事实及不可继续的原因，不打开不能执行的新迁移 | StorageDockerHandoff、docker/ | 真实拒绝正确；接入按钮仍能进入空表单，技术代码直出 | canPlan=false时不能进入新迁移；已知原因用可理解文字，原始诊断可折叠；不提供忽略或自动改权限 |
| Docker目标/目录 | 从合格EXT4选目标，保留外部bind、原位置及独立备份边界 | dockerTarget、docker/plans/ | 候选过滤已有实现；完整正向UI未验；未挂载时当前前端按UUID猜默认挂载目录，需按既有后端规则核对 | 系统/Incus/未知/重复UUID不可选；自动目录复用既有后端命名接缝，手动值保留；不新建另一挂载流程 |
| Docker核对/返回 | 选择→统一核对→最终确认，核对原/新位置、UUID、空间、停机 | dockerClient、docker/plans/、docker/apply/ | 原签名/停机复制校验保留；当前表单与preview并列，返回编辑及最终确认正向待对照 | 核对目标绑定，返回保留草稿并复原焦点；改目标/状态后旧确认失效；typed/ack前不提交 |
| Docker未知/中断 | 原回执/原任务查询，不盲重发；失败停后续、原目录保留 | 原pendingStore、StoragePendingSubmission、docker resume | 领域实现存在，本轮未验这些UI状态 | 独立合成回放，所有apply拦截；异键/第二次apply必须失败，不与native执行混算 |
| LightHost所属设置 | 通用页展示/交接；位置设置在LightHost所属语境，已有EXT4优先；无运行时不继续 | StorageHostHandoff、lighthost/、ownerURL/returnTo | 正确显示运行时缺失；当前语境仍是通用“存储交接”表单，需要对齐既有所属入口 | 不增加管理卷用途；不迁移/释放原管理卷或引用；若真实LightHost缺设置接缝，记跨模块缺口，禁止在通用页复制所属业务 |
| Incus归属 | 主机池由Incus独占，通用页不操作内部卷 | 原hostapp/owner、HostPool与原接收API | 现机无可验证运行时；本轮不计正向 | 正向/旧池/中断/外部改配置分别回放；无真实owner证明不能宣称native就绪，不重建已有池 |
| 视觉/返回 | 单一侧栏层级、清晰阶段与主操作、44px、手机明暗/焦点/滚动 | 原StorageDrawer + 两个handoff组件 | 桌面按钮不足44px、信息层级与已确认工具原型仍需对齐 | 四组合计算样式与截图；返回/取消/刷新不移目标、不误提交 |

设计依据：最新优先级沿用[设计README](../../../ui-design/README.md)；[LightHost所属入口](../../../ui-design/storage-lighthost-owner-entry-20261129/README.md)仍有效，其“创建用途”旧条目已由通用卷规则替代。现A接缝在web/src/design/StorageBusinessToolsPrototype.vue及StorageCarePrototype.vue。此次设计是源代码对照，不声称新做了原型浏览器验收。

## 下一有限里程碑（每项最多三轮，只有新增产品语义才回原型确认）

1. C0现状与映射：本文件及受限态审计完成；不把它算作完整A通过。
2. C1 Docker A流程：只复用原客户端、候选规则、签名/任务和pending回执，整理已确认的选择/核对/返回/最终确认与受限态；不改迁移领域协议。先拦截全部apply的真实壳回放，再做类型/生产构建和相关前端回归。四组合目标/目录/原UUID/确认失效/原键查询、样式和焦点必须通过。
3. C2 LightHost所属边界：复用原ownerURL/returnTo、hostClient/hostapp及既有管理卷归属，优先明确实际所属模块可提供的设置接缝；不存在的功能标缺口，不在QuickStart重造。受限/正常/旧池/中断/无目录与Incus内部卷只读分别验，正向回放不能冒充30.7运行时能力。
4. C3合并：仅在C1/C2所声明范围通过后做候选与设计对照、必要构建与部署后只读回归。真正Docker迁移、LightHost/Incus接收及false开机策略实写仍需独立专用目标验收，当前只读授权不扩成真实写入。

本轮没有改确认过的交互、加入新需求或重建平行业务。C1/C2尚未开始产品实现，完整A最终人工也未完成。
