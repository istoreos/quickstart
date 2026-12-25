# 配套手工安装、实装只读回归与剩余入口

> 后续（2026-12-06）：下表保留安装轮当时记录。H03已获两次追加，第二次32项真实交接/返回通过，外部易有云内容不计在内；[最新结果](../file-entry-extra2-20261206/README.md)。V04已进入[受限态审计与下一任务树](../consumer-audit-20261206/README.md)，正向及完整A未完成。


用户同意继续后，按有限里程碑配套安装，不再仅覆盖新Web。SDK仍按用户要求跳过。本轮没有格式化、挂卸载、分区、创建卷、恢复、维护apply或系统重启。

## 目标与结果分账

| 项目 | 结果 | 证据 / 限制 |
| --- | --- | --- |
| 配套构建/安装 | 通过 | clean源码276058fc的amd64 backend/guard，既有安装器安装后逐字节读回；最终Web后续为cadad997 |
| 首页真实库存 | 92项 / 20图，通过 | home；实际安装资产与30.7 API，无资产或库存替换 |
| 磁盘详情/规划/退出/自然刷新 | 68项 / 20图，通过 | disk；仅inspect/plans及内存草稿，不提交layout/apply |
| 创建通用卷表单 | 52项 / 8图，通过 | pool；三种处理、4MiB、手动目录及返回，不创建卷 |
| 其余首页菜单 | 第3轮24项 / 12图，通过 | other-destinations-r3；实际RAID/SMART/LuCI挂载点及浏览器返回，不执行业务操作 |
| 可选开机策略接口 | 第2轮9项，通过 | mount-policy-wire-r2.json；省略/true/false均进入原签名和响应，目标/后端目录/十进制扇区绑定；只读计划，不等于VM策略写入 |
| 旧EXT4沙箱/正常回写/解除关联界面 | 第2轮候选44项 / 12图、安装后44项 / 12图，通过 | maintenance-replay-r2、maintenance-installed；**合成状态**，真实LuCI壳/实装Web，0转发storage POST；不能计作实际根或普通EXT4维护执行 |
| 文件入口与实际目录 | 三轮后未完整通过，等待追加1轮 | file-entry-r1/r2/r3；第3轮首页文件入口及返回3项通过，目录跳转后的包检查响应体被浏览器释放；没有假记全部通过 |
| 本地检查 | 延用已通过215项Web、类型、后端全量/race/models | 产品新增仅局部CSS；SSD新生产构建通过，backend代码与225c17ec既有测试版本无领域差异 |
| 原型 / 最终人工 | 原型未改，最终逐项视觉仍待 | 127.0.0.1:5181冻结设计；不以自动化代替用户确认 |

完整通过的真实库存/导航套件合计236项、60图；状态回放单列44项、12图。候选与实装的同一44项不重复相加。文件入口的部分检查不并入通过总数。

## 实际安装

- backend：276058fc，clean版本标识，标准build-backend.sh编译；后端功能与225c17ec一致。新autoMount可选字段需要此配套backend。
- guard/hook：同源码配套，hotplug-install-check写前通过；保留原网关及服务脚本。
- Web：先配套276058fc；后仅局部旧EXT4嵌入样式提交cadad997并Web-only安装。两份40文件只有style.css不同，原236项行为接缝未变。
- 两次均复用install-candidate-remote.sh；配套安装受控替换一次QuickStart服务，后续Web-only保持PID。系统、Docker、R3均未重启。
- 备份：/root/quickstart-backups/storage-ui-20261205-276058fc及/root/quickstart-backups/ui-alignment-20261205-cadad997。Web缓存键采用全部文件摘要，CSS独立变化也更新缓存键。
- deploy.json、deploy/review.json、MANIFEST与安装日志记录全部摘要、来源、备份位置及40文件读回；不含认证信息。

手工产物已从SSD晋升到持久本地bin/storage-ui-20261205-installed，四文件摘要见artifacts.json；未计作SDK包。

构建执行前加载ssd-build-cache，实际输出在/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work。Go使用GOMAXPROCS=2，浏览器串行执行，不在VM上编译或施加磁盘压力。

## 每项轮次与真实发现

1. **策略接口R1→R2**：首轮脚本把原action误写为disk-layout，在false字段、目录、目标已核对后失败；按既有ordinary-editor-layout协议修正，三态9项通过。不改协议、不apply。
2. **旧沙箱R1→R2**：实际样式缺陷，旧组件scoped样式与原生LuCI按钮覆盖嵌入适配，出现重复标题和不足44px按钮。局部选择器只作用storage-sandbox-legacy，复用原业务；隐藏内层壳/标题、统一44px、手机两列。候选与安装各44项通过，已查看手机暗色图。
3. **其它菜单R1→R2→R3**：首轮错误等待不存在的data属性值；第二轮真实到达挂载点403。核实专用会话仅有ubus/uci授权，没有luci-mod-system-mounts页面读权限；仅对该临时会话添加这一个read组，未改系统ACL文件。第三轮24项通过，随后撤销该临时read授权。
4. **文件入口R1→R2→R3，已停止**：第一轮错误假设易有云未安装，实际已跳文件页，目录list读请求被保守拦截，0转发写操作。第二轮过窄要求旧App接口必须显式success:0，实际契约成功省略success，返回指定包installed。第三轮首页文件入口及返回3项通过；第二次目录跳转后CDP response.json读取失败，前页响应已被导航释放。保存全部失败原证据；按三轮上限，未再修改/重跑此项，已询问追加1轮仅只读续验。拟在响应交给页面前完成捕获，保留真实包状态、目录路径及禁止安装/写请求的断言。

新增回放维护计划均使用无效synthetic签名，绝不提交。普通EXT4保留原旧业务，没有增加LVM恢复点或借用新根协议。

## 数据保全与例外

preflight.json、after-install.json及final-preservation.json分阶段留证：同boot、30个原终态任务逐文件摘要、业务配置、卷登记、完整块设备/UUID与完整挂载表一致。独立R3的原配置/任务/完整挂载证明与extra2精确一致。

preservation-difference.json保留一次严格检查差异：仅attention.json摘要变化，其余被保护文件均相同。既有attention.Sample会持久观察状态，并每五分钟更新sampledAt；诊断后的当前语义摘要稳定。**本轮没有变前文档原文，因此不能证明更早的差异仅为时间字段**，不将其抹掉或恢复。final-preservation将该监控文件作为显式例外列出原/新摘要；不声称所有/etc/quickstart文件字节完全不变。没有发通知、确认提醒或执行修复操作。

30.7仍为b343c440-695c-4e00-8bde-789d1a87aaa3；实际根仍是旧ROM/普通overlay，不能因更新runtime宣称具备新固件根能力。当前沙箱/Incus限制没有放宽。

## 下一有限任务树

- H03：待用户批准追加1轮，仅修正响应捕获时序并完成文件目录交接/返回；不得安装组件或写文件。
- V04：Docker最终迁移确认、Incus正向UI与能力受限分别对照；仍按各项最多三轮，不能将合成能力当作30.7真实能力。
- H08：false开机策略的native执行仍未验，需独立计划重新核实专用可销毁目标；当前三态plans不能代替fstab写入/普通启动证据。
- 最终A：按COMPARISON.md的29项及VISUAL-COMPARISON.md供人工逐项看图；SDK、物理硬盘、ARM与物理断电仍未验，不由本轮结果覆盖。
