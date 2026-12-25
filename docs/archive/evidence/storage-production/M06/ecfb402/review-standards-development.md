# M06 Standards 开发批审阅：ecfb402

固定范围 `b11bda8...ecfb402`；依据 Q1–Q7、开发方案、M06 实施记录及既定 smell baseline。只读审阅，未操作 VM、未修改实现。

## 硬违反

**P2 · Q4/Q7：停机状态的未知运行事实被填成支持且无容器，迁移后无法完成。**

`backend/modules/storage/dockerapp/native.go:131` 在 `docker info` 失败且进程已停止时，直接返回 `Driver=overlay2`、`LiveRestore=false` 和 nil/0 容器集合。`planner.go:76` 据此允许迁移；若原目录实际含有停止的容器，正确复制并启动后，`workflow.go:153` 与持久保存的空集合比较，必然报 `DOCKER_RUNTIME_VERIFICATION_FAILED`，状态留在 starting；继续操作仍复用原集合，不能到 active。未知驱动/live-restore 也不能据此认定合格。

本机用真实 Service 工作流和 Native 停机分支的同形返回值复现：源停机、nil/0 容器；Start 恢复原有一个容器；复制/校验/切换/启动均成功，最终任务 interrupted、phase=starting。临时 Go overlay：`/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/review-m06-stopped-sd1a32dp/overlay.json`，测试 `TestReviewStoppedSourceContainerSet` 失败。应在写入前拒绝未核实的运行事实，或可靠采集停机状态的驱动、配置及容器清单。

## 范围与验证

未发现其他已证实 P1/P2 或需报告的 possible smell。职责、固定恢复阶段、私有 UCI/CAS、共享目录与挂载边界、双入口与幂等复用总体清楚；RAID 请求协议未改。文档已明确排除 root 手工强制卸载的权限隔离，未将该情形或待补验证矩阵列为缺陷。

SSD + Go 1.26.11：dockerapp、appmount、execution、storage 包 race 测试通过；Node 24 Docker 客户端四项通过。Standards 共 1 项 P2；不代表 M06 整体验收。
