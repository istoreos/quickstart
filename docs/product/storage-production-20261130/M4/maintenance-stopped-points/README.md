# F4b-1 停止态恢复点删除

承接 F4a 提交240741b5，只实现已确认A的停止态点删除；解除关联另为F4b-2，不提前开放。继续使用同一个明确可销毁的维护VM（24572/24580，DMI QS-M4-MAINT-20261201、完整20字节NVMe序列号末尾四空格）。旧正常恢复/清理VM、部分根R3、关机R2及外层不改，原ROM不改。

## 有限任务树与验收

1. 停止根资格/窄LVM点删除：原开启和已核实退出任务、当前实际基础、原LV/FS/pool及无挂载/其他占用同时成立；仅删除精确只读快照，不能创建、格式化、恢复、挂载或删除原卷。通用写资格不变。
2. 复用既有root point签名plans/apply、外部SystemPoints登记与execution任务：在opaque签名参数中绑定原退出TaskID、当前boot及snapshot UUID。登记沿用原Deletion{taskId,state}，不增加重复协议字段，不改创建时freeze、base、runtime或其他点。未知只观察原任务，未核实删除会阻止重新开启及其他根修改；不伪造冻结、不suspend/resume未挂载根。
3. 生产两入口×桌面/手机×明暗：已退出、恢复禁用、精确点删除确认/返回，焦点/滚动/后台DOM保持；零POST的对照矩阵先通过。再用手机只删除自有A一次、丢真实受理响应、同tab只查原键，核实物理A消失、B/原根/所有历史及独立数据保持，同一boot。
4. 点删除限定通过后进入F4b-2：停止态仅在全部实际点消失且没有未知任务、挂载、其他消费者和启动引用后解除关联；逐步失败仍保留保护。原EXT4/文件保留，复用普通卷手动/mnt推荐挂载并核实UUID，不格式化。随后F4c重置、F4d回写、完整A/M5。

每个门禁最多三轮；失败不覆盖、不用新目录隐藏次数。原型无新增语义，本轮不重算720/72。F4b-2、F4c/d、物理断电、ARM/物理盘、跨版本升级和外层部署尚无通过结论。

## 本地与候选账

- foundation-r1误用另一个包的variadic fresh签名，编译失败；R2中“移除kernel保护”的负例仍对一个只读事实函数强求写权限拒绝，测试断言错误；R3通过lvm/sandboxapp race。三个原始日志保留。
- workflow-r1、最终workflow-final-race-r1/r2通过；完整backend-full-r1/r2旧业务回归通过。R2是将重复的退出/boot证明移回现有签名任务后主动复验，非隐藏失败。最后源与原生断点修复见下一节及r3日志。
- 最终前端166项、类型、es2015 SSD生产包通过。新增停止态删除/恢复隔离、返回/持久回执、严格exit/snapshot绑定，以及父级停止态确认优先于重新开启的行为断言。命令JSON及日志分开留存。
- 候选r1只装入沙箱视图，原boot、根控制、点/卷登记、原任务、文件及硬链接inode/SHA保持。随后仅一次exit准备，原任务30551676…，实际基础boot db11804d-ac97-483f-9a11-9ec955f8189d，12项退出观察通过，根未挂载，两个原点未动。
- 基础视图标准部署r1为candidate-artifacts-r2；协议已保留旧登记字段。部署前后控制/数据/历史/ROM同SHA、同boot，runtime单独核实。它不能代表另一根视图也运行相同最终字节，跨视图自动更新仍归M5验证。

## 真机只读断点与最小回归

实际只读GET sandbox/points稳定出现两个ROOT_STOPPED_ORIGIN_CHANGED，零删除。候选判断三项：①kernel Protected与应用预留混淆；②FS UUID/几何/device差异；③claim/sampling不一致。`stopped-origin-diagnosis-r1.json`证明LV/FS都Protected=false、无挂载，精确rootSandboxClaim/task/phase及唯一sandbox consumer保持；UUID、几何、253:4及sources全fresh。公开inventory有意省略内部RootSandboxTask（json:"-"），其null不能解读为内部归属丢失。

原`InspectStoppedRoot`从运行根复制了Protected必为true的条件；原夹具也复制了该flag，未再现退出。`stopped-kernel-flag-red.log`先复现not-kernel-root的原错误，并暴露缺少consumer时未拒绝。现在仅停止根的窄入口以精确claim/task/phase与LV/FS各自唯一sandbox reservation核实，无mount/外部consumer/未知holder/冻结；不使用kernel Protected授权。writeguard.Evaluate的普通mount/delete/init/grow仍必须SANDBOX_OWNED拒绝，未改通用guard。GREEN、五包race及完整旧业务r3通过后才重建并部署基础候选r2（candidate-artifacts-r3）。全部仍为原两点，格式化/删除/恢复/重启均零（唯一退出准备另账）。

## 生产对照、真实删除与原卷再核实（F4b-1限定通过）

- `browser-delete-readonly-r1` **10组/16图**：两个入口×1440/390×明暗，精确A确认与返回、焦点/滚动/背景DOM保持，不能恢复，storage POST0。原根/点/配置/文件/boot前后同SHA。
- `browser-delete-live-r1` **4组/3图**：手机亮色只apply **1次**，原任务 **39dbf9b3…**；route.fetch确认接收后route.abort，sessionStorage保留原开启task/退出task/boot/snapshot UUID及同一原键，重新开启禁用。重开同tab只查原键，实际deleted历史/物理缺失核实才清回执，B继续显示；没有其他业务POST或reboot。
- 其 `outcome` **7项**：仅A `lEepXL-EGKm-HOwZ-fFvV-NBa5-izKH-ZyQeou`消失；A创建的TaskKey/base/runtime/freeze及所有原字段保持，只增加原Deletion引用并变为deleted/done。B `DEwJK1-IJk0-qWAj-IPg4-lAGd-sT7E-aTfipR`、原LV/thin ID/FS登记/peer/pool、原开启及退出历史、fstab/基础文件/独立数据/ROM保持；根所有路径均未挂载，同一基础boot db11804d…。
- 不挂载停止根补证：`reenter-baseline-r1`只沿用原实际文件证明作为期望、接纳已验证的A删除历史，不声称重新读过文件。只受理一次原卷reenter任务 **d39078f6…**，`reenter-after-delete-outcome-r1` **13项**通过：新boot **629b8f34…**，原文件/硬链接inode131091、nlink2、640/0:0、LV/FS UUID与B及删除历史全部保持，未初始化或格式化。
- `backend-restart-r1` **6项**：同boot，procd serve PID14621→15525，只restart1次；原维护任务完整对象、原开启/根/点/意图/卷登记、文件/硬链接/fstab/ROM不变，业务apply和guest reboot0。
- 视觉复查发现停止态把“不可恢复”计为0且手机数量标签折行；按已确认A显示保留点数量，不授予恢复资格，标签不折行。最终166项前端、类型与SSD生产包再次通过。最终candidate-artifacts-r4：backend **7a34a192…**、guard **0ce199af…**、Web index **081802f5…**/asset **1d95a61effa6**；沙箱视图完整部署、基础视图仅Web更新分别核实，原控制/数据/同boot保持，不把中间候选混作最终版本。
- 再正常exit只apply1次，原任务 **c8667106…**，`exit-after-reenter-outcome-r1` **12项**通过；当前基础boot **fe34f9a9-b570-4cf1-aa39-229ead6e495a**，根未挂载，B仍保留，A已删除历史保持。`browser-delete-readonly-r2` **10组/16图**：只选B做取消对照，新增保留数量1及不折行断言、原焦点/滚动/DOM/标题检查，零POST、无页面异常；没有再删A或删除B。

F4b-1限定通过，按原计划自动进入F4b-2解除关联。当前解除按钮仍关闭，B尚未删除，原EXT4仍保留沙箱关联；不能把停止态删除当作解除、普通挂载、断电或整版验收。旧VM、外层和ROM保持。
