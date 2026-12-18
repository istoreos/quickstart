# M07 开发修正 Spec 复核：def293d

固定范围 `0aa2ddd...def293d`，限定复核779f97e的三项问题及相关改动。原三项主要反例已闭环；**仍有1项明确P2，未给 scoped PASS，也不计整体验收失败轮次。**

**P2，分区来源范围未知仍可签发破坏计划。** Q5要求后端写准入可靠（`storage-milestones-20261122.md:38`），M07-04要求稳定来源交接（:198）。`hostapp/source.go:14` 的CaptureSource仅调用通用erase guard，未要求分区Extent、kernelRangeState及范围采集成功；`native.go` 的sameGeometry允许双方Extent均nil，创建前只核实块容量，没有补足原始父GPT/内核范围资格。真实分区在parted缺失/范围读取失败时仍可能有新鲜块身份及容量，因此可将未知范围交给Incus，而M05的受限分区来源会拒绝。本机最小反例：管理接收完成后，使用可靠PARTUUID、GPT父盘、Extent=nil且无已核实范围的partition，create-pool预检仍签发erase；应在预检和最终创建前拒绝未知范围，并核实所选条目/内核映射与批准范围一致。

已核对闭环：原来源新增EXT4布局的overlay反例现通过；PoolSource持久指纹/使用事实，Native创建前复核及容量核实；固定等待进程保留源FD和同一flock至Incus同步响应，worker-kill回归通过；owner接受后立即checkpoint，继续查原ID，已知failed/cancelled才在新确认中换键。Unix HTTP协议回归覆盖接受后中断及failed查询。用途布局复用同一workflow，SID仅留在闭包；未知部分创建未伪装可自动恢复。

本机RTK＋SSD wrapper／Go1.26.11：hostapp/dockerapp/purpose/execution race及Web16项通过；未知范围反例失败，位于 `/tmp/quickstart-m07-spec-def293d/overlay.json`。未操作VM、未改实现；样例主机、启动矩阵及页面待验不据此判失败，不称完整M07通过。
