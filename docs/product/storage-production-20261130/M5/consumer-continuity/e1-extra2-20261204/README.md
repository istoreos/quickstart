# E1 第二次授权追加轮：停止等待栈与资源预算

**最终：E1 主流程在 2 CPU/1 GiB 配置限定通过；原 512 MiB 强杀原因未解决。** 正常迁移11项、真实rsync部分中断14项、同目标显式续作11项、一次普通启动12项通过；15个原任务（含原失败任务）字节及状态保持。原根/目标FS UUID、原目录、128×2 MiB文件/硬链接/符号链接、容器内xattr及同容器/镜像保持，续作0格式化/0新卷。内核信号与pidfd记录交叉核实唯一实际rsync KILL，目标只有4/128个完整测试叶子时停止；正常停止没有强杀daemon。

| 独立分账 | 本轮实际结果 |
| --- | --- |
| 组件与资格 | 错误P1引用的只读拒绝保留；正确工件绑定续验11项、独立数据准备7项、基础资格15项 |
| 根与维护 | 原开启只读15项、两点/选点恢复16项、退出16项、原LV重新开启16项；4个业务请求触发新boot，0手动daemon启动 |
| 正常迁移 | 唯一原API创建1 GiB新目标、迁移/校验/原生启动11项；原生TERM到daemon退出约1.033秒，无daemon KILL |
| 真实复制故障 | 再创建1 GiB独立目标，一次真实非dry-run rsync由FD/意图/pidfd绑定，在部分数据落盘后STOP/KILL一次；14项及[内核交叉核实](kernel-copy-signal-readonly.json)通过，持久copying，未切换data-root |
| 显式续作 | 沿原源/目标/UUID签名resume一次，完成复制/校验/切换/原生启动；11项通过，原失败与正常任务保留，未创建或格式化文件系统 |
| 普通启动 | 仅一次额外普通reboot，12项通过；同根/15任务/3独立通用FS及准确Docker共享bind、配置/点/恢复/维护记录保持；SDK/guard/Web/native字节读回一致 |
| 最终只读 | 根anchor/原属性与根版本A、点后独立文件保留；正常/失败/续作三个原私有key分别定位原任务；外层boot/FS和旧R2/R3/R4 boot保持 |
| 本地 | Python28项（含复用原挂载/身份/等待接缝）及lab Go观察器2项通过；编译/diff检查。生产Go/guard/Web/native包未改，未重跑全量生产后端/前端/浏览器 |
| 未授予范围 | 原型0、完整A浏览器0、外层部署0；512 MiB故障原因/修复、最低内存与大并发、Incus配套使用方、新SDK重置/回写组合、M5.3/M5.4整项、ARM/物理盘/断电仍未验证 |

两次停止仅取得各一份基线Go栈；daemon已在约1.03/1.04秒退出，未能在TERM后一秒取得阻塞态栈。本轮无原生daemon强杀，不能把增加内存、提前完成网络夹具或增加观测直接当成旧故障原因/修复。旧场景本boot OOM计数也为0，不能把旧强杀说成已证实OOM。保留原5秒协议和保护，不为复现而压低资源或增加破坏循环。详见[最终范围](final-scope.json)、[资源实测](resource-summary.json)及各阶段review。

资源实测：业务阶段153次5秒宿主采样，可用内存最低13.28 GiB、SSD最低46.05 GiB；E1来宾采样最低可用645.4 MiB、OOM计数0。宿主一分钟负载短时最高10.09（8 CPU，负载不是CPU百分比）；已有35个历史QEMU仍持续运行。本轮验收结束后，按本任务work根、QEMU pidfile/exe/start ticks、所有打开的COW FD逐个核实，仅在宿主暂停这35个旧QEMU进程，当前rootqual5保持运行。保留RAM和COW、不释放RAM、不复制/删除镜像、不向来宾发信号或重启；这不等于离线一致性快照。宿主不支持pidfd（ENOSYS，首次尝试0信号），采用立即的PID/start/FD前后核对，过程见[计划](historical-host-pause-plan.json)与[实际清单](historical-host-pause.json)。之后两秒CPU忙碌采样3.6%，当前VM原boot保持；此调整发生在验收后，不能归因于它已通过的E1结果。

旧现场需要观察时，先用暂停清单核对对应PID/start ticks/exe/打开的镜像，再只CONT这一进程，核实原boot/原任务后继续只读检查。旧端口暂时不可用是宿主暂停，不应因此重启、重放业务或批量唤醒全部VM。测试机192.168.30.7和设计预览不在暂停清单。

下一M5.3 E2只读前置已完成：**Incus原生二进制确实存在**（incus6.0.6、旧lighthost0.3.0），但管理位置配套runtime.env、lighthost-incus及所有者接口未就绪，生产lighthost状态正确返回CanPlan=false/Ready=false、LIGHTHOST_RUNTIME_NOT_INSTALLED。没有安装、启动或修改Incus卷；不是“Incus未安装”。见[next-Incus-prerequisites-readonly.json](next-Incus-prerequisites-readonly.json)与[下一有限计划](../incus-next-gate-20261204.md)。

本地安全复核入口（仓库根，均不访问来宾业务）：

```sh
rtk proxy python3 scripts/ops/storage-consumer-package.test.py
rtk proxy python3 scripts/ops/storage-native-root.test.py
rtk proxy python3 scripts/ops/storage-e1-console.test.py
rtk proxy python3 scripts/ops/storage-consumer-boot.test.py
```

Go观察器测试从backend执行：

```sh
rtk proxy /var/cache/build-cache/run.sh -- env GOMAXPROCS=2 GOPROXY=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -p 2 ../scripts/ops/fixtures/docker-stop-stack.go ../scripts/ops/fixtures/docker-stop-stack_test.go
```

`storage-e1-traced-migration.py`、`storage-e1-copy-resume.py`、`storage-e1-copy-boot.py --phase request`及根prepare/enable/points/maintenance均是实际写入入口，已执行的本轮不能重新运行。原key/签名仅保留在私有/tmp回执；再次核对普通boot只用`storage-e1-copy-boot.py --phase observe --request`绑定原boot-request/review.json及已经记录的bootAfter，输出新独立观察目录，不再请求reboot。新资源分配必须通过工件→离线安装→包清单绑定以及宿主内存/SSD余量检查；第5资源追加标记不能用于第6资源。

以下保留本轮最初任务树和准备记录，以以上最终结果为准。

用户同意再追加一轮，要求合理利用测试服务器资源，避免资源过大导致死机。本轮只新建 rootqual5，保留原 VM/磁盘/任务/失败现场，外层只读。宿主 32 GiB/8 CPU，初始约 17 GiB 可用，SSD 47.6 GiB；已有 35 个保留 QEMU，RSS 合计 18.2 GiB（含共享页，不等于独占物理内存）。外层仅 2 GiB/约 1.6 GiB 可用，不在外层再叠加 VM 或构建。

新资源固定 2 CPU/1 GiB，与前轮 512 MiB 单列，不能仅凭资源变化宣布原生停止已修复。重任务并发为 1，Go 构建 GOMAXPROCS=2、-p 2、离线缓存，执行前核验 SSD。开始时预留宿主 5 GiB 可用和 SSD 29 GiB；每阶段前及运行中每 5 秒记录资源，低于宿主 4 GiB/SSD 25 GiB 时不安排下一写入阶段，当前已受理操作仅继续观察，不强杀 QEMU 或重放请求。资源账见 resource-budget.json 与 resource-samples.json。

有限顺序：有效单网卡夹具→组件/原有独立 Docker 迁移→实际根开启→两点/恢复/退出/原卷再开启→唯一正常迁移前置中的停止栈。正常前置通过才进入真实 rsync 中断/显式原流程续作和普通启动；来源、原型、VM、局部包和完整 A 分账。一次诊断修复轮，未知受理查询原键，不再分配第六资源。

排序后的待证方向：①关闭预算不足，若属正常关闭，TERM 后栈应落在正常关闭链；②RPC/容器关闭阻塞，栈和 shim/容器状态应指向具体等待；③挂载/namespace 阻塞，内核栈/FD 与调用栈应相符。捕获原生 TERM/KILL 时间线及 daemon 基线、TERM 后约一秒的原生 SIGUSR1 栈后才定位修复，不能盲目把 5 秒调大。采样使用 pidfd、原 boot/DMI/两块盘、daemon exe/start ticks，最多两次 SIGUSR1，不注入 TERM/KILL、不改原生停止代码。原始栈只保存私有文件，公开函数栈删除参数；隔离 trace 结束移除。

准备问题已保留：首次组件核对错误用了 P1 的 20261203 清单，实际固定 Q3 工件为 P2-extra1 的 20261203a，七项只读后拒绝，存储请求为零。已核对工件原始 native install 证明及其 packageReviewSHA256，只修正输入清单引用，同一 VM/PID/boot/COW，未更新或替换包。原 vm/review.json 和 components 失败保留，修正引用单列 vm-package-binding-continued.json。VM 工厂补上分配前“工件→离线安装→包清单”摘要绑定；真实旧 P1 反例回归通过，不放宽版本或字节核对。

单网卡夹具在任何存储操作前完成：eth0 为 NAT WAN，br-lan 无物理口且 bridge_empty=1，保留原 DHNS 虚拟端口；只向 NAT 控制端放行 SSH/Web。原网络/firewall 字节私有备份，用 UCI -t 原生提交和一次 reload，基础与当前有效字节一致；不禁用原生服务。沿用前轮网络规则，不增加产品交互或基础配置自动同步能力。

阶段结果以各自review.json及preparation-continued/interrupt/resume/boot-driver独立记录为准；完整支持范围以final-scope.json限定。
