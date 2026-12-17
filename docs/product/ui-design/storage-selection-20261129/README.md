# 整盘、分区与未分配空间的选中反馈

[目标、任务树与验收记录](../../storage-resource-selection-execution-20261129.md)。当前仅为 5180 内存原型。

人工检查：

1. [首页](http://192.168.98.2:5180/?presentation=1&identity-scene=a) → SDB 右侧信息 → 前往磁盘管理。SDB 整卡边框与身份区高亮，显示“整盘已选中”，不弹出抽屉。
2. 点击 SDB 左侧身份区进入整盘概览 → 点击 sdb1 → 返回硬盘概览。主地图随详情层级同步，关闭详情后保持当前选择。
3. 点击分区或未分配块，再关闭详情：只有该块出现主题色内侧描边及选中标记，所属硬盘身份区轻度高亮；其他用途颜色与未分配斜纹保持。
4. 点击 SDC 后，SDB 不再保留首页来源标记。普通进入管理页不默认选中任何分区。
5. 手机、浅色和暗色行为相同；系统小分区仍可通过边框、勾号与底部所选资源说明识别。

直达对照：

- [普通进入，无选中](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a)
- [SDB 整盘选中，不自动打开详情](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&disk=sdb)
- [sdb1 分区详情](http://192.168.98.2:5180/storage?presentation=1&review=pools&identity-scene=a&part=sdb1)

复现：

```bash
rtk proxy node docs/product/ui-design/storage-selection-20261129/review.cjs
```

`OUTPUT_DIR` 可指定新目录。`round-1` 是首轮自动检查；人工检查发现分区边框不够突出。`round-2` 是第一轮视觉优化后的最终复验，包含实际渲染描边检查以及原空闲范围被明确应用的新分区替换后，选中状态正确回到整盘并可继续选新分区的用例。

`home-regression`、`existing-mount-regression`、`advanced-regression` 分别记录首页快捷滑块、已有 EXT4 保留文件挂载和高级规划回归。最终轮只增加地图选中块的内侧描边，规划与首页业务没有更改。

选中不会执行磁盘操作；专项中的“空闲范围替换”检查会显式核对并应用一次内存计划，不操作真实设备。页面异常及真实接口请求均应为零。
