# M04 Spec 初审

固定比较：`26967dd...ed1cb40`。仅审已提交代码；未把明确待验的4Kn/故障/重启矩阵记为虚假完成。

1. **P1，Q4/Q5（里程碑37–38行）“核对事实／边界可信”**：`raidexec/scope.go:177–189`将可变资源整对象恢复为旧值，`members.go:120–128`仅核对文件系统和成员集合。Recover同时加入预期成员、意外将级别raid1改raid5及配置成员数2改3，仍被accept接受。应仅放行本操作应改变的字段，保留其余布局承诺。
2. **P2，M04-02及接入文档30行“成员或状态变化会使删除确认失效”**：`StorageRaidWorkspace.vue:127`仅watch草稿；轮询替换state.arrays后draft.array仍是旧对象，成员/状态变化不清除确认。后端会拒绝写入，但页面确认仍可提交。
3. **P2，接入文档24行“输入阵列名称并勾选确认”**：同组件48–49行仅有复选框，缺少删除名称输入和相等检查。

无新增业务范围扩张。初审不通过；最严重为已知成员转换掩盖未批准的静态布局变化。

## 反例验证

纯代码临时overlay，未修改仓库代码、未访问VM：

```text
TestReviewMemberTransitionMustRejectUnrequestedLevelChange
FAIL: unrequested raid1->raid5 and configured-member-count change was masked by whole-resource projection
```

命令：`/var/cache/build-cache/run.sh -- env -u GOROOT /config/.local/share/mise/installs/go/1.26.11/bin/go -C backend test -overlay /tmp/quickstart-m04-review-spec-ed1cb40/overlay.json ./modules/storage/raidexec -run '^TestReviewMemberTransitionMustRejectUnrequestedLevelChange$' -count=1`。

该反例复用生产同形核对（arrayUnchangedFilesystem + verifyMembers），父来源、目标UUID及预期新成员不变，仅额外改变阵列级别和配置成员数；预期拒绝，实际accept返回nil。临时fixture只用于规格反例，不作为真实设备验收。
