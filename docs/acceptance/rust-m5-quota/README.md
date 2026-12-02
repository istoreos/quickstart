# M5-C2 WIP：第三轮失败后停止

Go 常规 service/server/cmd 回归通过，命令和源码摘要见 [checks.json](checks.json)。这些命令未设置 `QSR_QUOTA_FIXTURE`，新 quota oracle 被跳过，不能据此声明差分兼容通过。

Rust 显式调用本仓库新 Go oracle 后，`TestRustQuotaOracle` 在 `rust_quota_fixture_test.go:40` 写 nil `module.document.Quotas` 而 panic。构造器不自动 load；该新测试没有走加载路径。按最多三轮约束本次不再修复。未获得 24 个时区/周期/动作对照结果，未完成 C2 原生检查。

本分支包含候选恢复 marker guard 与测试，不作生产交付或 M5 通过声明。完整停止报告在配对 quickstart-rust 仓库 `docs/acceptance/m5/C2-quota/README.md`；已通过 Go 基线为 `fa8d14ef`，包含 B1/B2/C1 实际对照证据。没有 push、合并、发布或替换测试机服务。
