# M5-B2 Rust 共享存储的 Go oracle

Rust 的受管共享存储由实际 Go 文件 store/Mutate、执行租约和配置锁验证。fixture/oracle 为 env 显式激活的独立子进程，普通 go test 中跳过这些入口不算互操作证据。

实际执行证据在配对 quickstart-rust/docs/acceptance/m5/B2-store/，含默认/guest 两个 scope、traffic/group 两文件的 Go→Rust→Go 再 Rust 冷读、配置锁双向排斥和不确定目录同步期间 Go 不得写、六个 Rust SIGKILL 后由 Go 再读取。checks.json 为 service/server/cmd 回归、定向 race 和 vet；cross-build.json 为 ARM oracle 及 SHA。原生机 root@192.168.3.117 47 个 Rust policy 库入口、3 个互操作/HTTP入口和14个Go顶层回归通过，真实配置指纹不变。

此提交无 Go 生产逻辑变更。不是整服务交接/真实策略应用/掉电或小内存验收；Go 旧文件持久化的目录 fsync 行为留待 E2 明确验证。
