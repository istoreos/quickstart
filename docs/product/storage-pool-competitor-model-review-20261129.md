# 存储池、卷与应用用途：竞品模型复核

> 后续状态：用户已认可下述分类与命名建议；5180 原型实施与验收见[执行记录](ui-design/storage-pool-purpose-20261129/README.md)。下文保留调研时的事实及建议边界，生产后端未因此开放新用途。

日期：2026-11-29。范围：核对官方存储模型，评审「系统应用存储 → 创建卷」中 Docker、文件存储卷（LVM）、LightHost 管理文件的并列分类。本记录只提出建议，不表示已经修改原型、后端或测试机；也不替代人工产品确认。

## 1. 结论

同一个由系统管理的 LVM 池，可以在技术上承载多个 EXT4 逻辑卷，再分别供文件存储或应用使用。因此三种用途共存本身并不错误。问题是当前界面混用了不同层级：Docker 和 LightHost 是使用方，LVM 是实现方式，EXT4 是文件系统，文件存储是用户用途。把三者直接呈现为同级「卷类型」，容易让用户误以为 LightHost 主机池、Docker named volume、普通文件系统都是一种东西。

建议先区分管理归属，再把卷的存储属性与使用方分开表达；用途可以是帮助配置的快捷预设，不必成为不同的底层卷类型。

## 2. 官方产品如何划分

| 产品 | 官方模型与操作 | 对本项目的启发（推断） |
| --- | --- | --- |
| Synology DSM | 先创建存储池，再从池创建卷；创建卷时选择容量与文件系统。共享文件夹和套件建立在完成的存储环境之上。 | 「卷」首先回答空间在哪里、多少、采用什么文件系统；应用用途不需要成为卷的技术类型。 |
| TrueNAS | 池中创建 dataset（文件系统）或 zvol（虚拟块设备）。Dataset Preset 包括 Generic、SMB、Apps 等，预设调整权限等属性。系统为 Docker 创建 ix-apps，同时建议应用数据另建 dataset。 | 存储对象、使用场景、应用自身管理空间要分清。可采用用途预设，但不能照搬 ZFS dataset 能力到 LVM。 |
| Proxmox VE | LVM-thin 后端指定 VG 与 thin-pool，支持 images/rootdir 内容，用于虚拟机磁盘和容器根目录，提供快照与克隆。 | 允许的内容与后端能力关联，而不是把所有块存储默认视作可浏览的 EXT4 文件卷。 |
| Incus | 池内管理实例、镜像与自定义卷；LVM 驱动默认使用 thin-pool。官方明确假定完整控制 VG，不应混入非 Incus 管理的文件系统对象。 | LightHost/Incus 主机池应保持独立归属；通用页面不能因为都是 LVM 就直接增删其卷。 |

来源：

- [Synology Storage Manager Quick Start Guide](https://kb.synology.com/en-global/DSM/tutorial/Quick_Start_Storage_Manager_admin)。检索摘要可读取正文；直接打开知识库受动态呈现限制。本次仅采用其明确给出的池→卷与容量/文件系统流程。
- [Synology Create a Volume](https://kb.synology.com/index.php/en-us/DSM/help/DSM/StorageManager/volume_create_volume?version=7)。明确卷依托存储池，单池可划分多个卷。
- [TrueNAS Setting Up Storage](https://www.truenas.com/docs/scale/gettingstarted/configure/setupstoragescale/)，Adding Datasets or Zvols 一节；本次页面呈现版本为 25.04。
- [TrueNAS 当前 App Storage 文档](https://apps.truenas.com/getting-started/app-storage/)。当前文档入口已迁移至 Apps Market；不要继续把旧版 ix-applications 细节作为现行模型。
- [Proxmox 官方 LVM-thin 文档源码](https://github.com/proxmox/pve-docs/blob/master/pve-storage-lvmthin.adoc)。
- [Incus LVM 驱动](https://linuxcontainers.org/incus/docs/main/reference/storage_lvm/)、[池与卷](https://linuxcontainers.org/incus/docs/main/explanation/storage/)。

## 3. 本项目已确认的业务边界

### 系统管理卷与 LightHost 主机池是两种归属

现有[所有者契约调查](storage-owner-contract-research-20261122.md)已经区分：

- LightHost 管理目录可位于已有普通 EXT4 的子目录，或系统管理 LV 上的 EXT4。它包含 control/cache/backups/support/vm-media/runtime 等内容，不应只描述成「配置文件」。
- LightHost/Incus 主机池另有 storage_pool 配置，保存实例磁盘等，由 Incus 独占管理 VG。不能在其 VG 内创建系统应用卷，也不能把系统 VG 强制复用给 Incus。
- 创建系统 LV 不等于完成 LightHost 接入。目录资格、真实挂载、稳定身份、模块接收和运行验证必须独立完成。

因此「LightHost 管理文件」可以由系统卷承载，但不能暗示这是创建 LightHost 实例存储池；也不要求每个用户为此单独创建一个 LV。

### Docker 数据目录不是 Docker named volume

Docker 官方将 daemon 的 data-root 与容器 volume 分开定义：前者是 daemon 数据目录配置，后者由 Docker 创建和管理，供容器持久化数据。故本项目为 Docker data-root 准备的宿主 LV，不宜只叫「Docker 数据卷」，否则容易被理解成 docker volume create。

- [Docker daemon data directory](https://docs.docker.com/engine/daemon/#daemon-data-directory)。另需注意新版 containerd image store 的部分数据可能由 containerd 独立管理，不能承诺切换 data-root 就迁移所有 Docker 相关数据。
- [Docker Volumes](https://docs.docker.com/engine/storage/volumes/)。

### 后端现状不能由原型推广

`backend/modules/storage/lvm/volume_plan.go` 当前用途准入为 `docker` 与 `lighthost-management`。普通文件 LV 是已认可的新增设计方向，当前原型仍标记待后端接入。不能仅改展示名称就把任意文件卷按 docker 用途提交，也不能把未完成的应用接入标成「已使用」。

实际接入还需遵守[生产契约](storage-production-contract-20261122.md) B09/B14/B15：thin 容量监控、应用接入、恢复点分别校验，创建、挂载、接入、恢复点与备份不能混为一个完成状态。

## 4. 建议的最小产品调整（待确认）

1. 将当前「系统应用存储」提议改为「文件与应用存储」，副标签注明「系统管理 · LVM」，避免「系统存储池」被误认为根系统盘。命名属于待确认建议；若实际只允许应用专用用途，就不能将普通文件用途混入。
2. 池内统一称「卷」；卷的基本属性是名称、容量上限、文件系统和状态。LVM 放在技术信息，EXT4 显示为文件系统。
3. 统一单一创建表单：卷名、容量、用途。用途分「文件存储」「应用数据」，默认文件存储；EXT4 固定说明。挂载与恢复点能力按实际接入状态显示；文件卷后端未完成时继续明确设计示例。
4. 只有选择「应用数据」才展开应用选择：Docker 数据目录、LightHost 管理数据。前者明确宿主 Docker data-root，后者明确管理目录且与主机磁盘池分离。可预置别名与接入下一步，但仍是系统管理的卷。创建多个候选目标不代表可有多个 data-root 同时生效。
5. LightHost 管理文件优先由 LightHost 初始化/存储设置带入；通用创建页可收至高级应用用途。仅安装不代表可接入，未安装不展示可选项，已有登记仍可查看。
6. LightHost 主机池继续单独显示，按钮「在 LightHost 中管理」。不为追求界面统一而开放通用页直接改其卷。
7. 卷列表显示明确的「使用方/接入状态」：如「普通文件 · 已挂载」「Docker 数据目录 · 待接入」「LightHost 管理文件 · 已接入」。已有未接入卷不能仅凭创建用途标成运行就绪。

用途切换并非现有数据的在线迁移承诺；有数据或已被应用占用的卷不提供任意一键改用途。不要额外增加面向普通用户的裸块卷、任意文件系统选择、沙箱卷或跨所有者迁移。

## 5. 人工确认时应看的三个案例

- 用户只想保存文件：不需要先理解 Docker/LightHost，创建文件存储卷后有清楚的挂载入口；后端未接入时不伪报成功。
- 用户准备 Docker：知道这是为宿主数据目录准备空间，不是给单个容器创建 named volume；创建后接入步骤和影响独立确认。
- 用户使用 LightHost：知道管理文件与主机磁盘池不同；已有 EXT4 目录可以复用，实例池仍由 LightHost/Incus 管理。

确认这些语义后再更新 5180 原型；本记录不将竞品能力视为 QuickStart 已有能力。

## 后续产品确认

用户进一步确认：LightHost 需要管理数据目录，但不要求专属 LV；通用创建卷移除 LightHost 选项，初始化/位置设置统一由 LightHost 承接，已有卷与引用保留。[原型执行与验收](ui-design/storage-lighthost-owner-entry-20261129/README.md)。这覆盖第 4 节中通用创建页继续提供 LightHost 应用用途的旧建议，底层管理归属不变。

用户进一步确认：创建卷只创建存储空间，不预选使用方；Docker 迁移和沙箱创建是文件系统上的具体使用行为，按独立状态给可选提醒。[通用卷原型与接入边界](ui-design/storage-generic-volume-20261129/README.md)。这替代通用创建页仍要求选择文件/应用用途的旧提案，不自动修改既有应用绑定或生产用途登记。
