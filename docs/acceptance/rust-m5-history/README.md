# M5-C1 Go 历史差分 oracle

Rust history 模型/受管缓存通过实际 TrafficInsightsModule.Record 和 file store 验证。5组25步涵盖CST跨年/月、计数与epoch复位、partial、DST跳过/重复小时、NPT45分钟偏移、大整数、历史过期和不同设备。每步导出规范JSON与实际写入次数，Rust逐字节/逐次数比对；不是手写Go近似实现。恢复 oracle 读取三次真实Rust SIGKILL后落盘文件，核对总量及baseline没有重复入账。

fixtures仅在显式环境变量激活，普通Go测试中跳过的入口不算通过。配对Rust证据为docs/acceptance/m5/C1-history：153个Rust入口、四个Go oracle显式提供、交叉源码/产物SHA、测试机64个Rust policy/conntrack入口（含实际只读内核dump）、3个interop/HTTP入口和14个Go顶层回归；真实配置指纹不变、私有目录已清理。

checks.json为service/server/cmd全量、定向race、vet；local-build.json和cross-build.json为本地/ARM oracle SHA。此提交无Go生产逻辑变更，不代表整服务交接/真实策略应用/掉电或小内存长期验收。
