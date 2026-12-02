# Rust M5-A 配对证据

Go 新增两个测试入口：实际 SetWebhook 生成 wire fixture，以及按 Rust 强杀/恢复结果读取 delivered 回执并验证原文件不变。生产 Go handler/投递实现未改；共享 Swagger 补 operationId、query 和真实 nullable DTO。

checks.json：service/server/cmd 回归、审计定向 race、vet。
frontend.json：49 项 CJS、go-full/rust-lite 构建；新增 rust-lite 审计通知页/客户端，按两个独立能力准入，URL 不持久化，不引入策略/探测的 Go 回退。
cross-build.json：linux/arm64 Go service oracle，与 Rust 原生测试配对。两个 fixture/oracle 入口不等同两个已交付业务功能；未请求的 oracle 不算运行通过，实际进程调用在 Rust 原生记录中确认 marker。

Rust docs/acceptance/m5/webhook-delivery/ 为完整检查/浏览器/原生索引。未替换已安装后端，无真实外部收件方通知。
