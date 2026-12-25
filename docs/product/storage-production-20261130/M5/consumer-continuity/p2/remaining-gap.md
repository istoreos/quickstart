# 第三轮停止：已找回原任务，旧网络错误仍显示

真实数据流程已通过，但P2完整门禁未通过。三轮上限已用尽，停止生产修改、构建和重跑；P3没有请求重启。

## 已有的准确复现

第三轮以`M3_DROP_ACCEPTANCE=1`执行现有`storage-docker-generic-live.cjs`。真实`docker/apply`仅一次受理，浏览器主动丢弃其响应；生产组件通过task-by-key找回原任务，清除pending键，出现“查看原迁移任务”。[原始结果](docker-ui-r3/review.json)及日志中的10项脚本断言通过，随后原任务真实完成停止、复制、核验、切换与启动，常驻容器/镜像、文件/硬链接/权限/属主/xattr及源目录保留均通过。

但实际手机暗色画面：`docker-ui-r3/docker-accepted-mobile-dark.png`（历史产物，已清理）同时显示“任务已接收”和过期的`Failed to fetch`。脚本遗漏了“找回原任务后旧错误消失”的DOM断言；截图复核补足这一反例，不能以原脚本status=passed宣称P2完整通过。

当前`web/src/storage/StorageDockerHandoff.vue:62`的`found(id)`只清pending、设置taskId、移除preview并刷新状态，没有清掉先前提交失败的error；成功refresh也不会清error。原提交失败被保存在同一error ref，事实已经确认受理后仍展示。这是已确认未知受理流程中的缺陷，无新增产品语义。

## 最小修复及追加轮目标（尚未执行）

1. 仅在`found(id)`收到原任务确证时清旧提交错误。拟变更为`clearPending(); error.value=''; taskId.value=id; ...`。不把清错塞进共用`clearPending()`，因为明确后端拒绝时也会调用它，仍须保留真实拒绝原因。
2. 组件接缝先复现“提交报网络错→找到原任务→旧错误清除”，并保留明确拒绝错误与原键/原任务、不再POST的断言。生产浏览器补“原任务链接存在、pending已清、过期网络alert不存在”，区分脚本功能通过和画面通过。
3. 使用新的配套Web/包输入和一台新的专属VM验证一次真实丢响应受理，保留本轮已完成迁移，不重复本轮任务。原随机提交键没有被脚本持久保留，不能声称仅凭任务ID可重放原key查询；下一次仅在受保护文件记录该键，报告不写其值。
4. P2通过后再执行已规划P3：一次普通系统重启，原生启动同一容器，核对文件/UUID/自动挂载/NoMount、包字节与任务记录，不手动补start。物理断电、根恢复后的应用引用、新包根Runtime/Incus内部卷实样仍各自未验证。

本轮只读保全见[final-readonly-preservation.json](final-readonly-preservation.json)：9个本轮原任务均成功，包关键字节、源/目标文件及元数据保持，原容器运行、无根关联；保全请求storage apply和reboot均0。原两个包失败VM、旧GPT/MBR、正常/部分根及外层不改。
