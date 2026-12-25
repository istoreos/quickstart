# LightHost所属目录选择/原交接恢复：代码及只读候选验收通过

用户已确认纳入LightHost自身仓库；所属源码已提交181f822（隔离分支af/3d0a-lighthost-storage，未合入上游），在隔离工作树实现，未改其他任务或LightHost上游工作树，未部署。最新用户授权追加一轮只读验收已通过，详见[l3-r4](l3-r4/README.md)。QuickStart当前生产仍backend276058fc/Webb8bf88d3；真实LightHost runtime仍缺，所属API502。不能把本地通过当作实际接收或A视觉通过。

| 里程碑 | 结果 | 明确范围 |
| --- | --- | --- |
| L1共享资格/API | 第二轮通过 | [L1](L1.md)：60操作/213 schemas，YAML主文档引用/生成models/确定性契约通过；完整backend及storage/RAID/server race通过。普通EXT4、已挂载通用LV与旧管理LV共用原Proof，catalogue不调用provider或写任务 |
| L2所属设置代码 | 第三轮通过本地检查 | [L2](L2.md)：QuickStart220项、LightHost最终189项、类型及独立/Desktop构建通过；所属选择/核对/最终确认/原登记resume/跨页持久原键已编码。后续L3补运行服务缺失入口回归，最终189项通过 |
| L3浏览器/视觉 | 用户授权追加r4通过 | [r4](l3-r4/README.md)：定位为夹具HTML的Chromium地址空间错误，修正网络文档加载后195项/45图通过；四组合实际旧后端拒绝与正向合成分账，Desktop远程隔离另验。前三轮失败保留 |
| 部署与原生接收 | 未执行 | 新60接口、两套新Web均未安装30.7。真实管理目录切换、运行时安装、Incus接收和新主机池仍另验 |

## 需求→原型→生产接缝→实现/缺口→验收

| 要求 | 已确认A / 生产接缝 | 当前实现与证据 |
| --- | --- | --- |
| 合格目录优先、无需管理卷 | 所属存储设置；原hostapp/appvolume.Proof | 新GET lighthost/locations，metadata资格与management预检共用managementBinding；普通目录优先，通用/旧LV保留；未知/只读/系统/Incus/重复UUID/不足空间拒绝有领域测试 |
| 所属页选择→核对→确认 | LightHost settings/storage，原lighthost/plans/apply | 客户端薄适配、hook编排与视图分层；原计划/target/UUID/路径/最低空间/期限绑定，本地负例通过。r4四组合正向浏览器合成通过，真实接收仍另验 |
| 原交接恢复，不重新初始化 | 原kind=resume、原管理绑定与intent.source | 沿用原域和原任务查询；保留来源及清空范围。缺原source或替换目标拒绝有契约测试；r4原绑定/原来源恢复UI合成通过，原生恢复另验 |
| 未知受理只查原键 | 既有pending.v1，task-by-key/task | 跨页localStorage回执兼容旧sessionStorage，接收前保存读回；旧响应不能覆盖新未知键。原协议测试通过，r4跨页/刷新/未知查原键通过 |
| 配套缺失及独立运行 | 同机可选适配；原setup验证保持 | 远程/外部API不回落本机有测试；原独立验证不改。服务缺失可显示新页回归189通过，r4已确认并修正夹具地址空间问题，真实404/502保留 |
| 返回、焦点、刷新/明暗 | 原A步骤与现LightHost设计系统 | 已编排保留草稿与原型流程，Desktop复用inline样式；r4自然刷新/焦点/44px/无溢出通过，有45图；最终人工审美及全部A不冒充完成 |

## L3逐轮原证据（前三轮历史失败，r4通过另列）

- [r1](l3-r1/browser/review.json)：实际owner核心API不可达，旧host门禁让存储设置全部隐藏，无pageerror。原截图/错误保留。
- [r2](l3-r2/browser/review.json)：第一次修复只排除空态卡片，未移出独立host片段，新增单元也红；失败保留。
- [r3](l3-r3/browser/review.json)：存储设置和禁止新提交的状态现已显示，新增回归转绿；浏览器页面报Failed to fetch，nativeHTTP=[]，未得到脚本预期的404中文拒绝。errors/blocked=[]并不能证明网络成功。截图仅证明入口/拒绝画面存在，没有自动通过计数，也未到正向流程。

命令行只读另采样：QuickStart实际status为LIGHTHOST_RUNTIME_NOT_INSTALLED，新locations404，owner setup502；owner深链/settings/storage与/setup的HTML壳200。[原生状态](native-before.json)、[路由壳](native-owner-routes.json)。**命令行结果不能替代浏览器请求结果**，当前还不能断定认证、重定向或请求策略的原因。

## 数据保护及追加轮建议

[前后保全](preservation/after.json)精确通过：两机同boot、原30任务/配置/文件摘要、UUID/完整挂载、服务及40个Web保持；本窗口监控语义只排除sampledAt。0部署/运行时安装/存储apply/格式化/重启，未触及原根和恢复点。所有浏览器写请求有拦截，但本轮尚未走到模拟apply，不能用零写断言冒充正向流程通过。

以上是前三轮暂停时点。用户随后明确授权追加一轮，现[r4](l3-r4/README.md)以195项/45图通过，前后保全再次精确通过。修复只在测试文档加载接缝，未改产品请求、权限和浏览器安全策略。真实部署、运行时安装及原生接收保持未验证。
