# D2b 下一接缝：安装与基础代次（实施约束与本地验收）

暂存、安装与代次记录子门禁已通过本地测试。本文件记录有限实现选择，不宣称不可变启动owner或VM验收。

1. stageCommitTree只读两个输入、写新隔离暂存；SourceSHA/TargetSHA是语义清单（含内容、mode/uid/gid、文件mtime、xattr、层内硬链接），文件系统自动生成的extent/index/inline标志不作为复制语义。flags未知、redirect/metacopy/另一Overlay命名空间、非白化设备/FIFO/socket均在写暂存前拒绝。原生owner须先证明实际Overlay命名空间，暂存位于私有0700 envelope，数据目录权限才允许按原数据复制。本机whiteout特权测试SKIP，D3真实验证不可省略。
2. installCommitTree需同时匹配原基础语义摘要与暂存目标摘要、同一挂载/设备、目录互不包含和原任务资格；persist writing在任何基础变更前完成。固定控制路径及其父目录保留；非控制子树用同FS renameat2 exchange安装，原对象移入私有暂存，缺项用rename移出，不跟随符号链接。不用分区复制或旧NAS shell。
3. 完整安装后syncfs、对实际基础重新扫描并匹配TargetSHA，才生成实际BaseIdentity并进入base-verified。计划目标摘要不能冒充实际基础读回。后续重入/错误不回滚、不自动重放。
4. RootCommitProgress应区分写前的SourceSHA/TargetSHA/对象数与读回后的ResultBase（写前为空），仅writing→base-verified允许后者首次出现；后续不可改变。当前D2a模型的planned ResultBase在这一接缝细化，不存在历史生产commit记录兼容负担，旧reset/exit协议不变。
5. 新基础有独立代次，放在基础控制区而不随原卷/点恢复。BaseIdentity外部形状保持v1；v1-v4旧摘要算法不变；全新v5工件必须在离线制备时建立初始代次记录，运行中缺失/损坏则停止，不自动补建。v5以域分隔的hash(treeDigest,generationTaskID)产生基础摘要。这样即使内容相同，一次显式回写后旧点仍不能恢复；跨退出/重置/解除/新Root时代次不因maintenance记录替换丢失。新版本采样读取可信代次记录，只有不可变owner在实际基础核实后可CAS发布。
6. 写基础前，原Root文件系统upper/work之外还需持久本次固定防护标记，原marker/FS UUID不改；普通启动发现未完成标记不得启用该卷，即使维护意图缺失/损坏。仅基础已核实、暂存清理/原卷清理同步与全量读回后才移除标记、持久prepared并允许本次boot挂载。任何部分效果仅查询原任务。
7. 基础完整核实/发布代次之前不清原卷。旧暂存备份清理、原卷upper/work清理分别受原任务和持久阶段约束，失败不自动继续。现有私有Root清理原语可复用，不能开放给HTTP或用旧基础reset证明代替新基础证明。

D2b安装/代次已通过本地验收（完整storage/RAID/server/cmd/service/NAS、相关race），未接入实际执行；D2c原生owner/签名/对账、D3新v5工件/专用VM、D4共用A前端仍各自独立门禁，每项最多3轮；外层和既有通过/部分Root不改。
