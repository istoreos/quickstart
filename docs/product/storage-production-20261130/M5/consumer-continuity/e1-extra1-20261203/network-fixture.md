# 新专属 VM 的网络夹具

外层被用户重置后的只读事实见 outer-reset-readonly.json：旧包、普通基础 EXT4 根，有 eth0/eth1/eth2。E1 新 VM 只有 eth0，不能直接沿用外层的三网卡配置。外层与三个保留 VM 均未改。

新 VM 的第一次 LAN 修正使 br-lan 接到 eth0，解决缺桥探测，但冷启动后暴露 eth0 同属 WAN 与 LAN 桥的角色冲突。原根开启任务实际成功；观察脚本的 SSH TimeoutExpired 没有被原 RuntimeError 分支处理，保存失败报告并停止，没有重发开启或重启。随后通过只读串口核实原 task、原 LV/FS 和实际根挂载，再恢复 SSH 查询。

最终夹具仅作用于 rootqual4、确切 managed-root boot：eth0 是 10.0.2.15/24 的 NAT WAN，默认网关 10.0.2.2；br-lan 是 172.31.254.1/24，启用原生 bridge_empty，保留原 DHNS 虚拟端口 dheth0，无物理端口。原生服务全部保留。测试 SSH/Web 的 WAN 放行仅限 NAT 控制端 10.0.2.2，QEMU 仍 restrict=on，宿主仅监听 localhost 转发。

先把有效 /etc/config 和物理基础 /overlay/upper/etc/config 的 network/firewall 四份原字节全部保存到宿主私有目录（0700/0600），之后才分别用原生 UCI 修改。不能假设 /ext_overlay/upper 一定已有配置副本：新根可继承基础下层。没有直接覆盖配置文件，也没有以重置功能同步基础配置。

第一次提交使用 -P，仅生成 delta，最终字节相等检查拒绝，未 reload。核对原生 [UCI cli.c](https://git.openwrt.org/project/uci/tree/cli.c) 后确认 -P 设置 CLI_FLAG_NOCOMMIT；只对已经核实的本轮 delta 使用 -t 完成原生提交，随后一次 network reload、一次 firewall reload。未清空系统共享 UCI pending，未重发存储请求，未重启。

single-nic-fixture.json 的六项实测通过：同 boot/原任务、四份原字节私有保留、物理 WAN 与空 LAN 桥、受限控制规则、基础与当前有效字节一致、Docker/fstab/登记/根关联及原开启任务摘要不变。随后 enable-outcome-continued 的十五项通过。配置内容不进报告或代码；报告仅保留摘要和本夹具固定地址。

这是测试环境修正，不是原 E1 merged 残留的原因结论。原生 TERM/KILL 和挂载命名空间仍须在后续正常迁移／真实复制中断中独立取证。
