# GPT 容量与用途统一规划原型

用户已确认限定 GPT，并加入“带恢复点的文件存储（LVM）”。目标、任务树、逐项验收和三轮记录见 [实施记录](../../storage-unified-planning-execution-20261128.md)。原会议新增能力的范围与待办仍保留在 [提案](../../storage-unified-planning-proposal-20261128.md)。

只修改当前 worktree 的设计原型；生产页面、后端、RAID 协议及测试机均未改动。首页受保护组件保持原 blob。

## 人工体验

- [快捷创建](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sda-free)：点击“创建分区”，拖动容量，或点一半 / 全部；高级设置可改为 1 MiB 和精确数值。保留自动 / 手动目录及独立开机策略。
- [批量调整](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdd-free)：点击“调整整块硬盘”，完成示例准备检查。可连续添加分区，拖动预览边界或容量滑块，选不同用途；最终统一核对。普通 EXT4 完成后未挂载，再点击“挂载并使用”。
- [同盘保留其他用途](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdc-free)：快捷创建的“更多用途”或范围详情中的“其他存储用途”进入所选范围规划；其他区域不被视为空盘。
- [MBR 只读样例](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdd-free&table-scene=mbr)：创建不可用，说明 GPT 范围；不能通过修改分区表绕过。
- [LightHost 未安装](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdd-free&capability=no-lighthost)：新用途不显示 LightHost，已有池保留查看。

“带恢复点的文件存储”是新增系统文件卷用途。原型可以演示预算与归属，池 / 卷及恢复点页均标注真实后端待接入；不会把普通直连 EXT4 或 VG 本身当作具备文件卷恢复点的对象。

## 检查方式

启动仍使用仓库现有命令 `bash scripts/ui-design.sh start`。已运行的 5180 保持当前 worktree 所有权。

模型检查需使用 SSD 缓存入口，并按轮保存证据：

```bash
OUTPUT_DIR=docs/product/ui-design/storage-unified-planning-20261128/round-3 \
  /var/cache/build-cache/run.sh -- node docs/product/ui-design/storage-unified-planning-20261128/model-check.cjs
```

浏览器脚本使用 `/config/playwright-runner` 中的 Playwright，只允许 localhost:5180，禁止实际存储 API 及外部请求：

```bash
OUTPUT_DIR=docs/product/ui-design/storage-unified-planning-20261128/round-3 \
  node docs/product/ui-design/storage-unified-planning-20261128/review.cjs
```

`round-1` 保留初检问题，`round-2` 为修复后的结果，`round-3` 为最后检查。`round-3/harness-before-visible` 是手柄未滚入可见范围导致误命中其他控件的自动化记录，不作为最终通过证明。最终结果以第三轮根目录的 JSON、构建日志和截图为准。

## 后续实施仍需保留的边界

- MiB 示例计算不替代真实扇区、GPT 保留区域、设备 I/O 及能力预检。MBR / 扩展分区、启动标记写入不在本次范围。
- 新建 GPT 分区表的真实空盘资格沿已有后端另行验证；本轮不把未核实无表设备或整盘文件系统当作空盘。
- 批量不挂载需要后续后端契约同步；本轮只演示用户主动挂载的后续路径。
- 文件 LVM 卷的真实创建、挂载、扩容及恢复点仍需接入，不借用 Docker 或 LightHost 入口冒充支持。
- 共享、首次安装场景、快捷应用 / 视频及 OAF 事项已登记，未混入本次磁盘操作。

## 最终自检

第三轮完成：236 项浏览器断言、20 组模型检查、24 张截图通过；页面错误与真实 / 外部请求为 0。类型检查、设计构建及 diff 格式检查通过。详见 [验证来源](verification.json)。已更新 5180，刷新页面后可人工评审；生产与测试机未修改。
