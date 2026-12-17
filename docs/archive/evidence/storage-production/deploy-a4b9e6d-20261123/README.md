# 存储工作台测试机部署

目标：`root@192.168.30.7`，iStoreOS 24.10.8 / x86_64。最终业务代码提交 `14ae850`（包含 M00–M10）；工作仅在当前 worktree，未合并或推送上游。

入口：[硬盘与存储](http://192.168.30.7/cgi-bin/luci/admin/quickstart/storage)，使用原 LuCI 登录。首页“管理硬盘”可进入，保留系统菜单。部署正式生产前端，不是 presentation 原型。

部署使用仓库 `scripts/ops/build-backend.sh`、`deploy.sh`、`install-candidate-remote.sh` 和 `verify.sh`。SSD 构建目录为 `/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/deploy-14ae850`，通过仅本次的 `ENV_DIR` 将默认目标明确覆盖为本机，未修改其他机器配置。后端及全部前端文件逐项核对 SHA256；运行时版本包含完整 `14ae850` SHA，没有 dirty。正式路径同时安装存储守卫和 M10 原生验证过的真实 Backuprepo，引擎能力协议通过；不是暂停器或模拟 CLI。

第一次 a4b9e6d 候选功能可用，但实机截图暴露 LuCI 的 `header` 白色文字及蓝色 `::after` 装饰覆盖内部标题/按钮。`14ae850` 仅在 `.storage-workbench` 内继承内容文字颜色并取消该装饰，系统顶栏保持；增加实机断言后重新完整部署。Web 75 项及正式构建通过。首次 smoke 的临时 rpcd session 缺少 uci/read，已销毁并使用完整的只读页面会话重验；没有修改产品 ACL。此前尝试按原目录保留，不混入最终 PASS。

最终七组检查见 [smoke-final](smoke-final/summary.json)：真实认证库存/恢复点/备份、未认证拒绝、主页入口、LuCI 标题样式隔离、四工作区、手机详情及关闭按钮、原 RAID/SMART 地址加载。所有 API 来自正式 LuCI/3038 后端；未伪造响应，未提交存储写入。验证器 `scripts/ops/storage-deployed-smoke.cjs` 依赖本机已有 M10 样本恢复点和备份，不是任意设备的无条件健康探针。调用需显式目标、临时会话和输出目录；rpcd 临时 root 会话需 ubus 调用及 uci/read 授权，finally 销毁，凭据不留证据。

配置、原任务 JSON 校验值保持；MD101/102 UUID 与 [UU] 保持，Incus 源/克隆和 Docker sentinel 保持，procd 正常运行。完整文件清单、校验值、版本和备份路径见 [deployment.json](deployment.json)。未格式化或操作物理硬盘。

原始旧版备份在 `/root/quickstart-backups/storage-a4b9e6d-20261123T124842Z`；修正前候选备份在 `/root/quickstart-backups/storage-14ae850-20261123T125616Z`，均包含后端、前端、模板及配置校验。原 guard/hook 和 Backuprepo 原先不存在标记另在前者加 `-storage-components` 的目录。此处只保留回退资料，未执行回退。

这是测试机候选部署，opkg 仍保留原包元数据；不冒充新 IPK 发布或完整 M11 验收。VM 产品创建流程开关仍为 0，已经存在的 VM 恢复点可按已确认的单盘 EXT4 范围使用目录备份；其他文件系统、多盘及默认 4 GiB 镜像预算限制见产品支持矩阵。完整菜单整合、打包/升级和物理硬件矩阵后续执行。
