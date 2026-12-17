# M06 最终 Spec 复核：a48d832

**Spec PASS。未发现明确 P1/P2，ecfb402 的三个 P2 已闭环；未发现 M06-01–04 范围内仍缺失的实现。** 固定范围 `b11bda8...a48d832`，重点复核后续修正；本记录不代替最终构建/整体验收汇总。

- 初始迁移必须读取运行中的真实驱动与容器集合；停机状态保持未知并在写入前拒绝，继续原迁移仍使用已持久清单。最终核对单一真实data-root、驱动、live-restore及容器集合，符合 M06-01/02 和 Q4。
- Copy 在冷源/目标FD下执行checksum dry-run，解析真实剩余传输量，再核对目标实际可用空间与thin池物理余量，保留原有安全余量；不足不执行真实复制。原生空间下降记录证明目标保持空，释放实验占用后从原阶段继续成功，符合 M06-04。
- Prepare保持已核实父目录FD，通过OpenAt相对创建；路径替换回归证明不会写到替代路径。已有手工挂载及先挂载后保存失败均补齐UUID fstab核对；启动恢复仅处理原登记UUID并受主机租约约束，符合 M06-03/Q5。

已独立核对六类真实重启摘要：normal/delayed启动原容器，missing/wrong-uuid/readonly/overlay-empty保持停止，bootID、故障适配与配置/归属/任务记录边界清楚。原生六故障点及继续保留阶段；切换后Copy/Verify均为0。文件hash、硬链接、ACL/xattr、权限及16MiB稀疏文件仅8个512字节块一致。浏览器记录明确只发起一次实际迁移，原失败验证器记录与后续只读续验分列，未把续验冒充第二次迁移。

本机RTK＋SSD wrapper／Go1.26.11：dockerapp/appmount/execution/lvm race通过；storage/raid/service回归通过；Web Docker/RAID13项通过。RAID实现及首页原型无本批变更。未操作VM、未修改实现；物理盘与其他架构运行未外推，最终固定版本基线/类型/构建由主执行者补齐。
