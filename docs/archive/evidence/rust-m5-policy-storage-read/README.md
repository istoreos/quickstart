# M5-B Go 存储读取保护前置

三项顶层行为用例及完整 service/server/cmd 回归、定向 SharedPolicy/TrafficInsights/DeviceGroup race、vet 通过，见 checks.json。native.json 为 root@192.168.3.117 的 aarch64 Go 原生三项顶层入口，实际配置指纹不变，隔离临时目录清理成功。

保护范围：traffic-insights Load、device-groups readDocument/恢复快照；2 MiB 有界 regular/no-follow 读取，重复/未知/尾随/未来/损坏 JSON 明确拒绝，原文件不变。保留 Go 原规范化版本、nil map 与缺失默认语义。

这是 Rust 接入前的数据保护；没有 Rust 历史/策略存储写入、共同配置锁互操作或完整 Go/Rust 切换证明，不能作为 M5-B 或 M5 总体完成。Rust docs/contracts/policy-storage.md 记录待实现格式与版本规则。
