# BEN-11-04 长期待确认

## 2026-12-15 独立功能演练

本轮用户核准独立双副本 K3s、真实 PostgreSQL、授权合成运营和专用接收端。按最终指示实等 [P05](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p05-生命周期重投冲突与不明确结果) 的 15 分钟。MASTER 确认本轮未接手满 16 分钟升级，两次投递各观察 30 秒。后两项是演练指标。生产值班渠道、人员响应及 P01 高可用专项另验。

### 版本与复跑

- 受控运行 `bento-test-ben1104-1b53fdc`，原始记录仅限本次测试及获授权复核者。Go 1.25.3 从 `1b53fdc7cb430d10080d29566a6e1ebc54708d69` 构建 Linux amd64 Server 与节点观察器。两副本镜像 ID 均为 `sha256:5e338dafb190355f3eb255defeefd67b1f8bf4dc6091a0ac81dc5143b38f75f5`，运行二进制 SHA-256 均为 `0581894a68682d4907687ae38ad51be9462891ffdc9bafb8541f4e26d2443ae0`。平台和沙盒各一套 K3s v1.34.1+k3s1，共用 PostgreSQL 17.11，Keycloak 26.8.2，HostPath CSI，DSH 镜像 ID `sha256:b8ab22aee435e1f407966fc9b5fffad54679e8fd97829f2529e1ceb31b3ffb31`。单节点能复现绑定、写入权和回执，不能证明节点故障切换。
- 按[时序](../../30-designs/TIMEOUT-AND-TIMING.md)设置 `BENTO_WORKSPACE_CONFIRMATION_REMINDER_AFTER=900s`。初始配置曾为 60s，业务操作前替换全部副本，在空库核验。见 `verify.log`、`verify2.log`、`verify3.log`。首批用 HostPath 持续观察器，销毁批使用同版本单次节点观察与实际 CSI 删除回执，关闭独立物理容量测量。
- Chromium 经 HTTPS/OIDC 登录六个成员和两名运营。保留一名未分配成员，另五名经默认打开取得独立卷，写入各自标记并记 SHA-256，预先停止其中一名供重开。见 `markers.log`、`bindings.log`、`prepare.log`。只中断独立平台到沙盒管理 API 的路由，保持状态库、身份和门户可用。经[正式接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)提交首次打开、停止、释放、重开、成员退出。首批销毁缺少退出前置，409 未受理。第二批在正常连接下重新申请、确认、退出并受理销毁，约两秒后中断，保持不可达超过 15 分钟。以原持久受理时间起算，无推进时钟、回填时间或替换操作。
- Bento 双副本写入唯一提醒。外部轮询器经第一运营会话读取 `GET /api/v1/ops/confirmation-cases`，将待处理记录 POST 到独立回环工单服务。按操作和阶段去重，首次 201、重投 200。刻意不接手，到 960s 投递升级，第二运营独立会话按 Workspace 查回相同未结操作再登记接手。接手由测试账号自动执行。Bento 原生提供持久提醒和查询，投递、升级与接手回执由演练工具提供。两批之间滚动切换时首个轮询进程因无有效响应退出，第二批重启并记录缺失响应。见 `watch.log`、`watch2.log`、`receipts.jsonl`。
- 核对处于保护状态时成员访问 404，停止、释放、重开、退出及销毁再次打开 409，首次分配重投 202 仍为原操作。退出后登录回调 403，经运营恢复同一身份再验证写入保护。销毁锁保持。见 `protected.log`、`denied.log`、`eve.log`、`fred-denied.log`、`fred.log`、`fred-early.log`。恢复路由后核对真实操作和绑定，查询成员与运营记录。重开原卷标记 SHA-256 前后均为 `27a80198a7ff32b2c098b96da988d293ee1a1b4c541e58d20ed6a585c36c2121`。见 `switch.log`。

### 环境与故障范围

本机运行浏览器、轮询器和接收端。远端同一台共享 Linux 主机承载独立平台和沙盒集群，各一个节点。使用独立网络、数据库、身份域和测试卷，避免操作常驻集群的路由和数据。未申请独占单机，未发压。

| 断言                 | 环境与判据                                                                                                                                            |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 六类提醒、幂等与接手 | 两个 Server 共享数据库，按原操作核对唯一提醒、实际投递、升级时限和第二运营查询。                                                                      |
| 持续未知与保护       | 仅使平台节点到沙盒管理地址不可达。沙盒节点未停机。核对受理后原绑定、成员拒绝访问与重开限制。                                                          |
| 恢复与结案           | 恢复管理连接，在原节点观察停止和 CSI 回执，核对持久状态与成员结论。未模拟节点分区或异机接管，不能据此判定跨故障域写入权回收、故障切换或故障期间性能。 |

北京时间 14:56:38 开始占用，15:43 完成功能取证，15:48:27 确认四个容器均停止。下表为 15:47 起采集的收尾快照，非峰值。见 `resources.log`、`stopped.log`。

| 容器       | CPU 上限（核） | 内存上限 | Docker CPU | 已用内存  |
| ---------- | -------------- | -------- | ---------- | --------- |
| 平台       | 3              | 3 GiB    | 12.21%     | 555.5 MiB |
| 沙盒       | 3              | 3 GiB    | 41.26%     | 1.204 GiB |
| PostgreSQL | 1              | 768 MiB  | 12.71%     | 33.79 MiB |
| Keycloak   | 2              | 1.5 GiB  | 0.21%      | 529.6 MiB |

### 七条操作的实测结果

表内时刻均为 2026-12-15 UTC。提醒为平台落库时刻，首达、升级与接手为工单服务回执时刻。预期每个原操作在 900 秒前零提醒，此后唯一提醒，首达不晚于 930 秒，未接手的升级在 960 至 990 秒内送达。全部符合。

| 类型         | 操作 ID                              | 受理         | 提醒         | 首达         | 升级         | 接手         | 结案         |
| ------------ | ------------------------------------ | ------------ | ------------ | ------------ | ------------ | ------------ | ------------ |
| exit         | 4b42de02-bbc9-4737-ba91-5fc4c7d3a156 | 07:26:31.221 | 07:41:31.959 | 07:41:32.211 | 07:42:31.620 | 07:42:31.682 | 07:42:52.959 |
| destroy      | c908c9b3-22ac-4343-b087-482acaf191d1 | 07:26:31.256 | 07:41:31.959 | 07:41:32.227 | 07:42:31.685 | 07:42:31.701 | 07:43:15.956 |
| reopen       | 3a3c0d27-5440-4d35-bfa5-662668055178 | 07:08:58.798 | 07:23:58.801 | 07:23:58.882 | 07:24:59.439 | 07:24:59.510 | 07:25:55.808 |
| stop         | 7b8e455e-1c11-48bc-bf4b-f6fd5d05aae1 | 07:08:58.788 | 07:23:58.801 | 07:23:58.897 | 07:24:59.512 | 07:24:59.526 | 07:25:20.809 |
| exit         | 9654714e-20a4-4840-81f5-367353fcb234 | 07:08:58.790 | 07:23:58.801 | 07:23:58.902 | 07:24:59.528 | 07:24:59.714 | 07:25:20.809 |
| initial_open | 9e304dcb-0f7d-402e-8722-b2e3c7c49945 | 07:08:58.787 | 07:23:58.801 | 07:23:58.910 | 07:24:59.718 | 07:24:59.748 | 07:25:58.800 |
| release      | efa4f85b-190b-412b-aec6-632e58fcd9fe | 07:08:58.797 | 07:23:58.801 | 07:23:58.916 | 07:24:59.751 | 07:24:59.825 | 07:25:22.018 |

运营结案审计按类型列出。两条退出记录相同字段均已核对。成员按同一操作查到 `protected` 到 `closed` 的变化与结案时间，未返回内部证据。

| 类型         | 证据                                  | 残留                      | 后续操作                   |
| ------------ | ------------------------------------- | ------------------------- | -------------------------- |
| exit         | write_release_confirmed               | workspace_volume          | check_disposition          |
| destroy      | online_deletion_and_storage_confirmed | capacity_backups          | check_destruction_receipts |
| reopen       | replacement_binding_recorded          | workspace_volume          | check_workspace_access     |
| stop         | write_release_confirmed               | retained_workspace_volume | check_reopen_eligibility   |
| initial_open | initial_binding_recorded              | workspace_volume          | check_workspace_access     |
| release      | write_release_confirmed               | retained_workspace_volume | check_reopen_eligibility   |

首批 07:25:03 恢复管理 API。第二批 07:42:34 恢复，节点观察原写入端已停止后，关联退出先结案。07:43:02 原卷仍在，销毁审计仍无结案时间。只对已核对 UID 的原 PVC 授予删除权限，节点观察器确认原 PV 消失并于 07:43:11 发布回执，随后销毁结案。成员查询默认环境已无实例，仍可查询两条历史记录。容量、备份保留不据此判定。

取证顺序为 `timing.log`、`timing2.log` 受理与绑定，`before.log`、`before2.log` 阈值前快照，`escalated.log`、`escalated2.log` 接手后快照，`fred-protected.log` 销毁锁，`pending-delete.log`、`deletion.log` 删除与回执，`final.log` 数据库核对，`closed5.log`、`fred-final.log` 与 `ops-final.json` 成员和运营查询。受控运行目录执行 `node check.mjs 7` 核对投递顺序和时限，`node report.mjs` 按操作 ID 比对成员结论、运营审计和工单。复跑时使用全新身份和独占卷，归档后撤销单卷授权并清理本轮独占资源。

**BEN-11-04 核准功能范围通过。** 六类操作共七条均通过，未向外部人员发信。生产通知接入、人员值班演练及 K8S-P05 其余场景另验。

## 隔离 PostgreSQL 开发验证

- 范围为 BEN-11-04 开发验证。起点 `229647aebca74f2f9f8c4e3eca0f351e8d887916`。仅本任务分支、独占 PostgreSQL 17.12 实例和测试 schema。
- 使用 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向隔离 PostgreSQL，运行 `go -C apps/bento-server test ./internal/workspace -run TestPendingConfirmationCases -count=1 -v`。测试对首次分配、停止、释放、重开、退出和销毁设置同一个受理时刻，验证 59.999s 无提醒，60s 两副本竞争后各有一条。首次分配、重开和销毁重投仍返回原操作，推进重试时间也不会移动提醒起点。
- 从注册后的 HTTP 路由验证运营权限、成员隔离及成员结案响应。持续未知期间，Workspace 访问检查均拒绝进入，销毁锁拒绝重开。首次分配、关停和重开通过现有服务推进；退出复用其关联关停结果；以合入 PR #99 的主干复验，销毁由现有受理入口在旧写入权待回收时持久锁定，关停完成前工作器不执行删除。用现有工作器和测试 Provider 验证删除结果未知、在线删除完成和存储回收回执分别推进。收到回收证据后结案。已有首次分配提醒在绑定失配期间保持待处理，可信绑定恢复后结案。各结案具有可追溯操作 ID、结案时间、证据类型、残留项与后续动作。后续重复核对保留原审计。
- 运行 `npm run check`，并在同一隔离库执行 Workspace 与 Server 包测试。工作器以 PostgreSQL 时钟判断阈值，回归使用注入的观测时刻验证边界。
- 结案只依据现有持久生命周期状态。销毁受理、执行以及删除判断沿用原实现。容量恢复与备份保留仍属独立验收。
- 本次开发验证未覆盖生产通知渠道、投递／升级时限、运行故障接手和人员处置演练。入口链接见[生产 P05](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p05-生命周期重投冲突与不明确结果)。

## 2026-12-16 绑定错配提醒

基于 `4a3f2f6cff3fcf5b443879a9302eb70414eb1dbd` 的本次增量回归通过。双副本实际等待仅覆盖原六类操作。本轮将阈值设为 60 秒并推进测试时钟。分配后第 30 秒发生错配，第 89 秒无提醒，第 90 秒生成一条。重复观察不重置计时，恢复结案后再次错配会生成独立记录。另将状态时间回拨 16 分钟，验证通知、维护员回查与恢复结案。该结果不计入生产实际等待验证。

使用独占空白 PostgreSQL 17.12 测试库，配置 `BENTO_WORKSPACE_TEST_DATABASE_URL` 和 `BENTO_AUTH_TEST_DATABASE_URL`，确认专项执行且无跳过。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^(TestPendingConfirmationCases|TestCloseWorkspaceOperations)$' ./internal/workspace
go -C apps/bento-server test -race -count=1 -v -run '^TestOperationsAlerts$' ./internal/server
```
