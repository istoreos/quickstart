# M5 Go serve 生命周期与进程租约

本切片接续持久化审计队列，实施前输出任务树及验收：HTTP 关准入/真实 handler 排空；启动恢复与周期生产者受管；dirty/baseline 检查点；所有通知 scope close/wait；最终租约归属；真实进程竞争、失败/取消/启动回滚及原生适用验证。checks.json、cross-build.json、native.json 分别记录实际本地、交叉构建和设备结果。

CLI serve 在两个 listener 绑定后、NewServiceBackend 开始工作前取得 /var/lock/quickstart-policy-executor.lock（协议 1）。锁是全设备单执行者的常驻 flock，与原单次配置锁不同；独立 open 竞争，私有同 UID/单硬链接普通文件，CLOEXEC、NOFOLLOW、NONBLOCK，不写 PID 标记、不删除锁文件。它只协调参与同一协议的进程，不识别/阻止未升级的旧 Go 或其他未配合 writer。

显式启动恢复所有保存的 Webhook scope，再完成首次 LAN access 恢复才开放 HTTP。首次恢复错误向入口返回；不再仅告警后开放写入。两个 HTTP server/handler gate、启动恢复 goroutine、生产者和通知 owner 都保留等待责任。SIGTERM/SIGINT/Serve 错误进入一次 60 秒退出预算；关闭两 socket 的 handler 准入与周期生产源，排空连接/handler（含 hijacked handler 仍未返回的情况），等待启动恢复及生产者，刷写 dirty/baseline，然后关闭/等待所有通知 scope。一个 HTTP 等待失败仍尝试独立 producer join；存在 writer 未退出时不刷写快照、不提前关闭其通知依赖。

超时或持久化失败返回携带真实 owner 的 FailedToStop 错误，保留句柄与租约，可重试等待，CLI 非零退出；顶层对错误显式 KeepAlive。正常结束也将租约移交 CLI 顶层，并 KeepAlive 到进程真正结束。原因是旧 Go 仍有 DHNS 等非本次策略 owner 的后台工作；不在此切片声称它们全部 joined，也不在 Rust 增加 DHNS。下一执行者应等待旧进程退出/内核释放 flock，不能在函数返回即假设设备全部工作结束。

新增 13 个行为测试及 1 个子进程 fixture；覆盖真实两个 OS 进程竞争及正常/强杀释放、helper 不继承锁、拒绝危险 inode、请求取消仍 drain、hijacked handler 超时、失败检查点保留租约/GC/重试、启动失败/启动中退出、listener/租约失败不构造业务、准入关闭及顶层保留 fence。原 Webhook/生产者用例继续回归。只在临时目录和 loopback 测试，没有生产替换或外部通知。

限制：Rust 尚未参加协议、兼容共享数据/投递/策略 executor 尚未实现；这不是 Go→Rust→Go 通过。Go 其他嵌入式调用者直接 NewServiceBackend 仍应由自身入口取得租约；此处只接入 CLI serve。原有同步硬件组合构造不是本次重构范围，不能称为整个 Go 应用构造/退出均已符合 Rust 协议。Go/DHNS 等旧 helper 的强杀后代矩阵仍须 M7/M8 完成；procd 的总终止期限与 60 秒应用预算仍须 M6 集成核对。测试机器约 8 GB，原生短测不代表小内存预算或 24 小时/100 轮验收。
