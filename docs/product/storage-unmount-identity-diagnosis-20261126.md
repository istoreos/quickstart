# `/dev/sdc` 卸载身份拒绝核查

> 本文为最初诊断与仅修复前端入口阶段的历史记录。用户随后已批准普通挂卸载改用文件系统/内核实例证明，当前实现与验收见[后续执行记录](storage-uuid-mount-implementation-20261126.md)。共享占用保护继续有效。

2026-11-26。用户报告 `EXT4_IDENTITY_REQUIRED`，随后要求对照 OpenWrt 标准源码。本轮保持后端准入规则，修复前端资格遗漏并核查标准依据。

## 实际原因

只读读取测试机，`blkid` 和标准 `/sbin/block info /dev/sdc` 均确认 EXT4 UUID 为 `e11d1614-8475-4674-9f21-9174c2085d5d`，挂载于 `/mnt/vio4-0`。库存中只有一条对应文件系统记录，没有重复 UUID。磁盘无可信硬件序列号，`Identity.Reliable=false`；文件系统继承该标记，尽管其 UUID 存在。

`ext4/planner.go` 的普通挂载/卸载分支要求文件系统 Identity.Reliable；后续 `currentParent` 和 writeguard 也要求可信物理来源。因此不是把请求从 disk ID 换成 filesystem ID 就能修复，也不能只删一处校验。仅调用无写入预检即可稳定复现同一错误，未调用 apply。

现有 [DS01](storage-safe-editor-production-milestones-20261126.md) 的“身份不可靠……不能绕过”包含这类拒绝。但经用户要求核查，[官方 OpenWrt 行为](openwrt-ext4-mount-identity-research-20261126.md)并没有给普通挂卸载设置硬件序列号门槛。建议将普通文件系统挂卸载与格式化/分区调整的准入分开；这是后续待确认的后端规则调整，本轮不把建议写成已实现。

## 已修复的前端问题

首页轻弹窗仅检查全局权限/新鲜度，没有消费资源 `operations.unmount` 的拒绝结果；挂载表单同样等到预检才报错。新增共用的 `mountOperationIssue`，首页、资源概况和表单统一使用后端资格。拒绝时按钮置灰并直接说明；本例准确提示“已读到 UUID，但来源设备缺少可信身份”，不再误导为 UUID 丢失。

表单在核对和提交时都检查资格；权限/资格变化纳入已确认方案失效依据。未来后端明确允许挂卸载时，前端不会自行再附加硬件序列号门槛。重复 UUID、过期、无权限、待查原任务等拒绝继续保留。

## 验证

- [实际目标与预检拒绝](ui-design/storage-unmount-identity-20261126/source.json)；[修复前浏览器失败](ui-design/storage-unmount-identity-20261126/before/review.json)。
- 109 项前端回归通过，包含真实拒绝数据、资格变化及实际表单 SSR 的禁用/提示验证；类型与正式构建通过。
- [真实 LuCI 外壳中的候选检查](ui-design/storage-unmount-identity-20261126/candidate/review.json)：1440/390，首页按钮按真实库存置灰并展示原因，无存储写请求。
- 未执行 `/dev/sdc` 的实际卸载、格式化或分区修改。此修复解决错误开放入口，不等于后端已支持该无硬件序列号磁盘的卸载。


前端资格与提示修复已部署到测试机，资产版本 `0.17.1-rc20261028-candidate-5d0bc2b65bba`。安装 hash 与资源版本验证通过；[安装后实时检查](ui-design/storage-unmount-identity-20261126/live/review.json)在 1440/390 下通过，确认后端拒绝的卸载入口已置灰、原因可见。当前仍未实际卸载 `/dev/sdc`，后端身份策略保持。
