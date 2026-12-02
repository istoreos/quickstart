# M5 Rust 审计存储配对 Go 证据

service/rust_audit_storage_fixture_test.go 用实际 Go mutator/JSON 编码生成共享文档 before/after-Rust/after-Go、匿名 payload、尝试次数与通知检查点。Go 端的真实重启包含 deviceOrder:nil→[] 规范化。QSR_AUDIT_STORAGE_FIXTURE 显式导出 Rust tests/fixtures/go-audit-storage.json；QSR_AUDIT_ROUNDTRIP/QSR_AUDIT_LEASE 在真实 Go oracle 模式验证并追加 Rust 输出；QSR_AUDIT_PROBE_LEASE 检查双向常驻租约。

network_audit.go 对未知字段明确拒绝，防止保存时静默丢弃未来数据。policy_execution_lease.go 在 Release 的前置实际 join 完成后显式解锁；已有 CLOEXEC 不能覆盖 fork/exec 之间继承描述符的短暂寿命。配对 Rust 同样处理并有确定性回归。Go CLI 正常路径仍由顶层持有 fence 到进程退出。

checks.json 保存当前源码 SHA、service/server/cmd-backend 回归、定向 race 和 vet。cross-build.json 是 linux/arm64 Go oracle 测试 binary。Rust 配对 docs/acceptance/m5/audit-storage/ 保存全量 Rust 检查及原生结果，原生复测入口 scripts/policy-audit-native.py 在 Rust 仓库。

边界：只通过共享审计文件读写及租约互斥；没有 Rust HTTP sender/配额/策略执行器、没有真实通知/生产部署或网络变更，不代表 M5 总体及 M6–M8 完成。旧不配合版本/其他 writer 不能据此视为可安全接管。
