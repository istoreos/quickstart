# F4a 退出与原卷重新开启：生产证据

仅新建的专属 2 核/512 MiB VM：DMI `QS-M4-MAINT-20261201`，SSH24572/HTTP24580。NVMe 完整原始序列号为 `QS-M4-MAINT-ROOT    `（20 字节、末尾四个空格）；sysfs 规范身份为 `QS-M4-MAINT-ROOT`。没有使用前缀匹配。旧正常恢复/清理 VM、部分恢复 R3、已关机 R2 及外层192.168.30.7均未改。

## 需求、实现与验收边界

| 已确认 A 流程 | 生产实现 | 可核实结果 |
| --- | --- | --- |
| 更多维护→退出→独立确认→重启→停止 | `sandbox/maintenance/plans/`、`apply/`；独立维护意图与任务，沿用 execution、主机 lease、签名预检与 ReconcileReboot | 当前根、完整源、原开启任务、当前 boot、外部控制及点历史摘要绑定；确认前零写，实际新 boot 为原基础且原卷所有挂载释放后才成功 |
| 停止→重新开启原卷→独立确认→重启 | 同一维护协议的 reenter；不转调失败初始化 resume | 原 RootStore.TaskID、LV/FS UUID、pool、初始 boot 与原开启历史不变；不初始化、不格式化、不复制；ROM v2 实际原 LV 根启动才成功 |
| 未知受理/并发/重启/部分控制写失败 | 同键返回原任务；浏览器 sessionStorage 保存原键，查询沿用原绑定；外部意图 CAS，requested→armed→done/failed | 不重发危险步骤；事实未知保持 waiting；RootStore 保存成功而 intent arm 失败时停止，不重启、不回滚、不重放；失败只核对原任务 |
| 两入口、两尺寸、明暗及返回 | 首页/高级共用 StorageSandboxMaintenance；主内容/点行保留 DOM | 目标、确认文案、返回焦点与滚动、后台刷新、标题及滚动锁；停止态原点只读显示，尚未开放删除/解除关联/重置/回写 |

维护运行时接口只包含资格核验、实际观察和重启，没有格式化、挂载或复制方法。保护声明即使 RootStore 丢失也保留原 LV/FS；未知意图不降级为空闲。GET 不对账、不改控制、不访问停止根的文件系统；显示不授予写权限。原型没有新增语义，本轮未重算原型720项/72图。

## 本地测试账

- `domain-r2.log`、`domain-race.log`、`fault-race-r1.log`：领域与并发、同键、manager 重建、未知新 boot、部分持久化、冻结前置通过。
- `api-status-domain-race-r1.log`：sandboxapp/sandboxboot/inventory/recovery/execution/writeguard/storage 七包 race 通过；严格 JSON/动作/原对象/角色权限及缺缓存停止态投影覆盖。
- `backend-full-r2.log`：storage/RAID/server/backend/guard/lab/service/NAS 回归通过。之后仅补充状态提示文本，最终二进制已重建；不将早期回归表述为对该文本字节的重新运行。
- `web-tests-r2.log`：163项通过（严格客户端、真实组件未知受理/取消/资格改变/存储失败/后台更新及旧业务）；`web-types-final.log`、`web-build-r1.log` 类型与 es2015 生产构建通过。
- 所有 npm/Go 命令使用 SSD wrapper，命令 JSON 与日志同目录；最终产物在 SSD 的 work/bin、maintenance-web-r1，证据留持久仓库。没有将 node_modules 或源码迁移到缓存。

失败不覆盖：domain-r1 因 ReconcileReboot 内重入同一个 manager.Peek 死锁，保留实际栈，改为同一可信任务目录的独立原子只读 Peek 后通过。backend-full-r1 在并发编辑未完成时启动，编译遇尚未写入的 Maintenance 字段；代码稳定后 R2 通过，后续禁止边改 Go 边构建。web-tests-r1 为155项阶段性通过，最终为163项，不相加。

## 新环境与部署账

`vm-start-r1` 在启动前被 UNIX socket 路径长度拒绝，旧镜像保留；R2使用短socket。冷启动首次断言误把 lsblk 原始20字节序列号当作 trimmed 值，保留 identity-diagnosis，按完整实际字段只读续验11项通过，没有重建或重启来隐藏失败。创建一个自有池和两个 raw 卷；独立数据卷在开启前完成原 EXT4/自动挂载配置，随后原根复制保留该配置。

部署R1在停止服务/替换前被共享 `/www/luci-static` 组可写拒绝；错误编排曾随后调用资源脚本，但在只读GET404停止，零计划/任务/资源。现在 prepare/enable 强制核实精确候选 backend、guard、Web 字节。权限预检R2误猜2775，实际775，任何 chmod/部署前停止；R3精确核实 root/无链接，只将该自有目录775改755后标准部署通过。没有全局放宽信任条件。该部署门禁三轮内通过。

候选及 SHA 见 `candidate-artifacts-r1.json`：backend `e53b62b5…`、guard `2e708b56…`、Web index `407016d6…`（asset e922091282bc）。原 ROM/FWID `6e3bbe80…` 不变，旧 v2 固件已能拒绝 exited 根并实际回到基础系统。所有真实写入仅在上述新 VM。

## 实际结果账

- `enable-outcome-r1`：原始开启15项通过；原开启任务 `096b09f9…`，原 LV `CmDjB1-9h6D-439C-hJSJ-X3CZ-t374-XR7oMi`，EXT4 `40407275-326d-484e-b646-161b6716ac48`。维护不重绑该归属。
- `base-data-r1`、`running-data-r1`：独立哨兵及原根文件/硬链接、两条真实 qualified 点准备通过；每项操作仅一次 apply。文件640、0:0，原生 inode/nlink 与文件/配置/历史/ROM SHA 可对照。
- `native-exit-r1`→`native-exit-outcome-r1`：仅一次 apply，调用方故意丢弃已解析响应（不是网络中断）；原键只读续查12项通过。新 boot `5b1f3922…`，原卷完全卸载，基础系统运行；原开启历史/点/卷登记/fstab/ROM与独立文件保持。
- `native-reenter-r1`→`native-reenter-outcome-r1`：同样仅一次 apply，13项通过；新 boot `9e1c3c8f…`，原根只挂于 `/ext_overlay`，原文件/硬链接 inode/nlink/权限、LV/FS、thin ID/origin 与全部历史保持。未执行格式化、初始化、恢复、重置或回写。
- `browser-running-r1` 与 `browser-stopped-r1`：各10组/16图，分别覆盖首页/高级×1440/390×明暗。精确目标、本地确认/返回、稳定 DOM、焦点/滚动、后台刷新及标题通过；每组均零 storage POST，无页面异常，前后控制/文件/boot SHA相同。两状态合计20组/32图，不与真实写入相加。

## 手机真实写入与重启对账（第三轮续验通过）

R1只有预检POST，明确STORAGE_BUSY拒绝、apply0；夹具还过早阻断状态刷新，保留失败截图，未重发任何已受理操作。R2将断网注入移至实际apply，并记录每次预检结果：两次明确busy后预检成功，仅apply1次。真实响应经route.fetch证明接收后route.abort，页面只查询原键；新boot `97e6212a…`，原任务 `1f64cd62…` 与12项实际退出结果通过。重开页面已显示退出成功并清回执，但随后行断言在“正在核对恢复点”时立即执行，失败保留；只读API确认原两行仍存在，不能计整轮浏览器通过。

R3 `browser-live-r3` **4组/4图通过**，续验同一已成功退出结果，不再exit：等待实际异步行读取后两个原点显示正确；手机暗色从高级页重新开启，实际apply1次、真实响应再次中断、原键和绑定保留、不可撤销或重新初始化。重开同一tab仅查询原键，实际新boot `94630fca-4f4d-44d2-af70-a722d8835896`，原任务 `40ac47a0…`、原卷/文件/硬链接/点/fstab/ROM全部核实后清回执。其 `reenter-outcome` **13项通过**。本轮reenter预检中的明确busy拒绝见报告；仅重试已明确未受理的只读预检，apply不重试。R2/R3合计exit1+reenter1，不能将两轮拼称一次无失败运行，也不与只读矩阵相加。

`backend-restart-r1` **6项通过**：只执行一次自有procd后端restart，serve PID8619→14583，同一kernel boot；原维护任务完整对象/响应、稳定开启归属、原根/点/意图/卷登记/原任务/fstab/ROM和文件硬链接SHA与inode保持，apply0、guest reboot0。没有重放开启、恢复、维护或初始化。

F4a在专属VM范围限定通过，自动进入F4b。全部四个维护任务分别对应四次真实启动，原开启任务始终096b09f9…；目前原根运行、两个点保留、独立数据已挂载，ROM未改。物理断电/故障后人工恢复、F4b/c/d与整版交付不在此结论内。

## 尚未支持或未验证

停止态点删除与解除关联F4b、重置F4c、回写F4d、完整A/M5尚未完成；普通卷、RAID、Incus、Docker没有迁移协议变化。没有物理断电、物理盘、ARM设备或外层部署验收。文件与 UUID 保留不代表旧点自动获得新基础的恢复资格；独立挂载数据不属于根恢复范围，基础区仍承载启动控制写入。
