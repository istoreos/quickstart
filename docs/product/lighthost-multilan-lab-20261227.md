# LightHost 多 LAN 虚拟测试拓扑

测试机：`root@192.168.30.7`，iStoreOS 25.12.6。2026-12-27 已实施并验证。此拓扑只为开发测试；不连接物理或虚拟交换机外部端口。

| 作用 | 系统接口 | 网段 | 连接 |
| --- | --- | --- | --- |
| 管理 WAN | `eth0` / `wan` | `192.168.30.7/24` | 原路由 `192.168.30.1`，未改动 |
| 原 LAN | `br-lan` / `lan` | `192.168.100.0/24` | 原有 `eth1/eth2`，LightHost 当前接入此处 |
| 测试 LAN | `br-lh-test` / `lh_test_lan` | `192.168.120.0/24` | 空桥 + `lh-lan-test` namespace 的 veth 测试客户端 |

`network.lh_test_bridge` 使用 `type=bridge` 与 `bridge_empty=1`，使空桥在没有额外物理网口时也能由 netifd 建立。`network.lh_test_lan` 有独立 IPv4、`dhcp.lh_test_lan` 与 `firewall.lh_test_zone`；只允许该 zone 转发到原 `wan`，没有到 `lan` 的转发。现有 `eth0–eth2`、`br-lan`、`lighthost-lan` 均未改动。修改前三份 UCI 文件的备份在设备管理卷 `upgrade-candidate-20261227/multilan-before/`，不要在未来配置已变化时整份覆盖恢复。

## 测试客户端

仓库脚本：[lighthost-multilan-client.sh](../../scripts/lab/lighthost-multilan-client.sh)；测试机已安装为 `/usr/sbin/lh-multilan-lab-client`。

```sh
ssh root@192.168.30.7 '/usr/sbin/lh-multilan-lab-client status'
ssh root@192.168.30.7 '/usr/sbin/lh-multilan-lab-client down'
ssh root@192.168.30.7 '/usr/sbin/lh-multilan-lab-client up'
```

UCI 测试 LAN 配置会保留；namespace 与 veth 是运行态，设备重启后用 `up` 重建。`down` 只删除模拟客户端，不删除第二个 LAN。

## 验收事实

- Quickstart `/lanctrl/v2/networks/` 同时返回 `lan` 与 `lh_test_lan`；后者 `state=up`，独立设备 `br-lh-test`、前缀 `192.168.120.0/24`、DHCP 绑定和版本齐全。网关候选 `default` / `self` 可用，对模拟设备的路线预览返回 `canApply=true`。
- namespace 经 DHCP 得到 `192.168.120.110`；脚本删除并重建后再次得到 `192.168.120.123`、网关/DNS `192.168.120.1`。访问测试网关和 `1.1.1.1` 成功，访问原 LAN 的 LightHost 来宾 `192.168.100.164` 失败。Quickstart 设备清单将模拟 MAC 归于 `lh_test_lan`。
- 原 WAN 默认路由仍为 `192.168.30.1 dev eth0`，Quickstart 与 LightHost 服务运行，LightHost 主机 API 返回 200。

## 与正式多 LAN 产品的边界

这个环境已可测试 Quickstart 的多 LAN 发现、设备身份、DHCP、网关路线与隔离。LightHost 当前仍将 Incus 网卡固定接到 `lighthost-lan`，且主机路线接口只将该桥对应到 `br-lan`；**创建第二个 LAN 不等于 LightHost 主机已支持切换 LAN**。下一步需在 LightHost 增加每台主机的 LAN 绑定、网卡切换预览、地址更新观测与失败回滚，之后再让测试主机接入 `br-lh-test`。

如果要验证真实 VLAN 标记和交换机链路，在虚拟化宿主机给此 VM 增加一块连接到隔离 vSwitch 的 vNIC；需要 tagged VLAN 时再将该 vNIC 接到允许 VLAN 120 的 trunk，并在客体中建立 VLAN 120 设备。当前 `eth1/eth2` 无链路且属于 `br-lan`，直接在它们上面加 VLAN 不能验证外部 trunk，还会改变原 LAN 的端口关系。纯软件 `br-lh-test + veth` 足够先验收多 LAN 业务逻辑。[Linux veth 文档](https://man7.org/linux/man-pages/man4/veth.4.html)说明 veth 可连接网络命名空间；[OpenWrt 网络配置说明](https://lists.openwrt.org/pipermail/openwrt-announce/2021-May/000016.html)给出 `device`/`interface` 分层的 UCI 桥接语法。

如需移除整个测试 LAN，先运行客户端 `down`，再仅删除 `network.lh_test_bridge`、`network.lh_test_lan`、`dhcp.lh_test_lan`、`firewall.lh_test_zone`、`firewall.lh_test_to_wan` 五个 UCI section，提交相应配置并重载 netifd、dnsmasq 与 fw4；不要恢复整份旧 UCI 文件。
