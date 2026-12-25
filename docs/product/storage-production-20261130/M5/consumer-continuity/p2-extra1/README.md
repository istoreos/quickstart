# P2授权追加一轮通过；P3普通启动限定通过

用户在P2三轮停止账后授权一次追加。旧R1/R2/R3和全部旧VM保留；本轮新consumer round4仅由显式授权参数准入，没有开放round5。

| 分账 | 实施与验收 | 结果 |
| --- | --- | --- |
| U1本地 | 真实Vue setup/apply/found的丢响应→原任务确认红/绿；明确拒绝及新的读取错误保留 | 组件3场景、存储前端180项、类型检查、Go api/cmd/server、传输3项通过；领域与6包race沿用f81977a5/P1，未重复计数 |
| U1构建 | SSD release保留原3架构/flags，manifest与40项Web资产；未发布测试版本0.18.1-test20261203a | runtime源码51a885cd，归档SHA见runtime-input.json；构建不等于ARM实机 |
| U2 SDK | 隔离builder提交648db66及新BuildID quickstart-storage-x64-ipk-20261203-p2-extra1，固定SDK/六feed/补丁；四包解包核对 | builder26项、preflight/release/deploy/verify、SDK/fetch及4包/4项字节检查通过；nas 5ae6164未变，两个旧builder current未改；无公开发布 |
| U2新VM包 | 新专属COW，DMI QS-M5-CONSUMER-20261203，SSH27672/HTTP27680；严格四包原生安装、服务/Unix gateway/guard/hook/native Docker读回 | 15项通过。仅新COW的已知旧Docker hold与历史失效登记有显式SHA前置及原字节存档，不提供生产忽略入口；原生block-mount卸载/overlay入口，逻辑Store控制字节保持，未手动补mount |
| U2生产通用卷 | 实际三初始化方式、后续格式化/挂载、未知受理只找原键；桌面/手机明暗、返回/焦点/32秒真实后台刷新 | 20项/13图通过；6个新通用任务，原始卷仍无文件系统，不以预留fsUUID冒充已格式化 |
| U2生产Docker | 手机实际一次迁移，丢失受理响应；原键/同一任务/一次apply/pending清空及过期alert消失联合断言 | 10项/5图通过。真实原容器/image、源目标文件/硬链接/权限/属主/xattr保留；accepted-mobile-dark截图已人工复核。原键仅在/tmp私有文件，报告只记保存成功 |
| U3/P3普通boot | U2通过后仅一次reboot；观察同一新boot，原生启动同一容器，未手动start | 第3轮只读观察14项通过，另有9项观察器回归；R1/R2失败账保留。详见../p3-boot-observe-r3/review.json及下文 |

产品最小修复仅StorageDockerHandoff的found回调清除旧error；共用clearPending不清错，避免抹掉明确后端拒绝。原提交51a885cd已完成，部署资产与该提交一致。SDK未修改原生Docker init，原生补丁标识仍为41ca978-qs-native-backoff1；QuickStart不增加Docker服务hook。

## P3轮次与证据

[p3-boot-request-r1/review.json](../p3-boot-request-r1/review.json)持久记录一次reboot，旧boot d695ac55-8e3a-4ea0-8ddf-267c70ce1ad2，新boot be465acb-a414-4c2c-bd55-39a05cd8e992。以下观察都属于这一次启动，没有再次请求重启、重放迁移或补start。

1. R1六项通过后，观察器按单一挂载路径选择FS而StopIteration。真实记录证明同一253:4设备在卷根及/docker有共享绑定，文件系统UUID/LV未变。[真实库存](../p3-boot-observe-r1/inventory-diagnosis.json)保留；回归先复现AssertionError，修正只认可配置精确路径、同设备、/docker根、ext4和shared标记，未知附加挂载仍拒绝。
2. R2七项通过后，原始卷被观察器误按已有文件系统检查。领域协议为ready+initialization=raw，fsUUID预留不证明实际格式化；卷实际无FS/挂载。[真实库存](../p3-boot-observe-r2/inventory-diagnosis.json)及[原始LV](../p3-boot-observe-r2/raw-lv-readonly.json)保留；回归先红后绿。一次只读诊断打印省略的filesystem字段时KeyError，JSON已保存，未产生写入或重启。
3. R3绑定此前确切新boot；14项通过：同容器原生启动、SDK字节、Docker驱动/data-root/安全选项/补丁标识、原handoff ready、目标及源FS UUID/挂载、5个新通用卷身份及NoMount、源目标文件、容器内部内容/符号链接/xattr、完整fstab/使用方登记/历史/base-generation、9个原任务字节及GET成功状态。

观察器修正不改变生产Go/guard/init、挂载配置或写入保护。9项本地测试使用真实采样及实际CLI，覆盖共享绑定正例、外设备/异根/非共享/非ext4/未知挂载拒绝、raw无FS、已格式化卷丢FS、raw意外挂载拒绝、SSH未就绪/异盘/根关联和续验boot变化拒绝。无需重复Go/npm构建。

## 仍未通过的范围

P2本轮新包正常迁移及未知受理、P3普通boot限定通过，不能计为完整M5.3或完整A。根固件Runtime资格、新包Incus内部卷实样、真实Docker复制中断续作、根恢复后外部引用仍分别待验；M5.4完整A及外层部署、ARM运行、物理盘/物理断电也未通过。Incus来源不可用有明确库存状态，不虚构其内部卷验证。根内嵌Docker层仍ROOT_COMMIT_NESTED_OVERLAY_UNSUPPORTED。

所有旧正常/部分根、原始镜像、外层192.168.30.7和之前consumer VM均未改。本轮未推送、未合并主树、未公开发布。后续先只读核对包运行资格和当前A矩阵，再建立相应独立有限门禁；不借本轮结果开放未知能力。
