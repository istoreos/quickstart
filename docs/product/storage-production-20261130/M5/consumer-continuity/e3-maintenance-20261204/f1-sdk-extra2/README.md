# F1 第二次追加：浅获取已实证，四包仍未合格

用户答复call_fa9cfada53bf435999925a07bd99ba52，同意追加1轮。构建器910a12df的33项回归、资源预检通过；标准release/deploy/verify后远端current为runtime-910a12dfb63e，脚本/两补丁/测试runtime归档摘要逐项一致。唯一新Build ID为`quickstart-storage-x64-ipk-20261204-e3-source-extra2`，feeds/fast/auto/ipk、JOBS=2。业务源保持7ccbc7c1、未发布runtime版本0.18.1-test20261204a；没有第二次构建。

实际缺目录/缺mirror的base路径执行了depth1精确获取：HEAD为配置的d183d7bb…，isShallow=true，reachableCommits=1，随后全部本地索引生成完成。此前910a12df修复已在真实冷缓存分支得到实证，不再把本轮失败称为全历史clone。

本轮在编译前自然失败：`feed origin mismatch: packages`。只读核实发现packages仍是SDK默认origin `https://git.openwrt.org/feed/packages.git`和旧HEAD d8cd30f4…，配置要求Github canonical origin与079b8812…pin，而本地没有该pin。初始化只遍历可选mirror表；表内没有packages，导致它被漏过，旧索引/目录存在后进入cache路径，最终来源校验正确拒绝。没有跳过校验或手改远端缓存。

本地真实Git复现17项中5项红灯，覆盖漏表旧checkout/缺目录/离线与完整prepare_feeds接缝；额外离线分支两项红灯。修复**185307e3b76537cdf157567d293af6f430ad6c34**改为按已配置feed逐项初始化，以feed来源为真相、mirror仅作可选对象种子；不匹配mirror元数据拒绝，固定pin仍只depth1获取，never缺pin/分支在fetch/clone前停止，最终origin/pin检查保持。完整40项与diff检查通过，代码已提交，尚未部署；没有新SDK复验，不能据此宣布四包通过。

原E3验前/验后精确保全均通过：同boot、九原任务/根/点/登记/配置/独立文件完整摘要和原设备节点不变，来宾OOM0；0业务apply/重启/新VM/外层部署。13次本机采样最低可用内存18.71GiB、SSD31.75GiB。仅新建并移除一个8MiB临时文件验证零区间稀疏化，完整SHA与长度不变，不操作旧镜像；新镜像仍未创建。

本次追加单轮已用完，构建已退出，无后续构建运行。下一次需要追加1轮正式SDK验收：将185307e按标准流程部署，用新Build ID核对成功状态、四包、SDK摘要、六feed锁、补丁快照与包内字节。`qualify-input.py`是本轮未执行的输入检查器，绑定本轮失败ID/runtime；不能直接拿它替代下一轮证据。通过后再自动进入原已授权F2/F3。新SDK四包、真实新系统安装/API浏览器、系统专用回写/普通boot、LightHost/Incus实样、完整A和外层部署仍未通过；M5.3/M5.4不标完成。
