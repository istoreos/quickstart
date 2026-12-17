# 根重置的独立挂载配置保护：已确认实施指针

F4c/C2真实VM已核实同原LV/EXT4与原开启归属的根重置、两个点保留、独立文件/UUID保持，并通过随后普通启动不重复清理。但开启后修改/新增的挂载配置随根改动回到基础：原独立卷回到旧目标，新卷没有自动挂载，外部登记仍指向新目标。证据见[真实重置与只读续验](storage-production-20261130/M4/maintenance-reset/c2/reset-outcome-r2-readonly/review.json)、[普通启动](storage-production-20261130/M4/maintenance-reset/c2/later-boot-outcome-r2.json)。没有为验收自动修复或重挂载。

建议新增唯一保护语义：**独立挂载配置与基础不同或无法核实时停止重置**，当前根、数据、恢复点和配置保持。不自动同步/改写配置，也不提供忽略继续。正常已确认A流程和其他维护/恢复点保持。保护须由所属模块的真实事实、原签名任务与不可变预根owner共同核实，不能只在前端禁按钮。

依据用户原要求：“实际新增且有价值的需求，先补回原型供人工确认，不擅自改变确认过的交互。” 2026-12-01用户已明确选择推荐方案，确认这条保护，可以继续生产实现。当前C3重置按钮仍关闭，直到生产门禁通过。不能因本次原型通过宣称完整根重置或独立业务连续性通过。

原型分支poc/storage-reset-config-boundary-20261201，提交**657a733c**。源码/结果位于该提交docs/product/ui-design/storage-reset-config-20261201，使用git show可持久读取；缓存工作树reset-config-prototype可按该提交重建。已按本次人工确认将设计依据合入任务分支f11cc787；它仍为原型，不直接作为生产实现。

- [首页预览](http://192.168.98.2:5181/?sandbox-demo=1&pool-scene=sandbox-reset-mount-config&presentation=1)
- [高级页预览](http://192.168.98.2:5181/storage?review=pools&tab=pools&pool=apps&business=sandbox&pool-scene=sandbox-reset-mount-config&presentation=1)

进入后点“更多维护→重置沙箱”：目标和原A影响文案保持，显示差异原因及保留范围，“暂不能重置”禁用，返回恢复入口焦点与滚动。须通过[health](http://192.168.98.2:5181/health)核对owner为reset-config-prototype/docs/product/ui-design，5180既有预览未停止或替换。

本次新保护与正常重置对照236项/24图；正常A/原生首页/滚动/首页滑块回归586项/60图，共**822项/84图，仅原型**，全部首轮通过，零页面异常/设备请求。类型检查、SSD生产构建及提案标记不进入生产zip均通过。真实重置14项、普通启动10项、原型822项各自计账。

确认后按既定节奏：先补所属模块配置事实及签名/预根复核，验证差异/未知/并发停止且零清理；再做真实中断门禁、C3生产A接入和浏览器；通过后进入F4d与完整A/M5。新门禁仍最多三轮。本次确认只授权上述保护语义，未加入自动同步、忽略继续或新故障恢复按钮。
