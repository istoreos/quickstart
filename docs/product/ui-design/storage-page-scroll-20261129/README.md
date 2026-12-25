# 磁盘页关闭抽屉后无法滚动

状态：已修复并更新 5180，最终回归全部通过。设计基线已先提交为 `fbb73f7`；此次只调整存储原型的滚动锁与测试，不改变磁盘业务、RAID 请求协议或生产后端。

## 用户场景与复现

目标链接：`/storage?tab=disks&review=pools&identity-scene=a&disk=sdb&presentation=1`。

1. 打开该链接，点击 SDB 身份区查看硬盘。
2. 关闭抽屉，继续滚轮或手机上下滑动。
3. 修复前页面不动，body 留下 `overflow: hidden`。

实际失败命令：

```bash
rtk proxy env ENTRY=drawer OUTPUT_DIR=docs/product/ui-design/storage-page-scroll-20261129/drawer-before /var/cache/build-cache/run.sh -- node docs/product/ui-design/storage-page-scroll-20261129/repro.cjs
```

桌面滚轮和手机 CDP 触摸都失败：桌面 scrollTop 282 → 282，手机 390 → 390。省去选盘/场景参数、只打开关闭抽屉仍失败，见 [最小复现](minimal-before/result.json)。直接全新打开和从首页轻量弹窗进入本身可滚动，见 [直接打开](before/result.json)、[首页跳转](home-before/result.json)。问题来自关闭过程，而非 URL 参数本身。

## 诊断与修复

排序检查过的原因：父页和子抽屉重复保存恢复滚动状态；隐藏弹层残留；路由关闭后重新加锁。

DOM 中硬盘抽屉已卸载，路由没有重开抽屉，但 body 仍为 hidden。仅清除该残留样式便恢复实际滚轮和触摸，见 [单变量验证](unlock-probe/result.json)。代码显示父页与抽屉都保存 overflow，抽屉保存了父页设置的 hidden，关闭时又把它恢复。

第一步让父页只管理自己的 modal，直接问题消失，见 [第一次修复后的原链接](drawer-after/result.json)。补充实际浏览器返回检查发现：硬盘抽屉内打开健康维护，再直接回首页，两个抽屉同时卸载也会按错误顺序恢复 hidden；该版本 [130 项通过、4 项失败](after/review.json)。

最终引入小型 `storageScrollLockPrototype.ts`：每个存储弹层独立获取/释放，最后一个持有者退出才恢复原样式；重复释放无效，保留原值及 CSS priority。硬盘、维护、池与卷、独立规划器及父页 modal 使用同一机制。嵌入式规划器由外层抽屉持有，不重复加锁。关闭顺序不再决定最后的 overflow。

## 验收

- [原链接最终验证](final-repro/result.json)：桌面 282 → 907，手机 390 → 1059，关闭后 body 无残留 hidden。
- [滚动专项](final-review/review.json)：158 项通过，1440/390、明暗主题，含 X/返回/Esc/桌面遮罩、重复打开、已有 auto !important 恢复、嵌套维护、浏览器返回、池与卷嵌套维护；无页面错误及外部/CGI 请求。
- [分区方案退出回归](exit-regression-final/review.json)：184 项 / 16 图通过。首次沿用旧脚本时，空盘已认可的新入口导致 4 项旧选择器定位失败，保留 [记录](exit-regression/review.json)；只更新空盘入口及返回预期后通过，未更改产品业务。
- 类型检查：`tsc.log`（历史产物，已清理）、预览构建：`build.log`（历史产物，已清理）通过。保留既有 Sass 弃用提示。
- 首页保护文件 `StorageHomeSummaryPrototype.vue` blob 仍为 `45c43229552804b032470d75a63f9ea95fc2f7c1`。

本轮没有临时调试日志或真实存储请求。修复前与第一步未覆盖的失败记录保留，回归脚本只在本地设计预览执行。

## 防止再次遗漏

此前关闭检查主要断言 DOM、返回位置和焦点，不能发现“看起来已经关闭，但页面仍不能滚动”。此次增加真实滚轮与触摸输入，并覆盖嵌套弹层同时卸载。以后存储原型新增弹层复用同一滚动锁，不再自行保存并恢复 hidden。

5180 已更新。旧标签页若残留旧状态，需要刷新后再检查。
