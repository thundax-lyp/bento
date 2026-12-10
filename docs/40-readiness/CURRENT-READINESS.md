# Bento 当前 Readiness

验收标准见 [Bento 整体需求](../10-requirements/BENTO-REQUIREMENTS.md)，实现方案见 [Bento 整体设计](../30-designs/BENTO-DESIGN.md)，生产执行与取证见 [首批 Kubernetes 生产验收清单](KUBERNETES-PRODUCTION-CHECKLIST.md)。

## 当前基线与状态口径

截至 2026-12-09，核对的主干基线为 `4a47f99`，包含成员退出期间未绑定分配的对账及隔离 Kubernetes 浏览器验收。以下记录按各自实际验证版本保留。

2026-12-09，Bento Server 的配置启动基线为 `1dc3e45`，包含 [门户、Workspace 与 DSH 网关装配](../../apps/bento-server/main.go)。`npm run check` 与 PostgreSQL 17 下的全包竞态测试通过。用隔离 Keycloak 26.8.2、实际 Server 进程、Kubernetes 命令替身和 DSH HTTP 替身验证了双用户隔离、一次性入口、代理转发及登出断连。[验证记录](https://github.com/thundax-lyp/bento/pull/9)

- **开发状态**记录当前工作区的可执行能力。已有文档、接口草案或候选组件时，业务能力仍按代码和部署交付物判断。
- **验收状态**绑定到本行场景、部署、后端、版本和输入条件。缺实现、核准配置或前置证据时记为**受阻**；前置齐全、还需现场取证记为**待验证**；已执行且未达标记为**失败**；符合所有断言且证据齐全记为**通过**。不适用须注明理由及相关用户承诺如何覆盖。
- 标记**已实现**须附实现提交及可复现的 testcase 或验证记录，覆盖本行要求的正常入口和关键断言。标记**验收通过**还须附目标环境的实测证据，注明日期、提交、部署及组件版本、核准配置、用例、结果、证据链接和未覆盖范围。父项在所有适用的必测子项通过后才计为通过。

本页沿用旧版按子场景记录、限定验收环境及列出剩余项的结构。旧版在单执行宿主、Docker/OpenShell 或双宿主人工切换的结果，仅适用于对应旧版提交和部署。本页的通过数只计当前 Bento 的证据。

## 开发状态、验收状态与下一步

**开发状态看交付物是否具备；验收状态看指定范围是否已经有足够证据。** 两列均以本行必测范围为单位。一个接口写完、默认方案写进文档，或某个场景在另一套环境通过，都只更新它实际覆盖的范围。

| 开发状态 | 判定依据                                                                             | 更新时记录                                                                                       |
| -------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------ |
| 待实现   | 本行所需的业务实现或部署交付物尚未落地。                                             | 缺少的组件、调用路径或部署配置。                                                                 |
| 部分实现 | 已有可运行的子路径，但正常入口、异常分支或部署交付物仍有缺项。                       | 已工作的路径及其版本、缺项和对应场景。                                                           |
| 已实现   | 本行所需的代码和部署交付物均已落地，从正常入口可走完整路径，关键断言有可复现的验证。 | 关联实现提交、正常入口和配置引用，附可复现的 testcase 或验证记录，写明执行方式、输入条件与结果。 |

| 验收状态 | 触发条件                                                     | 下一步                                                                                       |
| -------- | ------------------------------------------------------------ | -------------------------------------------------------------------------------------------- |
| 受阻     | 当前范围缺实现、核准配置、依赖用例证据或能安全取证的环境。   | 记录阻塞项、解除条件和受影响的用例。                                                         |
| 待验证   | 前置具备，但当前范围的现场证据缺失或不完整。                 | 执行尚缺的断言；已有子项证据继续挂在对应子项。                                               |
| 失败     | 在声明的环境下已执行，至少一条必测断言未通过。               | 保留失败现场与判定，修复后按影响范围复验。修复提交落地可将新版本置为待验证，原失败记录保留。 |
| 通过     | 目标环境和指定版本下，全部适用断言达到标准且实测证据可追溯。 | 关联目标环境证据，记录适用范围，按清单放行依赖项。                                           |
| 不适用   | 经评审确认该断言不适用于声明的部署。                         | 写明原因、批准依据及相同用户承诺由哪项证据覆盖。                                             |

- **P01 的例子。** PostgreSQL、CSI、入口和身份的默认方案写齐，配置可以进入评审。实际部署交付物落地后可更新开发状态；目标环境端点、身份或权限还未核准时，验收仍受阻。配置核准且前置具备后，才进入实际路径验证。
- **P04 的例子。** 正常停止与重开已读回原文件，只覆盖正常路径。沙盒节点或存储节点失效后，如果缺匹配原实例和卷的旧写入端隔离证据，单节点故障断言仍没有通过。若演练中观察到旧端未隔离就授予新写入权，则该次验收失败。
- **P08 的例子。** 备份生成、恢复任务完成和安全重新开放是三条不同的断言。恢复任务已完成时仍需核对后续撤权与销毁记录、原卷绑定、文件读回及恢复时限，才能判定备份恢复通过。

### 证据沿用与汇总

版本、配置或断言变化时，先判断是否触及已有证据的前提。未受影响的证据可沿用，记录原证据和适用理由。涉及状态库切换、CSI 和 StorageClass、身份信任边界、故障域、负载或通过阈值的变化，应复验受影响场景。前置尚未满足时记受阻，前置齐全时记待验证。历史通过和失败都保留在原版本记录中。

对上汇总时列出通过数、必测项总数和未通过项的类型。父项仅在所有适用必测子项都通过时计为通过；同一父项同时存在失败、受阻或待验证时，分别保留原因。实现进度和验收通过数各自计算，MVP 验收组、生产清单用例和其他后端准入分别报告。

### 仓库检查证据

- **PR 标题校验（2026-12-09）。** `node --test scripts/checks/pr-title.test.mjs` 的 14 项用例通过。PR #6 和 #7 的历史标题被拒，修正后的标题通过。已核对工作流仅对 PR 运行标题校验，`main` push 保留原检查。GitHub Actions 在 PR 新建和标题修改后均运行了标题检查步骤并通过。这项检查属于仓库治理，业务验收计数不变。 [标题校验回归测试](../../scripts/checks/pr-title.test.mjs) · [必需检查工作流](../../.github/workflows/checks.yml) · [新建 PR 运行](https://github.com/thundax-lyp/bento/actions/runs/48254129835) · [标题修改后运行](https://github.com/thundax-lyp/bento/actions/runs/48254171392)

## 需求编号主表

主表按 BEN-01 至 BEN-13 组织，每个子场景对应 [整体需求](../10-requirements/BENTO-REQUIREMENTS.md#需求与验收)中的同一编号。下方按批次查看 MVP、Kubernetes 生产执行用例及其他后端准入；这些视图与主表关联，不累加计数。

当前 **0/58 个子场景通过，0/13 个一级需求通过**。子场景只有在该行所有适用范围通过后才计入完成。例如，MVP 的准入拒绝通过后，BEN-01-02 的其余生产场景仍须独立取证。BEN-08 仍须按 E2B 与 OpenShell 分开记录结论。

部分子场景已有可执行路径。目标环境验收仍受阻，原因和证据缺口按对应批次见下方视图。

### BEN-01 登录、身份隔离与撤权

| 子场景编号 | 验收场景       | 对应批次                      | 开发状态 | 验收状态 |
| ---------- | -------------- | ----------------------------- | -------- | -------- |
| BEN-01-01  | 正常登录与登出 | A01                           | 已实现   | 受阻     |
| BEN-01-02  | 登录失败       | A01（准入拒绝） / A04（其余） | 已实现   | 受阻     |
| BEN-01-03  | 跨用户访问     | A01                           | 部分实现 | 受阻     |
| BEN-01-04  | 活跃期间撤权   | A04                           | 已实现   | 受阻     |

BEN-01-01 已在隔离 HTTPS 门户、两个独立 Bento Server 进程、签名 OIDC 和 PostgreSQL 上完成 Chromium 复测。登录与回调落在不同副本，登出后旧门户与 Gateway 会话均被拒绝，独立登录继续有效，重登找回原 Workspace 并读回原测试文件。Workspace 使用测试后端，核准目标的组织 OIDC、Ingress、原生 DSH 与 PVC 仍待验收。 [执行命令与结果](BEN-01-01-LOGIN-LOGOUT-VERIFICATION.md)

BEN-01-02 已通过隔离 PostgreSQL 和真实 Bento HTTPS 路由验证。四类登录失败均未新增会话、绑定或 Provider 分配，身份服务恢复后已准入成员可重新登录并访问原 Workspace。A01 和 A04 仍需目标环境取证。 [执行命令与结果](BEN-01-02-LOGIN-FAILURE-VERIFICATION.md)

BEN-01-04 已在本地双 Gateway、共享 PostgreSQL 和 HTTPS 入口验证运营退出。未收到回调的副本由持久授权复核关闭旧连接，另一成员连接继续可用。原 Workspace 绑定保留，运营可领取原测试文件。原生 DSH、实际 PVC 和核准目标拓扑仍待联验。[执行记录与验收步骤](BEN-01-04-REVOCATION-RUNBOOK.md)

### BEN-02 默认环境分配与重试

| 子场景编号 | 验收场景               | 对应批次 | 开发状态 | 验收状态 |
| ---------- | ---------------------- | -------- | -------- | -------- |
| BEN-02-01  | 首次分配               | A01      | 已实现   | 部分验收 |
| BEN-02-02  | 并发打开及平台回执丢失 | A04      | 已实现   | 部分验收 |
| BEN-02-03  | 后端创建结果未知       | A04      | 已实现   | 部分验收 |
| BEN-02-04  | 准备失败               | A04      | 已实现   | 部分验收 |
| BEN-02-05  | 绑定不一致             | A04      | 已实现   | 部分验收 |

BEN-02-01 已从无 Workspace 的准入成员复验首次打开。HTTPS 门户可从刷新后的摘要继续查询原操作，原卷与 DSH 未确认时入口关闭，确认后经 Gateway 进入页面。组合证据及核准目标缺口见[首次分配验收记录](BEN-02-01-FIRST-OPEN-RUNBOOK.md)。

BEN-02-05 已在隔离 HTTPS 门户、Gateway 和 PostgreSQL 上验证。同名实例 UID 变化或归属不符时，原操作和原绑定进入待核对，受影响 Workspace 无应用转发和破坏性操作，另一 Workspace 正常可用。Kubernetes 命令替身另证实同名 PVC/PV 替换时适配器不会发出变更命令。A04 核准目标部署待完整验收。[执行证据](BEN-02-05-BINDING-RUNBOOK.md)

BEN-02-02 已在隔离 HTTPS 双副本、PostgreSQL 和真实 Kubernetes Provider 上验证。并发打开与跨副本重投复用原操作和绑定，控制成员持有独立资产。A04 核准目标部署待完整验收。[实测与复跑步骤](BEN-02-02-OPEN-RUNBOOK.md)

BEN-02-03 在隔离 K3s 验证了创建请求未到达、资源已创建且回执丢失，以及持续无法观测。原操作持续可查询，绑定读回后使用同一个 PVC、Sandbox 和写入端进入环境。核准目标部署待验收。 [实测与复跑步骤](BEN-02-03-CREATE-RUNBOOK.md)

BEN-02-04 在本地隔离 Chromium、HTTPS、签名 OIDC、PostgreSQL 与测试 Provider 验证四类准备失败。刷新保留操作，失败期间入口关闭，恢复后复用原分配并读回旧文件，控制 Workspace 持续可读。核准目标上的 Kubernetes、CSI 和原生 DSH 故障注入待完成。[执行记录和复跑步骤](BEN-02-04-PREPARATION-RUNBOOK.md)

### BEN-03 原生 DSH Web 访问

| 子场景编号 | 验收场景             | 对应批次 | 开发状态 | 验收状态 |
| ---------- | -------------------- | -------- | -------- | -------- |
| BEN-03-01  | 正常使用             | A01      | 已实现   | 受阻     |
| BEN-03-02  | 连接中断             | A04      | 已实现   | 受阻     |
| BEN-03-03  | 非法路由或后端不可达 | A04      | 待实现   | 受阻     |

BEN-03-01 已在隔离双副本 HTTPS 门户上从已就绪 Workspace 打开原生 DSH。Chromium 观察到入口兑换 `303`、页面及脚本和样式 `200`、原生 WebSocket `101`。页面和 WebSocket 分别经过不同副本并落到同一绑定，原生界面展示固定流式模型的一轮回复。核准目标的入口、绑定和模型待验。 [取证与复跑步骤](BEN-03-01-NATIVE-DSH-RUNBOOK.md)

BEN-03-02 已在本线隔离 HTTPS 入口、两个 Gateway、共享 PostgreSQL 和原生 DSH Kubernetes 环境中验证。浏览器断网和实际代理进程退出后，健康副本重新授权并建立原生 WebSocket。Workspace、Pod、PVC/PV 标识一致，Sandbox 和 Pod 各一个，关闭操作为零。跨副本一次性兑换和环境会话复用已实测，核准目标部署尚待验收。跨副本主动取消已建立的流继续由 BEN-01-04 跟踪。[实测及复跑步骤](BEN-03-02-RECONNECT-RUNBOOK.md)

### BEN-04 停止、重开与释放计算资源

| 子场景编号 | 验收场景           | 对应批次 | 开发状态 | 验收状态 |
| ---------- | ------------------ | -------- | -------- | -------- |
| BEN-04-01  | 停止后重开         | A02      | 已实现   | 受阻     |
| BEN-04-02  | 停止或释放回执丢失 | A04      | 已实现   | 受阻     |
| BEN-04-03  | 操作竞争或迟到     | A04      | 已实现   | 受阻     |
| BEN-04-04  | 释放计算资源       | A02      | 已实现   | 受阻     |

BEN-04-02 的门户可在回执丢失或刷新后回读原关停操作。关停待确认时拒绝访问与重开，可信写入权回收后才允许使用原卷重开。核准目标仍待完整联合验收。 [证据与复跑](BEN-04-02-CLOSE-RECEIPT-RUNBOOK.md)

BEN-04-03 已在本地 HTTP、PostgreSQL 和文件排他锁上复测关停与重开竞争、旧结果迟到及原文件保留。核准目标上的运行时和存储联合验收仍受阻。 [实测与复跑](BEN-04-03-LIFECYCLE-RACE-RUNBOOK.md)

BEN-04-04 已接入门户释放，复用 #44 隔离双集群的实际计算释放及文件读回证据，并在当前基线复测门户、操作回读及实际 CRI/CSI 关停与原卷重开。核准目标仍待联合验收。 [证据与复跑](BEN-04-04-RELEASE-REOPEN-RUNBOOK.md)

2026-12-09，基于 `239082b` 的 Provider 候选改动在隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上通过[停止测试](../../apps/bento-server/internal/environment/stop_integration_test.go)。暂停后，按原 Pod UID 检查 CRI 容器状态，并核对原 CSI 卷与该 Pod 挂载路径的成功卸载观测，确认原 PVC/PV 保留。缺少观测或观测超时仍待确认，错绑或不同操作不会推进原停止。该次验证覆盖 Provider，后续隔离浏览器文件读回见 [BEN-A02 联合取证](#ben-a02-隔离-kubernetes-与浏览器联合取证)。目标 CSI 和运行时仍待验收。

2026-12-09，基于 `c175400` 的候选改动在同版本隔离 K3s/CSI 中通过[证据接入测试](../../apps/bento-server/internal/environment/stop_integration_test.go)。节点采集器核对原 Pod、Sandbox、节点与 CSI 卷，记录 CRI 状态、卸载时间和证据来源。独立服务账号写入专用命名空间，Provider 以只读身份取证后才确认停止，缺失、过期、错绑或信号不全保持待确认。目标运行时与 CSI 仍需匹配的可信采集器，Server 配置装配和目标双集群验收尚未完成。

### BEN-05 Workspace 文件连续性

| 子场景编号 | 验收场景           | 对应批次                            | 开发状态 | 验收状态 |
| ---------- | ------------------ | ----------------------------------- | -------- | -------- |
| BEN-05-01  | 原路径复用         | A02                                 | 已实现   | 受阻     |
| BEN-05-02  | 卷不可用或挂错     | A04                                 | 待实现   | 受阻     |
| BEN-05-03  | 写入失败           | A04                                 | 已实现   | 受阻     |
| BEN-05-04  | 节点失联时的写入权 | A04                                 | 待实现   | 受阻     |
| BEN-05-05  | 浏览器导入并复用   | A02                                 | 已实现   | 受阻     |
| BEN-05-06  | 超限与重名         | A02（基本限额与重名） / A04（其余） | 部分实现 | 受阻     |
| BEN-05-07  | 导入中断或回执丢失 | A04                                 | 已实现   | 受阻     |
| BEN-05-08  | 路径与归属限制     | A04                                 | 待实现   | 受阻     |
| BEN-05-09  | DSH 数据挂载与重连 | A04                                 | 待实现   | 受阻     |

2026-12-09，基于 `89f47e3` 的 Kubernetes 重开候选改动通过[隔离验收](../../apps/bento-server/internal/environment/stop_integration_test.go)。K3s v1.34.1、Agent Sandbox v1.0.10 与 CSI HostPath v1.17.1 上，先确认旧写入端停止，再用同一预留重开，获得新 Pod UID 和绑定版本，原 PVC/PV 与原路径的测试文件 SHA-256 不变。重试复用新绑定；缺卷、同名替换卷和旧证据不匹配均保持关闭。测试文件由容器内写入，目标 CSI、HTTP 生命周期装配和原生 DSH 浏览器 PDF 路径仍待验证。

2026-12-09，基于 `2c07f8f` 在两套隔离 K3s v1.34.1 集群运行 [Provider 验收](../../scripts/acceptance/ben-a02-provider.mjs)。平台 Pod 以 900 秒有效的 Provider 身份通过受信 TLS 查询沙盒 API，并访问 Pod 私网端口；缺少证据时停止仍待确认。独立沙盒节点以短期观察身份发布匹配的 CRI/CSI 证据后，Provider 完成释放并重开。原 PVC/PV 身份不变，Pod UID 和绑定版本更新，测试文件原路径的 SHA-256 一致。该证据不包含 HTTP 停止与重开装配、原生 DSH PDF 浏览器联动或目标环境验收。

### BEN-06 生产集群故障切换

| 子场景编号 | 验收场景                     | 对应批次  | 开发状态 | 验收状态 |
| ---------- | ---------------------------- | --------- | -------- | -------- |
| BEN-06-01  | 双集群服务路径               | A01       | 已实现   | 受阻     |
| BEN-06-02  | Bento 副本或入口实例故障     | A04 / P01 | 已实现   | 受阻     |
| BEN-06-03  | 状态存储切换                 | A04 / P01 | 已实现   | 受阻     |
| BEN-06-04  | 沙盒节点与存储节点故障       | A04 / P01 | 待实现   | 受阻     |
| BEN-06-05  | 后端管理入口或跨集群网络异常 | A04 / P01 | 已实现   | 受阻     |
| BEN-06-06  | 身份服务实例故障             | A04 / P01 | 待实现   | 受阻     |

BEN-06-01 的平台运行镜像、Deployment、Service、HTTPS 入口和沙盒 RBAC 已可装配。候选版本的管理身份和原生应用流量须与首次分配的绑定共同取证，目标验收仍受阻。 [双集群复验 RUNBOOK](BEN-06-01-DUAL-CLUSTER-RUNBOOK.md)

BEN-06-02 的两类进程故障均已通过隔离 HTTPS 浏览器复验。健康路径处理新请求、完成原登录尝试、保留已授权会话，并用原 ID 完成未决分配。核准部署的真实入口、沙盒和生产负载时延仍待取证。 [双故障复验 RUNBOOK](BEN-06-02-PLATFORM-FAILOVER-RUNBOOK.md)

BEN-06-03 已在本机 PostgreSQL 物理主备上，经 Bento HTTPS 门户验证提交前和 WAL 已持久化但提交回执未返回时的主库失效。中断及不可写期间返回可重试的 `503`，提升备库后已确认操作仍可查，原键重投复用已持久化操作及后端分配。核准部署的状态库仲裁、旧主隔离、读写 Service 和真实 Provider 联验仍受阻。 [切换复验 RUNBOOK](BEN-06-03-STATE-STORE-FAILOVER-RUNBOOK.md)

BEN-06-05 已在隔离双 K3s 经 HTTPS 门户分别停止后端管理监听进程、切断平台到管理端点的路由。原操作保持可查并在恢复后续成，数据库、实际资源 UID 和审计确认未重复创建。已就绪用户的应用私网直连和原 Gateway 事件流继续工作，新 Gateway 请求在无法复核绑定时被拒。核准目标的管理入口、私网与原生运行时联验受阻。 [管理断路复验 RUNBOOK](BEN-06-05-MANAGEMENT-OUTAGE-RUNBOOK.md)

### BEN-07 运营查询与处置

| 子场景编号 | 验收场景             | 对应批次 | 开发状态 | 验收状态 |
| ---------- | -------------------- | -------- | -------- | -------- |
| BEN-07-01  | 查询与授权处置       | A04      | 部分实现 | 部分验收 |
| BEN-07-02  | 权限不足或证据不充分 | A04      | 待实现   | 受阻     |

2026-12-10，BEN-07-01 只读查询在隔离 PostgreSQL 17 和 HTTPS 上通过 [门户与查询验收](../../apps/bento-server/disposition_test.go)。通过测试 OIDC 发行方登录并使用 Bento 会话，验证运营门户入口、Workspace 归属及绑定、退出待确认、写入权释放后的保留、销毁锁定、在线删除与 CSI 回收的独立状态，以及原操作按 ID 回读。无会话和已撤权会话返回 `401`，普通成员的页面与查询请求返回 `403`，授权运营查不存在的 Workspace 返回 `404`。含测试文件路径、领取人核验引用和处置原因的种子记录仅返回公开投影，缺观测时间返回 `null`，实际容量和备份继续待确认。

2026-12-10，运营查询门户接入正常退出。隔离 Chromium 通过实际 HTTPS、签名测试 OIDC 和 PostgreSQL 17 核对 Workspace 与归属成员、输入原因、取消及确认退出。普通成员无门户入口，直接访问页面或退出 API 返回 `403`；运营会话的跨站提交返回 `403`。查询失败可重新查询，提交已持久化但返回 `503` 时以原原因和幂等键重试，取得受理回执后回读同一操作。回读失败可单独重试，数据库审计核对原操作 ID、操作者、成员和原因。[浏览器验收入口](../../apps/bento-server/exit_browser_test.go)

在线删除及 CSI 回执来自只读验收的测试写入。目标环境的角色配置、实际后端资源与回执核对、容量计量和备份仍待验。BEN-07-02 的全场景验收仍待开展。

### BEN-08 E2B 与 OpenShell 后端接入

| 子场景编号 | 验收场景           | 对应批次                       | 开发状态 | 验收状态 |
| ---------- | ------------------ | ------------------------------ | -------- | -------- |
| BEN-08-01  | 独立接入验收       | P04（E2B、OpenShell 分别验收） | 待实现   | 受阻     |
| BEN-08-02  | 不支持的操作       | P04（E2B、OpenShell 分别验收） | 待实现   | 受阻     |
| BEN-08-03  | 后端连接或恢复异常 | P04（E2B、OpenShell 分别验收） | 待实现   | 受阻     |

### BEN-09 成员准入与退出

| 子场景编号 | 验收场景                   | 对应批次                                | 开发状态 | 验收状态 |
| ---------- | -------------------------- | --------------------------------------- | -------- | -------- |
| BEN-09-01  | 准入和首次使用             | A01 / A03（准入作为前置） / P03         | 已实现   | 部分验收 |
| BEN-09-02  | 同邮箱不同身份             | P03                                     | 已实现   | 受阻     |
| BEN-09-03  | 正常退出                   | A03（正常退出） / P03                   | 部分实现 | 部分验收 |
| BEN-09-04  | 退出期间仍有活动或后端失联 | P03                                     | 已实现   | 部分验收 |
| BEN-09-05  | 重投与重新加入             | P03                                     | 已实现   | 部分验收 |
| BEN-09-06  | 人工取回与拒绝             | A03（正常取回与超期拒绝） / P03（全量） | 部分实现 | 部分验收 |

BEN-09-02 已在本机隔离 PostgreSQL 17 上复验。Bento Server 的真实 HTTPS 路由使用两个测试 OIDC 发行方完成运营准入、签名令牌登录、默认 Workspace 打开和访问票据签发。对照会话、成员映射和 Workspace 绑定记录，核实同发行方不同主体独立分配，未准入身份不产生会话或分配，切换发行方后相同主体仍需独立准入。预置成员 ID 冲突导致启动失败。测试使用可记录分配请求的 Provider 替身。目标环境 P03 的真实卷和恢复演练仍待取证。 [HTTPS 回归与执行方法](BEN-09-02-IDENTITY-VERIFICATION.md)

2026-12-10，BEN-09-01 在隔离 PostgreSQL 17.4 上通过实际 Server HTTPS 路由和签名测试 OIDC 验证。未准入账号登录返回 `403`。运营通过 `POST /api/v1/ops/members` 持久化身份、准入原因及操作者，重投复用原成员 ID。普通成员、无会话、跨站和未知发行方请求均被拒绝。新 Server 实例识别已准入成员，登录后门户和默认 Workspace 可用，首次打开才调用 Provider。退出后原会话失效，重投准入返回 `409`，重新登录仍返回 `403`。本轮使用环境 Provider 替身，目标发行方、真实浏览器与 Kubernetes/PVC 绑定仍待验。[HTTPS 回归测试](../../apps/bento-server/admission_test.go)

2026-12-10，BEN-09-05 增加运营显式恢复入口。隔离 PostgreSQL 和签名测试 OIDC 的 HTTPS 回归覆盖原退出操作重投、身份错配和越权拦截、保留期和写入权限制、销毁锁、空 Workspace 首次分配，以及恢复后的旧会话和票据失效。本线隔离 K3s 联验读回原 PVC/PV 的文件，并确认在线销毁后的空卷及原处置审计。P03 核准部署完整链路待验。[验收记录与复跑条件](BEN-09-05-REJOIN-RUNBOOK.md)

2026-12-10，BEN-09-03 在上述隔离栈中通过浏览器退出。真实 Gateway 上的活动流断开，测试上游收到请求取消；原 Workspace 入口和原门户会话返回 `401`，该成员重新通过测试 OIDC 登录返回 `403`。页面显示已撤权与断连请求时间、待确认的写入权回收，随后显示退出完成、原 Workspace 保留、保留截止时间和组织工单渠道。替身 Provider 提供绑定和写入权释放结论，实际 close worker 使用原绑定推进持久状态。真实旧写入端和原卷文件由后续 [BEN-A03 联验](#ben-a03-运营退出与原卷保留)覆盖。[浏览器验收场景](../../scripts/acceptance/operations-exit.mjs)

2026-12-10，BEN-09-04 在隔离 PostgreSQL 17、签名测试 OIDC 和 Chromium 上通过正常入口回归。运营退出关闭实际 Gateway 活动流，旧会话和入口返回 `401`。停止结果未知时显示「退出清理待确认」，取回和销毁均返回 `409`。首次打开的响应在途时受理退出，迟到的未就绪实例归入原退出操作，后续打开和轮询未触发新分配。恢复后仅在原绑定确认释放时进入保留。浏览器场景使用 Provider 替身注入失联及恢复，Kubernetes 适配器另核对了未就绪 Pod 的原绑定识别。目标 Kubernetes、运行时及 CSI 的 P03 全量故障实测待完成。 [执行步骤与证据](BEN-09-04-EXIT-VERIFICATION.md)

2026-12-09，基于 `cd510d2` 的 [Provider 取回测试](../../apps/bento-server/internal/environment/stop_integration_test.go)在隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 通过。确认原写入端释放后，取回 Job 只读挂载原 PVC/PV，授权文件按字节读回。未确认释放、超期、错卷和越界路径未创建 Job；符号链接未返回内容。成功及符号链接拒绝的 Job 均确认清理，准入策略拒绝可写 Job 和对非取回 Pod 的 exec。验证使用测试文件，仍缺运营授权与退出状态、对外交付及目标环境证据。

### BEN-10 Workspace 销毁

| 子场景编号 | 验收场景           | 对应批次                      | 开发状态 | 验收状态 |
| ---------- | ------------------ | ----------------------------- | -------- | -------- |
| BEN-10-01  | 正常销毁           | A03（正常销毁） / P03         | 部分实现 | 受阻     |
| BEN-10-02  | 越权或目标变更     | A03（角色拒绝） / P03（全量） | 部分实现 | 受阻     |
| BEN-10-03  | 活动写入或停止未知 | P03                           | 部分实现 | 受阻     |
| BEN-10-04  | 删除超时或局部完成 | P03                           | 部分实现 | 受阻     |
| BEN-10-05  | 备份仍在保留期     | P03                           | 待实现   | 受阻     |

2026-12-09，基于 `89d0d25` 的 [Provider 销毁测试](../../apps/bento-server/internal/environment/destruction_integration_test.go)在独立 K3s v1.34.1 命名空间使用 CSI HostPath v1.17.1 验证。删除前核对原卷上的 Workspace 文件和 DSH 历史、附件与配置测试文件，删除后确认原 PVC/PV 和 CSI 后端目录消失，另一账号仍能读回对照文件。未确认写入权回收、取回未清理、有 Pod 引用、绑定或路径不符、同名换卷及 Retain 策略均被拒绝。PVC 已提交删除但仍存在时，重试保持待确认。真实 DSH 数据、目标双集群、容量计量和备份仍待验。

2026-12-09，基于 `8338168` 的 [删除对账测试](../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 与 CSI HostPath v1.17.1 通过。TLS 代理分别在请求转发前和收到真实 Kubernetes DELETE 成功响应后断开，重试保持原操作和 UID，删除中及对象消失后未再发起 DELETE。原 PVC/PV 消失但后端观测超时时保持待确认。原数据目录缺失和 CSI DeleteVolume 成功分别确认在线删除和存储资源回收。同名新卷与第二账号文件保留。模拟计量证据验证重复对账的容量去重键一致，实际入账、容量计量、备份和目标环境待验。

2026-12-09，基于 `ef319c6` 的 [原卷回收回执测试](../../apps/bento-server/internal/environment/destruction_integration_test.go)在隔离 K3s v1.34.1 和 CSI HostPath v1.17.1 通过。按原销毁操作的证据起点、PV UID 和 CSI VolumeHandle 核对实际删除事件与成功的 DeleteVolume 响应。缺失、迟到或错卷的回执保持待确认，同一真实回执重投得到相同去重键。在线目录移除与 CSI 资源回收已分别确认。HostPath 的 GetCapacity 提供配置上限或按存储类型汇总的模拟容量，无法测定原卷释放的实际容量，平台容量继续待确认。目标驱动、账务入账和备份待验。[HostPath v1.17.1 实现](https://github.com/kubernetes-csi/csi-driver-host-path/blob/v1.17.1/pkg/hostpath/controllerserver.go#L356-L385)

### BEN-11 生产运行与恢复

| 子场景编号 | 验收场景       | 对应批次 | 开发状态 | 验收状态 |
| ---------- | -------------- | -------- | -------- | -------- |
| BEN-11-01  | 单用户资源耗尽 | P02      | 待实现   | 受阻     |
| BEN-11-02  | 备份与还原     | P03      | 待实现   | 受阻     |
| BEN-11-03  | 滚动升级与中断 | P02      | 待实现   | 受阻     |
| BEN-11-04  | 长期待确认     | P01      | 待实现   | 受阻     |

### BEN-12 生产文件管理与传输

| 子场景编号 | 验收场景         | 对应批次 | 开发状态 | 验收状态 |
| ---------- | ---------------- | -------- | -------- | -------- |
| BEN-12-01  | 文件找回与下载   | P05      | 待实现   | 受阻     |
| BEN-12-02  | 改名、删除与竞争 | P05      | 待实现   | 受阻     |
| BEN-12-03  | 多用户与大型文件 | P05      | 待实现   | 受阻     |

### BEN-13 生产运营与审计

| 子场景编号 | 验收场景             | 对应批次 | 开发状态 | 验收状态 |
| ---------- | -------------------- | -------- | -------- | -------- |
| BEN-13-01  | 权限分工及变更       | P05      | 待实现   | 受阻     |
| BEN-13-02  | 异常发现及响应       | P05      | 待实现   | 受阻     |
| BEN-13-03  | 后端上线与退出服务   | P05      | 待实现   | 受阻     |
| BEN-13-04  | 授权处置和审计完整性 | P05      | 待实现   | 受阻     |

## 按批次查看 · MVP Kubernetes 双集群

A01–A03 各含两组必测断言。下表覆盖首批 Kubernetes 的真实 OIDC、浏览器、原生 DSH Web 和持久卷。跨副本撤权时限、节点故障、并发恢复和备份演练另见生产验收。

| 验收组                      | 本行状态覆盖的必测范围                                                                                             | 开发状态 | 验收状态与所缺证据                                                                                                                                                                                       |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------ | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| BEN-A01 登录和分配          | 受邀账号准入、未获准账号拒绝、双账号分别绑定 Workspace/PVC/实例、登出旧会话失效且重登找回原 Workspace。            | 部分实现 | **受阻**。隔离双集群已验证准入、双账号分配及重登原绑定复用。目标双集群的身份、PVC 和实例仍待取证。                                                                                                       |
| BEN-A01 原生 DSH Web 和隔离 | 从门户进入原生页面并完成一轮对话。跨账号入口、状态查询和应用长连接被拒，合法访问仍可用。                           | 部分实现 | **受阻**。隔离 HTTPS Ingress 已通过双账号原生 DSH 对话、跨账号拒绝与登出断连。目标入口、模型和长连接仍待验收。                                                                                           |
| BEN-A02 导入和继续使用      | 真实 PDF 导入。分别经停止和释放后重开，证明旧写入权回收、原 PVC 与 DSH 数据重挂、原路径文件一致。                  | 部分实现 | **受阻**。隔离双集群经 HTTPS Ingress 和 OIDC 验证两条重开路径、原卷与摘要一致、旧写入权回收和邻居持续访问。核准目标的网络、权限和 CSI 观察器仍待验。                                                     |
| BEN-A02 小规模导入边界      | 核准配置下验证文件大小边界及超出 1 字节、空间不足、第二个在途导入和重名保护。                                      | 部分实现 | **受阻**。已在固定版沙盒验证 256 KiB、1 MiB、一次在途及重名保护，待目标 CSI 与完整部署复验。                                                                                                             |
| BEN-A03 退出和取回          | 撤权、关闭活动连接、回收写入权并进入保留状态；核对授权范围内交付和到期拒绝。                                       | 部分实现 | **受阻**。隔离浏览器和 K3s 已联合验证正常退出至原卷保留。授权受理、超期拒绝及运营领取另有隔离证据。目标环境、运营对外交付和相关联合验收仍待完成。                                                        |
| BEN-A03 销毁及隔离          | 成员申请、拒绝成员直接销毁、授权人员受理并锁定；确认 Workspace 和 DSH 数据实际删除、容量收回，其他成员数据仍可读。 | 部分实现 | **受阻**。隔离 HTTPS 已验证申请到锁定、重开及取回拒绝。隔离 K3s 的持久工作器已按原操作删除原卷，HTTPS 分别确认在线删除和 CSI 回收，另一账号文件可读。真实 DSH 数据、取回后联合销毁、实际容量及备份待验。 |

### BEN-A01 隔离双集群与浏览器取证

2026-12-10，Bento Server 基线 `2822c14` 与浏览器验收脚本 `ddd40d7` 在两套隔离 K3s `v1.34.1+k3s1` 上复验。平台以 Traefik 3.3.6 提供 HTTPS 门户和环境通配子域，使用 Keycloak 26.8.2 与 PostgreSQL 17。沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和原生 DSH `0.2.2-rc.5`。DSH 默认目录初始化在 PVC 的 `/workspace/deepseek-harness/default-workspace` 下。模型服务使用固定的 Messages 流式应答。

在同一部署上先由两位种子账号首次打开并分配各自的 RWOP PVC 与 Pod，再从正常门户完整复测八项。未准入账号的 OIDC 回调返回 403，数据库只读回两个准入成员对应的 Workspace，未发现未准入会话。两个账号各通过原生界面完成一轮对话，WebSocket 均返回 101。跨账号入口、操作查询和票据重放返回 404，WebSocket 握手被拒绝。Alice 登出返回 303，旧会话与旧应用凭据返回 401，未兑换票据返回 404，Chromium 在 64 毫秒内观测到断连。Bob 的应用仍返回 200 且连接保持。重新登录后再次读取两组 Workspace、PVC UID、PV UID 和 Pod UID，与登出前及平台数据库记录一致。 [验证记录](https://github.com/thundax-lyp/bento/pull/40)

2026-12-09，在 Server 接线基线 `6569bd5` 上，使用实际 Bento Server 处理器、独立 PostgreSQL 17、签名 OIDC 测试发行方、两个原生 DSH `0.2.2-rc.5` 进程和 Chromium 复跑浏览器脚本。Kubernetes Provider 和模型调用使用本地替身。签发和兑换入口、原生 WebSocket、会话撤销与断连均走实际 Server 路径。

六项检查通过。未准入账号不能登录或触发分配，两个账号各自进入 Workspace 并建立 WebSocket。原生 DSH 渲染了一轮模型回复。跨账号入口、操作查询、票据重放和 WebSocket 均被拒。登出关闭本账号活动连接，另一账号仍可访问。重登复用原 Workspace 和环境。数据库复核只有两条 Workspace、两条已准入会话，未准入会话为零。

复测命令为 `node scripts/acceptance/ben-a01.mjs <config.json> <new-evidence.json>`。在沙盒集群以 `kubectl apply -k deploy/kubernetes/acceptance` 部署只读观察身份，并为其生成短时 kubeconfig。设置浏览器配置的 `bindingCommand`，复用 Kubernetes 观察器的 `binding` 命令。脚本核对两账号分别绑定不同的 Workspace、PVC、PV 和实例，并在重登后再次读回同一绑定。隔离部署设置 `isolated: true`。目标双集群仍需提供核准的门户和通配子域 TLS、OIDC 测试账号、平台到沙盒私网连通和只读观察权限。 [验收脚本](../../scripts/acceptance/ben-a01.mjs) · [配置示例](../../scripts/acceptance/ben-a01.example.json) · [观察身份](../../deploy/kubernetes/acceptance/binding-reader.yaml)

### BEN-A02 原生 PDF 上传取证

2026-12-09，Chromium 在固定 DSH `0.2.2-rc.5`、全新 DSH Home 和空挂载上选择 `/workspace`，用原生附件控件上传 594 字节的 `bento-a02.pdf`。浏览器出现同名附件。源文件和 `$DSH_HOME/attachments/v1/files/db/<sha256>/bento-a02.pdf` 的 SHA-256 均为 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`，`/workspace` 仍为空。原生附件路径的 Workspace 导入受阻。原有 Provider 重挂证据仍适用于各自用例。 [浏览器探测与读回脚本](../../scripts/acceptance/ben-a02-pdf.mjs) · [固定版原生文件上传实现](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/file-upload/src/index.ts)

读回脚本已用本地替身验证同一 Workspace 与 PVC、新实例、原相对路径及 SHA-256 的判定。实际通过还需先取得 Workspace 保存回执，并分别执行停止和释放后重开，独立核对旧写入端与新 DSH 会话。

固定版兼容性实测中，`dsh-workspace-upload` 0.1.0（`941b300`）写入 `/workspace/bento-a02.pdf`，重复上传返回跳过。 `dsh-doc-attach` 0.1.2（`6129aa7`）写入 `/workspace/.dsh-drops/bento-a02.pdf`，重复上传使用带编号的新文件名。两者均需补足实际文件系统目录边界和并发重名保护。扩展沿用 DSH 的认证 Fetch 路由和界面插槽。 [工作区上传插件](https://github.com/LI-Huaa/dsh-workspace-upload/tree/941b30062ca529571d1106ae9b8808afe0a6fd8b) · [文档附件插件](https://github.com/kkc97328-ship-it/dsh-doc-attach/tree/6129aa788558946fe9f497d23780bad3be09f86d)

2026-12-09，含扩展的隔离沙盒在 Chromium 用「导入 PDF」将同一 594 字节文件保存至 `/workspace/bento-a02.pdf`。HTTP 201，界面显示完整保存路径，落盘 SHA-256 与上述源文件一致。不同内容的同名 PDF 返回 409，原件摘要不变。未认证请求返回 401。本地回归验证只写根目录、拒绝符号链接及并发同名覆盖，单文件上限 256 KiB。停止和释放后原路径读回仍待目标环境验证。 [浏览器验收脚本](../../scripts/acceptance/ben-a02-pdf.mjs) · [沙盒上传扩展](../../deploy/images/dsh/pdf-import/host.mjs)

### BEN-A02 从门户重开并在新 DSH 会话读回

2026-12-09，使用 Chromium、固定 DSH `0.2.2-rc.5`、实际 Bento Server HTTP 和 WebSocket 路径、PostgreSQL 17、签名测试 OIDC 和本地容器 Provider 替身。主干 `89d0d25` 分别验证 stop 和 release 受理、未兑换票据返回 404、旧会话返回 401、活动 WebSocket 关闭，关停操作进入 `succeeded`。该基线的重开 POST 返回 409。

在已包含 HTTP 重开的主干 `8338168` 上，11 项 Chromium 检查通过，同一次验收跑通 stop→open 和 release→open。上传控件显示 `/workspace/bento-a02-<uuid>.pdf`，594 字节，初次及两次新 DSH 会话的二进制读回 SHA-256 均为 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`。两次均通过新入口建立 WebSocket，旧会话和票据仍被拒绝。独立观察确认同一 Workspace、同一本地挂载和三个不同容器。Kubernetes PVC/PV、CSI 写入权回收、DSH 持久数据挂载与目标双集群网络仍待完整联调。

复测用 `node scripts/acceptance/ben-a01.mjs --lifecycle <config.json> <new-evidence.json>`。目标环境需提供专用已准入账号和只读绑定观察命令，从活跃实例及实际挂载对象取得 Workspace ID、PVC UID、PV UID 和实例 ID。 [验收脚本](../../scripts/acceptance/ben-a02-lifecycle.mjs) · [配置示例](../../scripts/acceptance/ben-a01.example.json)

### BEN-A02 隔离 Kubernetes 与浏览器联合取证

2026-12-09，基于 `ef319c6`，在两套独立 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1、PostgreSQL 17、签名测试 OIDC 和 Chromium 上完成一次 13 项联合验收。实际 Bento Server 使用 Kubernetes Provider，原生 DSH `0.2.2-rc.5` 在沙盒 Pod 中运行。Server 经平台节点的受限 TCP 转发访问沙盒 Pod，浏览器使用本地 HTTPS；平台集群内的 Server 部署、目标入口网络和目标 CSI 未纳入。隔离沙盒节点以 overlayfs 运行 DSH 镜像，避免 native 快照的临时空间开销。

Chromium 上传 594 字节的 PDF，界面显示保存路径。stop→open 与 release→open 后，新 DSH 会话在原路径各读回 SHA-256 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`。Workspace ID 保持一致，PVC UID 为 `a7771fa6-6b02-4d5d-933c-f95b99ceb5a0`，PV UID 为 `44b2a5f4-f583-4720-b619-5bf96095baae`，三次 Pod UID 各异。两次关闭均断开活动 WebSocket、拒绝未兑换票据和旧会话。节点观察器按旧 Pod UID 和 CSI 卷句柄发布两份独立回执，浏览器验收通过只读身份复核后才触发重开；错误 Pod UID 的回执查询被拒绝。

联合验收沿用浏览器命令的 `--lifecycle`。将两个观察命令配置为 `["node", "<observer.mjs>", "<kubernetes.json>", "binding"]` 和 `["node", "<observer.mjs>", "<kubernetes.json>", "fence"]`，分别填入 `lifecycle.bindingCommand`、`lifecycle.fenceCommand`。观察身份需要读取 PVC/PV、列出专用沙盒命名空间的 Pod、列出可信回执命名空间的 ConfigMap。节点侧观察器独立发布回执。后续脚本复测会在每次绑定结果中额外记录经 Pod 定义核对的 `dshStorage.mountPath` 和 `dshStorage.homePath`。 [Kubernetes 观察脚本](../../scripts/acceptance/ben-a02-kubernetes.mjs) · [配置示例](../../scripts/acceptance/ben-a02-kubernetes.example.json)

### BEN-A02 双集群 HTTPS 正常路径复测

2026-12-10，Server 基线 `b84d3dc` 在两套隔离 K3s `v1.34.1+k3s1` 上通过 18 项检查。平台使用 Traefik 3.3.6、Keycloak 26.8.2 与 PostgreSQL 17，沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 与 DSH `0.2.2-rc.5`。Chromium 经实际 HTTPS 入口登录并导入 327 字节 PDF。上传回执与三次 DSH 原路径读回的 SHA-256 均为 `601c3f264e8f0aadddc14157a704bbeaaa5fd4db55467ea9cd0a07e14eb622c6`。

两次关停均关闭旧应用 WebSocket，拒绝旧票据和旧会话。重开前分别复核原 Pod 的 CRI 停止与 CSI 卸载回执。三次 Pod UID 不同，PVC/PV UID 保持 `24869a09-d78a-44fe-a193-3c4c0a73754c` 和 `1b7ed39c-5a22-4c62-8a88-ab54472b33eb`。两次关闭后和重开后，Bob 的原绑定保持，浏览器访问为 200，原 WebSocket 保持连接。PostgreSQL 读回与浏览器和沙盒取证一致。观察身份可读取绑定与回执，尝试修改回执、读取 Secret 和执行 Pod 命令均被拒绝。此处结果覆盖上述隔离配置，核准目标的 HTTPS、OIDC、网络和 CSI 仍待验。 [PR #44](https://github.com/thundax-lyp/bento/pull/44)

从 #40 的部署方式启动平台集群的 Bento Server、HTTPS Ingress、OIDC 和 PostgreSQL。门户与环境通配域共用 HTTPS 站点。Server 容器的运行身份需要能够通过指定 `kubectl` 和 Provider kubeconfig 访问沙盒 API。隔离部署使用 K3s 自带的 `kubectl` 时，为非 root 进程提供可写的初始化目录。沙盒集群使用带 PDF 导入扩展的 DSH 镜像、Agent Sandbox、RWOP CSI 和该运行时与 CSI 对应的可信观察器。Server 的 `BENTO_FENCE_EVIDENCE_NAMESPACE` 指向回执命名空间。隔离 HostPath 的[节点观察器](../../apps/bento-server/cmd/hostpath-fence/main.go)从标准输入接收原关停操作绑定，在原节点检查 CRI 和 CSI 后发布回执。模型替身可提供固定 Messages 流式响应。PDF 导入与 DSH 文件 RPC 不调用模型。

1. 在沙盒集群以显式 kubeconfig 和 context 部署 `kubectl apply -k deploy/kubernetes/acceptance` 和 `kubectl apply -f deploy/kubernetes/acceptance/fence-reader.yaml`。示例使用 `bento-sandbox` 和 `bento-fence`。为 `ben-a01-observer` 签发短期只读 kubeconfig，用它配置 [Kubernetes 观察命令](../../scripts/acceptance/ben-a02-kubernetes.example.json)。浏览器观察身份只读取绑定和回执，回执写入使用节点观察器的独立身份。
2. 将 [浏览器配置](../../scripts/acceptance/ben-a02-normal-path.example.json) 复制到仓库外，填写证书受信的 HTTPS 入口、两位专用已准入成员和不超过 64 KiB 的测试 PDF。账号密码从环境变量读取。`isolated: true` 标记隔离环境。核准目标使用 `isolated: false`。
3. 在仓库根运行 `node scripts/acceptance/ben-a01.mjs --normal-path <browser.json> <new-evidence.json>`。同一 PDF 经浏览器控件导入后，依次执行 stop→open 和 release→open。每次关闭核对旧连接、旧票据、原 Pod 的 CRI 与 CSI 回执。每次重开核对原 PVC/PV、新 Pod、持久 DSH Home 及新 DSH 会话读回的原路径和 SHA-256。邻居在每次关闭后与重开后保有同一绑定、浏览器访问和原 WebSocket。

复测会在测试 Workspace 留下 PDF 和 DSH 会话。证据文件使用新路径保存，凭据和证书私钥留在部署侧。隔离运行结束后，按部署记录清理本次创建的测试资源。

### BEN-05-05 浏览器保存与查找复测

2026-12-10，使用从干净 PR HEAD `8fe26d4` 构建的 Server、DSH 镜像和节点观察器，在本线隔离双集群上完成 29 项 Chromium 检查。Alice 和 Bob 各从 HTTPS 门户登录原生 DSH Web，导入不同的 327 字节 PDF，界面可见保存回执和路径。Alice 停止和释放后各重开一次，Bob 停止后重开一次。三次都在新入口按文件名和完整保存路径定位文件，再用新 DSH 会话读回，SHA-256 与各自上传回执一致。两位成员各自的 Workspace 和 PVC/PV UID 保持，重开获新 Pod UID。三次关停均在重开前取得原 Pod 的 CRI 停止和 CSI 卸载回执，PostgreSQL 回读与浏览器证据吻合。核准目标的入口、OIDC、网络和 CSI 仍待全量验收。 [隔离复测证据及镜像摘要](evidence/BEN-05-05-2026-12-10.json) · [实现 PR #50](https://github.com/thundax-lyp/bento/pull/50)

在上节的双集群配置中部署含查找入口的 DSH 镜像。使用两个专用成员和两份内容不同、大小不超过 64 KiB 的 PDF。在浏览器配置中将第二份文件填入 `lifecycle.neighborPdf`，并确保节点侧观察器能为两个测试成员的关停发布回执。隔离 HostPath 节点观察器须部署 [原卷和节点观察权限](../../deploy/kubernetes/fence/hostpath-isolated.yaml)。

运行 `node scripts/acceptance/ben-a01.mjs --browser-reuse <browser.json> <new-evidence.json>`。Alice 和 Bob 都从门户打开原生 DSH Web，用文件控件导入并核对保存路径、字节数与 SHA-256。Alice 沿用原有 stop 和 release 复测，Bob 执行 stop。每次重开后，先通过界面分别按文件名和保存路径查找，核对界面返回的路径与字节数，再由新建 DSH 会话从该路径读回并比对 SHA-256。脚本沿用原 PVC/PV、旧入口失效及可信关停回执检查。运行会留下测试文件和会话，按隔离部署记录清理两位成员的测试资源。 [浏览器入口](../../scripts/acceptance/ben-a01.mjs)

### BEN-05-06 小规模导入边界取证

2026-12-09，在隔离 DSH `0.2.2-rc.5` 沙盒中，Chromium 在上传前显示单文件 256 KiB、Workspace 1 MiB 和一次在途，认证接口复跑了五项边界。有效 PDF 恰好 262144 字节时保存成功，多 1 字节返回 413；暂停首个请求的请求体时第二个返回 409；同名不同内容返回 409，原件 SHA-256 不变；Workspace 剩余 1 字节时返回 507。最终共 5 个文件、1048575 字节，无新增暂存或在途。 [认证接口取证脚本](../../scripts/acceptance/ben-a02-limits.mjs) · [本地回归测试](../../deploy/images/dsh/pdf-import/host.test.mjs)

限额按 Workspace 用户文件逻辑字节计量，排除 DSH Home 和导入暂存。同一沙盒的上传从接收到发布只允许一个请求在途。目标 CSI、完整部署和生产配额仍待取证。

### BEN-05-03 卷写入失败

2026-12-10，通过实际 Bento HTTPS 门户、签名 OIDC 测试发行方、隔离 PostgreSQL 和 Gateway 进入原生 DSH。Linux 隔离卷的空间耗尽、只读挂载、暂存同步 7 字节后终止写入者均已验证。恢复后从门户重新进入，核对同路径原版本仍可匹配、失败版本不可见、暂存已清空、同卷其他 PDF 和另一成员的同名 PDF 校验值一致。恢复写入后三次重试均返回 201。 [执行与结果](BEN-05-03-WRITE-FAILURE-RUNBOOK.md)

A04 受阻于核准目标部署的现场取证。当前证据覆盖 Docker/Linux 卷和真实应用入口，目标 OIDC、Ingress、Provider 与 CSI 联合实测仍待完成。

### BEN-05-07 导入恢复与版本核对

DSH Web 导入前计算本地 PDF 的 SHA-256，沙盒收到完整且匹配的内容后才暂存，并在同步暂存文件后使用硬链接发布。同名且校验值一致时重试返回原版本，同名不同内容时保留原件。新写入进程在首次查询或导入前清理上次进程的导入暂存。此恢复依赖 Workspace 在原写入者停止后才交给新写入者。

`node --test deploy/images/dsh/pdf-import/host.test.mjs` 在独立临时目录复现了传输以有效 PDF 前缀提前结束、流式传输报错、暂存写入 7 字节后子进程被 SIGKILL、以及保存成功后丢弃回执。重开后核对 404 或匹配的版本、原文件内容、inode 和暂存清理。 [故障回归测试](../../deploy/images/dsh/pdf-import/host.test.mjs)

2026-12-10，Chromium 通过本线 HTTPS 故障注入代理进入原生 DSH 0.2.2-rc.5。代理只向上游发送 PDF 前 7 字节后断开；第二次由 DSH 写入并同步 7 字节暂存后强制终止进程。两次重进都提示找不到所选版本，独立只读容器核对目标路径缺失、暂存清空，重传返回 201。第三次代理丢弃上游 201 回执，重进通过界面匹配原版本的 SHA-256，同名异内容的查找和导入分别返回 409。相同文件重传返回 200，原文件 SHA-256 和 inode 保持一致。测试使用本线独立 Docker 挂载卷。 [浏览器与卷证据](evidence/BEN-05-07-2026-12-10.json)

#53 隔离环境已回收。另用实际 Bento HTTPS 门户、隔离 PostgreSQL、签名 OIDC 测试发行方和 Provider 测试绑定接入同一 DSH 镜像。Chromium 通过原门户按钮领取入口票据，Gateway 兑换返回 303，原生 DSH WebSocket 升级返回 101。普通导入返回 201，另一次导入的 201 被浏览器拦下。两次都用新的浏览器上下文重新登录门户并进入，界面核对返回 200 和原始 SHA-256，卷上两份文件的校验值一致，未发现导入暂存。该组证据覆盖门户、认证回调、Gateway 和原生 DSH 的行为。

核准目标的 A04 验收从 HTTPS 门户登录原生 DSH Web，在本线独立卷上分别中断上传连接、在暂存写入期间终止写入者、拦下成功响应。每次重开后通过「核对 PDF 版本」选择原始 PDF，记录界面状态、文件路径、卷上 SHA-256 和暂存目录列表，再重试同一个文件。第三组另用同名不同内容的 PDF 核对 409 和原文件校验值。最终核对未完成文件不可见、成功重试保留同一原件、临时数据清空。核准目标的三组浏览器与卷联合验收仍待完成。

### BEN-A02 门户停止后重开与原路径复用

门户提供「停止 Workspace」，确认前提示正在运行的 DSH 任务可能中断。门户查询操作及 Workspace 摘要，关停确认后允许重开。停止和释放分别显示，计算关停期间原卷保留。本轮复测了当前代码的门户状态、原卷绑定和新实例发布，并结合历史隔离双集群的实际写入端与原路径读回证据。两个子场景的核准环境验收均受阻。[证据沿用和复跑步骤](BEN-04-01-STOP-REOPEN-RUNBOOK.md)

### BEN-A02 停止与释放受理证据

2026-12-09，BEN-04-01、BEN-04-04 已验证受理子路径。隔离 PostgreSQL 17 上以 `BENTO_WORKSPACE_TEST_DATABASE_URL` 运行 `go -C apps/bento-server test -race -count=3 ./...`，覆盖存量记录升级、同键重投、跨成员拒绝、迟到就绪和原卷绑定保留。[受理测试](../../apps/bento-server/internal/workspace/closing_test.go)

实际 Bento 进程连接隔离 Keycloak 和 PostgreSQL，以 Kubernetes 命令和 DSH HTTP 替身验证 `closing` 后旧会话及未兑换票据失效，同进程的活动流被关闭。操作保持 `accepted`，仍需目标环境提供实际计算回收、旧写入权回收及重开读回证据。

### BEN-A02 停止与释放确认

2026-12-09，在隔离 Bento Server、Keycloak 26.8.2、PostgreSQL 17、K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，从 HTTP 分别受理 stop 和 release。没有回执时，两笔操作均停在 `pending_confirmation`。节点观察器使用独立写入身份，按原 Pod UID 核对 CRI 状态，并按原 CSI 卷 ID 与 Pod 路径核对成功卸载后发布 ConfigMap。Server 通过 `BENTO_FENCE_EVIDENCE_NAMESPACE` 使用只读身份读取，数据库才同时显示 `succeeded` 和 `released`。重投复用原操作，原 PVC/PV 保留，环境入口未重新开放。

隔离 PostgreSQL 上的竞态测试覆盖旧记录迁移、未知结果、超时后迟到的成功、错绑和并发重试。目标环境仍需配置并验证适用的运行时和 CSI 观察器、HTTP 重开与浏览器 PDF 读回。 [操作推进测试](../../apps/bento-server/internal/workspace/close_worker_test.go) · [观察器配置](../../.env.example)

### BEN-A02 HTTP 重开与原卷复用

2026-12-09，在实际 Bento Server、Keycloak 26.8.2、PostgreSQL 17、隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，两个成员分别通过 HTTP 停止和释放，凭可信 ConfigMap 回执确认释放后重投默认 Workspace 打开。两条路径均复用原操作 ID、Workspace ID、PVC/PV UID 与测试文件内容，并观测到新的 Pod UID 和绑定版本。迟到的首次打开重投返回原操作，未触发重开。原票据在签发后约 34 秒和 22 秒被拒绝，仍处于一分钟有效期内。

隔离 PostgreSQL 上的竞态测试覆盖并发重投、迟到的首次打开重投、跨操作幂等键冲突、未知或超时响应、错卷和绑定变化后的迟到结果。隔离联调的测试文件经 Pod 命令写入与读回。目标网络上的原生 DSH 浏览器 PDF 导入及停止、释放后原路径读回仍待验收。 [重开测试](../../apps/bento-server/internal/workspace/reopen_test.go) · [入口绑定测试](../../apps/bento-server/internal/gateway/gateway_test.go)

### BEN-A03 运营退出与原卷保留

2026-12-10，基于包含 #43 的主干 `7b45cf1`，BEN-09-03 在隔离 K3s `v1.34.1+k3s1`、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17 和 Chromium 158 上通过全部 8 项联合断言。Bento Server 使用生产门户、Gateway、Kubernetes Provider 与关闭工作器，经节点私网直连 Pod IP。浏览器使用同站点 HTTPS，身份由签名测试 OIDC 发出。

两名成员从门户进入原生 DSH `0.2.2-rc.5`，分别上传并读回 414 字节的 PDF，WebSocket 均返回 `101`。运营页面提交并回读同一操作，先显示待确认。被退出成员的旧会话、未兑换票据、环境入口和重新登录依次返回 `401`、`404`、`401`、`403`，原生 WebSocket 在提交后 68 ms 关闭。

独立节点观察器按原 Pod UID 与 CSI 卷句柄确认 CRI 停止和卸载，服务端凭可信回执推进原退出操作，浏览器刷新后显示 `retained`、保留截止与组织工单。簇内临时 Pod 在原 PVC/PV 上验证只读挂载，读回 SHA-256 与上传一致。另一名成员的原 Workspace、Pod、PVC/PV 及文件摘要均保持一致。目标双集群、跨副本断连、授权取回交付与销毁联合验收仍待完成。 [复跑入口和配置](BEN-A03-EXIT-RUNBOOK.md) · [浏览器与 Kubernetes 证据](evidence/BEN-A03-2026-12-10.json)

`caea503` 的隔离 PostgreSQL 回归覆盖首次分配尚未绑定时退出、恢复旧退出记录、拒绝迟到的分配重试，以及晚到绑定确认后先持久化再停止。错卷、尚未就绪或缺少释放凭证时仍待确认，取回渠道保持关闭。这条竞态未在实际 K3s 重放。

2026-12-09，在实际 Bento Server、Keycloak 26.8.2、PostgreSQL 17、隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，普通成员和跨来源退出请求被拒且无状态变化。运营人员受理后，被退出成员的两个会话、旧入口票据和重新登录均被拒，另一账号仍可使用 Workspace。相同请求复用同一退出操作，缺少停止回执时保持待确认。`7e5dea0` 的回归还覆盖准入名单变化后重投原退出操作。重新加入的生产场景待 P03 取证。

节点观察器确认原写入端停止及原卷卸载后，运营查询显示保留，原 PVC/PV 和测试文件仍在。45 秒测试保留期到期后隐藏取回渠道，身份继续保持撤销。PostgreSQL 竞态测试和 Gateway WebSocket 测试还覆盖在途重开保持关闭、同进程连接取消及隔离。目标环境的跨副本断连、授权取回交付与销毁仍待验收。 [退出测试](../../apps/bento-server/internal/workspace/exit_test.go) · [Gateway 测试](../../apps/bento-server/internal/gateway/gateway_test.go)

### BEN-A03 授权取回 HTTP 受理与执行状态

2026-12-10，在隔离 PostgreSQL 17.4 上，经 HTTPS 路由与 Bento 会话 Cookie 受理运营工单，返回持久操作 ID 和 `202`，可按 `Location` 回读。相同请求复用原回执，同键更改路径返回 `409`。普通成员、跨来源、过期、未确认释放、错绑及已有销毁操作均被拒。数据库回读验证工单、领取人核验引用、路径、原因、操作者、时间及原退出、释放操作和卷引用，HTTP 回执只含状态字段。

在本机隔离 PostgreSQL 17 和 HTTPS 回归中，用预置会话、退出记录及 Provider 替身验证执行器从持久受理记录恢复，按原卷及路径请求提取，校验私有暂存字节和 SHA-256，回读清理状态和审计。模拟未确认清理时，重启式重投只重试清理。通过实际销毁受理 HTTP 路由锁定后，在途受理被收口，逻辑暂存被清空，取回 Job 未启动。回归还覆盖提取期间操作者撤权后拒绝发布、停用 Runner 时仍清空逻辑暂存。合入 #39 后，同库回归以销毁工作器的实际查询验证暂存存在或 Job 清理待确认时继续等待，两项收口后允许进入删除对账。

在本线隔离 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和 PostgreSQL 17.11 上，[停止验收](../../apps/bento-server/internal/environment/stop_integration_test.go)调用 [HTTPS 与真实 PVC 联合测试](../../apps/bento-server/internal/workspace/retrieval_kubernetes_test.go)。先确认旧写入端结束与 CSI 卸载，再以预置运营会话提交测试工单。实际受限 ServiceAccount 的临时 Job 从原 PVC 读出单个授权文件，暂存 SHA-256 为 `f136a9c548b9a4eb792d417f1f51724ee1651693a18055e9da457c7107e03196`。运营查询显示 `extracted` 和 `cleanup: confirmed`，数据库保留原卷、操作者和 Job UID，集群回读无取回 Job 或 Pod。该次使用测试工单及文件，真实取回后继续物理销毁的端到端演练、对外交付和目标环境仍待验。 [HTTPS 验证](../../apps/bento-server/internal/workspace/retrieval_test.go)

### BEN-A03 运营领取与审计

2026-12-10，在隔离 PostgreSQL 17、HTTPS 和 Bento 运营会话上，使用专属合成二进制文件，验证从原取回记录的私有暂存进入运营领取、附件字节一致、授权时间及传输结果可回读。使用 Provider 替身校验原绑定。覆盖错配工单与领取人核验引用、保留期届满、普通成员、已退出成员、跨来源与真实销毁受理锁拒绝领取。在模拟部分写入中断时，同键并发重投只得到审计入口，Workspace 行锁仍由传输持有。新键可在重新复核后领取。

在 UTC 隔离数据库上执行 `npm run check`、`go -C apps/bento-server test -race ./internal/workspace -run '^TestRetrievalAcceptanceHTTP$' -count=3 -v` 和 `go -C apps/bento-server test ./... -count=1` 均通过。外部交接仍待组织工单证据确认。目标环境的入口、运营角色、核准渠道与对外交付尚待实测。 [HTTPS 验证](../../apps/bento-server/internal/workspace/retrieval_test.go)

2026-12-10，在独立 PostgreSQL 17 上，通过 Chromium、Bento HTTPS 门户和签名测试 OIDC 完成 BEN-A03 / BEN-09-06 的运营正常路径。复用退出查询核对原卷与保留截止，填写组织工单、已核验领取人引用、单文件相对路径与原因。丢弃已受理回执后刷新页面，同键重试仅产生一条取回操作；回读等待提取、清理确认与可领取状态。浏览器下载测试附件并验证文件名、字节与审计。模拟请求未到服务端与服务端完成传输后响应丢失，两次均复用原领取键，后者仅回读原审计。刷新后外部交接仍显示未确认。普通成员无入口且调用被拒；保留期到期和实际销毁受理后页面关闭授权与领取入口。停止、保留绑定核验与文件提取使用 Provider 替身。实际原 PVC 取回见上节的独立验证，目标门户环境和组织对外交付仍待验。 [浏览器验收](../../scripts/acceptance/operations-exit.mjs) · [隔离测试入口](../../apps/bento-server/exit_browser_test.go)

### BEN-A03 成员登记销毁申请

2026-12-10，在隔离 PostgreSQL 17.7 与 HTTPS 路由测试中，通过实际 Bento 会话 Cookie 提交申请，收到 `201` 并按 `Location` 回读同一申请。数据库保存会话对应的申请人和原因。相同键与原因重投仍返回原申请，异因重投返回 `409`；另一成员的提交与查询返回 `404`，跨来源提交返回 `403`，撤权会话返回 `401`。登记后原 Workspace 的摘要与就绪绑定保持一致。验证使用预置会话和模拟就绪 Provider，目标环境中的 OIDC 登录、DSH 访问和销毁受理仍待联调。 [HTTP 验证](../../apps/bento-server/internal/workspace/destruction_request_test.go)

### BEN-A03 运营销毁确认

2026-12-10，在隔离 PostgreSQL 17.12 和 HTTPS 路由上，通过成员申请进入可信运营确认并收到 `201`。回读确认人、申请、所有者、原绑定、处置范围、备份规则和 5 分钟有效期。普通成员、跨来源、撤权会话、错误归属、其他 Workspace 的申请、缺绑定及不符的处置规则均被拒绝。确认后原 Workspace 仍可就绪访问。验证使用预置会话和模拟就绪 Provider。确认消费、销毁受理与锁定、CSI 和实际备份处置留待端到端验收。 [HTTPS 验证](../../apps/bento-server/internal/workspace/destruction_request_test.go)

### BEN-A03 销毁受理与锁定

2026-12-10，在隔离 PostgreSQL 17.12 与真实 HTTPS 连接上，用预置 Bento 会话提交成员申请、运营确认和退出，模拟 Provider 确认原计算已释放。运营受理返回 `202`，操作记录消费确认并持久锁定原 Workspace。运营通过 `Location` 回读同一操作，原请求在确认过期后重投仍返回原操作。过期未用确认、错 Workspace、绑定变化、改参重投和未授权请求均被拒绝。运营退出查询显示锁定并收起取回渠道，恢复成员资格后重开和 Gateway 就绪检查仍被拒绝。在线删除、容量回收及备份状态均为待确认。合入取回入口后复验，锁定后的新请求和旧请求重投均返回 `409`，两者均未调用原卷验证器。双集群联调及实际数据处置仍待完成。 [销毁 HTTPS 验证](../../apps/bento-server/internal/workspace/destruction_request_test.go) · [取回联验](../../apps/bento-server/internal/workspace/retrieval_test.go)

### BEN-A03 已锁定原卷的在线删除和 CSI 回收

2026-12-10，在独立 K3s v1.34.1、HostPath CSI v1.17.1、PostgreSQL 17.11 和 HTTPS 测试路由上预置已受理操作。运行时和 CSI 证据确认原写入端释放，工作器使用同一操作 ID 和原卷 CSI 身份执行删除，独立身份只获准删除目标 PVC。原 PVC、PV 和后端目录均已移除，目录包含 Workspace 文件和模拟 DSH 历史、附件及配置。HTTPS 首先确认在线删除，再依原 CSI 卷的成功 DeleteVolume 回执确认资源回收。第二账号读回原文件，实际容量和备份继续待确认。PostgreSQL 另验了绑定变化、取回在途、暂存未清、同一 Workspace 行被占用及提交结果不明时的行为。真实 DSH 写入、取回后联合销毁及目标部署的存储观察端待验。 [K3s HTTPS 验证](../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go) · [PostgreSQL 验证](../../apps/bento-server/internal/workspace/destruction_request_test.go)

汇总按 [MVP 验收](../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)的 3 个验收组统计，当前 **0/3 通过**。上表六行用于定位缺口。

## 按批次查看 · 首批 Kubernetes 生产

覆盖 [BEN-A04、BEN-P01 至 P03 及 P05](../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)。下表按生产清单的 9 项拆开记录，当前 **0/9 通过**，尚未达到首批成员开放条件。已有负载、服务指标和 P01 默认方案均为评审配置。

| 清单用例                     | 本行状态覆盖的场景与部署范围                                                                                         | 开发状态 | 验收状态与所缺证据                                                                                                                  |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| K8S-P01 部署和访问           | 首批双集群实际节点、版本和故障域，私有管理与 Web 路径，DNS/TLS、OIDC、RBAC、双用户真实浏览器接入。                   | 待实现   | **受阻**。实际环境参数未核准，部署、路径及权限核验无实测。                                                                          |
| K8S-P02 负载与过载           | 核准的 100 成员规模、20 环境、60 长连接和文件传输峰值。按操作和方向、文件档位计成功率及 P95，覆盖单用户超限。        | 待实现   | **受阻**。缺 P01 和基础文件传输证据，未取得混合负载样本和隔离结果。                                                                 |
| K8S-P03 平台和依赖单故障     | 分别验证入口、Bento 副本与平台节点、数据库、OIDC、DNS、管理 API 和私有入口故障。记录提交边界、原操作重投与恢复时间。 | 待实现   | **受阻**。缺目标故障域和健康负载基线，无切换时间线或已确认提交的 RPO 0 证据。                                                       |
| K8S-P04 沙盒和存储单节点故障 | 沙盒节点和存储节点分别失效。核对旧实例隔离、新一代写入权、原卷重挂、入口与 Workspace 恢复及已确认文件的 RPO 0。      | 待实现   | **受阻**。待选定实际 CSI 和隔离信号，缺独立故障演练与旧端写入观测。                                                                 |
| K8S-P05 生命周期异常         | 受理回执与后端结果丢失、重投、冲突、迟到结果、缺卷或挂错、长期待确认升级。核对唯一操作和资源绑定。                   | 部分实现 | **受阻**。已有生命周期操作持久化及隔离对账回归，仍缺目标环境跨副本接手、完整异常与告警验收。                                        |
| K8S-P06 文件和配额           | 浏览器定位、下载、改名、删除及并发保存。验证生产文件档位、容量和中断重试、暂存清理、跨用户隔离。                     | 部分实现 | **受阻**。已有隔离 PDF 导入和小规模配额证据，生产档位、完整文件管理和中断恢复待验。                                                 |
| K8S-P07 撤权和数据处置       | 多副本撤权和通知丢失、保留到期、授权取回、双人销毁、部分删除。在线数据、容量与备份保留分项取证。                     | 部分实现 | **受阻**。已有隔离撤权保留和 Provider 取回、删除证据，有跨副本断连的本地替身回归，仍缺原生 DSH 联验、运营交付及双人销毁端到端证据。 |
| K8S-P08 备份与恢复           | 在隔离环境使用配对恢复点还原，核对 4 小时 RTO 和 24 小时 RPO。应用快照后的撤权与销毁记录，证据缺失时锁定。           | 待实现   | **受阻**。缺备份、可信记录、恢复环境和核准数据规模，无恢复时间线或读回证据。                                                        |
| K8S-P09 升级与运营           | 有活跃连接及未决操作时滚动升级、独立中断及恢复、后端维护暂停分配、值班告警与角色审计。                               | 待实现   | **受阻**。缺可运行的相邻版本和生产运行配置，无升级、维护及运营证据。                                                                |

## 按批次查看 · 其他后端独立准入

| 验收组              | 本行状态覆盖的场景与部署范围                                                                                                             | 开发状态 | 验收状态与所缺证据                                                                    |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------------------------------------------------------------------------------------- |
| BEN-P04 · E2B       | 单独选定 E2B 模板和部署，验证分配、授权访问、释放和重开，读回原文件及 DSH 持久数据，并核对适用的生产故障、数据及运营要求。               | 待实现   | **受阻，未准入**。缺该后端固定版本、验证部署及同一 Workspace 的真实持久化和恢复证据。 |
| BEN-P04 · OpenShell | 单独选定 OpenShell Gateway、模板和部署。验证私有转发、释放和重开后的原数据、撤权关闭连接、Gateway 与状态存储的切换，以及适用的生产要求。 | 待实现   | **受阻，未准入**。缺该后端固定版本、验证部署及持久数据重挂和故障切换证据。            |
