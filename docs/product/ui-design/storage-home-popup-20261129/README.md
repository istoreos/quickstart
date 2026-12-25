# 首页信息与快捷挂载弹窗

2026-11-29，当前版本恢复带容量滑块的短流程；旧的目标分区/格式化选项表单不再用于空闲空间快捷创建。

[多盘首页](http://192.168.98.2:5180/?presentation=1&identity-scene=a)：

- SDB 信息弹窗：只看分区、容量、用量及挂载目录；不再显示详情、删除、创建、调整按钮。更多操作点“前往磁盘管理”。
- SDB 未分配 32 GiB → 格式化并挂载：固定这段空闲范围，默认全部；滑块、一半、使用全部；默认 4 MiB 对齐，高级中可改为 1 MiB。
- 默认自动推荐 `/mnt/vio3-3`，可切换手动；默认开机自动挂载，可取消。核对方案后创建并挂载，部分容量时剩余空间继续可用，原 sdb1 文件和 sdb2 LightHost 存储保留。
- SDA 未分配范围同样可用，系统分区保留。
- “展开其余 3 块” → SDD 首页直接格式化并挂载也使用相同快捷弹窗。首层没有返回按钮；取消或右上角关闭退出。

[已有文件系统仅挂载示例](http://192.168.98.2:5180/?presentation=1&identity-scene=ext4-unmounted)：SDC 96 GiB，sdc1 已有 EXT4。点击“手动挂载”，固定目标、无格式化选项；默认推荐 `/mnt/sata3-1` 或手动，成功后打开目录。内存模型原 24 GiB 用量保持，未挂载时不显示伪造的实时用量。

[详细边界](../../storage-home-popup-boundary-20261129.md)。全部为内存操作，未部署测试机。

当前验收复现（仓库根目录，使用 `OUTPUT_DIR` 指定新目录）：

```bash
rtk proxy node docs/product/ui-design/storage-home-popup-20261129/quick-slider.cjs
rtk proxy node docs/product/ui-design/storage-home-popup-20261129/preserve-files.cjs
```

`quick-slider` 保存首轮浏览器检查（旧脚本曾错误要求高级页自动展开抽屉，保留失败记录）；`quick-slider-final` 为修正高级导航检查后的最终矩阵。`quick-slider-preserve-final` 为已有 EXT4 保留文件回归。

旧 `review.cjs`、`details.cjs` 与相应历史目录记录过往方案，包含用户已取消的首页复杂入口或无滑块表单，勿作为当前首页验收条件。高级页原有矩阵仍可在其独立证据目录查看。
