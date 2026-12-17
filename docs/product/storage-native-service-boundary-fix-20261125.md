# 第三方服务启动边界修复

## 目标与任务树

QuickStart 不安装或修改 Docker、LightHost、Incus 的 init 钩子。校验仅用于 QuickStart 自己明确发起的迁移、恢复及启动。外部配置变化使旧登记失效；保留数据和记录，不覆盖、不自动回退、不阻断第三方原生启动。

1. 复现：测试机只读检查三个脚本、登记和当前目录；建立能失败的回归测试。
2. 修复：删除脚本注入和固定脚本版本依赖；通过原生服务接口启动；持久化迁移所依据的配置摘要，在恢复及各写入阶段重新核对。
3. 升级：旧记录仍可读，不足以证明当前配置的旧任务停止继续；旧版 CLI 启动钩子只兼容转交原生启动，不再读取旧登记或挂载旧位置。
4. 撤销：逐文件验证当前脚本是否等于“备份＋确定的 QuickStart 注入”；否则拒绝覆盖。备份当前脚本，再只撤销已确认改动，不动配置、任务和数据。
5. 验收：迁移成功、逐阶段中断恢复、LuCI 目录变化、计划后修改配置、同路径其他配置变化、旧登记升级、第三方定制脚本保持、重复撤销、冲突拒绝。最多三轮。

涉及服务重启先说明影响；整机重启、破坏性操作需确认。不能把 QuickStart 操作前检查称为系统启动时缺盘保护。

## 修复前证据

`.7` 三个 init 均有 QuickStart 注入；Docker 配置 `/mnt/mise-runtime/docker`，Docker 未运行。原脚本备份存在。只读取得的 SHA256 见后续证据。

已执行回归：`go test ./modules/storage ./modules/storage/dockerapp ./modules/storage/hostapp -run 'TestNoThirdPartyInitHookInstallers|TestExternalConfigurationInvalidates' -count=1`，三个包均失败：仍有安装钩子方法，Docker 复制 / 启动中断后允许外部 LuCI 目录覆盖的旧恢复计划，LightHost 也接受被外部修改的配置。根因已确认，无须重新归因 ChangeGuard。

## 执行与验收

完成时间：2026-11-26 UTC。共三轮，最终通过；未执行整机重启或破坏性操作。

### 第一轮：移除接管并锁定回归

- 删除 Docker `installGuard()` 与 LightHost `installGuards()`，准备流程不再写 init 或创建 init 备份。
- Docker 只核对原生服务文件的可信属性，不再匹配 / 替换启动参数；LightHost 不再绑定固定的脚本 SHA，升级后也不重新插入钩子。
- 通过软件原生 `/etc/init.d/...` 操作服务；原 `run` 兼容入口直接 exec 原生 dockerd，两个旧 host-check 兼容入口不再读登记或挂载旧目录。冻结与 hotplug 辅助协议保留。
- 登记增加配置摘要。外部修改目录或同路径下其他配置、旧记录无充分依据时，状态提示登记失效，旧恢复与后续写入停止；读取状态不写回登记。
- 存储全模块、Docker / LightHost 及服务层测试通过。原成功迁移和逐阶段中断恢复测试继续通过。

### 第二轮：并发修改与安全撤销

- 在准备、停服、复制、校验、切换及启动等阶段边界再次比较配置；不把外部修改重新登记为新的可信基线。
- 原生 Configure / Switch 返回**本次实际写入内容的摘要**，不把随后读到的未知配置当作自己写入。写入后外部再修改时下一阶段停止。
- Docker / LightHost / 兼容 CLI 的 `go test -race` 通过；旧登记、同路径改配置和各阶段改配置的拒绝检查通过。
- 显式撤销工具 `scripts/ops/repair-storage-service-hooks.py` 默认 dry-run。只有当前文件精确等于原备份加已知 QuickStart 注入才撤销；额外定制、缺失备份、符号链接等拒绝写入。已升级且没有 QuickStart 引用的脚本保持原样。
- 工具测试覆盖精确撤销、其他管理员附加修改、缺失备份、重复运行与原生升级脚本保留；`.7` 三个脚本 dry-run 均能精确证明注入范围。

### 第三轮：实机修复、兼容与验收

- 备份目录：`/root/quickstart-backups/native-service-boundary-20261125`。含原二进制、修复前脚本和服务配置 / 任务记录压缩备份；没有复制或迁移存储数据。
- 三个脚本仅撤销已确认 QuickStart 注入，修复后内容与原始备份 SHA 一致；重复 dry-run 均显示保留原生脚本。
- 首次候选沿用了本工作树旧 TCP 服务入口，未保留测试机已部署的 Unix HTTP API，导致 LuCI 短暂不可用。立即只恢复原 QuickStart 二进制和管理服务，未恢复 / 覆盖任何配置或数据。随后在当前分支保留既有已审查修复 `e55c0d3` 的 HTTP Unix listener 及其测试，再构建和部署。没有修改其他 worktree 或 LuCI 控制器。最终 HTTP socket `/var/run/quickstart/http.sock` 权限 0600，3038 不再监听。
- 只重启 QuickStart；Docker 原先停止，之后通过原生 start 启动，实际运行路径 `/mnt/mise-runtime/docker`、驱动 overlay2、1 个容器。后续重新部署 QuickStart 未重启 Docker。LightHost / Incus 未重启。
- 实机 Docker 与 LightHost 状态返回 `*_REGISTRATION_INVALID`，旧登记仍可查看；显式请求旧 resume 预检被拒绝，没有生成新计划或任务。Docker 原生运行不依赖旧登记。
- 用户的 dockerd / lighthost / runtime.env 配置、两个登记文件、已部署前端、84 个终态任务逐文件哈希保持一致。全体 JSON 中仅 `attention.json` 被原有后台提醒轮询更新，不宣称所有记录字节不变。
- Playwright 桌面 1440 / 手机 390 的 Docker、LightHost 提示共四视图通过，无页面错误、HTTP 错误或存储写请求。首次测试工具误拦只读 ubus RPC 造成 XHR aborted，修正只读 RPC 白名单后通过；初次结果保留。
- `go test ./cmd/backend ./cmd/storage-guard ./modules/storage/... ./service -count=1`、竞态测试、标准后端构建及 `git diff --check` 通过。新增及原有 RAID、EXT4、LVM、恢复点、任务等存储回归均保留通过。

## 能力与验证边界

- **QuickStart 操作前 / 阶段间检查不能保证系统启动时缺盘保护。** 当前本轮不再接管原生 init；原生服务在缺盘、延迟盘、只读文件系统等情形下的系统级策略，需由 Docker / LightHost / 系统所属模块提供和单独验收。
- 历史 `test-storage-docker-boot.py`、`test-storage-host-boot.py` 依赖已移除的注入式守卫，已在 SSH / 重启前直接拒绝执行，旧通过结果不适用于本修复。
- 本轮迁移与各阶段恢复通过隔离 Provider 故障测试验证；实机核对原生启动、保留外部修改、旧恢复拒绝与文件哈希。未在用户现有 Docker 数据上重新做迁移，未执行真实拔盘 / 重启 / 格式化验收。
- 旧记录缺少配置摘要不自动补签或删除；QuickStart 旧交接暂停，原生软件继续管理自己的服务。重新接管需显式核对，不能用“读取当前配置然后自动接受”绕过冲突。

证据：[实机接口与记录保持](evidence/storage-native-service-boundary-20261125/live.json)、[最终部署](evidence/storage-native-service-boundary-20261125/deploy.json)、[源码与验证命令](evidence/storage-native-service-boundary-20261125/verification.json)、[四视图页面检查](evidence/storage-native-service-boundary-20261125/ui.json)。
