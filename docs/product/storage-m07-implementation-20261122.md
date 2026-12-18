# M07 LightHost接收（通过，优化0/3）

职责：hostapp管理有限接收及持久意图，appvolume统一Docker和LightHost管理目录的UUID/来源链/目录句柄/挂载核实，execution保持同一主机锁及持久任务。主机来源仅交给Incus storage create，由Incus独占VG/thin-pool；通用页面不直接执行其内部LV增删。

管理文件先由LightHost归属安装流程准备配套运行时，再接收选定的已挂载EXT4目录。原型16GiB不作生产门槛，768MiB为当前已安装10.3所有者代码门槛，计划和实际启动前测量；没有运行时、挂载或容量时明确拒绝。已有文件区、新建文件区、独立区和系统管理卷均复用同一文件系统证明。

接收阶段preparing→configured→starting→active；初始意图先保存，初始化从所有者setup/actions提交，HTTP202不是完成，等待所有者ready。SID仅保存在任务闭包，不进入计划、命令argv、磁盘记录。GET状态只读，不触发verify。失败后按原意图显式继续，不自动回滚/清空已有池。

管理目录接收后，用途规划可创建独立主机来源和系统应用来源；主机部分由接收器在外层持锁任务中调用Incus，系统部分继续M05实现。后续池增删由LightHost完成，工作台返回后刷新库存。

启动：在LightHost及其Incus启动脚本的创建目录前调用独立guard，按登记的UUID/来源/inode核对实际EXT4；缺失时只恢复已登记且fstab匹配的挂载，不创建管理目录、不替换错误挂载。原init保存供人工核对；运行时安装仍由LightHost所有者负责。

当前单元覆盖各阶段失败/显式继续/权限、运行时、空间、身份变更及幂等；Docker原回归保持。实际VM初始化/样例主机/返回/重启和故障场景、正式浏览器及两轴审查尚未完成。优化0/3，不据局部测试标通过。

原生依据：[Incus 6.0 LVM驱动](https://raw.githubusercontent.com/lxc/incus/stable-6.0/doc/reference/storage_lvm.md)及[池管理](https://raw.githubusercontent.com/lxc/incus/stable-6.0/doc/howto/storage_pools.md)。现有LightHost接口与容量/运行时门槛见[接收契约调查](storage-owner-contract-research-20261122.md)。

## 开发审阅及VM安装修正

779f97e两轴去重问题：来源原批准范围重核、源FD/主机锁生命周期、组合路径最终核对、准备阶段重启顺序、所有者失败操作的持久关联。修正开发中，尚未作为整体验收轮次。来源持久guard指纹和几何，在Incus前重核；固定等待进程保留源FD和同一flock直至同步创建响应；组合路径复用同一workflow并捕获瞬时SID；Incus独立启动守卫支持未清空来源的preparing恢复，部分未知创建不清空而保留待所有者核实；所有者操作接收即持久ID/状态，未知继续查原操作，只有已知失败后新确认才换尝试键。

VM配套运行时解包保留了开发机UID，可信路径检查拒绝后只修正本任务runtime目录为root。已安装LightHost缺少postinst系统用户和ACL重载，原生初始化失败留证；测试安装按其官方postinst补账户/ubusd重载，未降低生产路径或鉴权检查。生产预检补安装完整性及管理目录可进入权限判断。

M07专属4GiB管理EXT4已通过原生接收、所有者操作01a20517-e9c6-7b81-a3e2-dd6deebc4c4b成功及实际就绪。另一个4GiB登记镜像通过生产用途布局，包含512MiB文件区、2GiB Incus专属主机区和剩余系统应用区。真实独立VG/UUID、所有者ready与整单核对通过。开发失败和修正分列；这仍不替代样例主机/开机故障/最终页面/两轴及整体验收。VM原生回归证明worker消失后源FD与flock保留至owner同步响应、原范围变动拒绝、组合路径所有者失败不active、已接收owner操作持久关联。

def293d限定复核发现2项新门禁：owner已ready的快捷分支漏掉UUID最终核对；未知分区范围可进入准入。现补实际Unix-socket ready/换UUID反例，并将分区资格复用lvm.QualifiedSource，要求GPT/内核范围及fresh采集、读取原始GPT绑定摘要，在创建前与持有块FD后复核。普通带布局整盘仍需通过明确用途规划，不能直接接管；普通EXT4仍不受此LVM来源资格限制。

当前仅适配已调查的LightHost r88和其Incus init脚本SHA；升级或自定义脚本须重新核实，不能只凭函数名插入守卫。工作台在新窗口进入所有者，原页保留受控返回位置，回来后显式刷新归属/就绪。Incus池保存资源ID、预期分区UUID、用途和固定返回目标；既有本任务池的补充metadata仅通过所有者API，不改PV/VG/LV。

所有者最终就绪另读取实际/host.runtimeStorage，核对池名、lvm驱动和真实容量，不把单纯setup ready视为运行池已经切换。安装不完整在状态读取即禁用计划并解释原因。管理路径受当前owner未引用shell配置格式限制，不含空格/引号/shell符号；未验证组合明确不支持，而不是改变已有文件区用途。

本地静态Go PID1镜像以明确fixture目录加入所有者镜像目录，LightHost真实API/worker创建并运行environment 01a20529-bd29-7ff0-a52e-2ee036c1812b。Incus自身卷由所有者创建，原M06容器未被修改；两个样例文件校验一致。此证据不冒充Ubuntu或完整VM镜像资格。原请求使用了仅VM支持的hostname初始化字段，两次已知400未接收；修正测试请求后用同一幂等键只创建一个真实主机，失败记录保留。

正常、缺管理盘、缺主机盘分别完成真实重启：正常恢复同一主机和文件；两类缺盘均阻止Incus/LightHost，终态任务和配置hash一致。专属到达fixture只重连登记镜像并恢复实验LAN bridge，不格式化、不重放任务；其余启动矩阵仍待完成。

4525da8规格复核补充当前内核映射漂移P1：在原GPT恢复而内核offset改变的反例中，原CheckSource没有重跑资格。现最终检查直接调用同一CaptureSource，对当前资源重跑QualifiedSource/fresh ranges/空白/守卫，并比较kernel start/length/state及原指纹；持有FD之后再次检查。对应偏移漂移反例通过，未重新批准当前未知映射。

延迟管理盘实际已等待到达并启动原主机，验证器被混合stderr的结果文件打断；原失败及raw保留，只读补验同一boot的UUID/文件/hash通过。随后分离stdout/stderr，延迟主机盘完整重启验证通过，来源到达后由生产guard/Incus处理挂载与激活，无fixture手工LVM操作。

正式Vue的5组浏览器交互已过：未安装置灰、明确范围/UUID/容量与双重确认、修改/取消无写、只读禁止提交、响应丢失按原键查询和刷新不重放、所有者新窗口返回刷新。此组API/导航为显式模拟，不当作真实Owner UI/写入证据；实际API/主机/重启另列。初次浏览器fixture漏掉由HTTP层投影的authorization能力，只读保护正确阻止了操作，修正fixture后通过，无生产放权。

共享appvolume现在按EXT4可用量与thin真实物理余量的较小值返回可用空间，普通EXT4不依赖LVM；不把虚拟LV空闲当作物理池空闲。系统管理卷正向/容量不足/错误用途的同一接收用例覆盖已补。延迟主机盘与实际错误UUID overmount重启均通过，错误挂载保持原样、所有者不启动。

## 最终验收

0ca9142两轴限定审阅PASS，无剩余P1/P2。后端38包1571项、Web236通过/1原有跳过；race、类型检查、生产/设计构建和ARM64/ARMv7守卫编译通过。六组RAID页面与原协议持续通过。
真实Owner API创建并运行同一样例主机，三用途布局分别归属；8类真实重启及最终代码正常重启通过，数据hash、UUID、终态任务及配置保持。故障注入/验证器早期失败均保留。正式Vue的模拟交互与实际VM只读数据页面分列，见[验收汇总](../archive/evidence/storage-production/M07/0ca9142/acceptance.json)。
原生完整接收/启动矩阵在独立EXT4管理目录执行；已有/新建文件区复用同一EXT4证明，系统管理卷正向/错误用途/容量门槛有单元覆盖，不据此声称每种来源分别完成所有者整机重启。Owner运行时由其安装模块准备，本任务没有接管运行时安装或已有主机数据迁移。
最新正常重启boot id为e973f92a-3b9b-4988-ba4c-01da4160c679。S85故障注入hook已禁用/移除；S09/S10仅登记镜像及实验bridge到达fixture保留供后续测试，normal模式，无手动LVM激活或任务重放。物理硬件及其他架构运行不外推。首次整体验收通过，自动进入M08。
