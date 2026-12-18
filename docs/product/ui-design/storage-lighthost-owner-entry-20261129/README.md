> 后续确认：创建卷已进一步移除全部用途选择，Docker/沙箱改为挂载后的可选使用行为。当前规则见[通用卷执行记录](../storage-generic-volume-20261129/README.md)。本页 LightHost 归属与旧卷保护仍有效，创建表单检查保留为历史证据。

# LightHost 存储入口收敛

状态：首轮专项及回归自检通过，待人工查看；仅 5180 当前 A 版内存原型，生产接口、历史对照方案与真实模块未改。

## 目标与任务树

1. 通用创建卷只保留文件存储、应用数据（当前为 Docker 数据目录）；移除 LightHost 新建选项和无意义的单选下拉框，不改变容量控件、最终统一核对和文件卷待后端边界。
2. LightHost 初始化/存储设置统一选择位置，复用已有目录接收、运行时检查、影响确认和失败任务流程。默认推荐合格的已有 EXT4 目录；没有合格目录时引导到磁盘管理准备空间。已有运行中位置的迁移继续待所属模块，不能误做成重新初始化。
3. 保留已有管理卷的 ID、数据、引用与所属池，显示 LightHost 引用及就绪待核实，详情直接进入 LightHost 存储设置；普通创建入口移除不会删除或释放任何记录。
4. LightHost 主机池独立归属；通用页面无内部卷写入。存储设置作为所属模块的设计接缝展示，不连接真实服务；实际系统应由 LightHost 承接，不应复制一套 LightHost 业务。
5. 桌面/手机、明暗主题、缺少 LightHost、运行时缺失、无合格目录、原交接中断/失效、返回/滚动和首页回归。最多三轮检查优化，产品语义问题交人工确认。

## 明确验收

- 默认创建文件用途不出现 LightHost，应用用途清晰显示 Docker 数据目录；填写容量/名称后切换用途仍保留，不增加第二套提交动作。
- 已有 LightHost 管理卷仍存在，引用未清除、不可直接删除；未安装时可查看但不能启动接收。
- 原型位置设置在“LightHost · 存储设置”上下文；推荐真实示例挂载目录 `/mnt/photos/lighthost`，不要求先创建管理卷；不会将未挂载管理 LV 虚构为 `/mnt/volume-id` 候选。
- 候选排除系统保护、离线/身份不可靠、非 EXT4、只读、UUID 未知/重复、配置冲突和容量未核实/不足的目录。实际容量门槛与最终身份必须由接收模块验证，不以本原型为生产准入。
- 运行时未就绪不能继续；确认前不改变位置；失败、未知、原登记失效保留事实，不自动重发或覆盖原配置。
- 已配置位置不提供无依据的迁移；主机池仍由 Incus 独立管理。返回恢复上层、草稿和滚动锁。

## 人工入口

- [文件与应用存储](http://192.168.98.2:5180/storage?tab=pools&review=pools&identity-scene=a&pool=apps&presentation=1)：创建卷中无 LightHost；已有 LightHost 管理数据 → 进入 LightHost 存储设置。
- [首次选择位置](http://192.168.98.2:5180/storage?tab=pools&review=pools&identity-scene=a&business=host&business-case=host-setup&runtime=ready&presentation=1)：选择存储位置，默认推荐已有目录。
- [运行时未就绪](http://192.168.98.2:5180/storage?tab=pools&review=pools&identity-scene=a&business=host&business-case=host-setup&presentation=1)。
- [无合格目录](http://192.168.98.2:5180/storage?tab=pools&review=pools&identity-scene=a&business=host&business-case=host-no-directory&presentation=1)。

保留原管理 LV 的扩容/恢复点由原管理归属及能力继续判断；移除创建选项不是移除管理能力。首次接收与已有数据迁移也不是同一个操作。

## 当前实现与检查

复用已有内存接收流程，通过所属模块设置上下文承载，不另造接收协议或真实 LightHost 页面。已有管理卷与主机池保留；初次设置位置不会创建管理 LV。已配置存储不开放无依据的迁移，已有主机池记录也不被当作空盘重建。

首轮[专项检查](round-1/review.json)：424 项检查 / 36 张截图通过，无页面异常或外部/CGI 请求。覆盖两类创建用途、可选名称、容量滑块/精确输入、最终内存应用、旧管理卷保护、所属设置入口、推荐目录、确认前保留、返回草稿、运行时安装交接、无合格目录、原交接中断与登记失效。

人工抽查了桌面/手机、明暗代表截图：

- 通用创建卷不再显示 LightHost：`round-1/docker-with-name-390-light.png`（历史产物，已清理）
- 已有管理卷进入存储设置：`round-1/existing-owner-settings-390-light.png`（历史产物，已清理）
- 首次位置核对：`round-1/owner-location-review-1440-light.png`（历史产物，已清理）
- 运行时未就绪：`round-1/runtime-missing-390-dark.png`（历史产物，已清理）
- 没有合格目录：`round-1/no-eligible-directory-390-light.png`（历史产物，已清理）

## 后续接入记录，防止遗漏

1. 此处是 LightHost 所属设置的设计接缝；生产中应交接 LightHost 自身的初始化/存储设置、安装与接收接口，不能把内存成功当作真实模块接收成功。
2. 当前原型优先示例普通 EXT4 目录。旧管理 LV 没有真实挂载/容量证明，不按内部 ID 虚构挂载目录。真实接入后应允许已经核实的系统管理 LV 上 EXT4，由真实 LV UUID、FS UUID、挂载、容量与所有者证明决定候选，不能退化为必须新建专属卷。
3. 已有位置迁移仍待 LightHost 接收模块的明确流程；不得复用首次设置覆盖已有管理目录、主机磁盘或数据库。
4. 服务停机/复制一致性/开机缺盘保护/失败恢复及真实容量门槛仍需模块实测；本轮没有真实安装、迁移、格式化、挂载或硬件测试。
5. 历史对照路由保留原设计用于比较；当前实施依据为本轮 A 版 `review=pools`，历史创建选项不应被重新接入生产默认流程。

## 最终验收

| 范围 | 结果 |
| --- | --- |
| 专项业务/交互 | 424 项检查，36 张截图通过 |
| 首页快捷弹窗回归 | [164 项检查，20 张截图通过](home-regression/review.json) |
| 滚动/嵌套弹层/浏览器返回 | [158 项检查，8 张截图通过](scroll-regression/review.json) |
| 总计 | 746 项检查、64 张截图通过；无页面异常或外部/CGI 请求 |
| 构建与保护 | vue-tsc：`tsc.log`（历史产物，已清理）、设计构建：`build.log`（历史产物，已清理）、git diff --check 通过；保护的首页文件内容未变 |

首轮通过，没有进入第二/第三轮优化。截图人工检查已完成；源码摘要、计数和边界见 [verification.json](verification.json)。既有 Sass 弃用提示保留，未视为构建失败。

本轮没有提交、推送、部署或操作测试机，生产 LightHost 接入仍需按上述归属与实际证明开发验收。
