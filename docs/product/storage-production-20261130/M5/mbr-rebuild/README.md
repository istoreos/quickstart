# M5.2：普通 MBR 明确清空后重建 GPT（核对与门禁）

> 最新：追加1轮只读续验已通过，M5.2普通MBR明确重建GPT限定完成。当前同一boot的文件/UUID/挂载/配置/7原任务通过，0新存储POST/0新重启；原三轮及失败现场保持。见[C最终限定账](gate-c/README.md)。下方停止记录为历史，正式包/完整A/原生NTFS-exFAT/外层-ARM-物理盘不计通过。

> 最新（2026-12-02）：M5.2 C三轮已用尽，普通boot续验未通过。5305ac7e修复已知VFAT复用起点命名前拒绝及结果刷新时序；完整后端/race、前端198项/类型/生产构建、配套部署10项、生产24项/20图、原生20项和挂载5项通过。一次reboot已产生新boot，但观察脚本先于SSH就绪执行fence而停止，0启动后验收断言。保全只读证明不替代门禁，不重启/重放；需追加只读续验后才可计限定完成。见[C最终账](gate-c/README.md)。下方保留起始缺口与实施历史。

2026-12-02：前置M5.1已限定完成。[A只读准入](gate-a/README.md)及[B完整原编辑器接入](gate-b/README.md)本地域与必要race、前端196项/类型通过；显式MBR→GPT顺序、原普通卸载和有限旧签名处理已实现。生产构建和C新专属VM尚待完成，M5.2业务仍未验收。仅实施已确认A，不新增交互；旧根/故障盘及GPT保留文件样本不作MBR夹具。

| 需求 | 已确认原型 | 生产入口/API与缺口 | 验收 |
| --- | --- | --- | --- |
| 准入 | storageDiskEditorPrototype.ts:gptRebuildIssue，空MBR或1–4普通主分区；ext4/vfat/ntfs/exfat；系统/整盘FS/扩展/混合/未知只读 | ext4/editor.go:editorScope、editorTable目前拒绝非GPT；空盘EmptyTable不能冒用为MBR证明。guestfs/layout.go有只读MBR解析经验，但它负责单文件系统恢复读取，不能直接放宽其领域 | 原始MBR签名、4槽、boot/type/range/重叠/完整内核节点证明；只接受已确认集合，布局损坏/残留GPT/系统/owner/占用拒绝 |
| 释放占用 | 实际普通卸载及后续核实，失败停止，保留目录与配置 | 现有EXT4普通任务最多16项；VFat等不能套用EXT4 UUID绑定。复用native卸载及writeguard保护，聚合编辑准备时须保持原协议/强范围，不全局放宽RAID目标数 | 文件/UUID/配置不变，挂载中或holder未释放零布局写入；未知后只查原任务 |
| 显式清空 | 逐项安排删除全部原分区，再安排GPT；统一最终备份确认/输入盘名，不宣称无损转换或回滚 | StorageDiskEditor/diskEditorClient缺rebuild范围与gpt操作；现有RunBlock/打开FD固定身份/lease/journal/内核读回应复用 | 核对/返回/取消零写入；最终只应用一次，顺序删除→GPT→新建→格式化/所属模块，不动其他盘；中途失败停止 |
| 结果 | 首尾4MiB保留，新建按已确认4MiB，普通EXT4保持未挂载，可保留文件挂载 | 沿用现有allocation/editor、UCI禁用UUID与挂载闭环，不新建业务执行器 | 新专属VM真实MBR两主分区和文件、清空后GPT主备CRC/扇区/UUID/无自动挂载；手机桌面明暗/未知受理/普通boot，正式包另验 |

三门禁：A只读准入与类型/保护证明，B既有编辑器最小接入与领域故障/storage/RAID/race/前端类型生产构建，C新专属VM与生产浏览器/真实boot。每门禁最多三次失败优化；不能因本表存在就把任何实现或验收计通过。
