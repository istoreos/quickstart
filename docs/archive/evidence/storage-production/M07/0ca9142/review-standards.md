# M07 Standards 最后源码限定复核：0ca9142

**Scoped PASS：未发现本轮明确 P1/P2 或需报告的 possible smell。**

固定整体范围 `0aa2ddd...0ca9142`，重点 `4525da8...0ca9142`；沿用 Q1–Q7、既定 smell baseline 与深模块标准。未操作 VM、未修改实现。

`hostapp/source.go:41` 以当前 Resource 重新经过唯一 `CaptureSource`，统一核对空白、QualifiedSource、新鲜范围与共享 guard，再比较原指纹、usage 和几何；`native.go:486` 补入内核 start/length/state，持块后仍重查。原 GPT 与内核映射分离的危险窗口得到明确拒绝，符合 Q2/Q4/Q5/Q7。

`appvolume/native.go:36` 在共享目录/UUID证明后，将目标可用空间取实际 EXT4 与 fresh thin 物理余量的较小值，Docker 和 LightHost 复用同一实现；普通 EXT4 无池依赖，没有新增跨归属写入或另一套资格逻辑，符合 Q1/Q2。

SSD + Go 1.26.11：hostapp、dockerapp、lvm、purpose、storage 包 race 测试通过，包含内核 offset 漂移及管理卷正向/不足/错误用途回归。浏览器模拟响应测试与真实 owner/guest/原生证据分列，未据前者推断设备业务完成。此结论仅覆盖源码 Standards，不代替 M07 整体验收。
