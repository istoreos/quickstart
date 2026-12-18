# 通用卷容量步长：生产约束候选

状态：用户已明确选择“后端要求 4 MiB 对齐”。现将 4 MiB 候选纳入原型默认；`volume-alignment=1` 仅保留历史对照。生产 M2 的 4 MiB 校验、构建、部署及真实浏览器验收已通过，见[分账记录](../../storage-production-milestones-20261130.md)；这里的原型结果单独保留。

当前生产 LVM 策略固定 4 MiB extent，`lvm/native_volume.go` 的 `volumeSize`、前端 `poolView.ts` 的 `volumeBytes` 都要求 4 MiB 整倍数。VM 工具版本为 2.03.25；该版本 [lvcreate.c](https://github.com/lvmteam/lvm2/blob/v2_03_25/tools/lvcreate.c#L263) 将虚拟容量换算为 VG extent 数，[metadata.c](https://github.com/lvmteam/lvm2/blob/v2_03_25/lib/metadata/metadata.c#L1075) 对不足一个 extent 的容量向上取整。不能把原型选择的 17 MiB 声称为实际创建的精确 17 MiB，也不为此修改已有 VG 的 extent。

候选只改两处容量反馈：滑块每次 4 MiB；精确容量不对齐时在加入待执行前说明原因。示例：17 MiB 提示对齐，20 MiB 可以加入；一半/全部仍在可分配范围内对齐。名称仍选填，空名称沿用“存储卷”，其他初始化、挂载、确认、返回交互不变。

- [候选预览](http://192.168.98.2:5180/storage?tab=pools&review=pools&pool=apps&presentation=1&volume-alignment=4)：选择“创建卷”，展开高级设置。
- [历史对照](http://192.168.98.2:5180/storage?tab=pools&review=pools&pool=apps&presentation=1&volume-alignment=1)：保留原 1 MiB 步长供对照。
- 浏览器结果与桌面/手机明暗截图见本目录。仅证明候选交互，不证明生产后端创建或 VM 真操作。

确认结果：采用明确 4 MiB 对齐。生产不得暗中向上取整后仍显示原输入容量；布局和高级设置沿用本候选。旧 review.json 的默认 1 MiB 检查属于确认前的历史结果。
