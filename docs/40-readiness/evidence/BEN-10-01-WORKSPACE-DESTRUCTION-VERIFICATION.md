# BEN-10-01 Workspace 销毁联合证据

隔离预执行 16 项检查通过，覆盖锁定、原卷删除和分配量核销。生产容量与备份处置仍需独立证据。相关 PR [#144](https://github.com/thundax-lyp/bento/pull/144)。

记录申请、运营确认、锁定及原卷删除分阶段验证。分阶段证据按各自环境和输入保留，实际运行源码 SHA 在现存记录中未逐轮核实。

## 2026-12-14 BEN-A03 第二组隔离预执行

北京时间 10:22:15–10:24:29，BEN-10-01 与 BEN-10-02 角色拒绝相关的 16 项浏览器断言通过。正式联合验收仍受阻。本轮没有适用于新目标的核准记录，使用合成工单与核验引用，未验证真实运营渠道、外部接收回执或第一组的超期拒绝。

在受控主机的独占网络 `198.19.242.0/28` 上，从 `84f25caa21ce34576d014eb59f1ffc274a358b32` 归档用 Go 1.25.3 构建 Server。运行 Pod 的镜像 ID 为 `sha256:96396f5015bf5221a3586e04e9994f6ed82569659623cb67551a42c529fcacf3`，容器内二进制与构建文件的 SHA-256 均为 `a243b701f32aae5568c7998d6ee5e3b4a73800fa144e09fcecfe8306b43863ff`。平台和沙盒各用独立 K3s v1.34.1+k3s1，配套 PostgreSQL 17.11、Keycloak 26.8.2 专用 realm、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和原生 DSH 0.2.2-rc.5，模型固定应答。Chrome for Testing 160.0.8195.19 经 `https://portal.ben1001.test:18082` 登录目标成员、对照成员和授权运营，门户及登录域名均通过测试 CA 校验。

- **申请与退出**。两名成员正常新建独立 Workspace，两个 WebSocket 均为 101，各写入并读回 329 字节 PDF。目标成员登记并回读申请，直接销毁返回 403。运营受理退出后，旧会话、票据、环境及再次登录依次返回 401、404、401、403，原连接在 57 ms 内关闭。运行时及 CSI 回执确认原写入权已回收。
- **原卷与领取**。目标 Workspace `757daf6f-3bc3-404d-845f-9ac1b47d4aaf` 的 PVC/PV UID 为 `b7189c57-2961-4678-9e00-51d61686b533` / `7787b77a-3b9a-4f7b-bf9d-238656bb1aad`。只读挂载原卷核对 PDF、DSH 会话历史、附件和配置。普通成员授权取回返回 403。运营经只读 Job 提取并领取，清理为 `confirmed`，文件 SHA-256 与原件一致，为 `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`。
- **锁定与删除**。运营确认后，销毁操作 `9da8ce9b-8f1f-4840-a16d-939e72ffc189` 于 10:24:10.474 锁定。新增取回、重放取回、再次领取及恢复登录后重开均返回 409。两个卷均为 1 GiB、RWOP、Immediate、Delete。原 CSI 句柄 `30bb0696-f765-11f1-901a-ee19c68d7cc6` 于 10:24:18.570 删除，原 PVC、PV 及底层目录均已消失，覆盖上述同卷数据。10:24:21.578 独立观察确认分配释放，10:24:23.994 确认在线删除。重放仍为原操作，按原 PV UID 派生的容量键仅入账一次。`hostpath_allocation_released` 仅证明卷分配释放，未测量物理字节。目标备份为 `pending_confirmation`，对照未发起销毁，未验证其备份。
- **对照**。销毁后旧环境和旧会话均返回 401。对照 PV UID `b2bccbbc-71a6-4228-9c2e-21591ee84eb3` 未变，底层目录仍在，原 WebSocket 检查为 101，原文件可读且摘要一致。

受限原件在受控主机的 `$RUN_ROOT/evidence/ben-a03-destruction-84f25ca/`。浏览器 `ben1001-20261214-102215.json` 的 SHA-256 为 `e652c491f4556721ab35205e929510ac2838b0240aeab11bac2e589a41e44ce7`。另存角色遮盖版、审计、CSI 回执、卷和版本快照、清理回读及 `SHA256SUMS`，37 个文件复核通过。10:25:26 已回读本轮容器、网络和端口释放。

按归档 `REPLAY.txt` 在全新隔离环境复跑。仅在沙盒容器内为 kubelet 的 pods 和 plugins 目录设置共享挂载。首轮登录遇到 Keycloak 的 `VERIFY_PROFILE`，尚未创建卷。补齐合成邮箱并将 psql 时区参数移入 PGOPTIONS 后重跑。按 `gate.diff` 在临时浏览器脚本中使用真实测试 realm 的 issuer 和 subject，锁定检查后创建专用删除 RoleBinding 代替本地测试放行入口。启动独立 HostPath 观察程序后执行 `node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"`。适配仅用于隔离预执行，未改动被测 Server。

## 2026-12-12 A 线原卷容量回收联验

14:55–14:56（UTC+8），在实现提交 `fa195a73165f6fa2e5f1f3cdb9ace053ba467845` 上通过全部 16 项浏览器断言。服务从 A 线 checkout 编译，使用正常 Bento HTTPS 门户、Gateway、运营 API 与持久工作器。使用签名测试 OIDC、A 线 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、原生 DSH 0.2.2-rc.5、独立 PostgreSQL 17.12 数据库和 Chromium 156.0.8078.149。新建测试 StorageClass `bento-a-capacity-delete` 使用 `Immediate`、`Delete` 和 RWOP 申请。沿用 A 线节点停机观察器，独立的受限观察账号发布存储回执。Bento 的读取者和 PVC 删除者均无权发布回执。

| BEN-A03 必测组             | A 线结果                                                                                                                                                                                                                                                                                                                                          |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 退出、保留、取回与超期拒绝 | 撤权后旧入口和会话返回 `401`，活动 DSH WebSocket 关闭。CRI 与 CSI 原写入端解绑后，原卷进入保留并以只读方式复核，运营授权取回一个 PDF，实际领取 337 字节，与源 SHA-256 一致。短保留期的授权及领取拒绝沿用[同日 A 线 180 秒联验](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md#2026-12-12-本机双-k3s-联验)，本变更未修改留存期限或到期资格判定。   |
| 申请、授权销毁和容量释放   | 退出前成员登记申请，直接销毁返回 `403`。运营确认并受理，销毁锁使重开、新取回、原取回重投和再次领取均返回 `409`。处置前原生 DSH 写入并确认历史、附件和配置均在原卷。处置后原 PVC、PV 与后端卷目录消失，在线删除、CSI 回收和容量释放均在同一操作确认。备份仍待确认。旧环境和门户会话仍为 `401`。另一账号的原绑定、WebSocket 及 PDF 校验和保持一致。 |

- 原 Workspace `ae198e54-c0c7-4e0c-8a26-7b5facbf8f77`，销毁操作 `2e4f0784-60d9-40be-8335-4a137c7bae69`。原 PVC/PV UID 为 `b48b02ec-2220-4da0-8067-543fbe2d6901` / `8f6ec06c-2de3-429f-bdac-7fffd9690bff`，原 CSI 句柄为 `f7e43711-f5f8-11f1-92fb-ee8116d8fb72`。
- 原 CSI 实际删除成功于 `14:56:35.274`，独立观察于 `14:56:41.381` 确认原卷分配释放，持久工作器于 `14:56:41.513` 确认在线删除。运营处置和原销毁查询回读相同依据 `hostpath_allocation_released` 及确认时间。原 PV UID 派生的入账键每卷唯一。
- 归档为本机 `bento-worker-stacks/a/evidence/ben-a03-capacity-20261212/`，含浏览器 JSON、同名回归、版本和 `SHA256SUMS`。浏览器 JSON 的 SHA-256 为 `0c8efc71a4fd9b47e9c7f1a605a5d5c091b873c671b31c6ef75182ecdabf9fe3`。

按[原卷取回后销毁](#ben-a03-原卷取回后销毁联验)复跑。另设置 `BENTO_A03_DESTRUCTION_OBSERVER_KUBECONFIG`，观察身份在 `default` 对固定 CSI Pod 具备 Pod、日志和 exec 权限，并可在 `bento-destruction-evidence` 读取、创建和更新回执。浏览器测试在原工作器对账时调用独立观察者并用正常 ConfigMap 路径回读。生产式隔离运维可从原操作及 Sandbox 销毁起点构造 `DestructionObservation`，用 [HostPath 回执入口](../../../apps/bento-server/cmd/hostpath-destruction/main.go)发布。证据包含原卷实际分配释放，HostPath 共享文件系统不提供可归因到单卷的物理字节回收口径。

BEN-A03 两组均具备正常入口和可复跑证据，A 线隔离结果通过。正式目标的联合验收保持受阻，恢复条件为在核准的组织 OIDC、运营角色、工单渠道和目标 CSI 环境复跑双组断言。外部交接未确认。生产 P03 的容量计量与备份仍缺核准口径和对应回执。

## BEN-10-01 核准 MVP 在线销毁

2026-12-11 17:34:33–17:37:09（北京时间），Bento A 在受控主机独占 `bento-l2-ben1001-189f385` 上运行提交 `189f38507da12ed0f74fa007539fc45f404b2a50`，16 项浏览器断言通过。平台与沙盒使用独立 K3s v1.34.1+k3s1，浏览器经 NGINX 1.27.5 的 HTTPS 入口和 Keycloak 26.8.2 的新 realm 登录三名合成成员。数据库使用 PostgreSQL 17.11，沙盒运行 Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和原生 DSH 0.2.2-rc.5。Chrome for Testing 为 160.0.8195.19。模型回复使用隔离固定应答，文件和 DSH 持久数据由原生 DSH 实际写入。目标与对照各使用独立的 `ReadWriteOncePod` 卷。

| 检查                 | 实测结果                                                                                                                                                                                                                                                                                                                          |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 成员申请与原卷数据   | 两个 DSH WebSocket 均为 `101`。目标和对照各写入并读回 329 字节 PDF。目标经原生 DSH 创建会话、提交带附件的提示并更新主题配置。成员提交销毁申请返回 `201`，直接销毁返回 `403`。                                                                                                                                                     |
| 正常退出与原绑定     | 运营受理退出返回 `202`。旧门户会话、旧入场票据、旧环境和再次登录分别返回 `401`、`404`、`401`、`403`，原 WebSocket 在 51 ms 内关闭。原 Pod 的 CRI 停止及原 CSI 卷解绑回执均匹配退出绑定。退出后只读挂载原 PVC，验证 PDF 摘要、压缩会话的提示和附件引用、附件字节摘要及主题配置标记。                                               |
| 授权取回             | 同一运营者提交合成工单和核验引用。独立身份的只读 Job 提取单一 PDF，清理确认为 `confirmed`。浏览器经 HTTPS 领取的字节与原文件及暂存摘要一致，领取审计为 `server_write_completed`。                                                                                                                                                 |
| 持久锁               | 运营确认返回 `201`，销毁受理返回 `202`。在 `destruction_locked` 状态下，新取回、重投旧取回和再次领取均返回 `409`。恢复登录资格后，从新会话请求重开原 Workspace 仍返回 `409`。完成这些检查才启用本轮专用 PVC 删除身份的 RoleBinding。                                                                                              |
| 在线删除与对照       | Server 工作器按原身份删除目标 PVC，独立观察端核对原 PVC、PV 和 HostPath 后端目录消失，确认保存在卷上的 PDF、DSH 会话历史、附件和配置已在线处置。运营查询回读同一销毁操作，`onlineDeletion` 为 `confirmed`。旧环境与旧门户会话均返回 `401`。对照账号保持同一 Workspace、实例、PVC/PV UID 和 WebSocket，实际 DSH 读回文件及原摘要。 |
| CSI 回收和未覆盖范围 | 原卷 CSI `DeleteVolume` 在 17:36:59.193 返回成功，`storageReclamation` 为 `confirmed`。`capacityRecovery` 与 `backupState` 均为 `pending_confirmation`，外部交接为 `unconfirmed`。                                                                                                                                                |

- Workspace / Pod UID · `d12616ca-aa4e-4633-a907-4eeae0ef4eae` / `478a7349-59c0-4719-9b9d-c125da6fcf4d`
- PVC / PV UID · `0df45fc1-cf2a-480a-9566-f756047d277e` / `6efe6413-8595-4383-b4c7-fa673fb66e6f`
- CSI 卷句柄 · `16bfcaba-f546-11f1-b391-ee483dfaf698`
- 退出 / 关闭 · `67675a6e-b4cc-46d3-8180-066c8c1b0d5b` / `b9254df5-c6dd-4df0-a0ab-1eaf946c3761`
- 取回 / 领取 · `c7b57f1e-6fe5-4a60-8c85-23800cd6bed1` / `c2db531c-2b8f-4e0f-82ce-111cfd8e692b`
- 销毁申请 / 确认 / 处置 · `8113c1bf-3cea-43fe-ac05-cc4055f76d5e` / `0445da79-8536-4d91-b2d8-d50d6289ddb9` / `d7332af0-795c-40ff-bdf6-673006e5bb4c`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

审计链回读写入权回收 17:36:13.365、销毁锁定 17:36:45.022、在线删除确认 17:37:04.653。最后一次持久观测与运营查询的 `lastObservedAt` 一致。归档位于 `$RUN_ROOT/ben1001-189f385/evidence/final/`，含 `ben1001-20261211-173433.json`、CSI 和写入权回执、部署及验收适配脚本和 `SHA256SUMS`。浏览器沿用 [BEN-A03 入口](../../../scripts/acceptance/ben-a01.mjs)，本轮在仓库外接入 Keycloak 登录和受限删除身份。Server 使用正常部署入口及持久工作器。

本次通过 BEN-10-01 的核准 MVP 在线销毁原子场景。BEN-A03 全阶段和生产 P03 的物理容量核算、备份处置及组织外部交接仍分别待验。

## BEN-A03 成员登记销毁申请

2026-12-10，在隔离 PostgreSQL 17.7 与 HTTPS 路由测试中，通过实际 Bento 会话 Cookie 提交申请，收到 `201` 并按 `Location` 回读同一申请。数据库保存会话对应的申请人和原因。相同键与原因重投仍返回原申请，异因重投返回 `409`；另一成员的提交与查询返回 `404`，跨来源提交返回 `403`，撤权会话返回 `401`。登记后原 Workspace 的摘要与就绪绑定保持一致。验证使用预置会话和模拟就绪 Provider，目标环境中的 OIDC 登录、DSH 访问和销毁受理仍待联调。 [HTTP 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 运营销毁确认

2026-12-10，在隔离 PostgreSQL 17.12 和 HTTPS 路由上，通过成员申请进入可信运营确认并收到 `201`。回读确认人、申请、所有者、原绑定、处置范围、备份规则和 5 分钟有效期。普通成员、跨来源、撤权会话、错误归属、其他 Workspace 的申请、缺绑定及不符的处置规则均被拒绝。确认后原 Workspace 仍可就绪访问。验证使用预置会话和模拟就绪 Provider。确认消费、销毁受理与锁定、CSI 和实际备份处置留待端到端验收。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 销毁受理与锁定

2026-12-10，在隔离 PostgreSQL 17.12 与真实 HTTPS 连接上，用预置 Bento 会话提交成员申请、运营确认和退出，模拟 Provider 确认原计算已释放。运营受理返回 `202`，操作记录消费确认并持久锁定原 Workspace。运营通过 `Location` 回读同一操作，原请求在确认过期后重投仍返回原操作。过期未用确认、错 Workspace、绑定变化、改参重投和未授权请求均被拒绝。运营退出查询显示锁定并收起取回渠道，恢复成员资格后重开和 Gateway 就绪检查仍被拒绝。在线删除、容量回收及备份状态均为待确认。合入取回入口后复验，锁定后的新请求和旧请求重投均返回 `409`，两者均未调用原卷验证器。双集群联调及实际数据处置仍待完成。 [销毁 HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go) · [取回联验](../../../apps/bento-server/internal/workspace/retrieval_test.go)

## BEN-A03 已锁定原卷的在线删除和 CSI 回收

2026-12-10，在独立 K3s v1.34.1、HostPath CSI v1.17.1、PostgreSQL 17.11 和 HTTPS 测试路由上预置已受理操作。运行时和 CSI 证据确认原写入端释放，工作器使用同一操作 ID 和原卷 CSI 身份执行删除，独立身份只获准删除目标 PVC。原 PVC、PV 和后端目录均已移除，目录包含 Workspace 文件和模拟 DSH 历史、附件及配置。HTTPS 首先确认在线删除，再依原 CSI 卷的成功 DeleteVolume 回执确认资源回收。第二账号读回原文件，实际容量和备份继续待确认。PostgreSQL 另验了绑定变化、取回在途、暂存未清、同一 Workspace 行被占用及提交结果不明时的行为。真实 DSH 写入、取回后联合销毁及目标部署的存储观察端待验。 [K3s HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go) · [PostgreSQL 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 原生 DSH 在线销毁复验入口

从 [BEN-A03 退出联验的隔离配置](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口) 开始。使用一个全新的独占 PostgreSQL 和 K3s，锁定 [DSH 镜像](../../../deploy/images/dsh/Dockerfile) 与 HostPath CSI v1.17.1。销毁轮使用 `ReadWriteOncePod`、`Immediate` 及 `Delete` 的 StorageClass，以便原 PVC 删除后由 CSI 回收原卷。保留退出回执观察器和原卷只读检查器。运行机器须能经隔离网络访问实际沙盒 Pod，且配备 `kubectl`、`psql`、`zstd` 和 Chromium。

在 BEN-A03 浏览器配置的 `operationsExit` 增加 `"destruction": true`，并设置 `destructionAuditCommand` 为 `["node", "scripts/acceptance/ben-a03-kubernetes.mjs", "<退出观察配置绝对路径>", "destruction-audit"]`。使用 [销毁权限配置](../../../deploy/kubernetes/destruction/access.yaml) 提供独立的 `BENTO_A03_DELETER_KUBECONFIG`，授予专用身份在沙盒命名空间执行 PVC 删除的权限。审计观察配置的 DSN 需要只读查询退出、关闭、销毁申请、确认和操作记录。运行与退出联验相同的 Go 浏览器入口，并为每次验证使用新证据路径。

浏览器从受邀账号进入实际 DSH，写入 PDF。退出账号通过原生 DSH RPC 创建会话、提交带附件的提示并写入主题设置。退出后在原 PVC 上只读验证 PDF、压缩会话记录、附件摘要和配置标记。读卷 Pod 退出后，运营账号确认并受理销毁，由持久工作器执行原卷删除。运营查询和只读审计回读关联原退出、关闭、申请、确认、销毁操作及 CSI 卷。核对目标 PVC、PV 及 HostPath 后端目录消失，旧环境和旧会话访问拒绝，对照账号仍经原 DSH 读取相同 PDF。

PDF 导入和读回用已登录浏览器上下文的请求接口。遇到导入回执 `502` 时只重投一次原文件名与原字节，并核对相同摘要。

成功的 CSI DeleteVolume 回执单独记录。物理容量核算和备份处置保持待确认。该轮的销毁入口从退出保留直接进入销毁，授权取回交付与核准目标拓扑由其独立场景验收。

### 2026-12-11 隔离联验实测

11:28:58–11:30:56（UTC+8），在 B 线独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17 和 Chrome Headless Shell 159.0.8154.6 上，通过上述 Go 浏览器入口完成 13 项断言。Bento 运行源码基于合入 C 线 PR #82 的 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7`，使用仓库镜像固定的原生 DSH 0.2.2-rc.5。三个测试身份经隔离签名 OIDC 登录。Bento 测试进程在该 K3s 节点的网络命名空间内直连沙盒 Pod。

| 检查                     | 实测结果                                                                                                                                                                                                                |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 两成员进入环境并保存文件 | 两个原生 WebSocket 返回 `101`。通过各自已认证的 DSH 导入接口保存 329 字节 PDF，再经原生 DSH 读回并核对 SHA-256。                                                                                                        |
| 原卷持久数据             | 退出释放后以只读方式挂载原卷，核对 PDF、原生 `session.v4.jsonl.zstd` 中的提示及附件引用、原生附件字节摘要、`cordis.patch.yml` 中的配置标记。                                                                            |
| 退出与在线销毁           | 申请和运营确认各返回 `201`，退出与销毁受理各返回 `202`。退出后旧会话、入场票据、原环境和重新登录分别返回 `401`、`404`、`401`、`403`，原 WebSocket 在 51 ms 内关闭。销毁后原环境和旧会话仍返回 `401`。                   |
| 原卷与处置审计           | 原 PVC、PV 和 CSI 后端目录消失。原卷成功 DeleteVolume，`onlineDeletion` 与 `storageReclamation` 分别确认为 `confirmed`。运营查询关联原退出、销毁与操作者，`lastObservedAt` 等于本轮最新持久观测 11:30:51.892（UTC+8）。 |
| 对照账号                 | 原 Workspace、实例和 PVC/PV UID 一致，原有 WebSocket 保持可用，并从实际 DSH 读回摘要相同的 PDF。                                                                                                                        |

- 退出操作 · `2dae3267-f059-4e8e-84cf-5e015e05d96c`
- 关闭操作 · `1a638b76-0bfe-4465-9927-e5c0abb9300c`
- 销毁申请 · `249d61ae-9bda-4d9b-a167-027b92e05bbc`
- 运营确认 · `c5f144c7-ddcb-481a-849e-1c737767c0d6`
- 销毁操作 · `dbf4984d-0d52-4252-81cb-35bbfefb0789`
- 原 PVC/PV UID · `4f1b0808-47fb-46b6-a504-c0ef36731957` / `3bd77d7f-b0cf-4c35-926b-c40ffc48205d`
- CSI 卷句柄 · `0187ac6e-f513-11f1-8967-aa4dd2a71225`

BEN-10-01 开发状态为「已实现」。`capacityRecovery` 和 `backupState` 均为 `pending_confirmation`。核准目标拓扑和依赖的正式验收为「受阻」。

## BEN-A03 原卷取回后销毁联验

从[退出联验的隔离配置](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口)和[原生 DSH 在线销毁复验入口](#ben-a03-原生-dsh-在线销毁复验入口)开始。沿用同一全新 PostgreSQL、独占 K3s 节点和采用 `Immediate`、`Delete` 的 HostPath StorageClass。应用[取回 RBAC 与准入](../../../deploy/kubernetes/retrieval/kustomization.yaml)，设置 `BENTO_RETRIEVAL_KUBECONFIG`、`BENTO_RETRIEVAL_KUBE_CONTEXT` 和 `BENTO_RETRIEVAL_IMAGE`。取回和销毁分别使用专用的 Kubernetes ServiceAccount。只读审计身份需要查询退出、关闭、取回、领取、销毁申请、确认和操作记录。

在启用 `operationsExit.destruction` 的浏览器配置中再加入以下取回配置，指定三名签名 OIDC 测试身份对应的运营成员 ID。测试入口会配置签名身份，以及控制销毁工作器启动的隔离测试路由。该路由在持久锁检查完成后才启动真实销毁工作器，避免拒绝演练跨入在线删除完成后的状态。

```json
{
    "actorId": "ben-a03-operator",
    "auditCommand": [
        "node",
        "scripts/acceptance/ben-a03-kubernetes.mjs",
        "<退出观察配置绝对路径>",
        "retrieval-audit"
    ]
}
```

将此对象放在 `operationsExit.retrieval`。从仓库根运行以下命令，证据路径须为新文件，调用进程须能直连沙盒 Pod。

```sh
go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server
npm run check
```

### 2026-12-11 Bento B 独立隔离实测

16:01:33–16:03:54（UTC+8），在源码 `61071f8d570b6f5a5fce5443c5cef482f71e3534` 上通过 16 项浏览器断言。环境为独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Chrome Headless Shell 158.0.8127.18 和原生 DSH 0.2.2-rc.5。服务进程经节点网络命名空间直连真实沙盒 Pod，三个合成身份经签名测试 OIDC 登录。

| 检查                   | 实测结果                                                                                                                                                                                                                                        |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 退出前申请与活动会话   | 两个原生 WebSocket 均为 `101`。成员提交申请获 `201`，直接销毁返回 `403`。通过原生 DSH 保存 PDF、会话历史、带摘要的附件和主题配置。                                                                                                              |
| 撤权与原卷保留         | 撤权后旧会话、旧票据、环境访问和再次登录依次为 `401`、`404`、`401`、`403`。原 WebSocket 在 50 ms 内关闭。CRI 与 CSI 回执绑定原写入端，确认写入权回收。只读挂载原 PVC 核对 PDF、压缩会话记录、附件及配置标记。                                   |
| 运营授权与领取         | 同一运营者凭合成工单和核验引用获 `202`，只读 Job 提取单一授权文件，清理状态为 `confirmed`。HTTPS 浏览器领取的附件名、329 字节和 SHA-256 与源文件及暂存摘要一致。领取为 `server_write_completed`，外部交接为 `unconfirmed`。                     |
| 销毁锁                 | 同一运营者确认并受理原 Workspace 销毁。在 `destruction_locked` 且在线删除待确认时，新取回、重投原取回和再次领取均返回 `409`，领取拒绝保存为 `eligibility_denied` 且没有附件。显式恢复成员登录资格后，原 Workspace 重开仍返回 `409`。            |
| 原卷在线删除及对照账号 | 工作器确认原 PVC、PV 和原 CSI 后端目录消失。运营查询回读同一销毁记录及两次领取结果，在线删除和 CSI 回收分别为 `confirmed`。旧环境及旧会话仍为 `401`。对照账号的 Workspace、实例、原 PVC/PV UID 和 WebSocket 不变，原生 DSH 读回字节和摘要一致。 |

- 原 Workspace · `82cc1e52-1ddb-47b5-9dc3-6a5a7132753a`
- 原 PVC/PV UID · `92b680f4-9482-455f-b729-a5cd7743edc4` / `804efafd-50ba-4dbb-afb4-d4cffeaffa7a`
- CSI 卷句柄 · `1584a43b-f539-11f1-b1aa-ea88d38c135b`
- 退出 / 关闭 · `2dd36e3f-026c-448f-aa69-167582ffa3b0` / `1746afa6-14ac-4894-83a1-d64a298e5536`
- 取回 / Job / 成功领取 · `383653c6-8259-4b33-94e6-290682394099` / `bb5ec5a0-b757-4f23-981f-d8c51a29d763` / `82147ef4-1bfc-4c1e-9aa3-f27d646a0044`
- 销毁申请 / 确认 / 操作 · `47057b1c-c341-4da8-a879-b6f4ecc5ae5e` / `56e0cbd0-574c-4d05-9463-7ce8f1cd500f` / `9f5e8442-a07a-42a9-ab1b-b998db025250`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

同一审计链按 UTC+8 回读申请 `16:02:56.987`、退出 `16:02:58.495`、写入权回收 `16:03:07.407`、取回受理 `16:03:19.377`、提取结束 `16:03:35.536`、领取授权与完成 `16:03:36.260` / `16:03:36.261`、销毁确认 `16:03:36.554`、锁定 `16:03:36.575`、领取拒绝 `16:03:36.939`、CSI DeleteVolume `16:03:44.473` 和在线删除确认 `16:03:50.528`。最后一个时间与运营查询的 `lastObservedAt` 一致。

首次浏览器运行在原卷只读复核阶段失败。隔离 CSI StatefulSet 缺少 liveness sidecar，导致挂载时报 socket 连接拒绝。补回 v2.15.0 sidecar 后以新数据库和新卷复验通过。基础检查 `npm run check` 通过。额外运行的 [旧浏览器回归](../../../scripts/acceptance/operations-exit.mjs)在起始提交和候选提交上均因同一旧断言失败，其期待写入权待确认时销毁受理返回 `409`，当前[接口契约](../../20-interfaces/BENTO-SERVER-INTERFACE.md)允许 `202` 并等待写入权回收。

本轮仅将 BEN-A03 的独立隔离「原卷取回后销毁」、BEN-10-01 的在线销毁及对照隔离、BEN-09-06 的授权单文件领取及销毁锁拒绝记录为通过。冒领与超期的隔离证据见 [BEN-09-06](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md)。正式目标环境、物理容量核算、备份与真实外部交接仍受阻。

## 历史验收记录

复跑历史 Provider 删除需要独占 K3s、HostPath CSI、`destroy-test` 模板及 `bento-destroy-rwop` StorageClass。设置 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_STOP_TEST_NODE` 和 `BENTO_DESTRUCTION_TEST_NAMESPACE`，命名空间须以 `bento-destruction-test-` 开头。从仓库根运行。

```sh
go -C apps/bento-server test ./internal/environment -run '^TestKubernetesDestroyWithLocalCSI$' -count=1 -v
```

2026-12-09，基于 `89d0d25` 的 [Provider 销毁测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在独立 K3s v1.34.1 命名空间使用 CSI HostPath v1.17.1 验证。删除前核对原卷上的 Workspace 文件和 DSH 历史、附件与配置测试文件，删除后确认原 PVC/PV 和 CSI 后端目录消失，另一账号仍能读回对照文件。未确认写入权回收、取回未清理、有 Pod 引用、绑定或路径不符、同名换卷及 Retain 策略均被拒绝。PVC 已提交删除但仍存在时，重试保持待确认。真实 DSH 数据、目标双集群、容量计量和备份仍待验。

- **BEN-A03 销毁及隔离**。成员申请、拒绝成员直接销毁、授权人员受理并锁定；确认 Workspace 和 DSH 数据实际删除、容量收回，其他成员数据仍可读。 隔离 HTTPS 已验证申请到锁定、重开及取回拒绝。隔离 K3s 的持久工作器已按原操作删除原卷，HTTPS 分别确认在线删除和 CSI 回收，另一账号文件可读。真实 DSH 数据和取回后联合销毁见本页独立隔离实测。实际容量及备份待验。
