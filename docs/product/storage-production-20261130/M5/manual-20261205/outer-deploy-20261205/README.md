# 192.168.30.7：授权手工配套部署通过

用户明确授权部署到192.168.30.7。目标仍为重置后的0.17.1/普通EXT4根（boot4045bf90-0a4d-4342-a301-223638a361f5），不能只装新Web。复用已在manual R3通过的后端8287846c、guard5412e310…、网关55b0d71/Unix service、配套block hotplug及75e3a3eb Web原产物；没有重跑SDK或改写固件。实际版本为0.18.1-test20261204a，编译字符串带-dirty来自当时测试夹具工作树；部署前与当前backend源码diff为空，二进制/guard和40项Web全部按已验收SHA核对，不把它当正式SDK发布。

| 分账 | 结果 |
| --- | --- |
| 部署前只读 | 实际x86_64/6.6.144、原普通根UUID aeff47af-c4e3-43a2-a78b-92f13cfe5655、无根沙箱归属/维护意图、无存储任务/MD阵列。空白sdb未操作 |
| 部署 | 5项通过；既有install-candidate-remote.sh配套安装、健康检查，后台执行/usr/sbin/quickstart serve --http-unix /var/run/quickstart/http.sock --unix /var/run/quickstart/local.sock，当前PID10831。需一次QuickStart服务更新，无系统/Docker重启；磁盘操作0 |
| 权限前置 | 仅对已只读核实root所有的固定安装目录移除组写位，原模式存档，具体列表见review.json。不存在外属/符号链接/世界可写目录的忽略继续；未放宽可信门禁 |
| 保全 | /etc/quickstart原JSON、fstab/dockerd/network/dhcp/firewall摘要保持；完整mountinfo、lsblk范围/UUID保持，同boot、存储任务0；没有格式化、分区、挂载、迁移或沙箱启动请求 |
| API | 原LuCI地址和私有HTTP Unix网关已配套，实际授权inventory fresh、tasks空、RAID真实空。Docker/LightHost未就绪如实返回；旧固件根沙箱unknown/SANDBOX_ROOT_FILESYSTEM_UNKNOWN，保持关闭，不装新ROM或伪造能力 |
| 浏览器 | 桌面1440/手机390×明暗4组10项/24图通过；首页、旧紧凑磁盘弹窗、返回焦点、四工作区，无横向溢出，0页面/API错误、0存储POST、0任务变化。选定人工看图范围及剩余A缺口见visual-review.json |

## 备份与来源

原backend/Web/template/guard缺失状态/hook与keep由既有安装器保存在 `/root/quickstart-backups/storage-manual-20261205-c601f62f`。原service、gateway、MANIFEST、目录模式及仅远端root可读的配置归档在 `/root/quickstart-deployments/storage-manual-20261205-c601f62f`（0700）；认证信息没有进入仓库或报告。保持这些两组配套备份，回退应用组件时还需恢复原平台适配器；不拿配置快照覆盖后来新增的任务或数据。

部署脚本只允许此确切boot/无原根沙箱场景，不是绕过保护的通用安装器。没有覆盖旧lab镜像/点。当前机器没有RAID，因此没有在此创建阵列验证挂载卡片；真实阵列的14项/16图限定结果见../r3/raid-ui-extra1。

## 尚未验收范围

系统沙箱/恢复点/维护在该旧ROM不获得新固件资格；不能以运行时升级代替v5不可变组件及独立基础代次。Docker/LightHost实际迁移、该机真实RAID写入、完整A最终人工、ARM/物理盘、SDK/IPK仍另验。人工看图发现首页保留引导小分区的快捷入口显示与后端禁用资格仍不一致；只读核实其format/delete均被实际后端禁止，未提交任何修改。此差异如实保留，未把部署冒充整版UI通过。
