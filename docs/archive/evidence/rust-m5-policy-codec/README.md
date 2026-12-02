# M5-B1 配对 Go file-store oracle

真实 Go store/validator/encoding-json 生成六个场景：分组 empty/normalized/null_scalars、流量 legacy_nil/full/empty。Rust 输出按实际 Go read/save/Replace 再读，规范化 bytes 和分组 version 必须一致，oracle 输出明确 marker，不能把零项测试算成功。

checks.json 为完整 service/server/cmd 回归、定向 race、vet；cross-build.json 为 linux/arm64 Go oracle。完整 Rust 与隔离原生证据在 Rust docs/acceptance/m5/B1-codec/。

本项只验私有格式，不是存储并发、采样/配额/策略业务或整服务接管通过。
