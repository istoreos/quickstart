# F1 第三次追加：feed 初始化通过，原生工具依赖缺失停止

用户答复call_c901213d162f47619ff7e46e2a05b2a7，同意追加1轮。185307e完整40项与资源预检通过，按标准release/deploy/verify部署runtime-185307e3b765；核实脚本、原两补丁和未发布0.18.1-test20261204a归档准确SHA。唯一新Build ID为`quickstart-storage-x64-ipk-20261204-e3-source-extra3`，feeds/fast/auto/ipk、JOBS=2。业务源仍7ccbc7c1，不另启第二个SDK构建。

前轮来源缺口已获真实验证：base和packages都完成depth1精确初始化；packages origin为配置的Github canonical、HEAD为079b8812…、可达提交1个。SDK继续配置和依赖编译。Unbound上游源码下载较慢，但临时文件实际从4到5到6MiB增长，因此保留正常传输，没有人为中断或替换下载来源。

本轮未通过：Unbound首次并行构建失败；同Build ID内构建器自带的一次串行详细重试也失败，真实configure报告`protoc`/`protoc-c`缺失，dnstap需要原生生成工具。build.status=failed，未fetch失败构建或收集部分包冒充四包。所有实际SDK构建已退出，尚无新四包资格、安装、浏览器或VM结果。

已提交构建器修复**98ab9d357b72f1a7a0ec803d2654412aff8d80b8**，尚未部署：为当前固定feed的Unbound增加第三份显式profile补丁，声明`PACKAGE_libunbound_dnstap:protobuf-c/host`；复用原生host配方已有的protobuf/host链。保留功能配置和目标端依赖；没有更改业务后端、guard、Web、Docker native init或runtime归档。真实固定Makefile的GNU make复现3项中2项先红，补齐DUMP无配置阶段后完整44项通过；重复应用补丁保持幂等。

额外用**当前真实SDK的package-metadata.pl/metadata.pm**和实际三份packageinfo，在新临时目录生成依赖图并由GNU make求值：开启仅新增protobuf-c/host边、关闭保持同配置原图、原目标依赖保持、原生protobuf/host链可达，4项通过。SDK输入前后SHA精确不变，0包编译/0新Build ID。诊断早期断言误假设没有原目标依赖、又将关闭态与开启态作基线比较；已改为同配置对照，保留所有原依赖。这项证明构建图接线，**不等于host工具已实际构建、configure已通过或四包合格**。metadata-proof-diagnostic.py是只读SDK加临时输出的诊断复现，非生产功能。

原E3验前/验后精确保全均通过：原boot、九任务/根/点/登记/配置/独立文件SHA和原设备节点保持，来宾OOM0。另按实际mount major:minor→sysfs DEVNAME→blkid核实根FS UUID 84b1afb3…、基础UUID a38dd99f…均保持；实际mount来源显示原FD，不跟随另一进程的/proc/self/fd。0业务apply/重启/新VM/外层部署。

资源共74条本机采样，最低可用内存18.55GiB、SSD31.03GiB；前期为快照与12次5秒采样，下载后期至SDK失败为连续5秒采样，不能称全构建每5秒覆盖。远端选定docker stats样本最高约763MiB/2.4核心，不宣称全程峰值。SDK退出后采样器也已停止；旧35个暂停QEMU、当前E1/E3和原镜像均未操作。

本次追加1轮已结束，停止新的实际构建。下一轮需标准部署98ab9d3、使用新Build ID，实际构建原生host工具及四包，核对成功状态、SDK摘要、六feed锁、**三份**补丁快照和包内字节。当前qualify-input.py仅绑定本次失败ID/185307e/两份旧补丁，未运行，不可代替下一轮证明。通过后继续原已授权F2/F3；LightHost/Incus实样、完整A、外层、ARM/物理盘及M5.3/M5.4仍未完成。
