# 恢复原 A 视觉，将新需求放回原界面

状态：已更新 5180，待人工确认；仅内存原型，生产未修改。

先看[原 A 未分配空间详情](http://192.168.98.2:5180/storage?review=pools&identity-scene=a&part=sdc-free&presentation=1)，点击“调整整块硬盘”查看原有分区图及准备卡片。不要用单盘特殊样本代替多盘默认设计。

新增业务查看正常文件详情的折叠区/更多及原有操作步骤。去掉 presentation 后可切换详情与调整场景；整盘文件系统、重复 UUID、Samba 占用、配置未知/冲突、组件缺失及失败保持单独的演示场景。

- `compare/review.json`：a589331 的旧原型组件，与当前预览在同宿主/同数据下的 4 组视口及主题对照。
- `compare/pixel-comparison.json`：8 个区域逐像素差异为 0；范围为未分配详情整个抽屉、分区编辑器正文。footer 的关闭→返回独立核对。
- `compare/restored-*.png` / `baseline-*.png`：原图与恢复结果。分区编辑器 CSS 与旧版本逐字相同。
- `flows/review.json`：当前外观下连续操作 228 项、64 张视图通过，无页面异常和真实路由器请求。
- `verification.json`、`tsc.log`、`build.log`：构建、类型、原型边界及受保护首页文件核验。
- `compare/setup-failure.json`：独立基线预览的构建资源缺失记录；补齐共享宿主的预览清单后重新检查通过。

本次保留了上一轮业务状态和连续路径，恢复了原视觉和默认 A 场景；检查后临时基线服务已关闭。最终呈现仍需人工认可。
