# R3：刷新取消修复与系统专用回写样本

> 最新：用户已授权RAID显示追加一轮，仅Web部署4项、生产只读14项/16图及选定人工看图通过，零创建/存储写入/重启；详见[追加轮账本](raid-ui-extra1/README.md)。此前“待答复/未部署”均为历史停止记录。完整A最终人工、Incus正向和外层部署仍待验。

手动编译源03435019，后端/guard Go1.26.11验证通过；Web复用同一已验证40项字节。新树使用首次Docker启动延后夹具：空的ROM /opt/docker未写入任何数据，只移除新树S99启动链接。原生init脚本/包控制/七文件guard保持精确核对；后续仅在新独立通用EXT4首次配置并启动原生所有者，再走正常Docker迁移API到另一个新通用卷。无原目录清理、移动、覆盖，不把首次初始化配置当生产迁移；所有旧VM/点保持。

首次compose命令漏传已验证的1MiB squashfs block，默认256KiB产物269205504字节超原ROM范围，被原布局门禁拒绝：零新VM、零存储apply、零基础FS初始化，失败b1保留。仅在新b2使用与R2完全相同的--block-size1048576重组装，不改GPT/引导或放宽容量限制。

本轮重阶段串行，2路构建/2CPU/1GiB VM，独立资源采样。接下来先真实HTTP断连与定向页面核实取消结果不会污染共享库存，再完成系统专用根、点、重置和回写的组合。尚未据此宣称通过。

第二次compose原1MiB参数8项通过，ROM255332352字节；新VM仅2CPU/1GiB，PID10417、SSH29272/HTTP29280，组件11项通过。额外仅两块新512MiB专用RAID成员，供补既有协议实际样本，不复用原磁盘。首次真实断连脚本三个后续响应均fresh，但新空系统的刷新在请求取消前完成，未观察到原样本保持，脚本按未覆盖窗口停止（不是已通过）。报告保留，待实际独立卷/Docker样本就绪后按同一断连方式补验。

## 实际接入与当前边界

取消修复：真实Unix HTTP断连命中一次采样中窗口，后继响应fresh；真实SPA离开/返回捕获4次ERR_ABORTED，11项/8图通过，未手动刷新恢复、零存储apply。原型结果不计入这些生产检查。

RAID原生第三轮：前两轮分别为512MiB夹具不符合旧1GB候选阈值、parted optimal末端被严格范围校验拒绝。后端8287846c仅兼容实际观察到的末端及原last usable；原保留起点、GUID、内核范围和身份校验保留。完整后端及相关race通过。完整失败VM的五个COW冻结并逐个SHA登记，新的空白成员来自更早的原始空白父镜像，原失败盘未擦除/修复、原任务未重放。

网关153eb0e修复CGI头名称还原后，真实零写入探针仍返回不支持RAID级别。uhttpd仅导出固定头白名单（[官方proc.c](https://github.com/openwrt/uhttpd/blob/master/proc.c)），自定义头在LuCI之前已丢失。配对55b0d71和前端7f268c37以Authorization中的QuickStart-Storage元数据兼容此传输边界；不提供认证权，仍需原root cookie，原地址/请求体/任务/签名确认不变。不把键和票据放入URL。原生负探针现分别得到IDEMPOTENCY_CONFLICT和CONFIRMATION_EXPIRED，任务及配置字节不变；本地前端207项、类型/构建、Lua完整回归通过。

第三轮实际仅一次创建，原键查同一任务aa1abe4359b3133aa217181abcf70a9d777664741136e2bc5917f79654aecbae最终succeeded，MD RAID1两成员UU、EXT4 UUID 23e58913-5e2d-44af-af08-3d3c7276fa02、后端目录/mnt/data_md1已核实。旧协议省略success被观察器误拒绝；随后只读续验未再次创建。只读卡片对照发现真实UI错误：旧列表漏mountPoint时显示尚未挂载，尽管共享库存明确已挂载。第三轮因此未通过完整RAID界面门禁，禁止再提交创建；失败账与只读观察失败账均保留。

挂载显示已补本地修复，按共享库存中精确md→filesystem/partition关系解析，不再从旧响应缺省推断未挂载；陈旧/未知/异阵列不显示为已核实。实际采样回归先复现旧缺陷，修复后前端208项、类型检查、生产构建通过。此挂载修复尚未部署或浏览器复验，不能计作UI通过；旧RAID写入协议未改。

手工安装记录见raid-cgi-deploy，确切后端进程、guard/不可变OS、40项Web/模板均读回，无SDK安装。后续基础15项、真实LV根与独立Docker15项通过，恢复点/恢复及维护继续分别记账。

恢复点：新R3两份点、选定点一次真实恢复已通过16项后验（points-outcome），原LV/FS、另一点、独立Docker容器/文件与原任务保持；原生RAID仍UU，未重放创建。重置及系统专用回写尚在单独观察，不能预记通过。

重置及普通启动：reset-outcome 15项、reset-boot-outcome 13项通过，均只核对原任务；根LV/FS、两点、独立Docker文件及同容器保留。历史失败RAID任务没有删除或改成成功；观察器仅允许确切原任务ID、原动作及RAID_RANGE_CHANGED失败步骤，任意其他失败/进行中/异样本均停止，8项本地回归通过。

当前源码提交：后端8287846c、CGI元数据7f268c37、挂载事实显示75e3a3eb；配对LuCI工作树55b0d71（独立工作树，原主树的用户修改未触碰）。CGI部署Web与7f268c37变更对应，挂载显示构建另存manual-20261205-raid-mount/web，不覆盖已安装Web或旧点运行时。已提出追加一轮仅部署Web及只读UI核对，尚未获得答复，未执行。

系统专用回写：commit-outcome 19项、commit-boot-outcome 14项均通过。只提交一次回写，实际新基础代次、系统文件/硬链接/符号链接、原点保留且不用于新基础恢复、同一独立容器和目录经普通启动核实，未补service start。报告中的历史status含native-SDK字符串为旧观察器状态码；每份deploymentKind=manual-payload、SDKQualified=false才是本次交付语义，绝不据此宣称新SDK通过。

最终跨功能只读保全12项/13任务通过（integrated-continuity.json）：同一最终boot、全部五个早期任务文件精确字节、成功/失败RAID原任务状态、MD UU/EXT4 UUID及后端挂载、两个独立Docker FS UUID/挂载/源目标哨兵、原容器/image和恢复peer文件、原baseUUID保持。当前已验证boot OOM0。资源摘要见resource-summary.json；重阶段串行，未清理其他任务或覆盖旧VM。

仍未完成：RAID挂载显示修复的有界部署/只读UI复验、完整A最终人工验收、Incus所属模块就绪后的正向实样、外层192.168.30.7部署、ARM/物理盘/物理断电、SDK/IPK。追加一轮只读UI验收的问题仍待答复；不再次创建或修改阵列。
