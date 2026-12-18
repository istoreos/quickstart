# 文件入口第一次授权追加：捕获修复通过，完整轮停在库存前置

用户批准追加1轮只读续验。沿用原失败file-entry-r3：目录跳转后，CDP响应体被前页生命周期回收，response.json失败；无产品页面异常。

新增captureReadJSON只用于浏览器测试：route.fetch读取真实响应，在原样fulfill给页面前保存普通JSON对象；按本次请求序号、包名和上下文绑定，不在导航后调用浏览器Response.json。不改生产App或storage接口，不补造success字段，不安装软件。

capture-regression.log本地最小浏览器回归通过：原响应在请求页面关闭后不可再读，提前捕获的真实JSON仍可核对；成功省略success的旧契约与响应字节不被重写。测试只连接本地临时HTTP服务器，不连接VM。

本轮正式browser只完成首个首页文件入口、正确交接与返回3项，之后失败。返回首页后只等菜单存在就判断“展开其余”是否存在，库存尚未到达时跳过展开，第四块sdd持续隐藏。该问题在测试前置条件，不是换了目标或读取不到磁盘；无页面错误/禁止写请求。

按本次追加1轮上限停止修改和重跑，原失败截图与report保留。用户随后批准第二次追加，见[file-entry-extra2](../file-entry-extra2-20261206/README.md)。中断后确认无残留浏览器测试，再补做本轮after保全；before/after的原任务、完整挂载、全部40个Web及backend/guard/配置均匹配，attention仅排除sampledAt，其他语义摘要必须匹配，R3证明精确保持。0部署/安装/存储apply/文件写入/重启。
