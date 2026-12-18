# 原生 Docker 的本地 containerd 连接补丁

这是 Moby 27.3.1 / OpenWrt dockerd 包的候选源码补丁，属于原生应用层。QuickStart 后端、挂载流程与启动脚本不调用它；没有新增 init hook、QS 启停守卫或依赖 QS 就绪的原生服务条件。当前仅用于专属嵌套 VM 验证，尚未合入固件包、发布或部署外层 VM。

Moby v27.3.1 的 supervisor 在 15 秒内等待 containerd，健康查询每次 3 秒；传给 containerd.WithDialOpts 的选项替换其默认连接选项，最终使用 grpc-go v1.62.0 的网络重连退避。socket 在约第 12 秒创建时，下一次重连可能晚于启动门禁。读取错误中的 ENOENT 不代表 socket 此时仍不存在。

补丁保留监控客户端的拦截器、凭据、消息限制、健康检查与原有超时，只把本地连接退避设为初始 100 ms、最大 200 ms（原有 20% 随机抖动）。不会延长启动预算或把尚未服务的 containerd 记为成功。AUFS 模块探测保留，没有禁用已有 snapshotter。

一手源码：

- [Moby supervisor v27.3.1](https://github.com/moby/moby/blob/v27.3.1/libcontainerd/supervisor/remote_daemon.go)
- [containerd client v1.7.22](https://github.com/containerd/containerd/blob/v1.7.22/client.go)、[WithDialOpts](https://github.com/containerd/containerd/blob/v1.7.22/client_opts.go)
- [Moby 依赖锁定](https://github.com/moby/moby/blob/v27.3.1/vendor.mod)
- [OpenWrt 24.10 dockerd 包](https://github.com/openwrt/packages/blob/openwrt-24.10/utils/dockerd/Makefile)

补丁在准确的 Moby 27.3.1 源码上应用；源码包 SHA256 必须为 `d18208d9e0b6421307342cdef266193984c97c87177b9262b1113e6e9e7e020e`。在源码根目录执行 `patch -p1 < 0001-bound-local-containerd-monitor-backoff.patch`。对 OpenWrt 包的正式集成应通过其 feeds/SDK 构建；不能由 QuickStart 在线覆盖用户的 dockerd。

专属候选构建使用 SSD 工作区、原 native Go 1.23.12、CGO_ENABLED=1、linux/amd64 和原 `netgo,osusergo,static_build` 标签，保留全部 vendor 版本。C 编译器使用 Zig 0.15.2 的 musl 静态目标与本机 Linux UAPI 头文件；未添加排除存储驱动或关闭安全能力的标签。候选有独立版本标识 `41ca978-qs-native-backoff1`，不伪称发行包的原始字节；完整摘要、参数及差异见 [构建证据](../../../docs/product/storage-production-20261130/M4/coexist-extra2/native-build.json)。

最小重现与回归直接使用实际 supervisor 连接选项：迟到 120 ms 的 socket 必须在 750 ms 内连接；迟到 12 秒的 socket 必须在原 15 秒预算内连接；不存在的 socket 必须遵守调用方截止时间。原选项已复现首项失败，补丁后含 race 的三个检查通过。原生安全选项、overlay2、配置、ROM 原程序与 containerd 字节另外通过 VM 验收核对。

本机 Go 测试/构建前必须加载 ssd-build-cache。源码包内为 vendor.mod/vendor.sum，独立工作区中复制成 go.mod/go.sum 后使用 `GOFLAGS=-mod=vendor`；不要修改 QuickStart 的依赖文件。已验证的领域测试命令为：

```sh
/var/cache/build-cache/run.sh -- env -u GOROOT GOTOOLCHAIN=go1.23.12 GOFLAGS=-mod=vendor CGO_ENABLED=1 go test -race -v ./libcontainerd/supervisor -count=1
```

正式固件包集成、多架构与不同资源机器仍须独立验收。当前真实 VM 结果及本轮是否通过以[生产账本](../../../docs/product/storage-production-milestones-20261130.md)为准，源码回归通过不等于冷启动已经通过。
