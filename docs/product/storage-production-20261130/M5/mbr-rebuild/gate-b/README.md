# B：复用编辑器接入（进行中，未验收业务）

2026-12-02最新：原编辑器完整MBR→GPT布局与已确认A入口已实现；209项相关领域/负例、完整storage/RAID/NAS/server/service/cmd、必要race、前端196项/类型分别通过。生产构建和新专属VM的C尚待完成，因此M5.2仍未验收。下文“布局关闭/下一补充”保留此前接缝历史，不是当前代码状态。

有限实施顺序：①签名和原生执行边界，②实际普通文件系统核验/卸载与删除全部→GPT→新建的原工作流，③生产已确认A入口及必要回归/类型/构建。随后C另用新专属VM验收，不更新既有GPT/根/故障样本。不是新增产品语义，仍按最初B/C门禁及三次上限记账。

①本地限定通过，尚未开放生产MBR inspect/plan/apply。writeguard新增可选mbrRebuild绑定，老请求省略时JSON/指纹规则保持；只用于原编辑器普通MBR整盘/主分区，签名包含实际原始摘要及完整主分区FS集合。没有绑定，通用erase仍拒绝vfat/ntfs/exfat；其他action/RAID/其他盘/缺槽/未知类型/根引导/Incus/挂载/应用/未知来源继续拒绝。该对象不是格式化授权。

原System.RunBlock固定FD、身份/范围/使用方、lease/journal及实际效果互斥继续使用。带MBR绑定仅允许真实editor上下文中的parted删除已绑定槽；绑定集合空后仅允许mklabel gpt。格式化/clear-header/gpt-name、错盘/错槽、无摘要/同时GPT摘要、提前mklabel均拒绝。在已固定FD读回MBR及独立签名并与当前拓扑核对后才进入原命令接缝，不增writer或重试。

boundary-r1先红：通用writeguard有意允许系统盘上的独立普通范围，因此单独绑定MBR整盘的根保护检查必需。补该约束后boundary-r2通过；完整storage/RAID/NAS/server/service/cmd回归、相关MBR race均通过，原始日志保留。未做VM真实删除/清空/格式化/重启，未构建部署候选，不能以这些本地结果计M5.2通过。

②下一补充：同一父FD内逐个核实实际FS签名与UUID、普通卸载固定挂载记录、完整原布局基线；非EXT4只作为已确认的可销毁MBR数据分区参与，不向通用EXT4挂载/格式化开放。布局最终确认前零写入，原任务未知/部分失败保持与不重放；MBR不转换或承诺保留数据。原型中的逐项删除、显式GPT草稿及首尾4MiB保持，普通GPT范围与RAID协议不变。

②准备接缝本地通过，布局执行仍明确 `MBR_LAYOUT_NOT_READY`：System.MBR在同一父FD按每个槽的精确字节offset/size核对实际FS/UUID，未知/冲突/未格式化数据不从type假定为EXT4。与完整库存和kernel512范围、PARTUUID、根/引导/Loop/所有者/应用/holder事实核对，生成只对整盘的基线。沿用editor/inspect、plans/apply、原普通UnmountFilesystem步骤与固定挂载记录；MBR数据类型绑定仅用于已签名MBR准备的unmount，通用EXT4挂载拒绝此绑定，旧协议默认不含新增字段。

最终156个MBR检查及子场景、完整storage/RAID/NAS/server/service/cmd通过；相关卸载准备/身份/MBR race通过（ext4 55.366秒，155个MBR场景，之后仅补Loop拒绝的纯策略负例并focused通过）。覆盖四种FS普通卸载、文件/UUID/表摘要与配置保持、原键不重放，忙/UUID变化/范围或操作伪造/原始签名未知零效果。父FD范围/实际blkid空数据拒绝、已核实UUID类型和精确字节探测参数另有针对性测试。没有新VM或平台写入、没有Web改动或部署，不计M5.2业务完成。

下一布局接缝仍使用同一个editorRun、原RunBlock/lease/journal和UCI原子配置；先实现签名完整顺序/读取原MBR与目标GPT的明确区分，再接已确认A与C真实VM。原始MBR对象从不冒充空GPT证据。

## 完整布局本地结果

BeforeMBR与TargetGPT明确分开，未制造empty:源证明。签署前必须逐项删除全部原主分区、安排唯一GPT草稿，再规划新分区；原分区格式化/保留部分转换、错顺序/重复GPT/伪造参数、首尾4MiB侵入均零效果。一个原任务复用editorRun：每次删除核对原MBR剩余槽与实际内核节点，全部消失后才mklabel并核对真实主备GPT；之后完全回到原GPT新建/名称/文件系统/所属模块步骤。删除、GPT、新建、格式化或删除后占用失败停止，同键不重放。

旧数据UUID禁用复用同一个UCI原子CAS：新条目保留实际ext4/vfat/ntfs/exfat类型，已有目录/options/自定义/权限保持；待提交编辑和无效UUID拒绝。普通Fstab与EXT4挂载协议保持，不增加非EXT4启用/挂载接口。

复用原起点时，已删除的VFAT签名可在新GPT节点重新出现；针对性先红实际为EDITOR_UNEXPECTED_SIGNATURE（发生在新建后的签名核对，比格式化资格更早）。只允许来自已确认原MBR、同起点/FS类型/UUID的已删数据，复用原ClearHeader，在新GPT父FD与分区FD核实后清除受限头部，再走原EXT4格式化。未知UUID/类型/起点、普通GPT或其他命令/硬盘不能借用此授权；不宣称安全擦除。红灯公共结果为reused-signature-red.json，完整原日志含临时本地签名计划，私下保留并只公开SHA和错误/阶段。转绿后209项检查通过。

完整领域日志layout-domain-r1（ext4 23.977秒）；全相关race见layout-race-r1（ext4 159.857秒）。原生块FD实际效果、并发/启动及MBR磁盘文件结果仍待C；单测假适配器不算真实写入。此前本地边界和准备失败/通过账不覆盖。

生产前端沿用现有整盘详情/编辑器：设备技术信息内“重新规划为GPT”，明确当前MBR与尚未应用GPT，底部准备/卸载确认/规划GPT下一步，逐项删除全部后才规划，沿用数量/容量/名称及最终备份确认。MBR放弃草稿使用确认后的底部双按钮、焦点与滚动恢复；普通GPT流程保持。新增解码意图、4MiB几何、撤销依赖、手机卸载确认回调等测试，前端最终196项/类型通过；真实四尺寸主题、后台刷新和返回/取消仍待C浏览器，不以单测计通过。

## C第2轮后的命名接缝修复（本地另账）

真实VFAT复用起点+GPT名称在runMetadata的普通erase保护被拒绝。named-vfat-boundary-red-r2准确复现后，先复用原clearMBRResidual精确旧签名授权及固定FD清除/读回，再进入原命名/归属元数据；不放宽普通erase或原生clear-header授权，不改格式化阶段。boundary-green及完整storage/RAID/NAS/server/service/cmd通过，五相关包race通过（ext4 163.054s）。首次新增命名夹具因旧起点未调整而复现另一个拒绝，diagnostic日志保留，不计准确红灯。

C2截图同时发现terminal任务先标完成、库存后刷新的窗口。原poll方法延迟到refresh成功再标finished；refreshForEditor核实查询fresh及实际目标仍在，失败只继续读原任务。执行开始/受理未知后隐藏“尚未应用原文件保留”的草稿提示，过渡布局标为上次记录。result-refresh-boundary-red-r2准确复现旧布局提前完成；本地两项实际方法时序回归、前端完整测试/类型按各日志记录。旧错误日志及C2部分现场保留。
