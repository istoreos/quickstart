# Quickstart Web

Quickstart 的 Vue 3 + TypeScript 前端，通过 LuCI 宿主页面接入 Go 后端。

依赖安装、构建、检查和 LuCI 联调方式见[开发指南](../docs/development.md)。
页面与数据流入口见[代码结构](../docs/architecture.md)。

`src/home/` 为首页组件，`src/pages/` 为正式页面；`src/design/` 是独立设计预览。
正式构建使用 `vite.config.ts`，设计预览使用 `vite.design.config.ts`。

Rust 精简后端共用本目录源码；适配分支为 `feat/quickstart-rust-web`，方案与验收要求见[共用前端设计](../docs/adr/shared-web-backend-capabilities.md)。

M0 最小系统页面已接入版本化能力协议。`npm run build:go` 保持旧 Go 页面/入口，产物为 `dist/go-full`；`npm run build:rust` 构建最小系统页面到 `dist/rust-lite`。Rust 只请求能力、版本和状态，不启动完整首页或未支持功能。默认旧的 `npm run build` 行为保持不变。

执行前按本机 SSD 构建缓存约定加载 wrapper。`npm test` 含能力/取消/legacy Go 测试；Rust 构建后运行 `node test/checkRustBuild.cjs` 检查产物。当前为本地 M0 构建与契约通过，尚未真实 LuCI/目标设备验收，也未提供 M1–M5 页面。

已构建 Rust 服务的跨仓库联通由 Rust 仓库 scripts/m0-smoke.py 调用本目录 `test/udsSmoke.cjs` 验证；它使用测试注入的 root 会话头，不是生产鉴权绕过。检查结果见 [本地前端证据](../docs/archive/evidence/rust-m0/frontend-checks.json)。
