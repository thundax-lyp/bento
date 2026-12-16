# BEN-10-02 销毁授权与原卷绑定联验

复跑时按[测试入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)的场景名和运行编号设置 `FIXTURE_NAME`，用于匹配专属节点和资源名称。

## 2026-12-15 模拟组织与真实 CSI 联验

**BEN-10-02 功能验收通过。** 使用用户指定的两位虚拟运营人员从 Bento 入口验证 [BEN-10-02](../../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)。A03 的角色拒绝及本项在 P03 下的全部功能断言均通过。生产 [BEN-P03](../CURRENT-READINESS.md#ben-p03-退出验收) 仍受阻。两名虚拟人员由同一自动化执行，未证明两个自然人独立审批。

### 版本、环境与适用范围

北京时间 15:01–15:10，独占 Docker 网络，Bento 单副本，独占 K3s v1.34.1+k3s1 沙盒节点，Agent Sandbox v1.0.10，HostPath CSI v1.17.1，PostgreSQL 17.11。从干净提交 `b1f6023aea4f040c6e3c1a3eca19e0782878d775` 用 Go 1.25.3 执行下节交叉编译命令，同时构建 `./cmd/hostpath-fence`。Server 进程与产物 SHA-256 同为 `1b1f2b02fb9c77b1f5e991b0d0b4cc8916e366b60cc995d8c28a6e9e8b1525d3`，镜像 ID 为 `sha256:dc7cd1e4b074b16aed6a03aff7970fadafdf32ec31c4704faaf774de8c70f58f`。使用已有原生 DSH 镜像 `364cea8`，运行 imageID 为 `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`。其余镜像见原件 `images`。

- **授权与入口。** 按用户指定的模拟组织和隔离验收范围，Chrome 使用各自独立的浏览器上下文，经 Nginx 1.27 HTTPS、Keycloak 26.8.2 表单及 OIDC 回调登录。浏览器限定测试证书公钥，Server 信任专用证书。网页同源请求进入实际 Bento API。林岚（`linlan`）确认、周衡（`zhouheng`）执行，启用 `BENTO_DESTRUCTION_TWO_OPERATORS=true`。确认期限设为 30 秒，使用真实时钟。该拓扑覆盖角色分离、确认有效性与持久操作，不覆盖生产组织审批或入口高可用。
- **存储。** 每位成员经门户申请独立 1 GiB RWOP 卷，使用 Immediate、Delete。测试管理员只在专用节点对两个目标原 PV 设置 Retain，保留底层文件以供换卷后读回。此变化影响管理员删除旧 PVC 后的回收，不能阻止工作器发出 DELETE，因此还核对 Kubernetes 审计和同名新 PVC 存续。覆盖绑定与删除选择，不外推至其他驱动的物理回收、备份处置或故障域。
- **数据。** `alpha` 的 Workspace 为 `c27e9c34-b1b1-4942-b079-89cc86ec9efc`，`beta` 为 `da02dc29-19f7-40c7-b61b-a8a96a6b1af8`，`control` 为 `0a243760-e510-4ace-bd9e-31eaa467fd95`。在各自挂载卷写入 `/workspace/ben1002.txt`。原文件依次为 50、49、52 字节，两份替换卷文件各 56 字节。取证用专用 Pod 写入、节点端只读校验。逐卷路径、字节、SHA-256 与 PVC/PV UID、CSI 句柄见 `original.json`、`alpha.marker`、`beta.marker`、`files` 和 `pv`。

### 断言与现场结果

| 断言                   | 预期及实测                                                                                                                                                                                                                                        | 证据                                 |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ |
| 普通成员直接销毁       | 两名申请人各自提交申请并回读。确认和直接销毁均为 403，无操作，申请人和对照仍 ready。                                                                                                                                                              | prepare.log                          |
| 退出与过期确认         | 两个原 Pod 已停止，节点观察器验证 CRI 和 CSI 卸载后发布回执。两笔关闭均成功。林岚确认于 15:07:39.528922 到期，周衡 15:07:40.770 收到 409，操作数为零。                                                                                            | fence.log、receipts.json、expiry.log |
| 确认后、受理前变化     | alpha 重新确认后，管理员按旧 PVC UID 前置条件换卷，名称和归属标签相同，PVC UID、PV UID、CSI 句柄均不同。周衡在到期前收到 409。重新核对并签发确认得到 201，确认仍绑定原卷，再次提交仍为 409。两次均无操作或锁。                                    | pre.log、db                          |
| 独立执行与受理锁       | beta 由林岚确认，同人执行返回 409 且无操作。周衡执行返回 202，立即进入 destruction_locked。仅生成操作 `9dbcc3d6-447c-4a15-b76d-172f04398b94`。                                                                                                    | post.log、db                         |
| 受理后、固定原卷再换卷 | 工作器持久固定原句柄 `c10aebe5-f855-11f1-894e-9eb7b37cec43` 后才换卷，新句柄为 `6ada4b5b-f856-11f1-894e-9eb7b37cec43`。启用目标名删除权限后两次调度仍保持完整原目标。相同幂等键重投返回 202 及同一操作，在线删除和回收均为 pending_confirmation。 | post.log、deleter.json、db           |
| 删除与内容             | ResponseComplete 只有管理员两次 PVC DELETE，工作器为零。原 PV 两个 Released，新卷和对照三个 Bound。对照门户仍 ready，五份标记按字节数及 SHA-256 全部匹配。                                                                                        | deletes、pv、files、post.log         |

### 原件与复跑

受控目录 `ben1002-b1f6023`。执行 `sha256sum -c replay.sha256`、`(cd evidence && sha256sum -c SHA256SUMS)` 和 `node verify.mjs`。脚本清单摘要为 `fd9d5c0164c20c88035401b5f16bc9588405b530cf6e590013f06c37fe364a84`，23 份原件的清单摘要为 `2c85d5b55d17fd43b5ae8a150b7c24ab64d682aa5bb25cab2496ba9523430876`。两端已独立核对清单和读回。原始日志使用 UTC。

1. 在新独占网络与空库中按上述版本部署，使用 `replay/` 内节点参数、审计、控制器和 CSI 清单及仓库 sandbox、destruction、fence 授权配置。按[共享挂载说明](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载)核实 CSI 4/4、CSINode、控制器及 Server。生成本轮证书、五个独立身份与服务配置，脚本另放入本轮工作目录，按本轮实例名、集群 UID、端口和公钥更新参数。凭据不归档。
2. 执行 `node portal.mjs`、`node open.mjs`。首次仅轮询摘要未推进延迟绑定，后续按门户流程查询原打开操作，三个 Workspace 均达到 ready。本轮数据准备时前两卷已写入，第三卷尚未就绪，复跑脚本保留了只写 beta 的续跑条件。全新空卷运行 `node data.mjs` 前移除该条件，保留独占创建与摘要断言。
3. 执行 `node prepare.mjs`，按两笔实际关闭记录给专用节点的 `hostpath-fence` 逐笔输入 StopTarget。等待两个真实回执、关闭成功且写入权释放。依次运行 `node expire.mjs alpha`、`node pre.mjs alpha` 和 `node post.mjs beta`。
4. 换卷前核对集群、Workspace、Sandbox 归属、停写、无挂载、PV 双向绑定和原文件。为固定受理后换卷时点，先将专用删除角色限制在未分配名称，换卷且写入 Pod 退出后再仅授权 beta 的目标 PVC 名称。只采信恢复目标授权后的重试。对照审计、数据库和五份文件后归档，按本轮独占清单回收，保留常驻资源。

## 2026-12-15 主干复核（联验前）

**当时受阻，后续联验见上节。** A03 的普通成员拒绝沿用下文核准 MVP 的历史结论。最新主干通过数据库和回执回归，尚未在同一核准环境完成本轮功能复验与生产 P03 联验。

**版本与环境。** 从干净的 `a48daf1717a7a95f24fb0846bbb4b1a8323ec0fb` 使用 Go 1.25.3 构建。执行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C apps/bento-server build -trimpath -o "$OUT/bento-server" .`，产物 SHA-256 为 `cc94ec5c431ff477aada4674a591cac8d7ccb3d0f557b1885c255b6c0a96f416`。本次未将产物部署到常驻栈。数据库回归使用独占 PostgreSQL 17.12，镜像 ID 为 `sha256:97fb53376be3e4fb1a8a61421daa69dcc3bf2fa39bda3259f5245f9a455af1a9`。

**运行版本核对。** [双运营账号联验](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#2026-12-15-双运营账号与异机副本)的两个服务副本均为 Ready。Kubernetes imageID 为 `sha256:e3e1fb0d928f76837a7c28f60ba77c0dc22fddd2956fc0c0cff0a43aced99662`，两个进程的 SHA-256 均为 `cc6d1fd91c031a91182bca5a47117907d46eb9768a0eabc95dff08695118144a`。历史构建带有 `vcs.modified=true`，无法仅凭标签认定与本轮产物一致。保留常驻卷与配置。

**复跑与结果。** 将 `BENTO_WORKSPACE_TEST_DATABASE_URL` 指向独占空测试库，运行以下命令。两组共六项顶层测试通过，无跳过。在同一基线上修改 [HTTP 测试](../../../apps/bento-server/internal/workspace/destruction_request_test.go)，绑定变化时由另一运营账号执行，核对返回 409 且销毁操作数为零，排除确认人自行执行造成的同码拒绝。该测试使用预置身份和绑定，覆盖双运营角色、确认失效、绑定版本变化与操作状态。其余测试核对关停、迟到绑定、重开和回执归属。测试结束后移除临时数据库容器及内存数据。

```sh
go -C apps/bento-server test ./internal/workspace -run '^Test(DestructionRequestHTTP|AdvanceCloseUsesOriginalBinding|ReopenReservesAndPublishesOriginalVolume|ExitReconcilesLateInitialBindingBeforeStop)$' -count=1 -v
go -C apps/bento-server test ./internal/workspace ./internal/environment -run '^Test(DestructionReceiptUsesOriginalTargetAndWindow|HostPathReceiptRequiresActualReclamationAndCurrentOperation)$' -count=1 -v
```

**业务证据缺口。** 历史 `kubernetes-https-verified.log`（SHA-256 `dbb14c1805a79f2bbaa6c6bba26601e9e09e0136b4d66dd4510aff06cfa868ca`）记录受理前与固定目标后两段通过。该轮采用测试 OIDC。双运营联验使用单人操作的两个账号，仅能说明账号分离。按 [P07](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p07-撤权退出取回与销毁) 核实不同人员处置，并记录组织身份、入口与 CSI 等效依据后，使用独占卷复跑下文业务场景。将申请、确认、操作、原卷及同名新卷标识与删除审计关联，逐份比对原卷、新卷和对照文件摘要。重新确认仍须核对实际绑定。未取得本轮联合证据前，不将不同版本结果拼作正式通过。

## 隔离复跑

1. 使用本轮专用 Docker K3s 节点，容器名、主机名和 Kubernetes 节点名均为 `${FIXTURE_NAME}`。安装 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1，配置匹配的 attacher 与 provisioner RBAC。按 [容器化 K3s 的 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载) 建立共享挂载。CSI Pod 在 `default` 命名空间，用 `hostpath` 容器提供实际存储。创建 `${FIXTURE_NAME}` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 与 `Delete`。确认 CSINode 已登记驱动。隔离运行保留 hostpath、node-driver-registrar、attacher 和 provisioner。裁掉 liveness sidecar 时同步移除依赖它的 hostpath 探针。
2. 构建 [验收负载](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile) 并导入节点 containerd，标签为 `${FIXTURE_NAME}-fixture:1`。按节点架构构建 [关闭观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go) 放入节点容器的 `/tmp/ben1002-fence`。开启 kube-apiserver 审计，文件为节点内的 `/tmp/ben1002-audit.jsonl`。记录 PVC `delete` 和 `deletecollection` 的 `ResponseComplete`，审计级别为 `Request`。
3. 将 `BENTO_BEN1002_KUBECONFIG` 指向隔离节点的 `default` context，将 `BENTO_BEN1002_DATABASE_URL` 指向本轮 PostgreSQL。执行 `go -C apps/bento-server test ./internal/server -run '^TestDestructionBindingKubernetesHTTPS$' -count=1 -v`。入口从签名测试 OIDC 登录并在实际 HTTPS 门户调用 API。测试为两个成员开真实 RWOP 卷，使用节点观察器核对 CRI 停止和 CSI 卸载，并从 API 和数据库回读原操作。
4. 联验在两个独立命名空间执行。第一个场景在运营确认之后、受理之前替换 PVC。第二个场景使用真实受理取得持久锁，等工作器提交原目标后才替换 PVC。两处都由测试管理员先将原 PV 改为 `Retain`，再卸除旧 PVC 引用并创建同名 PVC。分配的替换 PVC 与 PV 均有新 UID。工作器专用 ServiceAccount 仅可删除当前测试目标名称下的 PVC。审计中每个场景应只有测试管理员发出的那一次 DELETE。
5. 重跑会新建独立命名空间。保留已核实的运行输出，再删除本轮节点和数据库容器及其临时资源。

## 隔离联验结果

2026-12-11，独立服务器栈使用 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、签名测试 OIDC 和 Bento HTTPS 门户。两个成员经门户开卷后写入不同标记。运营退出由持久工作器推进，节点回执关联原 Pod 和 CSI 卸载。测试用 PostgreSQL 时钟把一笔确认置为已过期，其余申请、确认、授权和操作均通过正常 HTTPS 入口取得。

| 检查                  | 结果                                                                                                                                                                                     |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 普通成员和过期确认    | 普通成员确认和直接销毁返回 `403`。邻居不能读取原申请，也不能借用原申请取得其 Workspace 的销毁确认。运营提交已过期确认返回 `409`。这些请求均未留下持久销毁锁。                            |
| 确认后、受理前替换    | 实际 PVC、PV 和 CSI 卷均变化。旧确认返回 `409`，数据库没有销毁操作或锁，运营须重新核对目标和确认。用起始提交 `9cffe836` 的受理实现执行同一场景时收到 `202`，复现了缺少实际卷检查的行为。 |
| 受理并固定原卷后替换  | 工作器持久记录原 PVC/PV UID 与 CSI 卷句柄。替换后两次重试均报告 PVC 身份变化，持久目标保持原卷。幂等重投回读原操作，在线删除仍待确认。                                                   |
| Kubernetes 审计和文件 | 两个命名空间各只有一次测试管理员发出的 PVC DELETE，工作器 DELETE 为 0。原卷、同名替换卷和邻居卷的标记均按原字节回读。                                                                    |

最终复跑用时 118.95 秒。受理前换卷的 Workspace 为 `3998321b-c991-4b45-b03d-114f37f85334`，无销毁操作。受理后换卷的 Workspace 为 `606ef098-f9b3-401f-9298-3c9705384440`，原销毁操作为 `464abc90-64d3-4c22-8634-6e2301d35fba`。原 PVC UID 为 `7448a455-710d-49c9-8e21-2dd4f77ffb26`，同名替换 PVC UID 为 `02cd644e-fe2a-4106-b1a3-92caf3cf8eeb`。基线和候选的脱敏运行日志保存在 `evidence/ben1002-20261211`。

通过 `npm run check`。同版本 PostgreSQL 上还通过 `TestDestructionRequestHTTP` 和 `TestSameEmailIdentityIsolation`，覆盖绑定版本变化和身份隔离。 [联合测试入口](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)

## 核准目标拓扑

2026-12-11 17:28:57–17:31:55（北京时间），在测试主机的隔离双 K3s 上部署主干 `2fac8f50552aae3a20e8d7dbbaacdf4c8147fd8d`，验证 A03 的角色拒绝及 P03 中 BEN-10-02 的绑定变更。平台与沙盒均为 K3s `v1.34.1+k3s1`，使用独立的集群 UID、数据卷及 Pod 和 Service 网段。Nginx 将实际 HTTPS 门户与 Keycloak 登录接入同一专用回环端口 `127.0.0.1:${PORTAL_PORT}`，调用端和 Server 都校验证书。状态库为 PostgreSQL 17.11。沙盒运行 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1，按 `Immediate`、`Delete` 分配 1 GiB RWOP 卷。

Keycloak 26.8.2 的独立 realm 通过标准表单和 OIDC 回调建立 Bento 会话。运营账号由 `BENTO_OPERATOR_MEMBER_IDS` 授权。Alice 用于受理前场景，Carol 用于受理后场景，Bob 在两段中保持为独立普通成员对照。沙盒运行仓库的 [Provider 工作负载夹具](../../../scripts/acceptance/fixtures/ben-a02-provider/web.mjs)。平台 Provider 可创建和读取 PVC，节点观察器独立发布 CRI 停止和 CSI 卸载回执，销毁工作器使用独立 deleter 身份。

| 检查                     | 现场结果                                                                                                                                                                                                                                                                                       |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 普通成员与跨账号请求     | 申请本人回读 `200`。Bob 查询 Alice 的申请返回 `404`。Alice 确认销毁返回 `403`。运营取得有效确认后，Alice 和 Bob 携该确认直接调用销毁均返回 `403`。持久销毁操作为 0，两个 Workspace 仍为 ready，PVC/PV 和文件摘要一致。                                                                         |
| 已失效的确认             | 测试将 TTL 配置为 20 秒，等实际时钟越过服务返回的 `expiresAt`。运营提交过期确认收到 `409`，无持久销毁操作或 PVC DELETE，Alice 原卷与 Bob 对照保持。                                                                                                                                            |
| 确认后、受理前换卷       | 写入权回收后，测试管理员先核对集群 UID、Sandbox 归属、PVC/PV 双向绑定和 CSI 句柄，再用原 PVC UID 前置条件置换同名卷。旧确认提交返回 `409`。换卷后再次申请确认返回 `201`，数据库记录仍绑定原卷，该确认提交也返回 `409`。持久销毁操作为 0。                                                      |
| 受理后、已固定原卷时换卷 | 合法提交返回 `202` 并锁定 Carol 的 Workspace。工作器持久固定原 PVC/PV UID 和 CSI 句柄之后，测试管理员置换同名卷。试验期间先暂挂 deleter 的 RoleBinding，换卷后恢复为仅目标 PVC 名称可删除，并确认授权生效。两次调度重试沿用原目标，在线删除与 CSI 回收保持待确认。用原幂等键重投回读同一操作。 |
| 删除审计和数据           | 审计只有测试管理员发出的两次带原 UID 前置条件的 PVC DELETE，工作器 DELETE 为 0。两份原卷、两份同名替换卷及 Bob 的原卷共五份标记摘要全部匹配。Bob 的门户摘要仍为 ready。                                                                                                                        |

### 复跑与证据

原件目录为 `${EVIDENCE_ROOT}/ben1002-2fac8f5/`。将脚本中的本轮专用名称和目录替换为新一轮独占值后，使用 `bootstrap.sh` 建立专用 Docker 网络和双 K3s，通过 `deploy-replay.sh` 导入公共镜像并部署。使用 Go 1.25.3 从上述提交交叉编译 Linux amd64 的 Server 与 `cmd/hostpath-fence`，并按实际路径展开该提交的 `deploy/kubernetes` 和 `scripts/acceptance/fixtures/ben-a02-provider`。部署脚本汇总现场分段命令，已检查 Shell 语法。复跑使用新的数据库和本轮独占沙盒资源。HTTPS portal 与 issuer 的连通检查完成后运行 `BEN1002_DATABASE=<测试数据库> node scenario.mjs`。脚本用 curl 验证入口证书，以只读事务核对数据库，并在两次换卷前验证沙盒已停止及卷归属；任一校验失败即中止后续变更。

`evidence/scenario-07.jsonl` 和 `evidence/scenario-08.jsonl` 记录同一轮的两段执行。第一段在确认重发返回 `201` 时因脚本预期不同而暂停，保留生效中的数据库与沙盒。第二段回读同一替换卷和零销毁操作，从该点继续。复跑脚本默认从新数据库执行完整场景。`evidence/pvc-deletes.json` 记录 Kubernetes 删除审计，`evidence/alice-fence.json` 和 `evidence/carol-fence.json` 保留节点回执。使用 `sha256sum -c evidence/SHA256SUMS --quiet` 核对原件。清单 SHA-256 为 `cf2a0ef8c8963d48719d0b9b14f63e5e521caf7180f040d6dfc95cbb2e369cff`。受理后原操作为 `0b576e69-af13-485e-afcf-52ab4f47cc87`，清理回读路径为 `evidence/cleanup.log`。

BEN-10-02 在核准 MVP 目标通过。生产组织 OIDC、生产运营授权和双人处置、生产入口及生产 CSI 需分别复验。本次现场检查采用测试工作负载和缩短的确认期限。BEN-10-01 的正常在线销毁、物理容量和备份，以及 BEN-A03 的整体交付分别验收。

## 历史验收记录

2026-12-11，BEN-10-02 在独立服务器上通过签名 OIDC、Bento HTTPS、PostgreSQL 与 K3s／CSI 联验。普通成员和过期确认无权锁定。受理前换卷返回 `409` 且无锁，工作器固定原卷后再次遇到同名替换时仍保持原操作待确认。审计无工作器 PVC DELETE，原卷、替换卷及邻居数据均可读。核准目标拓扑仍待验证。
