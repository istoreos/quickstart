# 原生RAID生产接缝：最后一轮前的本地修复

R1：两块512MiB新盘被既有NAS磁盘规则（非系统盘至少1000000000字节）过滤，0创建。正常poweroff后仅两块空白夹具以冻结原盘为backing创建1GiB新child；未增加VM内存。13项实际冷启动/原四任务/配置/源目标文件核对通过，原512MiB工件保持。R2四组合真实预检/返回/取消通过；唯一手机最终请求在第一盘GPT/分区之后失败，0 MD、0新文件系统。原任务2c89970e9cfbef6bee9f17c036ab62e44d827805bb1ebea1a61950d1eaedf812及部分布局保留，不重放原提交。

两个紧密红绿：

- 既有命令是parted --align optimal ...16MiB100%。实际512扇区新成员[32768,2095103]，GPT最后可用2097118；SelectPartition只接受table.Last而拒绝已完成的原生布局。新增真实几何回归原代码红。候选只接受最后可用扇区或紧邻的MiB结束边界，仍核实固定16MiB起点、唯一LinuxRAID项、实际内核节点/范围/容量/保护；任意截短、邻扇区、其他边界、额外项均拒绝。512/4096单位回归通过，4K原生RAID仍未计。
- LuCI把CGI HTTP_IDEMPOTENCY_KEY原样当HTTP头转发，Go读不到Idempotency-Key；X-Storage-Confirmation同样丢语义。实际原键not-found，但新失败任务requestDigest精确匹配唯一私有原始body，任务ID也不等于所提供键的ID。隔离LuCI工作树在4b5cec7上修复下划线→连字符；完整代理测试原代码红、候选绿，伪造转发头继续过滤、非rootcookie不获转发权限。原主LuCI树的用户资产及测试改动不触碰，正式SDK跳过。

完整后端通过；raidexec/storage/execution/server race通过。两处候选尚未部署或原生复验。下一仅在保留整套失败COW后的新child安装新backend+Lua，复用相同且依赖未变的guard/Web；先以无效body/既有键的只读拒绝验证头转发，再在新的空白成员child上执行第3轮。失败源不清理、不格式化、不借重试隐藏部分效果；三轮仍未过再按用户上限停止询问。系统专用回写及Incus正向实样仍未完成。
