# E2-A：所有者安装契约只读核对

本次核对正式所有者源码与独立包 feed，而非用 Incus 二进制存在代替接收资格。[源码与实际 VM 证据](source-contract.json)记录两个提交、入口文件摘要及实际能力关闭原因。未安装包、启动服务、接收目录或创建 Incus 池；E2-B/C 未通过。

| 现有入口 | 核实结果 | 后续要求 |
| --- | --- | --- |
| LightHost `scripts/ops/{lib,preflight,deploy}.sh` | 包含真实 runtime 发布、current/state、启动及事务证据；预检拒绝固件已有的非本部署管理的 Incus/LXC 路径 | 在所有者安装层解决原生包归属兼容；不能删除路径、伪造 managed-paths 或由 QuickStart 另造 runtime |
| 本地 `incus-6.0.6-r8-x86_64-s1` | 旧清单没有当前 lib.sh 必需的 VM runtime/product 字段 | 新候选必须有完整来源、组件和清单闭包；不修改旧清单冒充新工件 |
| 所有者完整 one-click installer | 已有完整的包/固件、空间、硬件及部署目录保护；同时配置网络和存储 | 不能将设备专属整包流程直接套在当前根/Docker 现场，不能跳过其硬件或路径门禁 |
| 当前专用 rootqual5 `lighthost/` | `canPlan=false`、`ready=false`、`LIGHTHOST_RUNTIME_NOT_INSTALLED` | 保持关闭。原生 Incus 已安装，缺的是选定管理位置配套运行时 |

E2 的依赖缺口不阻止独立推进 E3。当前 VM 因 E1 在根开启后新增挂载配置，重置按已确认产品策略停止：[六项实际配置保护](e3-existing-config-refusal.json)。真实 plans 请求安全拒绝；15 个任务及控制文件摘要、原根与现有挂载保持，0 apply/0 重启/0 配置改写。
