# F1 获准追加1轮：冷缓存路径仍未通过，已停止

用户在66a4d28b后同意追加1轮正式SDK四包验收。本轮重新通过构建器31项与资源预检；按ops-release/deploy/verify部署3a166e62，核实远端脚本、runtime补丁及7ccbc7c1测试归档的准确SHA。唯一新Build ID为quickstart-storage-x64-ipk-20261204-e3-source-extra1，JOBS=2；没有第2次追加构建。

实际执行已重建packages等本地索引，但清除上轮不完整base checkout后，配置中的只读base mirror不可用。此前seed逻辑仅对已存在Git目录或带分支的full feed作准备，对“固定pin＋目录缺失＋mirror缺失”直接交给SDK；SDK因此进入全历史clone，尚未编译包。保存sdk.log/build.status后，核实专属BUILD_ID、Docker镜像、不可变workspace和output，受控停止唯一容器。退出137由显式停止产生，OOMKilled=false，不是机器OOM。

这是前轮31项覆盖遗漏的冷缓存分支。直接驱动原seed_feed_checkouts的新真Git用例，在0.807秒内复现两个失败：没有生成固定pin checkout；never模式没有正确报告缺失。修复提交**910a12dfb63e18e0de5bf45af5663af7b0c98d3b**：无mirror时从canonical origin初始化固定pin目录，复用depth1精确获取；离线缺失在创建目录和联网前停止。完整33项通过（0.929秒），原origin/pin校验和always/never行为保留。修复尚未部署，不临时修改运行中SDK或用本地开发feed伪造来源。

资源采样：容器0.12% CPU/69.14 MiB；当前宿主可用18.73 GiB、SSD31.78 GiB。没有新增VM、业务apply、既有VM重启或外层部署；原E3同boot、九任务/根/恢复点/登记/配置/独立文件摘要与原设备节点保持，来宾OOM0。旧35个QEMU、E1当前VM与全部原镜像/失败现场保留；没有手动清理共享SDK/download/ccache。

**本次单轮授权已用完，实际构建停止。** 下一次需追加1轮授权，将已提交且33项通过的910a12df按标准流程部署，使用新Build ID完成正式构建、fetch、状态/SDK摘要/六feed锁/补丁与四包字节核对。通过后自动进入原已授权F2/F3。当前没有合格新四包；F2新不可变原生系统、F3系统专用回写与普通boot、LightHost/Incus、完整A及外层部署仍未通过，不把M5.3/M5.4标完成。
