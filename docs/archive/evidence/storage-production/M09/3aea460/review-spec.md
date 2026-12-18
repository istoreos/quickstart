# Spec review 06dd0a5..3aea460

3项P2：同资源多owner挂载信号顺序合并会虚假恢复/复发；thinStatusState=stale的旧低值可能清除压力提醒；备份失败依赖当前库存，目标首次采样前掉线则漏报，应使用Plan.Check.Resources原绑定。无明确P1。未改文件/访问VM，不代表整体验收。
