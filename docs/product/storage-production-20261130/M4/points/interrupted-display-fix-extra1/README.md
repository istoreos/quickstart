# F3h 原点只读展示修复：追加一轮限定通过

用户同意追加一次修复与验收。当前 R3 专属 VM、原失败任务及两点保留，没有重做恢复或制造新中断。

| 验收范围 | 结果与证据 |
| --- | --- |
| 原问题反馈 | [before-api-red.json](before-api-red.json)：实际原 A/B 列表为空，精确身份断言失败 |
| 新领域回归 | 13 个子用例：无显示缓存、根/任务/所选快照/兄弟点绑定不符，任务或历史缺失、根/意图/历史损坏；两个全新 manager/monitor 与重复读取，Reader 零调用、持久字节不变 |
| 领域与 race | domain-race.log：`domain-race.log`（历史产物，已清理）：recovery、sandboxboot、execution、sandboxapp 通过 |
| 旧业务回归 | backend-full.log：`backend-full.log`（历史产物，已清理）：storage/RAID/server/backend/guard/lab/service/NAS 通过 |
| 前端 | web-tests.log：`web-tests.log`（历史产物，已清理）：152 通过；类型：`web-types.log`（历史产物，已清理）与es2015 生产构建：`web-build.log`（历史产物，已清理）通过，实际输出为命令文件中的 SSD 路径 |
| 部署 | deploy.log：`deploy.log`（历史产物，已清理）：仅 R3 专属 VM，安装与运行读回通过；部署前目录可信性检查保留 |
| 原任务与数据保护 | [部署前 4 项](before-deployment-readonly.json)、[部署后 10 项](after-deployment-readonly.json)通过；原失败任务完整文件 SHA 与控制/点/意图/卷登记/fstab/anchor/ROM/runtime guard/Web 摘要保持；同 boot，部分根没有任何挂载 |
| 严格生产浏览器 | [browser-strict/review.json](browser-strict/review.json)：10 组、16 图通过，diagnostic=false、gaps=[]、storagePosts=[]、errors=[]；两入口/两尺寸/明暗的原行、所选名称、原任务查询、刷新、滚动、焦点与返回 |

根因是 monitor 的显示采样复用了 currentRoot 当前激活 boot 要求。修复复用可信外部记录校验和原投影；只在 interrupted 意图、原失败任务与原点全部精确匹配时显示已登记身份，所有动作继续禁用。available 记录显示 unknown；fresh 是登记读取新鲜度，不是实际快照或恢复资格。根、点、普通 EXT4/RAID 与所有写入的 currentRoot/guard 准入均不变，无新增 API 或产品交互。

候选 `m4h-interrupted-display-extra1-20261201`：backend SHA256 `abdf8791291971e1b1c876e10b9c612788933144b0d1b0654243586d516c8cb2`；Web index `bc8365f9958f7d8a44781307ff98fe3434e0cc3594b026d59a4d7d4b9c8d46a0`，asset `7d7ef26f9617`。构建了生产 Web 以验证，但部署复用原已通过 ZIP，guard 与 ROM 同样保持。原任务的计划签名不进入报告，完整文件 SHA 仍证明其不可变。

本轮不增加根恢复、清理 apply、guest reboot、格式化、fsck 写修复、原 LV 或点的挂载/删除。此前9项实际进程中断、12项数据只读续验、8项 backend 重启证据继续分别计账。并未测试物理断电、ARM运行、外层部署或维护。独立卷内容此前已核实，本轮不重复挂载；当前基础系统缺少原根视图挂载条目，未自动修复。F4维护与整版剩余缺口另行推进，当前中断VM继续保留。

`*-command.json` 保存实际执行命令，`candidate-source.sha256` 保存候选源文件摘要；所有构建缓存、临时输出均在已核实的 SSD 路径。
