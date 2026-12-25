# 统一分区规划原型 UP01—UP05

仅内存交互，未部署测试机。当前 worktree 占用 5180；刷新浏览器获取新构建。

## 人工检查入口

- [首页](http://192.168.98.2:5180/?presentation=1&identity-scene=a)：磁盘信息 → SDA 右侧更多 → 未分配空间 → 创建分区，全程留在首页抽屉。
- [新盘](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sdd-free)：创建分区 → 默认 1 项全部 → 选择 2/3 项 → 拖动相邻边界 → 核对应用 → 挂载这些分区。
- [系统剩余空间](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sda-free)：创建多个普通分区，系统保护区不变。
- [已有池旁的空闲范围](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sdc-free)：只规划所选 96 GiB，不改原文件或池。
- [系统普通旁分区](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=system-spare&part=sda3)：更多操作 → 格式化 / 重新规划用途；后者先显式安排删除，再创建新分区。
- [已挂载普通旁分区](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=system-spare&part=sda4)：调整时先卸载与核实占用；退出不自动挂回。
- 无 LightHost：给新盘链接加 `&capability=no-lighthost`；无 LVM：`&capability=no-lvm`；无 EXT4：`&capability=no-ext4`。
- 非 GPT：给新盘链接加 `&table-scene=mbr` 或 `unknown`，只能查看。
- 异常演示：`&editor-case=unmount-failed|busy|unknown|format-failed|acceptance-unknown`；卸载失败应使用已挂载普通分区入口。

## 核心约定

1. 同一抽屉负责概览、规划、核对、执行结果与挂载；不因入口不同自动跳页。外部模块跳转由用户主动选择。
2. 普通模式默认 1 个完整 EXT4 分区；数量生成初始均分。手工编辑后新增优先用空闲，不足则选择来源；减少后仅新建草稿自动向前排列、容量不变，空闲留在末尾；全部移除仍可撤销。
3. LVM / 混合模式的推荐生成布局，不再进入另一套向导；管理归属在创建前确定。LightHost VG 与系统 VG 分离，不提供对已有池的直接归属切换。
4. 带恢复点文件用途对应系统池内文件卷。分区数量、池预算与卷容量分开；真实后端待接入，不伪造挂载或恢复点。
5. 新建/格式化普通分区后未挂载；原处主动设置单项或批量挂载，自动目录与开机策略独立。保留已有文件的挂载不要求重新格式化。
6. 卸载已发生即是独立事实；放弃草稿不自动挂回。部分执行失败保留已完成事实，受理未知暂停重复提交。

## 检查命令

在仓库根目录，模型检查使用 SSD 缓存：

```bash
rtk proxy /var/cache/build-cache/run.sh -- node docs/product/ui-design/storage-planning-up-20261128/model.cjs
rtk proxy node docs/product/ui-design/storage-planning-up-20261128/review.cjs
```

用 `OUTPUT_DIR` 指定新一轮证据目录，避免覆盖。`up01.cjs`—`up04.cjs` 是阶段实施时的针对性检查，后续入口精简后以最终 `review.cjs` 为完整验收；阶段脚本不保证永久兼容后续控件。

## 边界与后续生产接入

- 所有 geometry 是整数 MiB 示例；生产必须按扇区、设备 I/O、GPT 元数据和真实最小容量重新预检。示例 GPT 表按 128 个新建项设界限，不代表探测到了真实表槽位。
- 空盘样本明确带 GPT；未知/无表并不视为空白盘。真实空白盘 GPT 初始化仍需生产资格核实，不能绕过未知结构保护。
- LVM 文件卷创建与恢复点为待接入能力。LightHost 安装、运行、接收就绪需分别核实，不能把隐藏选项等同已完成主机接入。
- 单项/批量未挂载结果、独立开机策略、目录命名、身份锁和任务查询需后续同步生产契约，本轮没有修改生产协议。
- MBR 写入、扩展/逻辑分区、启动标记修改、向已有池加 PV、已有分区移动/缩容、沙箱仍不在范围。其他文件系统沿用其明确支持状态，不因统一规划声称已支持新功能。
- RAID 既有专属管理与请求保持；通用分区规划不接管阵列或成员。

最终结果见 [执行记录](../../storage-planning-up-execution-20261128.md)。
