# L3 授权追加一轮：只读候选验收通过

本轮只修验收脚本；QuickStart产品源码148d3a5d、LightHost产品源码181f822保持。没有部署、安装、格式化、实际交接apply或重启。之前三轮失败证据保留，不合并为通过。

## 原因与最小对照

1. [network-before.json](network-before.json)：最小同机GET，error/manual/follow三种重定向策略均Failed to fetch，排除仅redirect:error造成失败。
2. [network-detail.json](network-detail.json)：补console/CDP后，六次请求均报告InsecurePrivateNetwork：被本地fulfill的顶层HTML没有真实网络地址空间，Chromium阻止它访问local地址。不是HTTP重定向，也尚未发到后端；不能为此修改业务认证或开放CORS。
3. [network-native-document.json](network-native-document.json)、[network-regression.json](network-regression.json)：保持浏览器安全策略，先真实GET建立同机网络文档，再setContent载入候选HTML。三种重定向策略均得到status200、locations404，redirected=false，0请求失败。后一记录由带断言的回归脚本生成。

完整脚本每次重新读取已有status接口建立新文档，再用history保留所属路径并载入原候选HTML，替代原来的HTML fulfill。仍由浏览器直接发原生只读请求；未把服务端请求代发冒充浏览器，不放宽认证、CORS或地址空间策略。实际深链服务器路由的此前HTML只读结果保持，本轮这种加载不等于部署或深链安装通过。

## 验收账本

| 范围 | 结果 | 实际含义 |
| --- | --- | --- |
| 真实旧后端拒绝 | 四组合通过 | 浏览器实际status200、locations404；目录选择不可用但入口可见，原目录与任务保留。owner核心API仍502，HTTP控制台错误原样保留，不能说运行时正常 |
| A所属流程候选 | 195检查、45截图通过 | 桌面1440/手机390 × 明暗共193检查，Desktop远程隔离另2项；[review.json](browser/review.json) |
| 正向交接/原任务 | 明确合成 | 目录优先/通用LV/旧卷、替换UUID拒绝、统一核对/最终双确认、返回焦点、缺运行时保留草稿、无合格目录、资格变化作废、未知原键跨页/刷新、原任务/原来源resume、配置不同停止、既有Incus池只读、坏回执停止。四次apply均被拦截并模拟未知，0真实存储写请求 |
| 自然刷新 | 真实30秒计时、合成库存响应 | 手机亮色核对输入节点/焦点/选择区间/勾选与滚动保持；不把合成库存算原生资格 |
| 视觉 | 四组合截图及局部查看 | 无横向溢出、可见控件44px；人工查看桌面暗色/手机亮色选择及手机核对图。仍不替代项目方最终审美确认或全部A业务验收 |
| 后端/单元/构建 | 继承L1/L2既有结果 | 本轮未改产品代码，不重复Go或npm大回归；原full/race、220/189前端、类型/双入口构建保持，[provenance.json](provenance.json)记录本轮实际候选字节和产品源码 |
| 前后保全 | 精确通过 | [after.json](preservation/after.json)：两机boot、30原任务、原配置/文件、UUID/完整挂载、服务、已装backend/guard及40个Web文件保持；monitor仅排除sampledAt |
| 部署/真实接收 | 未执行、未验证 | locations新API仍未安装30.7；运行时、管理目录切换、Incus接收/新主机池及原生resume仍另验 |

## 复现入口

- 最小回归：`QS_UI_NETWORK_NATIVE_DOCUMENT=1 QS_UI_NETWORK_OUT=<新的JSON路径> node scripts/ops/storage-ui-owner-network-readonly.cjs`。不设置native开关可复现旧夹具地址空间错误，预期失败模式由脚本断言；输出不记录Cookie、token、query值或响应正文。
- 完整：`QS_UI_OUT=<新的目录> QS_UI_OWNER_BUILD=<provenance中ownerStandalone目录> QS_UI_OWNER_DESKTOP=<ownerDesktop目录> QS_UI_QS_ASSETS=<quickstartWeb目录> node scripts/ops/storage-ui-owner-settings-readonly.cjs`。需要私有临时测试会话，凭据不进入报告；浏览器与VM请求串行，不在VM编译。

本里程碑L1/L2/L3在所述范围完成。下一项是配套部署与真实所属接收；本次用户授权明确不部署、不安装、不执行真实存储写入，故不将其自动纳入本轮。

临时会话已撤销，原status请求实际返回success=-1001，本地私有会话文件已删除；见[session-cleanup.json](session-cleanup.json)。本轮浏览器已退出，未给VM留下编译或测试后台进程。清理脚本首次本地mtime前置判断停止且没有发出远程调用，校正为前后证据时间后完成清理，原记录保留。
