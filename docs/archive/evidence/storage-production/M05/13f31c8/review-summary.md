# 13f31c8 开发批两轴审阅

固定范围：5869d49...13f31c8。当前是开发批审阅，M05尚未整体验收。

## Standards

# M05 Standards 开发批审阅：13f31c8

固定范围 `git diff 5869d49...13f31c8`，含 d348109、e05e2a6、13f31c8。依据 Q1–Q7、开发方案、M05 实施记录及既定 smell baseline。只审生产边界；不将开发实验或待验项目算作整体验收。

## 硬违反

**P2 · Q4/Q7：损坏的保留资源列表可越过解码并使核对页崩溃。**

`web/src/storage/layoutClient.ts:31` 仅验证 `preserved` 是数组；`StoragePlanReview.vue:17` 随即以 `r.name` 渲染每项。将有效用途预检响应的 `preserved` 改成 `[null]`，真实 `decodeLayoutPreview` 正常返回，随后原模板表达式抛出 `Cannot read properties of null (reading 'name')`，无法正常呈现预检失败。与既有库存/RAID资源边界一样，应复用严格资源解码，且以反例验证损坏响应不能进入确认页。

本机以真实 TypeScript 转译模块和现有 `vm-purpose-layout-512-development.json` 的 preview 重现，仅替换该字段，无网络或设备写入。

## 范围与验证

未发现其他已证实 P1/P2 或需报告的 possible smell。池/卷用例复用共享任务和 guard；所有权核对集中，原生命令固定 argv；卷意图、实际 UUID 与块/FS 部分完成分阶段保存；用途布局复用普通 EXT4 和系统池用例，没有另建通用步骤引擎。

SSD + Go 1.26.11：lvm、purpose、ownership、ext4info、inventory、writeguard、storage 包测试通过。未操作 VM、未修改生产代码。Standards 共 1 项 P2；此结论不代表 M05 完整通过。


## Spec

# M05 开发批 Spec 审阅：13f31c8

固定范围 `5869d49...13f31c8`；仅审已交付行为，M05 尚未整体验收。

1. **P1，扩大了已批准写入对象。** Q5 要求“写准入、身份、所有权…在后端执行”（`storage-milestones-20261122.md:38`）。`lvm/native_volume.go:58` 虽检查 LV UUID，`lvextend` 仍仅按 VG/LV 名定位。最后核对后将原卷改名、同 VG 另一卷占原名，PV FD 与 `--devices` 不变，命令会扩错卷，后验失败不能撤销该写入。
2. **P1，整盘转换掩盖新增使用者。** `storage-development-plan-20261122.md:191` 要求“执行前和关键阶段仍复查事实”；`storage-milestones-20261122.md:176`（M05-05）要求组合失败保留旁分区。`purpose/workflow.go:107` 删除当前父盘全部后代再恢复原父盘，吞掉新 holder/未知子结构。空 GPT 后外部新增整盘 DM 使用者，`snapshot` 仍成功，允许继续分区。原样生产检查的本机 overlay 反例已复现。
3. **P2，discard 资格遗漏。** `storage-milestones-20261122.md:175`（M05-04）要求“discard 不通…暂停不合格分配”。`lvm/capacity.go:54` 未检查已采集的 `discards`；`ignore` 或未知仍允许分配，内核 `no_discard_passdown` 无法区分是否回收 thin 映射。`healthyPool + discards=ignore` 本机反例错误通过。
4. **P2，卷详情关联错误池。** `storage-development-plan-20261122.md:32` 要求来源、VG/thin-pool 与容量分别展示；`storage-milestones-20261122.md:173`（M05-02）要求已有 Incus 卷可查看。`StoragePoolDetails.vue:27` 仅按 VG 取首池；同 VG 有 A/B 两池时，打开 B 内卷却显示 A 的占用、健康和 discard。

正常七个 Go 包及 Web 五项通过；两项 overlay 反例失败，路径 `/tmp/quickstart-m05-spec-13f31c8/overlay.json`。未操作 VM、未修改生产代码；公开待测的未分配组合、snapshot/discard、重启及后续模块接入不计为本批虚假完成。未发现另行范围扩张。


Standards共1项P2，最严重为预检响应可导致核对页崩溃；Spec共2项P1、2项P2，最严重为扩容身份与转换范围的安全缺口。

对应修正在后续提交实施并另行限定复核；原审阅记录不改写为通过。
