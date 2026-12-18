# M07 开发阶段 Spec 审阅：779f97e

固定范围 `0aa2ddd...779f97e`。发现2项P1、1项P2；不计整体验收失败轮次。

1. **P1，来源范围被重新批准。** Q5要求后端保证身份/准入（`storage-milestones-20261122.md:38`），M07-04要求稳定资源/预期UUID（:198）。`hostapp/native.go:324` 只比Identity/路径/新鲜度，:331重新批准当前erase范围；未绑定原Revision、容量、Extent/GPT和使用者。`service.go:28` 还让resume使用maintain。原空盘失败后新增未挂载EXT4子分区，resume仍签发通过，随后当前erase guard允许清除新布局。本机反例已复现；需保持原批准范围，仅接受本次已证明的创建转换。
2. **P1，owner执行期间来源FD会随worker消失。** 同文Q5/Q6（:38–39）要求身份与执行生命周期完整。`native.go:334` 的来源FD为CLOEXEC，仅Go持有；:347给Incus的是可变/dev路径，:44的command只继承host lease。杀worker时，Incus客户端/服务端可能仍执行，物理源引用已释放，存在detach/rebind后后续LVM步骤写错来源的窗口。应由固定等待进程/所有者接收协议持有同一来源直到完成；建议在owner接受后、LVM阶段之间杀worker验证引用与租约。
3. **P2，所有者失败后继续复用旧failed操作。** M07-03要求接收失败有独立结果（:197），实施文档要求按原意图显式继续。`owner.go:149` 固定UUID/path幂等键且不查询operations；`service.go:250` 仅成功后保存operationId。上游LightHost `sqlitecontrol/store.go:577` 对相同键直接返回旧记录，失败也保留7天。setup worker失败后即使修复条件，resume仍关联旧failed、只轮询review直至超时。需及时持久关联owner任务，区分pending/failed，再显式确认新尝试。

范围反例：`/tmp/quickstart-m07-spec-779f97e/overlay.json`。正常hostapp/dockerapp/purpose/execution race、storage/raid/service及Web16项通过；appvolume共享路径由Docker回归覆盖。未操作VM、未修改实现；已声明的初始化/样例主机/重启/页面待验不据此判失败，未发现另行业务扩张。
