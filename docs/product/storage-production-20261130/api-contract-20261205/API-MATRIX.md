# 逐接口实现与验收账

源码候选：af3fa98e，目标192.168.30.7，boot f3429b87-f81b-4f98-92fa-38b52981b6de。

59个操作全部已定义、生成模型并进入既有HTTP/领域实现；本表中的接口可达/拒绝通过不等于正向磁盘写入或根启动通过。42个POST在基础矩阵使用畸形JSON；17个GET有15个成功读取、两个实际拒绝。另有有效预检与撤销回执的独立验收。

| 方法/入口（storage/v1 下） | 请求模型 | 响应模型 | 30.7基础矩阵 | 正向业务补验 |
| --- | --- | --- | --- | --- |
| GET `attention/` | 无 | StorageAttentionResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `backups/` | 无 | StorageBackupsResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `diagnostics/` | 无 | StorageDiagnosticsResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `docker/` | 无 | StorageDockerResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `inventory/` | 无 | StorageInventoryResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `lighthost/` | 无 | StorageLighthostResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `loops/` | 无 | StorageLoopsResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `maintenance/` | 无 | StorageMaintenanceResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `raid/discovery/` | 无 | StorageRAIDDiscoveryResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `raid/replacement/` | 无 | StorageRaidReplacementResponse | 实际错误响应+认证拒绝通过 | 实际拒绝；非正向成功 |
| GET `raid/selected/` | 无 | StorageRaidSelectedResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `recovery/` | 无 | StorageRecoveryResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `sandbox/` | 无 | StorageSandboxResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `sandbox/points/` | 无 | StorageSandboxPointsResponse | 读取响应+认证拒绝通过 | 只读成功 |
| GET `task-by-key/` | 无 | StorageTaskByKeyResponse | 读取响应+认证拒绝通过 | 不存在查询与自有撤销原键查询成功 |
| GET `task/` | 无 | StorageTaskResponse | 实际错误响应+认证拒绝通过 | 不存在拒绝；自有撤销任务查询成功 |
| GET `tasks/` | 无 | StorageTasksResponse | 读取响应+认证拒绝通过 | 只读成功 |
| POST `attention/alias/` | StorageAttentionAlias | StorageAttentionAliasResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `attention/channel/` | StorageAttentionChannelUpdate | StorageAttentionChannelResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `attention/read/` | StorageIDRequest | StorageAttentionReadResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `attention/retry/` | StorageIDRequest | StorageAttentionRetryResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `attention/test/` | 无 | StorageAttentionTestResponse | 实际错误响应+认证拒绝通过 | 关闭通道的JSON拒绝通过；未发送通知 |
| POST `backups/apply/` | StorageApplyRequest | StorageBackupsApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `backups/cancel/` | StorageIDRequest | StorageBackupsCancelResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `backups/plans/` | StorageRecoveryBackupDraft | StorageBackupsPlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `backups/restore/apply/` | StorageApplyRequest | StorageBackupsRestoreApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `backups/restore/plans/` | StorageRecoveryRestoreDraft | StorageBackupsRestorePlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `docker/apply/` | StorageApplyRequest | StorageDockerApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `docker/plans/` | StorageDockerappDraft | StorageDockerPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `editor/inspect/` | StorageExt4EditorScope | StorageEditorInspectResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `editor/mount-point/` | StorageResourceRequest | StorageEditorMountPointResponse | 实际错误响应+认证拒绝通过 | 后端生成 /mnt/vio5-0 成功 |
| POST `editor/plans/` | StorageEditorPlanRequest | StorageEditorPlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `layout/apply/` | StorageApplyRequest | StorageLayoutApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `lighthost/apply/` | StorageApplyRequest | StorageLighthostApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `lighthost/plans/` | StorageHostappDraft | StorageLighthostPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `loops/apply/` | StorageApplyRequest | StorageLoopsApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `loops/plans/` | StorageLoopdiskDraft | StorageLoopsPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `lvm/plans/` | StorageLVMPlanRequest | StorageLvmPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `maintenance/acknowledge/` | StorageAcknowledgeRequest | StorageMaintenanceAcknowledgeResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `maintenance/apply/` | StorageMaintenanceApply | StorageMaintenanceApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `maintenance/plans/` | StorageMaintenanceRequest | StorageMaintenancePlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `maintenance/refresh/` | StorageIDRequest | StorageMaintenanceRefreshResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `maintenance/schedules/` | StorageMaintenanceSchedule | StorageMaintenanceSchedulesResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `plans/` | StorageOrdinaryPlanRequest | StoragePlansResponse | 实际错误响应+认证拒绝通过 | 已有EXT4保留文件挂载预检成功；未apply |
| POST `plans/apply/` | StorageApplyRequest | StoragePlansApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `purpose/plans/` | StoragePurposeDraft | StoragePurposePlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `raid/prepare/` | StorageRAIDPrepareRequest | StorageRaidPrepareResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `raid/selected/apply/` | StorageRAIDSelectedApplyRequest | StorageRaidSelectedApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `raid/selected/plans/` | StorageRAIDSelectedRequest | StorageRaidSelectedPlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `recovery/apply/` | StorageApplyRequest | StorageRecoveryApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `recovery/plans/` | StorageRecoveryDraft | StorageRecoveryPlansResponse | 实际错误响应+认证拒绝通过 | 未取得可执行的正向计划；另需合格夹具 |
| POST `sandbox/apply/` | StorageApplyRequest | StorageSandboxApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `sandbox/maintenance/apply/` | StorageApplyRequest | StorageSandboxMaintenanceApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `sandbox/maintenance/plans/` | StorageSandboxappMaintenanceDraft | StorageSandboxMaintenancePlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `sandbox/plans/` | StorageSandboxappDraft | StorageSandboxPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `sandbox/points/apply/` | StorageApplyRequest | StorageSandboxPointsApplyResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |
| POST `sandbox/points/plans/` | StorageRecoveryDraft | StorageSandboxPointsPlansResponse | 实际错误响应+认证拒绝通过 | 有效请求业务拒绝；见 native-preflights；未实写 |
| POST `submission/cancel/` | StorageKeyRequest | StorageSubmissionCancelResponse | 实际错误响应+认证拒绝通过 | 撤销、重复提交、原键/任务查询成功；只写1条撤销回执，无磁盘命令 |
| POST `task/reconcile/` | StorageReconcileRequest | StorageTaskReconcileResponse | 实际错误响应+认证拒绝通过 | 未验证实写 |

旧RAID另验：原list/create-list两个GET成功；create/add/remove/recover/delete/autofix六个旧POST的过期票据经原CGI元数据传输后被CONFIRMATION_EXPIRED拒绝，原请求体/地址保持。没有阵列实写或autofix作用。旧models的success字段采用omitempty，成功时可省略，测试按原协议接受，不改返回格式。

数据保护：30.7原根、备份盘及运行时盘未被格式化/卸载/分区；原任务/配置字节、UUID、完整挂载与boot保持。生成的EXT4签名计划仅存私有文件，不提交执行；公开摘要见native-ext4-preview/plan-summary.json。

正向实写待验：带唯一稳定身份的专用可销毁虚拟盘（RAID需要两块）；Docker须独立可销毁运行时；LightHost/Incus须配套owner运行时；根沙箱启动/恢复/维护须合格不可变固件与独立根夹具。旧ROM或普通EXT4不能借运行中更新取得根沙箱能力，现有Incus/Docker内容不用于破坏性验收。

证据：[本轮汇总](README.md)、[全部原生接口](native-matrix-r2/review.json)、[有效预检](native-preflights/review.json)、[已有EXT4预检纠正](native-ext4-preview/review.json)、[旧RAID](native-legacy-raid-r2/review.json)。


2026-12-05补充：`plans/apply/`已在30.7现有sdb通过真实占用失败停止、正常卸载、同UUID保留文件重挂与三个原键终态幂等。非系统盘可销毁授权已明确；GPT/LVM/RAID等未计通过，硬件配置和owner/固件条件见[最新W1-W5账](../api-native-write-20261205/README.md)。
