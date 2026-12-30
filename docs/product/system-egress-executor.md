# Quickstart 系统出口执行器（开发候选）

2026-12-27。代码位于 `backend/modules/network/egress`；虚拟测试机 `192.168.30.7` 已通过单 WAN 和隔离虚拟双 WAN 演练。物理测试机原地址 `192.168.9.211` 在重启后由 DHCP 变为 `192.168.9.212`。两机现已安装包含同一二进制的 `quickstart 0.19.2_rc-r10` **开发 APK**；公开不可变来源和固件配方仍待完成。

## 合同

- 系统读取 OpenWrt 的逻辑 `network` 接口、netifd 状态、firewall zone 的源 LAN → 目标 WAN 转发与 masquerade。主机策略键是 `(networkId, MAC, 空 sourceIp)`；应用策略键是 `(networkId, MAC, sourceIp)`。`wanId` 是逻辑接口 ID；新增的应用专用 `gateway` 只接受所选 WAN 的直连网段中的 IPv4 下一跳。内核网卡仍从系统目录推导。
- 应用必须先调用 `reserve/`，Quickstart 根据 `(LAN, MAC, appId)` 从该 LAN 的专用池分配稳定 IPv4。`/24` 默认池为 `.250–.254`；可在 `/etc/config/quickstart` 增加 `config egress_pool`，设置 `network/start/limit`，每 LAN 最多一段、最多 64 个地址。池设置进入状态版本，改动后旧预览失效。分配要求 LAN 在线，并排除 DHCP 动态范围、静态绑定、租约、已有保留、已有策略和邻居探测发现的地址。重用旧保留时也重新探测：自身 MAC 可继续，其他 MAC 或探测故障拒绝。旧保留若与新 DHCP 范围或新池边界冲突，重试会拒绝。`plan/` 与 `apply/` 只接受匹配该保留的应用源 IP；同一 `appId` 不能换 MAC 领取第二个地址。`release/` 仅在对应策略已撤销、身份和版本仍匹配时释放地址，以供后续项目复用。
- `GET /cgi-bin/luci/istore/network/egress/v1/status/` 返回实时目录、持久意图和内核观测。`POST .../plan/` 只预览；`POST .../apply/` 要求 `expectedVersion` 和 `idempotencyKey`。`wanId:""` 恢复“跟随系统”。所有入口走 Quickstart 的 root session 和同源 JSON 写入保护。
- 只有唯一内核网卡、有效 IPv4 地址与默认网关、受防火墙允许且 NAT 的 WAN 能成为固定出口。`wan6` 没有 IPv4、共享内核网卡或线路停用时不会被当成可用出口。切换期间先装阻断，再安装 `ip rule`/路由，最后放行；失败留下阻断状态。主机固定 IPv4 出口的 IPv6 转发由 Quickstart 阻断；应用策略只有 IPv4 源地址身份，IPv6 必须由来宾执行器单独阻断，计划明确返回 `guest_block_required`。
- 状态区分 `blocked`、`pending`、`route_installed`、`traffic_observed`。最后一项要求 nft 计数器确实命中；计数自上次 fw4 reload 起算。它不代表外界观测到固定公网 IP。

## 持久化与恢复

- 意图：`/etc/quickstart/egress-policies.json`；fw4 片段：`/etc/nftables.d/95-quickstart-egress.nft`；路由表和规则优先级：`10401`–`10464`，mark 为 `0x4c480001`–`0x4c480040`。已有优先级冲突时停止写入，不覆盖他人的规则。
- 写入前先将旧新来源一起阻断，再推进持久意图；撤销中的旧来源和规则槽位一起持久化，中断重启后继续阻断旧来源，直到规则清理完成。清理未完成时不释放或重新分配应用地址。同一幂等键重试会继续未完成的应用。失败注入覆盖首次 fw4 校验失败、路由安装失败、撤销清理中断与外国规则占用。
- 启动和 netifd 接口事件运行 `quickstart egress-reconcile`。重算时先装阻断；线路不可用时路由表只保留 `unreachable default`，避免回退到系统默认 WAN。fw4 片段持久化保证重启时仍有出口守卫。
- 运维先读 `status/`，对原 `(networkId, MAC)` 计划并应用 `wanId:""` 回退。直接删除状态文件会失去意图与恢复能力；应使用 API 回退。

## 资格边界

- 当前仅有 IPv4 固定线路。路由器自身的 DNS 代理仍按系统网络出口工作；固定线路暂不保证 DNS 上游、上游 NAT 或公网地址一致。应用级 `sourceIp` 需要来宾的专用 Docker 网络、稳定源地址映射和 IPv6 守卫；仅有 Quickstart 路由器规则不足以证明单应用出口已生效。LightHost/Docker Manager 不得把该执行器描述成“固定公网 IP”。
- 自动地址池目前仅支持 /24 LAN。离线、未登记的静态地址不会出现在 DHCP 或邻居表中，因此无法由软件证明绝对无冲突；启用前需要网络管理员把动态 DHCP 范围之外的地址留给 Quickstart，并在来宾启用时再次探测。默认池只有 5 个地址；没有空闲地址时拒绝分配。Quickstart 网页尚未提供地址池容量和范围编辑入口。
- 保留当前已知 LAN 与 `docker0` 的内部转发；未登记的 VPN/自定义内部网络会被固定出口策略覆盖或阻断，接入前需单独资格验证。产品不集成 OpenWrt 的 `mwan3`、`pbr` 插件，也不提供它们的设置入口；本执行器自己的 `ip rule`/fw4 规则是应用独立出口所需的实现。已启用其他策略路由的设备不在当前验收范围内，启用固定出口前须先停用冲突规则。
- API 允许管理员按 MAC 设置规则；跨产品调用方必须从服务端实例/应用身份派生 MAC，不能信任浏览器传入的来源 MAC。
- 2026-12-28 产品重新要求应用可选择独立上游网关。应用级路由合同和专用预留池已在虚拟测试机 `192.168.30.7` 用开发二进制联调；它不是已发布的 Quickstart APK。两个 Compose 项目分别使用 `.250`、`.251`，选定虚拟 WAN 和原 WAN 后流量各走对应网关。普通 bridge/host 流量仍不能标成已独立生效；Docker 内置 DNS 的默认转发会绕开应用来源，正式发布以 DNS 修复及其余实机验收为门槛。

## 已验收

虚拟机用现有 `wan` 和临时 `lh_testwan`（veth + network namespace）分别做策略应用。真实轻主机 MAC 的 nft 计数随公网探测增加；专用表的 `ip route get ... mark` 指向目标 WAN。切换虚拟 WAN 后，隔离测试地址 `203.0.113.1` 可达；断开虚拟 WAN 时轻主机公网探测失败，而路由器原 WAN 可达；恢复后重新可达。撤销策略后 `ip rule` 清理、轻主机仍可达公网。临时 UCI、veth 与 namespace 已清理。

最终虚拟机候选二进制 `/usr/sbin/quickstart` SHA-256 为 `7378513fc70ac94d29e3047cace513cb183578251d50542a261cecceb008d64a`。本轮候选执行单 WAN 应用 → Quickstart 服务重启 → 轻主机公网探测 → `traffic_observed`（计数 1）→ 撤销，均通过；随后仅细分了“应用中断”和“线路不可用”的观测原因并通过测试。最终状态没有固定出口策略或专用 `ip rule`。

实机 `192.168.9.212` 原 Quickstart 包数据库为 `0.19.2_rc-r9`；原有二进制缺少系统出口接口。本轮先保留旧二进制于 Quickstart 管理卷，手工部署与虚拟机 SHA 一致的 `0.19.2-rc` 后端，再经重启验证 Quickstart 和 LightHost 服务、管理卷与 Incus 实例保留。运行中的 Debian 12 VM `01a2b30a-048d-7927-9d43-6077cbacdc77` 对 `wan` 的计划返回 `canApply:true`；应用后在来宾执行公网 ping，LightHost 读回 `traffic_observed` 且 nft 标记计数为 1。随后经 API 撤销，`/etc/quickstart/egress-policies.json` 的 `policies` 为空，10401–10464 无专用规则。此处只证明单 WAN 物理机路径；真实双 WAN、DNS、IPv6 与上游公网地址仍未验收。

开发 APK 候选位于编译机 `/builders/projects/lighthost/releases/quickstart-m3-20261227-r10/`，归档 SHA-256 为 `9915105b015c1f2d0c51e72aa0262f04b30a7ca84ffc1962a57d145c3a5b1fdf`，APK SHA-256 为 `a82e864cd657062da0c8c663f522e70c6d5066971994dc27b993feb062a939e9`。归档的 `MANIFEST` 明确标记 `working_tree=dirty`，只含 x86_64 目标，不作正式公开发布。虚拟机先离线模拟并从 r1 升到 r10，实机再从 r9 升到 r10；两机 `/usr/sbin/quickstart` SHA-256 均为上文二进制值，服务运行、配置未变。实机升级后的 6 个 Incus 实例名称清单 SHA-256 仍为 `046b04b57c504e814590bab73f3844259b52a5cc7975b6b49a65c4a8f0cf863c`，管理卷继续挂载，出口策略为空。未来固件须从已提交源码构造不可变多架构归档并更新 `feeds/base/quickstart` 的来源、哈希及版本；这份开发候选不满足该门槛。

2026-12-30 代码审查补齐撤销中断时的旧来源持久阻断、地址重探和非法网关拒绝；上述 r10 开发 APK 是此前验收基线，不包含这次审查修复，后续设备验收须重新构建候选。
