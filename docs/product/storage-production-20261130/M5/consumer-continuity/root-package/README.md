# M5.3根运行资格：有限后续门禁

> 最新（2026-12-03，Q3限定通过）：锁定SDK四包原生离线安装7项、新v5不可变工件8项、基础资格15项、真实LV根开启15项、两点/选点恢复16项、退出12项、原卷重新开启16项分别通过；独立Docker同容器/镜像、点后文件与内容/硬链接/符号链接/xattr保持。只初始化新的可信raw LV，4次业务请求的新boot，0手动reboot/服务start；原任务后验不重放。26项本地Python回归，Go/backend/guard/Web未变，本轮0完整A浏览器。旧包在线升级仍安全拒绝；Incus配套运行时/实样、真实复制中断、新包重置/回写组合与M5.4仍待验，M5.3不标整项完成。失败轮次及证据见[Q3独立账](q3/README.md)；全部旧根/原始镜像/失败现场/外层保持。此条优先于下方历史“根资格未通过”。

> Q2结束时历史：Q0/Q1定位及Q2安全拒绝通过，当时尚无新包根资格；当前以顶部Q3独立结果为准。在线旧包升级仍未解决。

P2授权追加轮及P3普通Docker启动已限定通过，提交9c13f940；不把它们计为根运行资格。当前consumer4只读发现根挂载来源未知，关闭沙箱入口是正确保护。[只读基线](../qualification-readonly-r1/sandbox-status.json)显示unknown/unavailable，ROM v5七项文件摘要均匹配，runtime guard单独升级，不能仅据两者摘要不同断定启动协议无效。

| 门禁 | 有限任务 | 可测试验收 |
| --- | --- | --- |
| Q0 只读定位 | consumer4仅读取API、挂载、白化标记与包prerm/启动日志，不补挂载、不动旧根 | 精确记录/overlay whiteout与新boot移动失败；区分事实和调用链推断。已完成，见qualification-readonly-r1及Q1 |
| Q1 最小原生复现 | 新rootpkg专属COW，原immutable源不改，2核/512MiB，两个空白NVMe；尚无新存储、Docker迁移或沙箱关联时，仅一次原生fstab stop | 前后boot/根FS UUID/挂载与/overlay入口，原生调用是否产生同样whiteout；不在consumer4重演，不请求重启，不重新挂载 |
| Q2 最小修复与包前置 | 依据Q1证据决定所属层；部署前实际根/持久配置无法核实则停止，不能靠放宽根识别或自动补mount通过 | 真实反例先红后绿；新专用副本配置夹具若需准备，必须明确限定且保存原字节，不能静默改生产配置；新包/读回独立验 |
| Q3 根与使用方资格 | 新正确工件/包/专属VM，以真实受管LV启动及原生Docker独立数据验证，复用原根点/维护API | 管理运行时/固件各自证明、根启动与原任务、创建/恢复点/维护边界及外部引用；不以普通boot或旧M4结果替代，不自动开放内嵌Docker回写 |

每项至多三轮，失败现场保留；通过自动下一项，三轮仍失败或新增产品语义再询问。rootpkg资源与consumer轮次独立，不能用于增加P2第5轮；原三轮和授权追加上限不变。Incus实际运行样本/复制中断续作、完整A/外层另计，不在这里冒充通过。

## 本轮实际结果与上限

Q1新rootpkg1，SSH27772/HTTP27780，DMI QS-M5-ROOTPKG-20261203，boot 63f2cdca-a9e9-4a0b-96f7-dfc90a32c7eb。R1错误地要求来宾IDE序列号（该固定内核不暴露）而在作用前停止，0请求；R2保留宿主QEMU三个COW FD、DMI、两NVMe序列号及实际8:3根挂载/UUID约束后，唯一一次原生fstab stop复现，6项通过。/overlay和/rom挂载入口均消失，Overlay根继续持有旧对象，/overlay目录消失；UUID及fstab/Docker/卷登记/base-generation/使用方登记原字节保持。重复调用在本地持久receipt处拒绝，未加载传输。无包安装、布局、格式化、重启或补mount。

consumer4的原始启动串口另采样保留：原挂载/新boot的/overlay目录不存在错误与白化标记相互吻合。[固定一手源码](https://raw.githubusercontent.com/openwrt/fstools/408c2cc48e6694446c89da7f8121b399063e1067/block.c)及[独立native复现](q1-stop-r2/review.json)支持此链；不能据UUID和配置字节相同宣称根挂载资格保持，也不能认定文件已经被擦除。

Q2安全接缝仅在现有四包lab部署入口，先于chmod、staging、opkg flag、service stop和安装。实际根挂载未核实则PACKAGE_ROOT_BACKING_UNVERIFIED；已知default_prerm→fstab stop路径返回PACKAGE_LIVE_FSTAB_STOP_UNSAFE；未知旧prerm关闭。仅字节精确的无操作旧prerm能通过这一单项检查，不代表包/固件/root完整资格；没有force/忽略开关，不重写旧脚本、配置或挂载。现有测试IPK的在线升级因此明确关闭，不能重用旧15项结论宣称可安全升级根。

8项本地回归通过，其中真实失败采样先红后绿，包含未知prerm、丢失根、精确无操作脚本、opkg状态，以及rootpkg最多3轮/consumer4仅既有追加授权且不开放5轮。Go/生产Web/guard未改，不重复其已通过的构建与race。

Q2全新rootpkg2（SSH27872/HTTP27880）两次只读预检均拒绝危险旧脚本，0安装/0服务停止。第一次独立前置采样早于SSH就绪而255，部署预检自身等待后正确拒绝，不能计完整保全通过；保留此事实。第二次在就绪后先留基线，实际预检再拒绝，5项精确前后对照通过：同boot、根/ROM/Overlay挂载记录、目录inode/权限/属主、根FS UUID，以及fstab/Docker/native init/prerm/opkg status/卷/base-generation/使用方登记摘要完全相同。见[q2-preservation-r2.json](q2-preservation-r2.json)。

## 下一可执行边界

根资格的下一步是新不可变工件中的包集成与实际启动，不在旧VM在线替换prerm、添加忽略参数、改根识别或补挂载。复用现有v5工件生成/manifest/base-generation、已锁定SDK四包、原API和根/使用方验收；离线安装依赖与native postinst/开机链接须独立证明，不能仅解压data.tar冒充正式包安装。若需要支持旧native包在线升级，须先在所属层解决其停止协议并另验，不通过这个lab脚本赋予产品支持承诺。此部署限制不改变已确认A交互。

Q2结束时只完成安全拒绝，当时未发布新固件、未启动新LV根、未执行新恢复点/维护或复制中断。consumer4、rootpkg1复现现场、rootpkg2未改变现场及所有旧根/镜像/外层均保留。
