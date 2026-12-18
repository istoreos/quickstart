# M02 初轮双轴审阅

固定点54e0e77，审阅e5f2e48，依据code-review技能，审阅代理只读；以下为两轴独立结论。

## Standards

1. P1/Q5：legacy.go RAID Delete 未校验members/mountPath实际影响集合。
2. P1/Q5：applications.go采集的QuickStart/qBittorrent字段与实际provider字段不符，漏占用却标fresh。
3. P1/Q6：writer锁CLOEXEC且子进程无继承，父进程死亡但写命令继续时可能接受第二任务。
4. P2/Q4/Q6：Reconcile接受stale，不能据此解除中断阻塞。

4项，最严重为未准入的RAID成员以及孤儿命令锁失效。

## Spec

1. P1/M02-01/02：删除RAID未准入members/mountPath。
2. P1/M02-01：NAS mount未核对系统目的位置。
3. P1/M02-01：应用字段漏采。
4. P1/RC5/RC8：Autofix仅看已组装md，未组装成员被零目标校验阻断。
5. P2/M02-03/Q4：旧用例仅整条任务，缺失已完成/未执行阶段及残留事实。
6. P1/D2：命令返回但MD内核同步仍在时未继续busy。

6项，最严重为未核对成员进入清元数据命令。无新增业务范围扩张。

## 第1轮处理

补全成员归属/卸载位置；系统挂载目标校验；对照当前provider修复占用字段；Autofix纳入未组装签名。
命令继承同一flock描述符并贯穿NAS/RAID命令适配上下文；真实VM验证父进程退出后子命令存活期间锁仍阻止另一写者。
任务观察每条存储命令，保存前后状态，失败后停止后续命令；最终采样保留相关资源现况；历史错误不能吞掉后再报成功。
Reconcile只接受当前核心来源及资源fresh；MD sync_action未知或非idle/frozen均阻止写。

## 第1轮复核（e54fc44）

Standards：P1沙箱格式化遗失ctx，P1新分区冗余卸载变成锁存失败，P2旧quickstart存储键接口绕过；3项。
Spec：P1新分区卸载，P1目的目录未最终复查，P2新子分区残留漏记；另既有sandbox运行操作不能按沙箱LVM排除；4项。
第2轮b88bca8逐项接入并补真实adapter与空工具联合测试。

## 第2轮复核（b88bca8）

Standards：P1 RAID卸载手工shell引号，P2允许32目标但执行中才碰64日志上限；2项。
Spec：P1中断后的旧success响应回放，P2最终状态核对空操作/失败仍成功；2项。
第3轮修复、命令分组有界记录，验证32目标与224条命令；中断清旧响应，最终读失败保留待核实。
