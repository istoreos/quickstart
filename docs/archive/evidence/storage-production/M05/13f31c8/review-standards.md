# M05 Standards 开发批审阅：13f31c8

固定范围 `git diff 5869d49...13f31c8`，含 d348109、e05e2a6、13f31c8。依据 Q1–Q7、开发方案、M05 实施记录及既定 smell baseline。只审生产边界；不将开发实验或待验项目算作整体验收。

## 硬违反

**P2 · Q4/Q7：损坏的保留资源列表可越过解码并使核对页崩溃。**

`web/src/storage/layoutClient.ts:31` 仅验证 `preserved` 是数组；`StoragePlanReview.vue:17` 随即以 `r.name` 渲染每项。将有效用途预检响应的 `preserved` 改成 `[null]`，真实 `decodeLayoutPreview` 正常返回，随后原模板表达式抛出 `Cannot read properties of null (reading 'name')`，无法正常呈现预检失败。与既有库存/RAID资源边界一样，应复用严格资源解码，且以反例验证损坏响应不能进入确认页。

本机以真实 TypeScript 转译模块和现有 `vm-purpose-layout-512-development.json` 的 preview 重现，仅替换该字段，无网络或设备写入。

## 范围与验证

未发现其他已证实 P1/P2 或需报告的 possible smell。池/卷用例复用共享任务和 guard；所有权核对集中，原生命令固定 argv；卷意图、实际 UUID 与块/FS 部分完成分阶段保存；用途布局复用普通 EXT4 和系统池用例，没有另建通用步骤引擎。

SSD + Go 1.26.11：lvm、purpose、ownership、ext4info、inventory、writeguard、storage 包测试通过。未操作 VM、未修改生产代码。Standards 共 1 项 P2；此结论不代表 M05 完整通过。
