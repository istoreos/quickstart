# F1：已确认阻断态的新未发布 SDK 候选

当前源码提交7ccbc7c1，测试版本0.18.1-test20261204a。原release脚本保持三架构、Go1.26.11、编译参数与Web配置，明确SSD输出；完整后端、相关race、206项Web、类型/生产构建已通过。runtime和40项Web摘要见runtime-input.json，归档以bin/storage-consumer-source-blocked-20261204/SHA256SUMS可独立校验。ARM产物构建不等于ARM设备通过。

SDK builder修改仅更新现有feeds测试补丁的runtime版本/hash、40项资产与LuCI缓存键；保留canonical feed、native hook/Docker补丁与既有协议。构建器26项测试、只读资源预检、提交8e610697、ops-release/deploy/verify均通过；远端current的补丁SHA再次精确核对。未发布归档只作为显式测试输入放入shared下载目录，原文件未覆盖，SHA已核实；未推送、未触发Actions或公开Release。

唯一Build ID：quickstart-storage-x64-ipk-20261204-e3-source-r1，PROFILE=quickstart-storage-x64，fast/ipk，JOBS=2。构建、fetch/状态/SDK摘要/6 feed锁/输入补丁/4包解包分别验收；启动不算通过。目前正式构建进行中，0业务包安装，0外层部署。

下一F2使用单独m5-native-root-source-r1..3-20261204路径和marker，资格与包安装证明须一致；旧Q3工件保持。新增范围/越界/串用负例与原conffile保护通过，离线树与新v5 owner尚未开始，不把准备代码计为新VM结果。

本轮在包编译前受控停止，退出137由明确的专属container stop产生，非OOM。固定提交seed漏了depth限制，实际下载了多余历史；本地真Git复现为5层而非1层，并发现offline仍获取。28项红绿回归通过，修复提交1c0125c；新Build ID见../f1-sdk-r2。原输入/归档/失败状态保留，未删除SDK/shared缓存或操作VM。
