# M5-C2 配对 Go 检查

本次接续已修正 oracle：构造后正常 load，quota.DeviceID 与 key 一致。24 组真实差分 fixture 通过；service/server/cmd、相关 race、vet 和 linux/arm64 测试二进制构建均通过，原始命令与源/产物摘要见 [本地门](resume-1/checks.json) 和 [交叉构建](resume-1/cross-build.json)。Rust 实际调用此 oracle 的 24 组比较也通过。

此前 WIP b4e5f221 的 nil map panic 是测试前提错误，当前加载/身份修正已经覆盖该复现。Go 启动/配置锁 marker guard 没有为测试降级。

配对 Rust C2 已经用户授权第四轮，通过全部适用门；最后仅修正测试 helper 的 BusyBox 等待和关闭配额应删除记录的测试断言。真实 UCI/nft/数据包、取消请求/join、进程强杀后的迟到 helper 与恢复都通过，源/产物摘要一致，宿主配置未变且私有资源已清理。具体见 quickstart-rust 的 docs/acceptance/m5/C2-quota/README.md 与 resume-4-final/。

C3 的共享 API/页面、E1/E2 完整策略 App 和整服务交接仍待实施。没有 push、合并、发布或替换测试机服务。
