# P1 测试IPK构建与解包接缝：限定通过

SDK第3轮通过，`make fetch`回执与全目录SHA256SUMS、六个feed锁、固定SDK hash及两份实际补丁快照一致；严格四包元数据/架构与关键字节检查4项通过。证据见`package-review-r3.json`、`sdk-round3.json`、`r3-build.env`及`r3-feeds.lock.txt`。这是未发布x86_64测试IPK构建/解包，不含包安装、业务迁移、ARM运行或根固件Runtime资格。R1/R2失败保留；以下准备记录按时间理解。

P0只读来源基线通过；原已部署5305ac7e与所有旧VM保持，本项不把其原生结果转计为新包验证。

已实现的最小变更：block-mount所属10-mount仅在guard完全不存在时保留原生hotplug，guard安装/失败/损坏链接不回退；仍要求完整嵌入脚本/原协议/可信安装路径匹配。真实shell接缝7场景先有缺失guard的add/remove红灯，再绿；完整storage/RAID/NAS/server/service/cmd与6相关包race通过，ext4 race 184.405s。前端未改，不重跑Web。

隔离nas工作树安装现有release归档中已包含的guard文件，升级keep列表沿用现安装器的/etc/quickstart/保存规则，覆盖全局存储/恢复/任务控制；不预置或覆盖用户状态。guard归quickstart，10-mount归原block-mount，不重复声明路径。此为配方实现，尚无SDK解包或升级运行验证。

SDK复用已校验缓存OpenWrt24.10.1 x86-64，与测试固件fstools 408c2cc4来源一致；官方SHA/源码URL在primary-inputs.json，测试包不等于上游发布。Docker27.3.1及其原生连接补丁须走原packages feed与SDK，不能由QS在线替换。根只读固件manifest仍另行输入/验收，不借可安装包宣称启动资格。

下一步：冻结生产hook/guard输入，prepare固定feed补丁与独立builder部署，运行make test/preflight、唯一新BUILD_ID构建并解包核对。每个实际P1门禁最多三轮失败优化；未产生真实构建结果前不计通过，不更新旧VM或共享current、不推送/公开发布、不清缓存。

发布准备仍复用scripts/ops/release.sh，新增WEB_BUILD_DIR显式SSD路径，仅该分支直接调用同一Vite生产配置并跳过未被tar使用的额外ZIP；默认调用保持。现有ops安装/回退契约检查通过。当前源码旧RC版本改为明确未发布0.18.1-test20261203，以便源码/归档/包元数据一致且不覆盖已有官方输入；没有发布或更新旧VM。版本相关api/cmd/server另做针对性回归，所有构建须从干净提交开始。

发布构建R1（不是SDK/VM）三架构编译和原verify-go-binaries均通过，但新增npm exec分支在repo根工作目录找index.html失败。保留runtime-release-r1.log；仅修正为显式cd web后执行同一Vite命令，R2使用新的SSD输出目录与干净提交，不覆盖R1、不用旧HDD dist充当新产物。此发布门禁剩余2轮；SDK/VM仍未计通过。

SDK R1真实门禁在package/block-mount/download停止，尚未进入该目标编译。block-mount是fstools源码的产物，原builder默认把二进制包名当源码目标。直接驱动实际build_format的回归先以42复现；可选BUILD_TARGETS只影响clean/download/compile，产物收集PACKAGES仍四项严格不变，默认profile不变。初次转绿测试夹具漏设原prepare_feeds提供的LAST_FEED_UPDATE_MODE，保留失败日志并补齐夹具，不计为SDK R2运行。SDK R2须新builder提交/独立实例current/新BUILD_ID，不覆盖R1证据。

发布R2已通过原release流程：Go1.26.11三架构及配对guard、40项Web与MANIFEST归档读回，SHA6a1bcf56…；只证明构建，不证明ARM运行。builder独立实例34ce9fb部署/验证后SDK R1因block-mount源码目标错配失败。fe5ba66分离可选BUILD_TARGETS与严格PACKAGES产物名单，23项本地回归通过；独立current更新后新BUILD_ID quickstart-storage-x64-ipk-20261203-r2正在编译，旧两实例指针不改。构建配置seccomp/过滤支持均y，仍须后续原生运行验证；尚无包安装或新VM写入。

解包检查器沿用原verify-home-ipk的内存解析，拒绝归一化重名及越界路径、不安装/执行脚本；三项测试通过。实际SDK状态必须success、SHA256SUMS/feeds.lock/build.env齐全，再核对四包版本/架构、原guard与backend字节、40项Web与cache版本、block-mount独占精确hook、原生Docker init及补丁标识；目前未执行包通过断言。

SDK R2在四包均编译生成后，收集器仅搜索feeds输出，漏掉`bin/targets/x86/64/packages/block-mount_2024.07.14~408c2cc4-r2_x86_64.ipk`，因严格缺包停止，仍记失败。四个编译包独立保全至本地持久bin目录，旧失败release不修改；只读关键字节诊断通过四项，不转为SDK门禁通过。实际collect_packages shell接缝红灯复现found 0，原生/feeds重名也复现了误收；4d273f3仅让既有INCLUDE_SDK_PACKAGES=1搜索SDK原生target目录，保持原feeds范围和精确唯一产物。26项回归通过。

4d273f3从干净提交打包，独立实例部署/verify通过，旧两个current指针保持；新BUILD_ID `quickstart-storage-x64-ipk-20261203-r3`进行中，是本SDK门禁最后允许一轮。P1没有package-install或新VM写入通过；P2仅[脚本/夹具准备](../p2/README.md)。未发布输入归档和夹具另有本地持久副本，不只依赖SSD缓存。
