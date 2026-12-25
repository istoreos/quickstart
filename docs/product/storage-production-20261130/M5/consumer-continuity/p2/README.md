# P2第三轮停止：子门禁通过，找回原任务后的旧错误未清

P1 SDK第三轮构建与解包限定通过。P2第三轮实际包检查15项、通用卷生产浏览器20项/13图、Docker功能10项/5图通过，原生迁移已完成；但截图显示已找回任务仍有过期`Failed to fetch`，完整P2未通过。按原三轮上限停止修改与重跑，P3未请求重启。见[最终分账](final-scope.json)、[具体缺口和拟修复](remaining-gap.md)、[只读保全](final-readonly-preservation.json)。

| 轮次 | 实际结果 | 保留范围 |
| --- | --- | --- |
| R1 | 原生安装一次返回成功，三包升级、同版本hold Docker被跳过；脚本把正常user状态限定为ok而停止。只读发现旧Docker字节与新SDK不同 | 0存储apply/0重启，两空盘不改；逻辑控制文件原字节保持；混合包现场保留 |
| R2 | 安装前将合法hold误限定为hold,user而停止，后者是R1显式安装尝试才补上的user标记 | 0包安装/0存储apply/0重启，配置/状态/两空盘保持 |
| R3 | 在新COW按明确旧SHA初始化复制来的实验Docker包标记，原生指定包重装，实际15项读回与服务进程核实；新池/卷两任务成功、原生常驻容器及seccomp通过；通用卷与迁移共30项/18图功能断言通过 | 真实迁移仅一次受理，丢响应只查原任务；9个本轮原任务均成功，源/目标文件/元数据及包字节保留；视觉反例使完整P2仍失败，0重启 |

状态断言按实际opkg标记解析；hold并非正常新安装通过条件。只有新专用COW显式给出旧Docker SHA/version/arch才初始化复制来的包状态并原生`--force-reinstall`指定测试包，保留原opkg状态，原配置由opkg保留、新默认配置另存dockerd-opkg。没有把此策略加进生产部署或解除旧VM的hold。opkg的flag赋值语义核对了[原生源码](https://raw.githubusercontent.com/openwrt/opkg-lede/master/libopkg/opkg_cmd.c)，真实夹具读回与4项红/绿回归另证。

原生block-mount旧包prerm经fstab stop调用block umount，升级后/overlay挂载入口不可见，根overlay仍引用原upper；逻辑/etc/quickstart/storage的原数据摘要保持。普通存储测试按生产Store路径核实，并保留control-logical-diagnosis及挂载证据，不手动补mount，也不把它作为根Runtime通过。系统盘仍受保护、两专用盘资格可信。R3实际原历史12任务/原池/5旧卷登记与同一父镜像未升级R2副本逐项保持，见copied-history-preservation.json。

- `storage-consumer-package-live.py`：新COW/PID/端口/boot/两空盘核对，原生opkg noaction后单次安装，四包元数据和关键字节读回，保留fstab、Docker配置、旧接入登记及存储控制字节；结果仍不授予根固件Runtime资格。
- `storage-consumer-fixture.py`：复用签名LVM计划和持久任务创建池/通用目标，未知受理只查原键；另一空盘明确创建普通EXT4源夹具，再以原生Docker初始化自校验常驻容器。夹具写入与产品API次数分记。
- 基准镜像含已完成的历史Docker接入登记，VM11只读核对为`d72d31bc39d47347158fb5dd7b9fbc98971b277bbd0f0dbb37070e30edca04f2`、active。本轮先验证新配置与旧登记不符时产品拒绝继续；仅在新专用COW中，按显式输入的原SHA把该不可达历史测试登记移至专属夹具备份目录，保留字节/属主/权限。原镜像和旧VM不改；这不是生产忽略继续入口，也不宣称迁移该历史卷。
- 原`storage-generic-live.cjs`和`storage-docker-generic-live.cjs`增加显式新VM部署输入、同一boot的private helper门禁；沿用现有四矩阵/生命周期/原任务查询。Docker可丢一次真实已受理响应，要求页面找回原键、仅一次apply；常驻容器通过exec复核文件，随后才能另做原生新boot。

准备阶段的两个JS语法检查、三个Python CLI语法检查，以及`storage-consumer-transport.test.py`三项实际CLI/声明接缝已通过。后者使用临时private helper，无SSH/HTTP/浏览器/VM写入，证明正确的多行身份命令、先读boot再执行及错boot不执行；实际生产浏览器另按上方最终分账。

容器输入沿用`backend/cmd/storage-docker-fixture`，Go1.26.11、linux/amd64、CGO=0、离线、SSD wrapper构建。源/二进制/tar摘要见`container-fixture-input.json`，本地持久副本见P1 `persistent-inputs.json`；R3已在原生Docker导入、运行并迁移同一自校验常驻容器，普通新boot尚未执行。`storage-consumer-boot.py`仅准备和语法检查，不能计为P3通过。
