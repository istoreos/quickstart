# M5-C2 配对 Go 检查

本次接续已修正 oracle：构造后正常 load，quota.DeviceID 与 key 一致。24 组真实差分 fixture 通过；service/server/cmd、相关 race、vet 和 linux/arm64 测试二进制构建均通过，原始命令与源/产物摘要见 [本地门](resume-1/checks.json) 和 [交叉构建](resume-1/cross-build.json)。Rust 实际调用此 oracle 的 24 组比较也通过。

此前 WIP b4e5f221 的 nil map panic 是测试前提错误，当前加载/身份修正已经覆盖该复现。Go 启动/配置锁 marker guard 没有为测试降级。

C2 整体仍未通过：Rust 原生第三轮已覆盖实际封禁、通知保存失败仍封禁、重复执行幂等、规则丢失后的修复、关闭 quota 保留 manual owner；随后取消 join 断言失败。后置探针确认测试 helper 使用的 sleep 0.05 被目标 BusyBox 拒绝，尚需兼容等待后验证取消/迟到 helper。按用户三轮限制，本次停在这里，不开放 C2 的 App/HTTP 能力。

详见配对 quickstart-rust 仓库 docs/acceptance/m5/C2-quota/README.md。代码仍在 WIP 分支；没有 push、合并、发布或替换测试机服务。
