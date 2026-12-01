# Rust M5 共用策略接管：Go 生产者退出前置切片

用户已确认 Rust 接管后继续兼容已有审计和 Webhook。本切片为配对 Go 提供可等待的配额采样、分组调度与访问 reconcile 退出句柄，以及退出前的按 LAN dirty/基线检查点刷写。

任务树：登记周期任务 owner → 停止下一轮、等待当前动作 → 等待取消后重试 → 刷写每个已加载脏 scope、保存失败保留重试状态 → 行为/竞态/静态检查。

验收见 checks.json 的实际命令、退出码、输出、源码 SHA：7 个新增行为测试含 race；service/server/cmd/backend 回归及 go vet 通过。等待使用持久 done 句柄，无额外 join 桥接 goroutine；已结束事实不会因重试 context 过期而丢失。分组构造不启动任务，服务组装与 lazy 路径显式恢复 saved scheduler，保持首轮访问规则恢复先于 serve 的顺序。

退出检查点追踪 baseline-only/epoch-reset 的内存变化，保持原有周期历史写入节奏；成功才清除 dirty。所有 worker 未实际结束前不刷写；一个文件失败仍处理其他 scope；最多 64 个 child scope 的交接快照，超限拒绝且保留数据；未加载文件不因退出创建/加载。刷写中的同步文件 I/O 不可被 context 强制终止，调用者必须等待返回，不能提前释放执行租约。

开发修正：首次新增持久化 fixture 少了形成待刷写桶的第三次样本，修正测试时序后通过；分析同时发现基线变化没有 dirty 标记，补单独 checkpointDirty 与回归。随后 go vet 报告两个既有问题（first-checks.json），修正 LCD tag 尾部字符和无限 select 后不可达 return，未引入 Rust LCD/DHNS 模块。共两轮修正；最终检查全绿。

边界：新 close/wait/flush 入口尚未接入 serve 的执行租约交接流程，HTTP 写入必须先停止并排空；Webhook 队列也尚未有可等待持久交接。本切片不是 Rust 配额/复杂策略实现，不是完整跨进程接管、故障恢复或原生验收。无部署、外部 Webhook 投递或生产 Go 替换。原 Rust 85 项与厂商原生证据仍仅代表各自提交，不作为本次 Go 实机证明。
