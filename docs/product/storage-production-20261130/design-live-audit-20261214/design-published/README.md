# 11000 端口设计页首次发布核对（已由范围修正取代）

此报告记录首次发布当时的状态。它误将系统盘未分配空间一并锁定；当前版本及核对结果见[范围修正后的发布](../design-published-free-scope/README.md)。

按用户授权通过 `scripts/ui-design.sh stop`、`scripts/ui-design.sh start` 重建并发布本工作区的设计页。发布前 `/storage` 引用 `/assets/index-DPM4t_XY.js`；发布后 `http://192.168.9.19:11000/storage` 引用 `/assets/index-BGD4tSMi.js`，该资源返回 HTTP 200。`/health` 返回本工作区所有者、PID `10164` 和 `vue-design-built` 模式；构建完成于 2026-12-14。

[历史浏览器核对报告](report.json)由 [发布检查脚本](../../../../../scripts/ops/storage-design-publish-check.cjs)直接访问 11000 端口生成。当时错误地把 sda-free 视为受保护范围，导致它没有调整入口；普通 sdb1 的调整和整盘入口仍在。该历史结论已失效，以[修正后的核对](../design-published-free-scope/report.json)为准。保护分区截图：`protected-sda1.png`（历史产物，已清理）、普通分区截图：`ordinary-sdb1.png`（历史产物，已清理）。
