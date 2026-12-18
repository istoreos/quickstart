# M04 实施接缝与待验证事项

当前基线26967dd；M03已通过，M04初始实施中（0/3），没有进行M04设备验收。
任务树和门槛见storage-execution-20261122.md及storage-milestones-20261122.md的M04/RC1–RC8。

## 已完成的初始代码部分

- writeflow.Store.Grow返回error；Add成功/Grow失败保留部分完成语义，调用方收到PARTIAL_RAID_ADD，不重放Erase。
- ActiveDeviceCount返回错误，在任何新成员写入前读取；未知/零/失败暂停。系统适配读取mdadm --detail有8秒期限，复用原ParseMDDetail。
- 新建不传assume-clean，六级别使用正常初始化；jbod请求保持不变，后端明确映射linear，原linear别名继续接受。
- 删除没有任何调用者的service/tools.go（Raid1Tool/createRaid/固定md1格式化/LoadDevices等整条旧备用流程），保留唯一writeflow权威实现。
- RAID/service/server/storage相关包通过；这些是代码测试，不是设备通过。

## 后续实现责任

1. **mdadmconfig事务**：当前Generate先删旧数组再Scan，Commit/Enable/Restart均void，必须改。先完整读取并验证发现结果；无效UUID、读取失败、槽位不足不写配置；一次原子替换并报告配置/启用/重启各阶段失败。不要把原错误顺序变成金样。
2. **已保存配置保护**：目标VM实际没有活跃MD，但已有有效的mdadm配置（设备md0）。不得把它当本任务数据或清除。成功发现/新建也应保留不相关的已有配置，删除只移除本次确认对象。FindFreeMd还需避开已保存配置的路径。设备测试使用专属配置/本任务创建的UUID，不能全局重启后顺带组装未知旧阵列。
3. **来源与命令**：复用M02准入、任务/锁与M03身份/范围核对成果。RAID内核工具有独占打开要求，先在专属镜像验证“持有物理父盘FD→mdadm打开成员分区”是否兼容；不要未经验证就照搬持有目标MD/成员FD的方式。保持原Create/Add/Remove/Recover/Delete业务，验证每一步事实和失败边界。
4. **原协议确认绑定**：新UI需在一次最终确认前得到后端预检，并将同一确认绑定到原POST；避免确认后同盘符换盘时后台重新预检却接受新盘。原两GET/七POST和字段不改；可采用可选小型确认凭证（有界、短时、仅内存）与Idempotency-Key，原客户端正常请求仍兼容。原Autofix保持有影响的扫描/恢复，不能替换为只读发现；只读发现另列。
5. **共用控制层**：新工作区和旧Vue入口复用一个RAID控制层，默认raid5、六级别、最少数、候选GET、原getDisabled规则、成功/错误回调及活跃5秒刷新不漂移。候选不另加前端过滤；新能力/权限/未知/失败分别说明。修改返回后确认失效；RAID不加入EXT4/LVM内存计划。
6. **呈现**：storage RAID工作区接真实业务，详情/操作抽屉手机全宽，确认具体来源和影响一次；初始化、同步、降级、重建、完成分别取实际状态。原路由进入同一新呈现，菜单宿主集成仍归M11。

## 设备与自检

目标root@192.168.30.7，mdadm4.3、Linux6.6.144，内核当前支持linear/raid0/raid1/raid5/raid6/raid10。
破坏性测试只用本任务创建、root登记的镜像/loop；已有sda/sdb/sdc/sdd和旧mdadm配置都不能当可销毁来源。
M03登记表上限32，目前已有多组专属镜像；开始RAID矩阵前检查数量/空间，必要时仅清理已确认不活动、无应用引用的本任务开发残留，不改其他来源。
六级别/不足成员、旧随机数据正常初始化、创建/挂载/成员/删除、扫描/配置失败、降级/重建与重启组装都须有真实VM证据。
模拟PATH/provider故障与真实块结果分列，保留RC契约；清空不称安全擦除，不把任务提交/阵列创建当同步完成。

## 原生FD兼容性实验（不是M04整体验收）

`cmd/storage-raid-lab fd-probe`仅用新建的两份96MiB随机内容镜像及其16MiB起始成员分区。
root登记并核对身份，持有父盘O_RDWR句柄、子进程继承时，原生命令创建RAID1成功；实际detail报告resyncing 3%。
持有活动MD的O_RDONLY句柄时，mdadm --stop被内核拒绝；同一已核实FD上的STOP_ARRAY ioctl成功。
停止后仅清除这两份镜像的成员superblock，既有mdadm配置hash前后完全相同，没有调用系统mdadm restart或scan-stop。
证据M04/initial/vm-fd-probe.json；工具的两个专属镜像保留以便后续测试，不是已有数据盘。

因此来源适配可以固定物理父盘以保护成员路径，同时验证其新分区。活动MD的增删成员/grow需分别验证可用句柄方式，
删除的stop不能简单在额外FD持有期间调用原生命令；可使用同一受控FD的内核停止操作并验证业务等价，不增加新的RAID业务能力。
Linux UAPI本机头文件`linux/raid/md_u.h`定义STOP_ARRAY为_IO(MD_MAJOR=9,0x32)。本实验数字0x0932仅证明当前x86_64 VM；
生产代码必须按目标架构UAPI定义处理（MIPS等_IO编码不同），不能把实验常量视为所有架构已支持。
实际磁盘/桥接器仍后置，来源固定的主机锁/父盘FD/每步资格及最终事实检查都要落实，不能仅凭此实验标RAID整体通过。

## 配置事务初始代码已接入（仍待完整M04集成）

mdadmconfig使用Current/Scan/Discover/Update/Enable/Restart分工，完整验证发现结果之后才进入Update。
UUID按真实MD表示规范化；PARTUUID不能冒充阵列UUID；扫描失败/无效结果/空发现/位置不足都不写配置。
Update在独立UCI树准备，保留不相关和未激活数组、全局和自定义选项，仅按确认UUID删除；检查UCI未提交变更，最后比较原文件后原子替换并fsync目录。
配置保存、服务启用/重启各自返回错误，不宣称自动回滚。Delete在停止前读取唯一UUID，只把该UUID交给配置生成。
MD位置分配避开已保存配置。原服务适配与新域测试覆盖字节未改、部分修改、保留选项、失败传播和旧特殊字符卸载路径。
这些仅为当前代码回归；原生FD会话、预检确认凭证、前端共用控制层和完整设备矩阵尚未接入，不能标M04完成。

## 确认、共用前端与只读发现初始接入

- 08ce278 后端预检凭证只读、有界64项、五分钟内存有效；原POST可选X-Storage-Confirmation和Idempotency-Key。确认后换盘/布局/请求/权限变化拒绝；接受任务后重启不重复写入。原无凭证客户端请求仍兼容。
- 生产工作区和旧RAID路由共用StorageRaidWorkspace/raidController/raidRules，保留原两GET/七POST、默认RAID5、六级别阈值和原始状态禁用规则。候选不另过滤；只有执行能力/权限和来源资格独立拒绝。旧演示页面脚本保存在设计目录供仅设计构建使用，首页原型未改。
- 创建因原业务自动格式化并挂载，必须在清盘前核实EXT4工具/内核、挂载、开机配置；Add/新盘Recover核实分区能力。Recover的已有成员分支由后端effect明确，不让前端猜测清空范围。
- 新GET storage/v1/raid/discovery仅读取已有配置、活动阵列与成员UUID，分别报告失败；失败不清除前端上次记录。该精确GET可供显式只读授权角色使用，预检/写接口仍不授权。原Autofix仍保存配置和组装，不改成只读。
- 17项共享规则/原请求契约通过；Go相关包、Vue类型检查及正式构建通过。4组RAID浏览器检查使用模拟API，无真实设备写入；初始开发发现的标签可访问名称/全宽抽屉/返回焦点问题已修正，证据initial/raid-ui/review.json。通用正式页面7组检查见initial/browser-shared-workbench。
- 上述不是M04完成；来源FD会话、全设备矩阵、故障与重启组装、完整固定提交自检仍需继续。初始实施轮数保持0/3。

## 原生命令来源验证的进一步实验与执行接口接缝

- vm-create-member-held-probe：父盘与两个精确成员分区同时持有FD时，原生RAID1正常创建成功；仅停止与清理本任务该阵列，系统配置哈希相同。
- vm-member-fd-probe：mdadm4.3拒绝把/proc/self/fd/6当作阵列devname。该实验记录所有操作被拒绝，不是功能通过。
- vm-member-held-probe：原路径加持有MD/候选分区FD，Add/Fail/Remove/Recover成功；Grow因真实初始同步未结束拒绝。这是预期的原生部分完成情形，不是Grow成功证据。
- vm-member-alias-probe：任意/dev子目录下的MD别名也被拒绝；不能使用该别名方案。
- vm-member-md-alias-probe：使用标准/dev/md/quickstart_<唯一值>的硬链接MD别名和私有成员别名，同时持有父盘、MD与候选分区FD；先等真实sync_action=idle，再Add/Grow/Fail/Remove/Recover全部成功。实际最终详情为三成员阵列、两活动一备用、degraded，清理后无活动MD且原系统配置哈希相同。
- 五份JSON都是受限原生兼容实验；尚不是生产端到端RAID矩阵。三份新96MiB镜像m04-3d0a-members-[0-2].img仅为本任务登记来源，当前登记数29/32，保留用于后续矩阵；现有物理盘和旧md0配置未作为测试来源。

执行域Store改为类型化阵列/成员/数量输入，不再让业务层拼shell字符串，也不从盘名猜测新成员分区。
MakeRaidPart返回经过双GPT校验及实际内核范围核对的分区节点；16MiB明确对齐，512/4096扇区、错范围、额外分区、类型变化、保护与重复节点都有回归。
移除Create错误后盲目rm设备节点的动作；保留原始错误与已完成事实，提示先核对，不引导用户再次清盘。业务步骤与原HTTP协议不变。
这些接口接缝已通过RAID/storage/service/server相关Go回归，尚未接入贯穿整次生产RAID操作的来源会话；该部分仍必须完成后才能开展M04正式自检。

下一步：把签名预检及reader传到生产执行上下文；一次固定物理父盘、当前MD和已有成员句柄，新建分区经已知GPT转换验证后才固定；mdadm使用原生已验证的标准MD别名和私有成员别名。
分区/dd/mkfs使用精确FD，stop在同一MD句柄执行按受支持目标架构定义的内核操作；每步保留系统/应用占用与未授权布局变化检查，失败不回滚或自动再清盘。
随后以类型化Store接唯一writeflow、替代旧固定等待，验证原创建后的EXT4/挂载结果；继续实际六级别/成员/失败/配置/重启矩阵，完成后才进入M04第一次完整自检（当前仍0/3）。

设计构建的旧RAID演示脚本由vite.design.config使用只读文件加载，生产入口改动不会使原型脚本引用失效；正式/设计构建和Vue类型检查均通过。首页原型blob没有变化。

## 已有可执行句柄层（尚未接全生产writeflow）

新增storage/approved上下文把实际已签名/已准入的Request、Check与Reader送到provider；新增回归在Submit后、provider打开来源前注入同盘符替换，真实raidexec.Open拒绝RAID_PLAN_CHANGED且任务失败，不重新批准当前盘符。
raidexec.Handles核实block类型、major:minor、容量、512/4096扇区、稳定身份/版本、root可信目录；以精确FD和私有硬链接固定内核对象，字面argv执行工具，任务锁及全部来源FD继承到子进程。
MD别名使用标准/dev/md命名且不足32字节；初始长名称实验失败后，先按两个登记镜像和UUID核实清理md123，再重测。development与cleanup JSON保留，不把失败隐藏成通过。
vm-native-handles-probe.json实际运行新raidexec句柄层：新建、Add/Grow/Fail/Remove/Recover、同MD句柄STOP_ARRAY、所有成员FD仍保持时zero-superblock全部成功；无活动测试MD残留、原配置hash不变。这仍是句柄层实验，不是完整生产任务验收。
STOP_ARRAY仅对当前项目支持的linux amd64/arm64/arm使用明确UAPI编码，其他架构返回未支持；arm64与armv7该包交叉编译通过，硬件运行仍未验证。
常规与symlink来源不能成为块来源、不写入哨兵文件；RAID/storage/service/server race检查通过。

raidexec.Session.Open现有基础完成原确认范围核对、物理父盘/既有分区/MD依次固定、已有GPT从已持有FD读取、最后再核对整份原签名范围；仅有打开阶段，尚无已知布局转换、typed operation方法和生产facade接线，不能据此宣称生产RAID已固定全部来源。
下一工作必须继续完成每步来源/占用/范围检查与已知转换、typed Store接入、原创建后的EXT4/挂载及配置结果核对，再进行完整六级别/故障/恢复/重启矩阵和第一次M04完整自检。
Autofix需独立配置会话：保留原全局扫描恢复语义，但再次核对整个发现集合及配置变化，不能把新增未确认成员纳入重启；MD持有与原服务重启的独占要求必须验证，不可盲目套用普通阵列会话。

UI共享控制层另外补齐：单一raid5能力缺失不隐藏其他可用级别的创建入口；灰色成员操作直接显示具体原因；原有管理读取失败或遗漏已有内核MD时仍保留只读库存记录，不能作为另一写入/候选权威。
18项协议/业务单元用例通过；5组RAID浏览器用例通过（模拟API、不写VM）；Vue类型检查通过。默认级别仍raid5，用户可选其他已确认级别。
当前M04仍初始实施0/3，M05–M10尚未开始。

## 已知布局转换已在真实任务中验证

Native Session增加before/accept：写入前核对当前承诺范围与父GPT；写入后先验证固定目标效果，再仅投影该操作确实可变的资源，确认其他布局、能力与使用者没有变化。应用引用、新挂载、其他硬盘变更和能力缺失都有拒绝用例；每一步等待实际内核事实，重复Erase/Create被会话阶段拒绝。
Erase以已核实RW FD写入原有前32MiB清除范围并fsync，之后建立空GPT；不使用可变/dev路径作为清除目标，不称安全擦除。
MakeRaidPart验证单一Linux RAID GPT类型、16MiB起始、实际末尾、扇区范围和真实内核节点后才固定新成员FD；共享分区选择器已移入raidexec，旧服务适配复用它，没有第二套选择规则。
CreateArray核对原级别能力、全部已确认来源与成员数、空闲MD路径，正常初始化新阵列；再核对实际UUID、级别、全部成员UUID/来源以及新MD句柄。只允许本次新阵列的初始resync进入后续文件准备，外部check/repair/reshape不被掩盖。

- vm-disk-session-probe：真实签名预检+任务管理器+会话完成两份登记镜像Erase/空GPT/分区，任务5de0df51...成功；重复Erase拒绝，无阵列创建，原系统配置hash不变。
- vm-create-session-probe：同一链路增加实际RAID1创建，任务829e3efa...成功，记录新阵列处于正常初始化阶段；重复Create拒绝。仅在成功后，以确切UUID、两份登记镜像和成员集合核对后做显式实验清理，原配置hash不变。未完成EXT4/挂载/配置接入，不称生产RAID创建端到端通过。
- vm-native-handles-scan-probe：持有标准MD别名时，mdadm --detail --scan仍输出/dev/md123，未输出临时别名；原系统配置不改。

仍需继续：Native成员增删恢复/停止删除、创建后的EXT4/挂载、typed生产Store/facade接线、配置会话及实际完整矩阵。父盘仅作为只读范围引用时，要与实际写目标区分，不要因打开祖先FD而扩大写授权或无故拒绝原本允许的独立分区；受保护实际写目标仍拒绝。
目标VM真实/etc/init.d/mdadm的stop_service是mdadm --stop --scan，start_service在assemble之后仍调用procd，末尾成功可能掩盖assemble失败；因此Autofix必须额外核实本次发现的预期UUID确实已激活，不能仅凭脚本退出0报恢复成功。保持既有全局恢复协议，不能改成只读扫描或擅自强制组装。
Generate扫描活动阵列时也需保留已有相同UUID的用户保存位置（例如命名设备），不能因扫描输出规范路径就改写无关配置；新增/删除仍按本次确认UUID保存。
M04仍初始实施0/3，没有开始正式整体验收。

配置进一步修正：Generate会读取并保留已保存相同UUID的用户命名位置，不因活动扫描的规范路径而改动无关设备位置；原配置读取失败时不进入Update。
Autofix在Restart之后额外调用VerifyActive：完整扫描结果中的目标UUID还必须对应真实内核MD块设备及激活状态；脚本返回0但目标未激活，明确PARTIAL_RAID_AUTOFIX，不回滚配置、不伪称恢复成功。
域回归覆盖原命名位置、配置读取失败、Restart成功但实际激活失败；服务检查拒绝普通文件与不存在设备冒充活跃阵列。该后验检查尚待M04完整真实恢复矩阵验证，不能替代原生组装/重启验收。

## 成员、文件系统与生产入口贯通检查点

M04仍为初始实施0/3；以下是真实开发验证，尚未完成全部正式验收。

- 三盘RAID1真实签名任务完成Create、Add/Grow、Remove、已有成员Recover；逻辑块哨兵在各阶段SHA256一致。已有成员恢复未退回Erase分支。证据vm-member-session-probe.json。
- 六级别原生创建均通过，正常初始化。linear由真实内核MD级别和UUID识别，不能把任意DM linear认成MD；RAID0/linear无sync_action属性时仅在已知活动内核级别下判断无同步阶段，权限/未知错误不能当idle。MD静态级别/成员数/组件尺寸计入布局版本，实时同步进度不计入。
- RAID5首次初始化实际可为recover，而非只有resync；只允许本次刚创建且无故障成员的阵列进入文件准备。开发失败与独立清理JSON保留，修正后创建通过。
- 新阵列EXT4格式化、实际挂载、UUID开机挂载及fsync文件通过；原生Delete任务实际先卸载有文件的阵列，再同一MD句柄停止并清理全部确认成员元数据。没有“仅空阵列可删”条件。证据vm-filesystem-session-probe.json、vm-delete-session-probe.json。
- 首次删除实验的前置Create遇到mdadm设备创建失败并保留失败任务；核实仅本测试槽位clear/零容量/无成员后显式停止，带跟踪重测通过。尚未把这次偶发失败归因于已证明的原因；失败时未继续格式化或自动重试清盘。
- 生产Create/Add/Remove/Recover/Delete已接入同一Native Session和唯一writeflow；不带原批准上下文直接调用facade时，在工具运行前拒绝。移除旧固定等待、旧分区选择器、无人调用的配置/分区shell入口和失败盲rm节点；新建后的EXT4/挂载复用M03安全目录和UUID配置逻辑。
- vm-production-facade-probe.json真实调用生产Create/Delete facade，实际保存/删除本次UUID配置、格式化、挂载和文件校验。UCI成功事务重排了原文件中的选项顺序：mdadm配置hash由b1ff7f54...变为6d7663c6...，原email=root和md0/52c5c44a:d2162820:f75d3464:799750f8语义完整保留，不能再声称该实验配置字节未变化。
- Autofix专属ConfigSession固定物理来源和成员引用，不持有会阻止原服务stop的MD FD；复核全部MD/成员集合，不能把确认后新出现的阵列悄悄纳入。原服务重启继承来源FD与主机锁，重启前核对本次保存的配置字节，之后验证实际UUID已激活。
- vm-autofix-production-facade-probe.json先核实实际附接MD/成员全部为本任务新建阵列（原md0 UUID没有附接成员），仅卸载本测试文件系统后调用真实生产Autofix和原系统mdadm restart。重新组装、再次挂载、文件内容一致；成功后删除测试阵列，最终原md0配置语义及重排后hash保持一致。没有用只读发现替代Autofix。
- 全局Autofix会停止阵列服务，因此已挂载阵列需先卸载；预检和provider均明确拒绝并给出原因。这是系统占用保护，单独记录为RC8安全差异，协议及卸载后的正常恢复业务不变。
- Go storage/raid/service/server回归及race、Vue类型检查通过。以上不是M04整体验收；生产六级别完整闭环矩阵正在执行，4Kn、实际部分失败/重启与完整固定提交审阅仍需完成。

## 固定提交初审与修正中的证据

ed1cb40的双轴初审记录见initial/review-spec-ed1cb40.md（1项P1、2项P2）与review-standards-ed1cb40.md（2项P2）；当前仍是M04初始实施0/3，尚未进行正式整体验收。

- 成员转换新增静态布局逐字段核对：级别、layout、组件KiB、配置成员数和逻辑容量不能被整个资源的Revision投影掩盖；Grow仅允许声明的数量与对应容量。component_size实际为KiB，内部详情键修正为mdComponentKiB。复制评审反例后的完整accept回归、单字段变化、Grow容量及后台reshape旧容量均有测试。
- 原生Remove在fail与remove之间增加事实接受与重新准入；只允许本次所选成员的已核实故障，其他故障/占用/能力变化依然停止。
- UI轮询更新成员、级别、状态、挂载或读取失败时撤销原核对与勾选；删除需输入阵列名称并勾选。RAID核对资源复用完整decodeResources，不再接受字符串mounts或畸形容量/型号。20项RAID规则/协议测试和6项浏览器检查通过，后者仍为模拟API，无设备写入。
- 生产Delete负责停用实际文件系统UUID的开机挂载项；lab不再额外补救。创建在任何Erase前核对生成挂载位置，全部清空目标的最小容量在只读预检及provider入口统一检查。
- UUID挂载配置改为私有UCI树、原文件CAS、原子替换与fsync，保留无关/匿名段及选项，不提交其他操作者的全局UCI未提交变更；挂载位置预检也提前检查未提交变更。测试覆盖匿名段、无关绑定、权限、并发改文件和已有pending变更。
- 六级别512和4096生产闭环矩阵均通过；4096首次在lab准备空GPT时遇到重复mklabel的busy拒绝，失败记录保留。lab改为识别有效空GPT后只建测试分区，不重复初始化；之后六级别通过。
- vm-grow-failure-production-facade-probe：真实生产Add成功后仅将Grow命令注入exit91，task保留PARTIAL_RAID_ADD；仅一次Erase；初始6MiB关键区及32MiB逻辑区hash保持；重建Manager后同键查询不执行步骤；已加入成员的新Erase预检拒绝。
- vm-raid5-grow-member-session-4096：四份4Kn镜像完成真实RAID5三增四、reshape、移除、已有成员恢复，全部阶段关键逻辑区SHA256一致。第一次对请求后仍为旧容量误判，失败/最终数据校验清理记录保留；现在只在真实reshape期间允许旧容量，不把请求完成等同于扩充/FS完成。
- 重复使用MD124两次遇到mdadm创建设备节点失败。对照[mdadm4.3 mdopen.c](https://kernel.googlesource.com/pub/scm/utils/mdadm/mdadm/+/refs/tags/mdadm-4.3/mdopen.c)的new_array→lstat→mknod路径及现场出现的正确clear节点，推断存在devtmpfs事件与mknod的EEXIST窗口；尚未捕获失败调用errno，不能把推断写成已证实根因。实现先准备空内核槽位、核对零容量/无成员及真实9:minor节点，再单次执行mdadm；没有重放清盘命令，没有失败盲rm。新增接口不支持时在来源清空前拒绝。修正后的RAID5完整成员数据验证通过，生产矩阵复核中。

仍需：不依赖lab fstab补救的连续生产闭环、最新源码完整六级别回归、真实重启组装与失败任务保留、固定源码复审及全部M04验收项汇总。M05–M10尚未开始。

## 34eb0d2复审继续收口

两轴上轮问题已核实修正；34eb0d2复审仍发现同一MD投影规则没有覆盖卸载/最终配置，以及fstab前置检查与事务读取original之间的并发窗口。记录分别为initial/review-spec-34eb0d2.md和review-standards-34eb0d2.md。

已将MD静态布局及FS类型/UUID的默认不变规则放到accept统一边界：除指定Grow的count/阶段容量、指定新阵列Format之外，任何既有MD的可变资源投影都不能批准这些字段变化。卸载反例已迁入回归，最终持久化也受同一默认规则约束。Remove继续保留底层失败原因，不吞掉部分完成后的后续资格错误。
Fstab资格校验提取为纯策略并在将被CAS提交的同一original上重核；最终CheckFstab同时拒绝其他启用UUID占用目标。新增并发者在事务首次读取前提交冲突项的反例，拒绝且保留并发者文件。
34eb0d2代码六级别4Kn连续生产闭环已全部通过，lab不再为Delete补救停用挂载项；baseline和设计构建也通过。最新默认转换保护下RAID1已经完成实际创建/格式化/挂载/配置/文件写入并保存重启记录，接下来由临时hook只重接登记镜像，原S10mdadm/S11fstab负责实际组装和UUID挂载。尚未执行重启，不将准备成功记为重启验收通过。
M04仍初始实施0/3，完整固定源码自检尚未开始。

## 完整设备验证与最后启用后验

9cc318f两轴复审均无明确P1/P2；30包1443条后端结果、Web223通过/1既有跳过、race、类型检查、设计/正式构建、6项手机RAID浏览器回归通过。源代码下六级别4Kn连续生产闭环通过。真实VM重启后的原系统mdadm组装、fstab UUID挂载、文件hash及持久失败任务状态均通过；临时启动hook已移除，生产Delete清理测试阵列后系统mdadm配置恢复为原md0语义及6d7663c6...字节hash。

实际OpenWrt rc.common的enable函数可在START链接失败、STOP链接成功时返回0，因此最后补齐启用后验：检查原init脚本的enabled结果，并核实S/K的mdadm链接确实指向该服务，单独记录核实失败步骤。原脚本/协议未替换；匿名目录/错误链接/缺少启动项有实际文件回归。
vm-config-failure-matrix通过四项：真实Create建立MD后，分别注入mdadm -Ds失败、成功返回无效UUID、uci changes mdadm失败、ln仅创建START链接失败。全部停在相应阶段，没有继续格式化；scan/invalid/pending不修改原配置，enable保留已保存的部分完成配置且后验失败；恢复测试临时链接并显式用生产Delete清理，最终原配置hash不变。
vm-autofix-missing-member通过：真实RAID0/EXT4写文件，卸载后只断开本任务一份登记镜像；原Autofix的服务脚本请求结束但预期UUID未激活，任务明确PARTIAL_RAID_AUTOFIX失败。之后重接同一镜像、另行预检提交Autofix成功，原FS UUID及文件hash保持，再通过生产Delete清理。未强制组装、未清空恢复成员、未重放失败任务。
当前完成初始实现与组件/设备验证，接下来固定最终源码进行M04整体验收；M04尚未标通过，优化次数仍0/3。
