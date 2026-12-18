# M07 开发限定 Spec 复核：4525da8

固定范围 `0aa2ddd...4525da8`。原“未知范围仍可预检”的P2已闭环；**最终准入仍剩1项P1，未给 scoped PASS。** 不计整体验收失败轮次。

**P1，最终创建未重新核对当前内核分区映射。** Q5要求后端保证写入身份/范围（`storage-milestones-20261122.md:38`），M07-04要求稳定资源交接（:198）。`hostapp/source.go:14` 仅Capture时调用QualifiedSource；:38的CheckSource不再调用。`native.go:486` 的sameGeometry不比较kernelStart512/kernelLength512/kernelRangeState，:571又用原p.Resource核对GPT。预检后若内核分区映射仍为另一偏移、原GPT已恢复，当前PARTUUID、parted Extent、块容量及rdev都可不变：指纹与raw GPT都通过，但Incus写的是偏移后的块节点。具体反例：批准start=2048/length=524288，当前kernelStart512变4096，Extent/GPT/容量不变；当前QualifiedSource明确返回范围不符，CheckSource和sameGeometry却接受。应在实际打开前/后对当前资源重跑同一QualifiedSource，拒绝映射未知或矛盾，再核对原批准证明。

最小本机反例已失败：`/tmp/quickstart-m07-spec-4525da8/overlay.json`，`TestReviewFinalSourceCheckRejectsKernelRangeDrift`。这不是要求增加新存储能力，而是使现有最终资格与预检一致。

其余修正已核对：复用M05资格、fresh ranges及真实GPT条目/摘要，原未知范围反例现通过；owner ready快捷路径也核对管理UUID及实际运行池/容量，安装缺失不开放计划；旧来源持久指纹、固定等待FD/租约和owner操作checkpoint没有发现回退。本机hostapp/lvm/dockerapp/purpose race与Web16项通过。未操作VM、未改实现；其余启动矩阵及正式页面待验不据此判失败，未发现其他明确P1/P2。
