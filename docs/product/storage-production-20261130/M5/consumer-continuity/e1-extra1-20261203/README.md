# E1授权追加一轮（2026-12-03启动，跨至12-04）

**本轮已停止，E1未通过。** 新VM的实际根开启、两点/选点恢复、退出及原LV重新开启均核实通过；正常迁移前置却在原生停止处失败。首次捕获实际TERM→5.075686秒→KILL dockerd，随后containerd亦被KILL，shim仍在；生产后端60秒等待后以DOCKER_STOP_NOT_CONFIRMED停止，未复制/校验/切换，不追加新的写入测试。见[最终分账](final-scope.json)、[7项只读保全](failure-preservation.json)、[完整信号](normal/native-signals.txt)及[38帧namespace/stack](normal/native-frames.json)。隔离trace完整无丢失、已移除，全局tracer保持。

| 分账 | 本轮实际结果 |
| --- | --- |
| 环境重读 | 外层已回旧版0.17.1-rc20261028-r2、普通EXT4根；本分支未部署。旧E1资源只读保留 |
| 新资源准备 | 仅rootqual4；原API建池/通用卷后首次迁移及第一次after-switch续作在native启动失败。网络夹具修正后的原after-switch续作9项通过，不重新复制/格式化，全部原任务保留 |
| 单网卡冷启动夹具 | 最终6项通过，明确物理WAN与无物理口LAN空桥，原配置私有备份；见[网络账](network-fixture.md)。之前LAN桥修正的局限和原UCI提交检查失败均保留 |
| 实际根与维护 | 基础资格15项；原开启只读续验15项、两点/选点恢复16项、退出16项、原LV重新开启16项。四个业务请求触发的新boot，0手动reboot；原FS UUID/文件/点后独立数据/同容器与镜像保持 |
| E1正常迁移前置 | 原API创建1 GiB新通用目标；128×2 MiB真实非零文件/硬链接/符号链接。唯一迁移73064be9501ed3430cd3494360a69b5a58a55e98f9b2bb6351e191eb40ad5922在停止步骤失败，持久blocked；目标空、data-root未切换 |
| 真正复制中断/续作 | **未执行、未通过**。本轮未启动rsync信号观察器，测试注入STOP/KILL为0；不可将原生服务KILL算成复制中断。普通迁移后boot也未验 |
| 本地 | 17项Python回归通过：资源授权9、NVMe身份/SSH等待5、串口帧3；只读等待修复保留原deadline和原任务，传输超时不再漏接。脚本编译、diff检查通过 |
| 原型/后端/Web/部署 | 本轮无新增产品交互、无Go/guard/Web/native包源码改动；无新Go/npm构建或完整A浏览器验收，外层0部署。旧包在线升级仍拒绝，Incus实样、新包重置/回写组合、M5.3/M5.4整项仍未完成 |

事实与原因边界：此前R2宿主和startdhns slave namespace共见同一merged挂载，仅为关联；此次正常停止真实强杀已证实，但仍不能证明R2就是这条原因，也没有捕获dockerd强杀前的Go等待栈。因而未加大超时、未改native停止协议、未杀shim或强制卸载。源128个文件、根关联/恢复点/恢复/维护/开启任务及配置字节保持，目标目录空且FS UUID不变；外层boot/根UUID、旧R2/R3 boot再读保持。新资源当前保留失败任务与仍存在的shim。

下一单轮的具体建议（**尚未授权、未执行**）：在新的同来源有效网络夹具中，围绕唯一一次原生停止，绑定dockerd PID/starttime，在TERM后、原生5秒KILL前使用Docker原生SIGUSR1采集Go等待栈，连同shim/容器PID、namespace、FD、内核信号时间线区分“正常关闭超过native预算”“RPC/容器关闭阻塞”“挂载/namespace等待”。[Docker官方方法](https://docs.docker.com/engine/daemon/logs/)说明SIGUSR1只输出栈并继续运行；必须由此确定所属接缝再做最小修复，不能仅把5改成更大数字。验收仍是一次正常迁移、真实rsync部分中断、显式原流程续作、同UUID/容器/文件和普通启动分别通过。所有旧失败VM不写、不重启、不卸载。后续资源授权不能复用本轮第4资源标记。

以下是本轮准备过程，按发生顺序保留，不能覆盖上述最终结果。

用户确认192.168.30.7已重置，要求重新只读核实环境并追加E1一轮。外层现在为0.17.1-rc20261028-r2、普通基础EXT4根；旧生产页面不代表本分支部署。原三个本地专属VM仍为原PID/boot/来源，旧E1失败现场只读保留。本轮仅新建rootqual4（28372/28380），新的追加标记只允许第4资源，不能借用于其他门禁或第5资源。原SDK/不可变来源保持。

有限顺序：①外层与保留资源只读、证明新工件/新资源；②原API重建独立Docker、受管根/两点恢复/退出及原卷重新开启后的匹配环境；③256 MiB真实负载与先前迁移状态，独立kernel signal事件及native namespace/FD证据；④仅在已核实原因时修复，在原流程复验真实copy中断、显式续作及普通启动。一次追加轮，不重放未知受理或旧失败效果，原型/本地/VM/浏览器/部署分账。

准备中断：首次默认Docker迁移已复制/校验/切换，但native启动失败；原 after-switch 续作亦失败。kernel trace实例68/68事件留存，显示启动期间dockerd等待containerd超时后主动SIGKILL containerd，不是stop_service的5秒强杀证据。测试网络lan指向eth0，而保留br-lan仅有不存在的eth1/eth2/dheth0，OAFD持续报缺桥，模块请求与aufs探测重叠。

仅在新rootqual4保存原网络字节到私有/tmp后，由原生UCI使br-lan绑定eth0，保持10.0.2.15/默认NAT路由；原Docker、fstab、handoff及卷登记摘要未变。native网络reload一次，不重启。修正夹具后的原after-switch续作9项通过，不复制/建卷/格式化，全部旧成功/失败任务字节保持。这只是有效测试网络下的准备结果，尚不证明原E1遗留merged原因已解决。

保留rootqual2只读发现同一merged superblock/共享组在宿主及startdhns slave namespace均存在，尚不据此卸载或停止DNS服务。新资源后续观察使用独立trace instance，过滤TERM/KILL及native exec/exit，读取已知进程namespace/stack和相关mount；不改全局tracer、生产Docker init或超时，不替换rsync；每段结束关闭并移除仅本段新建的instance。
