# 后端接口优先：契约、实现、30.7验收

用户最新要求：先保证接口实现，UI与设计差异后置。旧NAS/RAID已有yamls和models；新增storage/v1原来直接使用手写领域类型，未完整进入生成链。不能声称此前已在30.7完成所有业务API测试：此前该机只有配套部署与只读10项/24图，正向破坏性/启动闭环在独立VM分别验收。

| 有限里程碑 | 可测试目标 | 当前状态 |
| --- | --- | --- |
| C1 契约 | 实际注册→storage.yaml→quickstart.yaml引用；生成models可重复，旧NAS/RAID地址/请求协议保持 | 已通过：59个操作/206个schema，两个Swagger文档验证、生成确定性核对及路由/DTO边界审计 |
| C2 实现 | 生成DTO进入HTTP请求与成功包络，领域/签名/任务/保护不另建；全后端/故障及相关race通过 | 已通过：完整后端及storage/RAID/server race；签名参数/原键/纳秒时间/大整数/Raw RAID摘要/自动挂载三态等回归 |
| C3 30.7 | 重启后实际boot/资源核实；逐接口只读/认证/参数拒绝与能力拒绝；安全可支持的正向/幂等用专用可销毁资源验证，分别记账 | 接口传输/认证/响应矩阵通过；有效预检与撤销回执通过；正向磁盘实写、使用方和根启动尚未在重置后的30.7完成，缺少可信专用资源/配套环境 |

每门禁最多三次优化，未通过不计完成。测试重阶段串行，Go走SSD、p=2；不运行UI对齐矩阵、不重跑SDK，不发送通知或触碰现有磁盘数据。实际unsupported和未验证范围必须留下逐项结果，不用畸形参数/403代替正向业务完成。

## 生成与分层

契约源backend/yamls/storage.yaml，由quickstart.yaml路径引用。沿用go-swagger v0.33.1，通过原gen-models.py的--storage入口生成models/storage.gen.go；新增模式只在SSD临时目录生成storage，不触碰旧NAS/RAID models。原默认生成流程跳过storage.gen.go，避免删去标准json导入。没有给产品增加swagger运行库或其它Go依赖。

生成DTO负责HTTP请求形状与成功包络；既有domain对象负责资格、签名、原键、任务、命令和恢复。签名计划在请求DTO保持RawMessage，由原领域解码；RAID prepare的嵌套原请求体不做JSON正规化，防止摘要变化。返回的领域对象不穿过第二套业务模型，保留null/空数组及整数语义。原宽松/严格JSON解码策略分别保留，不借本轮改变旧请求协议。

复验命令（Go环境继承GOROOT时应移除旧工具链覆盖）：

```sh
/var/cache/build-cache/run.sh -- env -u GOROOT -u GOTOOLDIR GO=/config/.local/share/mise/installs/go/1.26.11/bin/go GOTOOLCHAIN=local GOPROXY=off GOMAXPROCS=2 GOFLAGS=-p=2 python3 backend/gen-models.py --storage --check
python3 backend/check-storage-contract.py
# backend cwd, same SSD/toolchain wrapper:
go test ./...
go test -race ./modules/storage/... ./modules/raid/... ./server
```

本地完整回归通过不等于30.7所有业务正向验收；后续逐接口记录能力限制。


## C3 第1轮与传输修复

候选120a74b4已在新boot的30.7配套部署通过5项，Web保持75e3a3eb原字节。原配置、UUID、完整挂载及boot保持；storage apply与系统重启均0。

逐接口矩阵前56个操作的认证拒绝与实际响应形状通过；第57个attention/test在通知关闭条件下两次稳定返回LuCI HTTP500 HTML，包含http.lua:65的连接重置104。未发送通知，未进入磁盘操作，不能计完整接口通过。首次失败账native-matrix/review.json保留。

真实TCP回归先红后绿，锁定无输入处理器未消费请求体、Connection: close提前关闭的问题。secureHTTP在已授权处理器结束后沿用有界请求体消费，保留1MiB限制、ReadTimeout、认证/同源/媒体类型保护和业务结果。全后端与server/storage相关race通过；部署后仍需原生复验。Swagger同时订正既有403/413/415文本错误，认证拒绝仍按原协议HTTP200/JSON -1001，不改变业务码。

transport-initial-nullable-build.log仅保留DTO切换期间首次编译失败历史；当前backend-tests.log、race-tests.log及bodyless-race.log分别记录最终通过结果。


## C3 第2轮：当前真实结果

修复af3fa98e已手工编译并配套部署30.7，5项部署读回通过；Web、guard字节保持。通知关闭接口的原HTTP500已变为HTTP200/JSON CHANNEL_DISABLED。第二轮完整59个操作（17 GET/42 POST）逐项认证拒绝和实际响应形状通过；15个GET成功、两个按实际状态拒绝。该矩阵不替代正向业务验收。

另验11类有效JSON预检：后端推荐挂载目录成功；系统范围/不可信磁盘/旧ROM/未安装使用方与不可信配置保持安全拒绝。首份EXT4夹具误用kind=mount，被原业务OPERATION_UNSUPPORTED拒绝，此项不能算有效操作验收；随后仅重跑该一项，使用原协议mount-existing-ext4，得到保留同UUID的签名预检（1 impact/4 steps），未apply。首次结果保留，不把脚本修正当产品修复。

撤销新测试提交生成1条failed/SUBMISSION_CANCELLED控制回执，重复提交与原键/任务查询4次返回同一任务、同文件摘要；这是撤销协议成功，不是磁盘任务失败。未执行磁盘命令。旧RAID两个GET和六个过期票据拒绝另通过8项；首轮脚本误要求旧响应必有success，实际原models使用omitempty，已按既有协议修正后复验，不改产品返回格式。

全部实际作用：配套应用部署与1条撤销回执；分区/格式化/存储apply/通知/系统重启均0。原配置与任务、UUID、完整挂载及boot保持。结束时MemAvailable约1.61GiB，load约0.29，运行时数据盘剩余约29.6GiB，内核OOM记录0；重阶段串行，未新增VM。

逐接口结果及待验范围见[API-MATRIX.md](API-MATRIX.md)。**C1/C2完成；C3传输与只读/安全拒绝完成，C3正向实写尚未完成。** 30.7没有稳定身份明确且可销毁的专用盘；Docker配置目录组可写、LightHost配套运行时缺失，旧ROM根协议不可用。没有放宽身份/目录/固件门禁，也未改现有磁盘序列号或覆盖系统。

下一有限门禁：C3a专用盘上GPT/EXT4与通用卷及原任务幂等；C3b独立使用方与RAID；C3c合格不可变固件上的根启动/恢复点/维护。每项最多3轮；待资源就绪再开始真实写入，不计旧独立VM证据为30.7本轮通过。UI与设计对照继续后置，SDK仍跳过。


2026-12-05用户进一步授权非系统盘可销毁并循环重建，旧“缺少可销毁授权”条件已解除。已有EXT4已通过真实占用/卸载/同UUID重挂与原键幂等，新业务和资源条件见[W1-W5实盘验收账](../api-native-write-20261205/README.md)。真实硬件序列号与运行时/固件条件仍按实际核实，不自动冒充可用。
