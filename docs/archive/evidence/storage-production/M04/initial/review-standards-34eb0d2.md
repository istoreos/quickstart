# M04 Standards 复审：34eb0d2

固定 diff：`ed1cb40...34eb0d2`，结合 `26967dd...34eb0d2`。
未将未提交 VM/lab 证据算入固定提交。未操作 VM、未修改生产文件。

## 上轮闭环

- Delete 停用本次阵列 FS UUID 的 fstab；创建在清盘前核对生成的挂载目的地，lab 已移除代做生产收尾的逻辑。
- 确认资源复用 `decodeResources` 的严格运行时验证，原坏 mounts 字段不能进入抽屉。

## 剩余硬违反

**P2 · Q4/Q5/Q7：目的资格校验与 CAS 使用了不同版本的 fstab。**

`backend/modules/storage/ext4/system.go:254` 的 `CheckMount` 先读取 UCI；
`fstab_store.go:32–56` 随后重新读取另一份 original，`87–110` 只检查 UUID/段名，不检查该 original 中其他已启用来源占用目标。
其他模块在前置 CheckMount 后、事务读取 original 前提交另一 UUID→同一 target 时，CAS 接受这份已冲突的 original 为基线，最终创建两个 enabled 的同目标挂载项。
`CheckFstab` 又只核对本 UUID，不会拒绝另一 UUID 同目标，可能虚报开机挂载已就绪。

本机以 SSD 临时 Go `-overlay` 执行真实 `updateFstabFile` 复现：首次 pending 检查时写入外部 UUID 的 `/mnt/review-data` 绑定，函数返回 nil，最终文件中两个 UUID 均 enabled=1、target 相同。
回归输出：`TestReviewFstabConflictBeforeTransactionRead` FAIL，`accepted changed destination and committed 2 active bindings`。

反例路径：
`/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/review-fstab-34eb0d2-r2q62eqj/overlay.json`

命令：
```bash
rtk proxy /var/cache/build-cache/run.sh -- env -u GOROOT /config/.local/share/mise/installs/go/1.26.11/bin/go -C backend test -overlay /var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/review-fstab-34eb0d2-r2q62eqj/overlay.json ./modules/storage/ext4 -run TestReviewFstabConflictBeforeTransactionRead -count=1
```

修复应把来源选择器、同 UUID 及目标冲突的纯资格校验复用于事务实际 original/private tree，验证后再 CAS 同一份内容；后验同时拒绝另一已启用来源占用目标。

Standards 共 1 项 P2；未发现其他已证实的本轮 P1/P2。不代表 M04 规格轴或真实矩阵整体验收。
