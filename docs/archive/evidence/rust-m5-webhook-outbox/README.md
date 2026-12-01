# M5 Go 审计 / Webhook 退出与恢复前置切片

用户确认继续兼容既有审计与配置的 Webhook。实现前先输出任务树与可测验收门；完整记录见 Rust 配对仓库 docs/acceptance/m5/audit-webhook.md。checks.json 保存实际命令、输出、返回码和本次源码 SHA。

本切片在共享 Go 分支实现 schema-1 的可选 webhookOutbox / webhookReceipts / quotaNotifications 元数据，保持既有 HTTP DTO、路径、响应和事件 payload 不变。最多 64 个待投递（包含正在发送项）、64 个近期投递结果、512 个最近配额设备去重检查点；原有审计 512、设备 2048，文件最多 2 MiB。根 owner 最多管理 64 个子 LAN；保存目录最多扫描 1024 项，超限拒绝而不删文件。

Record 返回持久化接收错误。一般事件在投递队列满时仍保存本地审计及 rejected_full 结果；拒绝的配额通知不消费 Notified，后续采样重试。配额通知失败不回滚已完成的封禁。Notified 只表示审计/队列已持久化接受，不表示对方 HTTP 已确认。最新每设备/周期开始的去重记录覆盖通常的 audit/traffic 两文件提交窗口；超过 512 个设备的历史轮换不保证无限期去重。

投递尝试先保存计数及下一次 not-before，再发固定事件 ID/匿名 payload。单 scope 最多一个 worker、一个 5 秒 HTTP 请求，至多 5 次尝试；重启不重置次数。重试顺序为有界 FIFO，不保证沿用旧内存重排的时序。发送前读取当前 Webhook 配置，URL 更新继续沿用 Go 的现有语义；禁用后的排队项记录 cancelled_disabled，在途项完成。HTTP 2xx 才记录 delivered，耗尽记录 attempts_exhausted（不能证明接收端从未收到）。网络结果未知/确认检查点前崩溃允许重复，接收端可按事件 ID 幂等。

Close 停新准入与后续发送；当前请求保留独立期限并保存结果。Wait 取消不丢 owner，结果落盘失败保留 checkpointDirty、阻止后续投递，等待可重试。同步 fsync 无法由 context 强杀。文件沿用同目录临时写、0600、文件 fsync/rename，并补目录 fsync；读入拒绝符号链接/FIFO/目录、损坏及超限输入。

新增 14 个行为测试及 1 个子进程 fixture 入口。包括真实 SIGKILL 于接受/尝试检查点后、父进程 wait 回收、重启以相同 payload 续投；真实本地 HTTP 503→204；多 scope 启动验证及 close/wait；写失败/饱和/重试耗尽/禁用/隐私和配额两文件窗口。所有 HTTP 发送均是注入 sender 或 loopback 接收端，没有外部通知。

限制：ResumeSavedWebhookDeliveries 和 CloseAll/WaitAll 已具备直接行为测试，尚未接入生产 serve 的统一启动/信号退出和跨进程执行租约；Rust 投递和策略执行器尚未交付。旧版 Go 会忽略并可能在保存时丢掉新可选元数据，切换只允许双方支持交接协议的配对版本。此切片不证明 Go→Rust→Go 接管、完整 M5、实机小内存、M6–M8；没有部署或替换测试机服务。
