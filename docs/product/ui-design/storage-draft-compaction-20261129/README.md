# 新建草稿移除后向前排列

2026-11-29，仅 5180 内存原型。保留现有 A 版外观、GPT 范围、统一抽屉、已有分区和 LVM 管理归属。

## 人工复现

[打开截图对应的 SDB 空闲范围](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sdb-free)，刷新后：

1. 创建分区 → LVM / 混合存储 → LightHost 与应用。
2. 普通分区、系统管理 LVM 分别减少至 0。
3. 新的 LightHost 草稿向前排列到该 32 GiB 范围的起点，约 10.67 GiB 容量不变，约 21.33 GiB 空闲位于末尾。已有 32/64 GiB 不动。
4. 点选尾部未分配：可以添加普通分区，或用于最后一个新分区。也可以选中最后草稿后点击“使用全部”。每次变化可撤销。
5. 将最后一个 LightHost 也设为 0，仍可以“撤销上一步”恢复。

其他入口：[空盘](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sdd-free)、[系统剩余范围](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sda-free)、[有对齐余量的 USB 示例](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=physical&part=sda-free)。

## 检查

仓库根目录执行，使用 `OUTPUT_DIR` 保存新的证据目录，避免覆盖已有结果。

```bash
rtk proxy /var/cache/build-cache/run.sh -- node docs/product/ui-design/storage-draft-compaction-20261129/model.cjs
rtk proxy node docs/product/ui-design/storage-draft-compaction-20261129/review.cjs
```

- `round-1`：首轮模型发现负零表示差异，原始失败保留。
- `round-2`：13 组模型、148 项专项浏览器断言通过；人工走查发现全部移除后的撤销入口缺失。
- `round-3`：补齐空方案撤销和对齐保留文案后，13 组模型、160 项专项浏览器断言及 16 张截图通过。
- `up-regression-final`：11 组统一规划模型检查，更新了旧“中间留洞”的预期。
- `safety-regression-final`：20 组既有保护、占用、身份、能力、失败及受理未知检查。
- `full-up-regression-final`：最终完整交互回归结果。

## 边界

自动重排只处理受影响连续范围中的未应用新建草稿，保留其容量、用途和草稿身份。不移动已有分区，不跨范围搬动，不把新 LVM 空间并入已有 VG。不同对齐粒度可能产生少量必要余量，图中有保留说明；容量与真实预检仍以未来生产契约为准。

本轮没有部署测试机，没有提交、推送或真实写盘；LVM 文件卷等未接入能力保持原状态。

[任务树与验收](../../storage-draft-compaction-execution-20261129.md)
