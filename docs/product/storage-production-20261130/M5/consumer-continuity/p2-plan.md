# P2/P3 待执行的有限原生使用方门禁

此为P1 SDK第2轮时制定的初始有限计划。最新P1构建/解包限定通过、P2第三轮因找回任务后的旧错误未清而停止，见[P2最终分账](p2/final-scope.json)。P2/P3沿原三轮上限，失败任务/镜像保留，不重放未知受理。

| 流程 | 复用入口 | 真实断言 |
| --- | --- | --- |
| 新专属VM包安装 | 已验证固件来源的新COW，正式SDK四包与opkg原生安装 | 只绑定新PID/端口/boot/两空白NVMe；包元数据/进程/ELF/Web/service/guard/原block-mount路径与已解包字节一致，已有VM不更新 |
| 通用卷与挂载 | 原lvm/plans、layout/apply及通用卷阶段 | 未格式化卷/EXT4/挂载/使用方分别读回；Docker只接收已核实普通EXT4，卷UUID/文件/目录保持 |
| Docker迁移与续作 | 原dockerapp、StorageDockerHandoff与docker/* | 真实原生daemon/容器/文件，新目标实际切换且源数据保留；未知受理只查原任务，复制/配置部分失败只续未完阶段，配置差异停止 |
| Incus边界 | 原hostapp与库存owner | 不改Incus内部卷，通用入口保留所属模块拒绝；没有可信原生样本时明确未验证 |
| 冷启动 | 原procd/containerd/dockerd，无QS服务钩子 | 真实新boot、同一容器/镜像/数据/UUID、原生补丁标识与安全能力保持，无手动补start；其它NoMount卷未自动挂载 |
| 根维护后的使用方配置 | 原sandboxapp/recovery及dockerapp配置核验 | 现有reset专门比较fstab，Docker GuardCheck/GuardReady仅显式QS启动调用。技术方案已要求根恢复后的服务核对外部数据绑定（storage-sandbox-lvm-design-20261130.md:156）；必须单独观测原生启动与当前外部引用，文件仍在不算连续性。此项尚无新原生结论，不改恢复/重置语义；若需要新增交互，先原型供人工确认 |

P1测试包不等于只读固件RootRuntime资格。旧正常/部分根、外层192.168.30.7、原三轮GPT/MBR现场均保持。原生NTFS/exFAT、ARM、其它资源矩阵及物理盘继续未验证。

VM准备复用现有`storage-gpt-batch-vm.py`的固定来源哈希、只读父镜像、新建COW、空闲端口及QEMU FD核对，新增显式`--milestone consumer`而不重复实现业务。只接受1–3轮且要求`--packages-review`为实际通过的P1四包解包账；使用新`m5-consumer-rN-20261203`目录、27372/27380起独立端口、QS-M5-CONSUMER身份、8GiB/2GiB两空盘。无P1结果时在分配目录/磁盘前停止，不借旧VM或旧安装证明跳过前置。实际三轮VM及各自结果见p2目录；未擅自放开第4轮入口。
