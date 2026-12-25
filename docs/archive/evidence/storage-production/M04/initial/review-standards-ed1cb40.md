# M04 Standards 初审

固定范围：`git diff 26967dd...ed1cb40`。未包含当前未提交的 lab 扩展。
依据：`storage-milestones-20261122.md` Q1–Q7 和用户清晰、简洁、可靠要求。
仅审阅生产执行、配置事务、共享控制与呈现；没有操作 VM 或修改生产文件。

## 硬违反

1. **P2 · Q4/Q7：删除后的开机挂载引用未收尾。**
   `backend/modules/storage/raidexec/delete.go:111`–176、`backend/service/raid.go:69`–90 只停止阵列、清成员元数据和移除 mdadm 配置，未停用原文件系统 UUID 的 fstab 条目。
   删除 `/dev/md1`（`/mnt/data_md1`）后再用该槽位创建，旧 enabled 条目仍预留位置；新操作先擦盘、建阵列及格式化，到 `raidexec/filesystem.go:87` 才由 `ext4.System.CheckMount` 报 `FSTAB_TARGET_CONFLICT`。
   现有生产 facade 实验的 `backend/cmd/storage-raid-lab/facade_probe.go:188` 在 Delete 后额外停用该条目，因此没有验证无实验补救的连续生产闭环。
   修复应只收尾已确认阵列的 FS UUID，并在任何清盘前处理可预知的目的冲突；增加连续 Delete→Create 的真实入口回归，不能由 lab 代做生产职责。

2. **P2 · Q4/Q7：确认响应接受会导致抽屉崩溃的坏字段。**
   `web/src/storage/raidController.ts:45`–48 未验证 `resources[].mounts`；`StorageRaidWorkspace.vue:46` 直接执行 `mounts.join`。
   本地执行实际 TypeScript decoder，输入合法 effect/ticket/expiresAt/id/path/name/identity，但 `mounts: '/mnt/data'`，decoder 接受；随后实际呈现表达式抛 `join is not a function`。
   应复用或补齐确认资源的运行时验证，覆盖全部渲染字段，坏响应保留可恢复的错误状态。

## 判断性 smell

未列出阻碍本批验收的独立 smell。原业务排序仍在 writeflow，句柄/系统适配与配置事务分层可辨；未把实验、平台明确未支持或后续里程碑目标计为缺失。

## 验证范围

第二项通过 Node 24、SSD wrapper、现有 TypeScript transpiler/VM loader 执行真实 `decodeRaidApproval` 复现；仅内存操作，无网络/设备写入。
第一项为生产调用链和已有实验清理证据交叉核对，未再次操作 VM。
Standards 共 2 项，均 P2；不代表 Spec 轴或 M04 整体验收结果。
