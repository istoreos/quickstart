# 选中对象的详情与操作范围

2026-11-29，修正人工截图中“选中未分配空间但混入整盘操作”的问题，继续保持 A 版右侧栏外观；仅修改原型。

- [未分配空间](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdb-free)：标题为“未分配空间”，突出所选 32 GiB，显示 96–128 GiB 范围，仅提供创建分区。所属 SDB 仅作弱化位置说明，不用整盘 128 GiB 冒充所选容量，不把 `sdb-free` 显示为真实设备节点。
- [已有分区](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdb1)：标题为“分区信息”，主标题包含 `sdb1 · 照片与下载`，直接展示分区容量、EXT4、已知文件占用和挂载位置。主操作打开文件，维护动作收在“更多分区操作”。
- [尚未挂载](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdc1)：保留文件挂载；未挂载时不把样本文件占用显示为实时读取结果。
- [LightHost 所属分区](http://192.168.98.2:5180/storage?review=pools&presentation=1&identity-scene=a&part=sdb2)：展示该分区、文件系统及归属，只进入关联池，不提供通用格式化或删除。

“调整整块硬盘”“硬盘健康与检测”保留在整盘概览；分区/空闲范围详情不再混入它们。底部“返回硬盘概览”仍按原路径返回，原有选择同步和关闭后保持选择的行为保留。整盘 EXT4 文件系统另标为“文件系统信息”，不冒充可删除分区。

验收：桌面/手机、浅/暗色；确认信息与主操作针对所选资源，创建仍限定原空闲范围、打开规划不写入、受保护及归属模块边界不变；回归原选中/返回矩阵。全部为内存操作，不接入或部署真实后端。

```bash
rtk proxy node docs/product/ui-design/storage-partition-scope-20261129/review.cjs
```

使用 `OUTPUT_DIR` 保存新证据。当前轮结果见 `round-1/review.json`，原选中状态回归见 `selection-regression/review.json`。

自检通过：详情范围专项 180 项、24 张截图；选中与导航回归 440 项、36 张截图。页面异常与真实接口请求均为 0。人工查看手机浅色空闲范围、桌面浅色已挂载分区、手机暗色未挂载分区，保持现有 A 版层级与间距。Vue 类型检查、设计构建及差异格式检查通过，受保护首页文件保持原 blob；未提交或部署。来源指纹见 `verification.json`。
