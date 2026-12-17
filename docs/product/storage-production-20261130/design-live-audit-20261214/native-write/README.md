# 专用虚拟机实写验收

用户确认 `root@192.168.30.7` 的数据盘可格式化、重新分区。执行前核对根目录来自 `overlayfs:/overlay`、系统盘为 sdb、目标 sda 为 16 GiB；未向 sdb、受管 sdc 或仍有业务数据的 sdd 提交写入。浏览器仅放行预先核对范围的单次签名应用请求。

| 场景 | 真实操作与核对 | 结果 |
| --- | --- | --- |
| 已挂载分区卸载 | sda1 同页勾选后点击“卸载并检查”；原任务 `50d7abde…` | 后台任务及全部步骤成功，内核卸载 sda1；EXT4 仍在。[任务回读](mount-unmount-task-reconciliation.json) |
| 保留文件重新挂载 | sda1 选择“沿用原目录”，核对并确认；原任务 `cf0192cd…` | 后台任务及全部步骤成功，重新挂载原目录；标记文件在随后清空测试盘前校验哈希一致。两个原始浏览器脚本报告因轮询脚本超时标记为中止，以独立任务回读及当时的内核状态为准：[卸载脚本](unmount-sda1-harness.json)、[挂载脚本](mount-sda1-harness.json)。 |
| 定向格式化 | sda2 进入“调整此分区”→安排格式化→核对范围→输入 `sda` 并确认备份；任务 `56b78597…` | 任务成功，EXT4 UUID 从 `4812776c-468e-44d5-9ac3-7a33272c5e33` 变为 `d0d6d3a3-91f3-4f90-b773-c1410aa01d9a`；sda1、sda3 当时仍保持挂载。核对页：`format-sda2-review.png`（历史产物，已清理）、[报告](format-sda2.json) |
| 真实空盘规划 | 在测试机上卸载 sda1/sda3，用 `parted` 将 sda 准备为空白 GPT；产品界面自动生成单分区草稿 | 核对页明确显示旧 EXT4 残留签名、覆盖范围及输入硬盘名确认。草稿：`blank-plan.png`（历史产物，已清理）、核对：`blank-review.png`（历史产物，已清理）、[只读检查](blank-inspect.json) |
| 空盘实际应用 | 经界面提交新建 `/dev/sda1` 的签名计划；任务 `1bc7cece…` | 任务及十个步骤成功，真实 GPT 分区和 EXT4 UUID `b5ee08d7-6965-4615-bb80-d86122e51285` 已读回；重新进入页面显示“1 个分区 · 0 个已挂载”。[应用报告](blank-apply.json)、应用后界面：`post-create-overview.png`（历史产物，已清理） |
| 整盘双分区重排 | 从整盘入口检查现有 sda1，二次确认释放全部，改为两个约 8 GiB 的普通文件分区；任务 `ea825ad9…` | 核对页列出一次删除、两次新建及预计挂载目录；任务 15 个步骤全部成功。新 sda1、sda2 都是 EXT4，并分别挂载在 `/mnt/vio3-1`、`/mnt/vio3-2`。草稿：`replan-plan.png`（历史产物，已清理）、核对：`replan-review.png`（历史产物，已清理）、[应用报告](replan-apply.json)、应用后界面：`post-replan-overview.png`（历史产物，已清理） |

格式化、空盘和整盘重排的首次提交尝试都被本地测试脚本的异步等待或过严断言挡住；每次都经任务列表和磁盘状态确认没有后台写入，才修正脚本并提交。最终通过的浏览器报告中 `blocked`、`errors` 为空。脚本在 [分区实写](../../../../../scripts/ops/storage-design-native-write.cjs)与[空盘及整盘实写](../../../../../scripts/ops/storage-design-native-blank.cjs)。幂等键仅保存在 `/tmp` 的私有文件，未纳入证据目录。

本次未注入内核或电源故障，失败恢复不能由成功路径推断为已通过。当前测试盘 sda 有两个新建、已挂载的 EXT4 分区，之前的 sda1 标记文件随空盘重建被清除。
