# 同一路由器上的测试入口

正式入口 `/cgi-bin/luci/admin/quickstart` 与源码测试入口
`/cgi-bin/luci/admin/quickstart_test` 使用同一台路由器、同一套 LuCI 登录。
测试入口是实机测试，不是模拟数据，也不是配置沙箱；修改设置、安装应用等操作仍会影响真实设备。

部署设计：

| 项目 | 正式实例 | 测试实例 |
| --- | --- | --- |
| 页面 | `/cgi-bin/luci/admin/quickstart` | `/cgi-bin/luci/admin/quickstart_test` |
| 静态资源 | `/luci-static/quickstart/` | `/luci-static/quickstart-test/` |
| API | `/cgi-bin/luci/istore/` | `/cgi-bin/luci/istore_test/` |
| 后端 | `/usr/sbin/quickstart` | `/root/quickstart-test/quickstart-test` |
| 监听 | `127.0.0.1:3038` | `127.0.0.1:3039` |
| 服务 | `quickstart` | `quickstart-test` |

测试 API 复制设备现有 LuCI 代理的认证与转发实现，仅替换入口与后端端口，
并在转发到 Go 路由前将路径还原为 `/cgi-bin/luci/istore/`。
测试包在独立产物目录中重写静态资源及 API 前缀，不修改正式构建产物。
测试页面始终显示测试标记。测试后端不创建正式 Unix socket，且关闭启动和周期性的
LAN 访问策略同步。由用户 API 操作触发的任务及设备配置仍共享，不能用两套版本并发编辑设置。

安装依赖 `npm --prefix web ci` 后，配置 SSH 目标，再运行：

```sh
make ops-deploy-test-selected
```

此命令根据设备架构构建后端并构建前端，仅替换测试实例；不会回滚或升级正式实例。
依赖设备已有 Quickstart LuCI 集成、unzip、sha256sum 和标准 SSH/SCP 访问。
SSH 密码应通过外部凭据工具提供，不写入仓库。
重复部署前保存上一套测试文件，失败时可按部署输出中的备份路径恢复。

本次正式恢复点是设备上的
`/root/quickstart-backups/0.17.1-rc20261028-c3565a795e98-20261116080535`。
恢复的是本次部署前的实机版本，不代表重新安装固件软件源中的版本。

DDNSTO 的首页和向导以 ASUS 工作树的实际流程为准，OpenWrt 原型仅作为布局参考。
扫码仍嵌入 `https://web.ddnsto.com/bind/services/#/services-add`；域名冲突、已有域名确认及账号额度由该页面处理。
本项目不包含或修改云端 iframe 源码。已有域名在控制台修改，停止服务不删除链接。

候选链接保存在路由器 `quickstart.main.ddnsto_draft`，创建结果不确定时恢复为查询流程。
确认后的服务快捷链接按设备 ID 缓存在浏览器，并可通过扫码同步云端记录；缓存不保存账号令牌。
内网目标读取路由器 LAN 配置。发现插件但无法读取端口时，需要在确认步骤填写其实际 HTTP/HTTPS 地址；未检测到运行的插件不能直接添加。
测试页面的安装、扫码授权和保存仍会操作真实设备，模拟情景测试应拦截写入接口。
