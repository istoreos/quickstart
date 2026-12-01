# Rust M5 共用前端与 Swagger 配对

共用源码仍为 quickstart/web，适配分支 feat/quickstart-rust-web；新增独立 /settings 轻量页面，Go full 启动图保留。设置使用 Rust 明确扩展的 preview/apply/recover；Go 同名兼容接口由原共享 Swagger 生成到 Rust，Go handler 未改。

[前端检查](frontend-checks.json)：42 项 CJS、两配置类型/构建和 Rust 产物排除检查通过。[Go 检查](go-checks.json)：真实模型序列化、httpapi、guidecore、wireless、lancontrol、首页和下载器模块通过。backend/contract/compat_test.go 提供跨语言 Go wire 样例，明确 SDK 的 unset success:null、DNS 可空数组和普通 JSONResponse 空对象差别。

Firefox 经真实 Rust UDS 验证九类设置动作、确认、owned job、整页刷新后只观察既有回执和凭据脱敏；首页和三下载器回归亦通过。原始浏览器/进程/源码 SHA/跨编译/原生证据保存在配对 quickstart-rust 的 docs/acceptance/m5/，不把本地 gateway/合成平台当作真实无线或 DHCP 服务证明。

系统操作首版范围仍待产品答复，M5 总体和 M6–M8 尚未完成。候选重功能未静默排除，下载器预安装前提保持；Docker/高级卷/DHNS 无 Rust 实现。当前约 8 GB 测试机的短测不代替 M8 低内存预算、24 小时、100 次原生门。
