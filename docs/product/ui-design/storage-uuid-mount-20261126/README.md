# 普通 EXT4 UUID 身份验收证据

最终结论以 `final/review.json`（整盘）、`partition-final/review.json`（分区）及对应截图为准。`ui/review.json` 记录真实用户盘被后端拒绝时首页按钮与原因一致，未点击执行。

`uuid-mount-go-tests.txt`、`uuid-mount-race.txt` 为全量 storage / RAID 回归及并发检查。

其余目录保留脚本调试过程，不能当成最终通过证明：

- `round1`、`round1-native`：VM 工具差异、签名 JSON 字符编码。
- `round2-native`：任务查询路径修正，`recovery.json` 记录已成功任务与安全清理。
- `final-native`、`acceptance`：浏览器语言、只读目录推荐 POST 白名单。
- `passed`：真实挂载与忙卸载已核对，脚本读取通用 task.error 而非失败 step.error，整体未通过。
- `verified`：接口正确拒绝重复 UUID；系统热插拔自动挂载干扰测试，`cleanup.json` 记录只清理自身资源。
- `partition`：前三个任务成功，最后提交遇到上一任务尚未释放锁；后续正常 API 卸载并清理，完整流程另测。

测试脚本只创建随机专用 Loop 镜像和随机 UUID，逐次核对 backing file；不卸载真实用户盘，不停应用。克隆实验临时禁用自身 UUID 的开机挂载项，隔离系统自动挂载。所有测试结束均移除自身配置、进程、设备、镜像及空目录。

生产实现、部署版本、业务边界见 [实施记录](../../storage-uuid-mount-implementation-20261126.md)。物理硬件验证未在本轮执行。
