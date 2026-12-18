# A：只读 MBR 准入接缝

2026-12-02，本地限定通过。生产 `InspectEditor` 仍拒绝 MBR，未签署或受理重建，未部署、未在VM写入；本结果不能算M5.2业务完成。

新增ext4/mbr.go只读解析器，不把MBR冒充空GPT，不改变guestfs单文件系统读取领域。解析原始55aa、四槽、磁盘签名、类型、起点/长度/重叠及512/4096逻辑扇区；引导程序/活动标记、保留未知字节、扩展/EFI/swap/LVM/RAID/未知类型、主备位置或旧512位置残留GPT均拒绝。只识别普通类型和ext4/vfat/ntfs/exfat的对应关系，实际FS事实必须另行核实；不是根据分区type假定文件系统。

只读准入联合原始槽与完整内核/库存：可信整盘、普通主分区1–4、实际kernel512范围/容量/PARTUUID、唯一FS/UUID/路径、挂载、root/boot/owner/holder/app及依赖来源。纯检查可以查看已挂载目标，但不授予布局资格。复用原writeguard的unmount模式检查身份/保护，原erase对非EXT4的FOREIGN_SIGNATURE继续拒绝；B阶段必须在实际执行边界增加严格受限的重建授权，不能将只读通过当作写权限。

本地完整ext4/writeguard/inventory回归通过，ext4 21.180秒，91个MBR测试及子场景通过；相关MBR/编辑准备race通过，ext4 52.002秒。命令原始JSONL分别为domain-r3、race-r3；Go1.26.11、GOPROXY/GOSUMDB离线、统一SSD wrapper，未运行npm或改Web。

失败与修正：首轮夹具的第4项在4K/128MiB下越界，并发现错误使用erase检查导致已确认非EXT4只读样本被拒绝；改夹具几何与只读检查，原erase规则未变。新增残留GPT测试又发现稀疏fixture的0..4096与512区段重叠，map遍历顺序可能抹掉签名；focused-r2-fixture-failure.jsonl保留，改为在原区段内写入签名，R3通过。没有原生写入重试。

一手技术核对：Linux [msdos.c](https://github.com/torvalds/linux/blob/master/block/partitions/msdos.c) 的逻辑扇区到kernel512换算、四主槽和 `%08x-%02x` 标识；util-linux [sfdisk手册](https://man7.org/linux/man-pages/man8/sfdisk.8.html) 的显式扇区、MBR槽及内核读回/并发说明。它们用于核实解析事实，生产执行仍复用既有parted/固定FD/lease/journal，不引入另一套工具执行路径。

下一B：显式rebuild范围、逐项全部删除→GPT草稿→新建的原编辑器接缝，有限MBR绑定与原任务、确认/过期/确认后变化/部分失败保护；先领域和回归，随后C才在新专属VM验实际MBR/普通boot与生产A。正式包、外层和物理盘继续另验。

固定来源补证：System.MBR已提供只读O_NOFOLLOW块FD、设备号/容量/逻辑扇区/可用boot及diskseq核实，再将同一FD交给原始解析器与blkid低级探测；全程不重新打开/dev。真实本机blkid针对可销毁普通文件的原句柄/路径替换、错签名/取消及冲突响应等9项通过、0跳过，相关race通过；pinned-read*.jsonl保留。文件夹具不能冒充原生块设备/4K VM验收，System.MBR明确拒绝普通文件和符号链接。生产MBR写入口仍未开放。
