# 首页磁盘分组标题：实际页面偏差修复

用户反馈：系统根目录、已挂载磁盘、RAID 设备三个标题相对确认原型发生偏差。

## 原因与修改

正式 LuCI 页面为 h3 附加了上下约14px、左右20px内边距和白底。三个标题实际高度52px，原型24px；图标额外右移20px。设备分组和排序没有发生变化。浏览器定点去掉附加 padding / 背景后，三个标题立即恢复24px与零额外缩进，排除父容器布局及分组逻辑原因。

仅修改生产 StorageHomeSummary.vue 的局部分组标题：使用独立 legacy-group-heading 样式，保留 role=heading、aria-level=3，避免落入主题的全局 h3 规则。不改变 DiskItem、设备归属、排序、默认三块 / 展开、首页轻量弹窗、挂载或 RAID 业务。已确认原型和5180服务未修改。

## 验收

- [修复前](before/review.json)：1440 / 390、明暗色共12个标题均检出高度、缩进、内边距及白底偏差。
- [定点覆盖验证](cascade-probe.json)：只在浏览器临时覆盖附加样式，三个标题均恢复高度24、图标缩进0。没有向业务接口写入。
- [修复后实际页面](after/review.json)：同一脚本通过；高度、缩进、图标位置、字号、内边距、背景、阴影、伪元素和标题到首行间距均与原型匹配；分组列表保持一致。页面无异常、没有业务写请求。
- 桌面截图：`after/actual-1440-light.png`（历史产物，已清理）、手机暗色截图：`after/actual-390-dark.png`（历史产物，已清理）已人工打开检查。
- vue-tsc 与生产构建通过，SSD构建产物；仅更新测试机前端，[部署记录](deploy.txt)。后端PID与SHA256前后逐字比较一致。
- 修复提交 b406a36。正式页面：http://192.168.30.7/cgi-bin/luci/admin/quickstart/

此前页面验收覆盖了入口、流程与溢出，却没有对这三个小标题测量尺寸，漏掉了主题样式覆盖。本次专项浏览器检查已直接比较真实 LuCI 与已确认原型的标题几何和样式，作为后续回归入口。

复查命令（会话文件由授权测试环境私下提供，不入库）：

```sh
rtk proxy /var/cache/build-cache/run.sh -- env HOME_GROUP_SESSION_FILE=/private/session-file HOME_GROUP_OUT=/tmp/home-group-review node scripts/ops/storage-home-groups-live.cjs
```
