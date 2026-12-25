# 根沙箱固件接缝

本目录是固件构建输入与独立 VM 产物工具，不是在线安装器。不能直接在运行中的 `/`、`/rom`、`/overlay` 使用。现有测试机普通 EXT4 沙箱禁止覆盖；受管LV开启已由生产签名API及专属VM验证，须分别核实当前管理运行时和不可变固件资格。

`root-sandbox-stage.py` 只接收带 `.qs-firmware-owned` 标记的离线固件目录，以及明确构建的静态 guard 和 thin_check。`mount_root` 必须与 iStoreOS 24.10 已核实版本的 SHA256 `e0035736317e79d4f5f884eb6e997973eb939c25d5ed1ee26ac0a98fb3fd2ccb` 完全一致；修改后的文件不能重复套补丁。重新构建从原始文件开始。额外的 `!ventoy` 目录不是内核版本。固件清单绑定确切内核和七个启动依赖，运行期只从只读 SquashFS 核对，不从根 upper 的替换文件判断启动能力。

新单程序固件必须使用 `--quickstart <静态 quickstart 二进制> --root-commit --storage-internal` 生成 v7 清单，启动脚本调用 `/usr/sbin/quickstart storage-internal ...`；清单校验同一 ROM 中的主程序。v6 的 `storage-guard` 启动路径已停用，工具会在写入前拒绝构建。`--guard` 只用于 v1–v5 历史构建流程；在线软件包升级不会赋予旧固件新的启动资格。

接缝顺序：原生 LVM preinit → 原生基础 overlay 挂载 → `root-sandbox-prepare` → 原生 OverlayFS 建立 → `root-sandbox-bind` → pivot → ROM 中的 `root-sandbox-verify`。无受管关联时退出码 10，保留原生 extroot 行为；有关联但未通过核实时不重放旧 extroot 或 reset/commit 标记。失败后观察到基础根不能记为“开启成功”，也不承诺所有业务自动回滚。脚本没有修改 Docker、LightHost 或 Incus 的 init 文件。

沙箱关联固定为 `/overlay/upper/etc/quickstart/sandbox/root.json`。卷仍为 generic，保留其原池、LV UUID 与未来 FS UUID。实际来源/VG/thin-pool/LV/EXT4 使用现有库存与 LVM 身份核对；挂载复用现有固定句柄 EXT4 校验。卷内私有 marker 绑定 VG/LV/FS，不绑定某一次任务，以免后续维护任务使同一卷的标记失效。关联本身不等于已启动。

`root-sandbox-bind` 在 pivot 前把全局 `/etc/quickstart/storage` 绑定到基础区对应目录，任务与卷登记不随根恢复点倒退。只有新 boot ID、实际根 upper/work、精确 LV/FS、完整 EXT4 挂载、外部控制目录和固件身份均核实，才可更新关联为 active；所属业务仍须通过 execution 的重启对账结束原任务。

`compose-sandbox-lab.py` 只为本任务新建的、可销毁 VM 生成另一份镜像。输入必须是普通文件，输出必须位于独立所有权目录且不存在。原固件 ROM 区约 256 MiB、已有内容约 253.8 MiB；最终包 267,460,608 字节，仍可容纳。只替换副本中的 ROM payload，不移动或调整分区；逐字节区间摘要核对所有 ROM 以外内容、原 GPT、基础 EXT4 与引导分区。源镜像 GPT 后的填充必须为零，原镜像不变。不能把它当作生产磁盘分区调整接口。

验证命令（Go 需先按 SSD skill 使用构建缓存）：

```sh
python3 scripts/firmware/diskman-mountinfo-stage.test.py
python3 scripts/firmware/root-sandbox-stage.test.py
python3 scripts/firmware/compose-sandbox-lab.test.py
/var/cache/build-cache/run.sh -- go test ./modules/storage/sandboxboot ./modules/storage/inventory ./internal/storageguard
```

`diskman-mountinfo-stage.py --root <离线固件树>` 是 DiskMan 0.2.18_beta 的
显式固件集成接缝。QuickStart 使用固定块设备 FD 挂载时，`mount` 的展示来源可能是
`/proc/self/fd/N`；该接缝保留固定 FD 安全性，让 DiskMan 改用
`/proc/self/mountinfo` 的 major:minor 判断分区是否已挂载。脚本只接受已知源码形态、
原子替换且可重复执行；它不会在线修改运行中的路由器，也不会由 QuickStart 服务在
启动时改写其他软件包文件。DiskMan 包升级后必须先让源码兼容测试重新通过。

打包还须保留 `/dev/console` 的字符设备类型，不能把独立 fakeroot 会话遗留的普通占位文件打入 ROM。打包后重新读取清单及每个依赖的实际字节，并核对设备节点。目录暂存或包摘要通过均不等于真实冷启动、根 LV 开启或恢复点已通过。


2026-12-01 F3d：stage 的 `--root-restore` 仅在新离线产物中生成 version=2 清单，绑定新 guard 的外部恢复意图启动保护；默认仍为 version=1，旧开启/创建/删除协议保持。version=2 当前不等于公共恢复 API 已开放；新增窄 owner 只在已核实原 awaiting-reboot 任务、可用点、基础身份、实际未挂载及新启动时恢复同一原卷，写前/后采样、同步与完整读回，不走 merge；写入中断、错误/缺失关联、原任务/点/基础不匹配不会落入 legacy extroot。`root-restore.json` 在基础控制区，库存仅增加保护性占用，状态不明暂停应用存储修改。真实预根/冷启动与恢复仍须后续专属门禁，不能更新已通过 VM 的 ROM 或篡改旧关联来冒称升级通过。

2026-12-03 Q3：`native-package-image.py`在新的固定来源树使用原生offline opkg安装锁定SDK四包，原配置仅在核实为维护者默认值时按native策略更新，定制/未知在安装前拒绝；不用于在线安装。`native-root-artifact.py`复用v5 stage/七文件manifest，打包后逐项核对包控制文件/运行字节/console，原GPT不变；只在新空白基础FS中预制初始代次及私有实验配置。v5 stage为既有静态thin toolbox增加相对入口`thin_metadata_size -> thin_check`，与七文件中的原thin_check完全同字节；入口冲突写前拒绝，v1–v4不变。新入口由ROM摘要及实际调用另核实，未改旧manifest/schema。新fakeroot会话避免opkg inode重用造成文件类型误判；1 MiB块ROM255332352字节在原分区内，并已由原6.6.144内核实际启动。四包native安装/真实根开启/恢复点恢复/退出/原卷重新开启及独立Docker在新VM限定通过，详见[Q3分账](../../docs/product/storage-production-20261130/M5/consumer-continuity/root-package/q3/README.md)。旧包在线升级仍安全拒绝，不据新镜像结果改写旧现场或承诺ARM/物理盘支持。
