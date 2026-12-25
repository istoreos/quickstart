# 自动挂载目录冲突：复现、修复与实装验收

用户在首页 SDB 未分配范围的“格式化并挂载”点击“核对方案”，收到 `MOUNT_TARGET_BUSY: 目标或子目录已有其他挂载`。已修复并部署 `2f285d2d` 到 192.168.30.7；Web 保持已确认的 `5f895151`，未改交互或接口契约。

后续按用户要求完成[职责与单元测试复查](code-quality/README.md)：提取私有来源解析函数，强化独立预期值和异常边界；保持接口及行为。重构 `45399118` 后按用户要求已部署30.7，运行进程字节/原生预检/页面36项4图及9项保全通过；详情见该复查记录末尾，Web不变。

## 原因与改动

库存中的空闲范围使用实际存在的整盘路径 `/dev/sdb`。原推荐接口直接把该路径交给既有 NAS 命名器，得到 `/mnt/vio3-0`；上次 H06 创建的 SDB2 已挂在这个目录。下一次创建再次推荐相同目录，预检正确拒绝。

后端现在从核实过的 GPT 表取得第一个可用分区编号，与实际编辑器共用 `nextNumber` 和 `plannedSource`，再调用原 NAS 命名器。当前编号为 3，因此推荐 `/mnt/vio3-3`，与计划中的 `/dev/sdb3` 一致。GPT 编号空洞、NVMe/MMC 的 p 分隔符沿用共用规则。已有整盘 EXT4 仍沿用原整盘命名；RAID、普通 EXT4、目录占用保护均未改。库存或布局变化仍由原预检及执行门禁核对，推荐本身不预留目录或写盘。

此前 H06 仅验证首次创建和成功结果，未继续验证“已有同盘挂载后再次推荐→预检”。这次补上真实服务调用链回归，避免仅测试命名函数而漏掉组合问题。

| 门禁 | 结果 | 证据与范围 |
| --- | --- | --- |
| 原生问题复现 | 两次相同错误 | [red r1](native-red-r1/review.json)、[red r2](native-red-r2/review.json)，0 apply，任务/fstab/挂载保持 |
| 排除错误保护规则 | 手动 `/mnt/vio3-3` 原生预检通过 | [控制组](manual-path-control.json)，未创建目录 |
| 领域红绿 | 共用 Recommend→Inspect→Preflight 调用链先红后绿 | 准确复现红：`regression-red-minimized.log`（历史产物，已清理）、绿：`regression-green.log`（历史产物，已清理）；4 种 GPT 设备/编号场景，空盘与已有整盘 EXT4、未知父资源；显式占用目录仍拒绝 |
| 后端测试 | 全量通过 | 完整 backend：`backend-full.log`（历史产物，已清理）；其后仅增加一条占用目录负向断言，无产品改动 |
| 并发回归 | storage、RAID、server race 通过 | race：`backend-race.log`（历史产物，已清理），包含最终新增的占用负向断言 |
| 配套部署 | 既有安装器、原全局 writer 锁下配套替换 | [安装记录](install-r1/review.json)、日志：`install-r1/install.log`（历史产物，已清理）；clean 源码二进制，40 个 Web 文件逐字节保持；仅 QuickStart 服务替换，0 系统重启 |
| 修复后原生接口 | 推荐 `/mnt/vio3-3` 且预检通过 | [green](native-green-r1/review.json)，128 MiB 只读计划，0 apply |
| 原生占用保护 | `/mnt/vio3-0` 仍拒绝 | [负向](occupied-path-green.json)，未卸载、未改现有挂载 |
| 已部署页面 | 36 项、4 图通过 | [browser r2](browser-r2/review.json)，桌面/手机×明暗，用户默认全部容量 15.74 GiB、开机挂载默认启用，原生最终方案、保留两分区、返回/取消/焦点及禁止写请求 |
| 独立保全 | 9 项通过 | [最终保全](final-preservation.json)：原 36 任务/配置字节、UUID/完整挂载、K1 文件/硬链接、监控语义和 boot 保持；SDB3 与新目录均未创建，写入锁已释放 |

最初 `regression-red.log` 的夹具缺内核范围元数据，先停在 readiness；补齐后 `regression-red-minimized.log` 才是准确复现用户错误的红证据。浏览器 r1 的原生预检已经成功，但脚本错误地要求默认策略显式返回 `autoMount=true`；既有契约省略表示启用，只有 false 显式返回。r2 按原契约核对，未改产品代码。失败记录均保留，没有扩大产品语义或放松保护。

## 重复验证命令

需另行建立临时私有会话；签名只在内存，会话、令牌不写报告。原生与浏览器脚本都是绑定本次 boot/库存的只读验收，不能作为跨机器通用写盘工具。

```sh
cd backend
/var/cache/build-cache/run.sh -- env -u GOROOT GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOMAXPROCS=2 /config/.local/share/mise/installs/go/1.26.11/bin/go test ./...
/var/cache/build-cache/run.sh -- env -u GOROOT GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOMAXPROCS=2 /config/.local/share/mise/installs/go/1.26.11/bin/go test -race -p 2 ./modules/storage/... ./modules/raid/... ./server
cd ..
python3 scripts/ops/storage-mount-naming-live.py --out <新的证据目录>
QS_UI_OUT=<新的浏览器证据目录> node scripts/ops/storage-mount-naming-ui.cjs
```

部署沿用 `scripts/ops/build-backend.sh` 与 `scripts/ops/install-candidate-remote.sh`，本次单次编排见 `scripts/ops/storage-mount-naming-install.py`。输出和缓存均在本机 SSD；没有 SDK 构建、VM 编译或压力测试。

本次没有替用户执行最终“创建并挂载”，也未重新格式化、卸载、迁移、创建卷或重启。用户刷新首页并重新打开弹窗后会获取新推荐；已打开的旧弹窗需关闭重开。当前验证不替代完整 A 人工评审或 V04 LightHost/Incus 依赖验收。
