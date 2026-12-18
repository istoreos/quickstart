# Standards（固定d601851...585f4a9）

上轮三项已闭环，剩1项P2硬违例Q4/Q7：maintenanceClient只检查events为数组，接受events=[null]，Vue过滤访问resourceId后崩溃；devicePreferences同样缺逐项验证。固定源码真实TypeScript模块已复现。
选定UUID恢复、FD、选择性配置及原Recover读审未发现其他明确P1/P2，无另列判断性smell。相关后端race和13项前端测试通过。未改文件/操作VM，非M08整体验收。
