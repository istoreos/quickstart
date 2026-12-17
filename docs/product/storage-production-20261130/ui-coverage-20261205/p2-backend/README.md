# P2 后端：普通文件系统独立开机挂载策略

复用 ext4 与 editor 签名、租约、任务及既有 System.ConfigureMount/CheckFstabMode。autoMount 为可选 nullable boolean；省略保留旧 enabled=true 与旧签名内容。false 仅允许普通文件挂载，禁止用于无挂载、删除、应用使用方；挂载前核对 pending 配置，执行后读回 UUID 策略。既有 EXT4 挂载保留文件与 UUID，不格式化。

YAML 为来源，官方 go-swagger 生成 models。顺带修正 editor/plans 响应以前误指向普通 EXT4 preview 的契约，明确 operations/preserved/bounds/owner；扇区仍是十进制字符串。

- 领域与 storage 传输回归通过：domain-and-transport.log。
- 完整 backend `go test -p 2 ./...` 通过：full-backend.log。
- ext4 / execution / storage 三包 race 通过：race.log。
- models 再生成一致性与接口契约检查通过：models-check.log、contract-check.log。
- targeted.log 保留首次测试观察器错误（旧 UUID 解除策略也计一次 false、原 fake Fstab 不更新 mountedUUID）；修正证据读取后 targeted-r2.log 通过。未放宽领域保护。

上述为本机领域/传输测试，不代表新 false 策略已在 VM 实写；部署与只读 API 另记。原 RAID 协议、LVM 与使用方流程不重建。
