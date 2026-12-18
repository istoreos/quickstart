# F1 三轮停止：正式四包未通过，缓存修复已可复验

当前目标是把已确认阻断态的生产提交7ccbc7c1打成明确未发布的SDK四包，再进入新不可变系统和专属VM。本轮三架构runtime/guard、40项Web资产与归档摘要已通过；这不能替代SDK安装或原生运行时验收。

| 分账 | 结果 |
| --- | --- |
| 已确认A阻断态生产源 | 完整后端、相关race、206项Web、类型/生产构建、8组合16图的真实GET+候选内容接缝检查通过；原9任务/控制/boot、Docker和旧设备节点保持 |
| F1 R1 | 包编译前受控停止。固定pin的seed缺depth限制，真Git最小复现5层历史而非1层；并发现never错误联网。修复1c0125c，28项通过 |
| F1 R2 | 新BuildID使用1c0125c，真实depth1获取基础pin通过；nas_luci canonical TLS超时，退出128。后续同镜像TLS探测200/证书校验0 |
| F1 R3 | 取得nas_luci固定pin后，仅packages.index缺失使auto/fast转入SDK更新，抛弃已seed基础库并全历史clone；保存sdk.log/build.status，核实专属BUILD_ID/工作区/输出/镜像后受控停止。OOMKilled=false，退出137是停止产生 |
| 当前本地修复 | builder提交3a166e624d48586be5447356b7cba82349123c00：先本地生成索引再判断缓存；canonical origin、固定pin、always与never规则仍验证。3个新分支检查及全31项通过；未部署、未开第4轮 |
| 新原生系统 | 独立工件命名与包来源绑定检查已提交84b7df89（固件5项、工厂/包12项）；实装浏览器入口已备，F2/F3尚未运行 |

R3最小复现直接驱动原prepare_feeds：三个真实已缓存Git checkout、一个缺失索引；旧代码错误进入网络更新而失败，always/never对照通过。修复后完整31项通过。初始反馈夹具的WORKSPACE被脚本固定值覆盖，修正夹具后才采集cached-index-red.log，不把这个设置错误作为原因。没有替换SDK运行中不可变代码、伪造缓存来源、改origin或放宽包校验。

资源：SDK JOBS=2；实际容器约50–194 MiB，宿主可用约17–18 GiB、磁盘153 GiB。TLS探测单容器128 MiB/0.5CPU、25秒上限，已结束。没有新增VM、业务apply、既有VM重启或外层部署；旧35个QEMU仍保留宿主暂停状态，原COW/RAM和当前E1/E3现场保持。没有手动删除共享SDK/download/ccache。

**按用户每门禁三轮上限停止实际构建，等待追加1轮授权。** 追加轮具体动作是：将已提交且31项通过的3a166e62按ops-release/deploy/verify部署到构建器；用全新Build ID重跑相同四包，核对成功状态、校验和、SDK/六feed锁/补丁快照与包内准确字节。通过后自动进入已授权的F2/F3。M5.3/M5.4、正式包实装、系统专用回写与外层部署仍未完成。
