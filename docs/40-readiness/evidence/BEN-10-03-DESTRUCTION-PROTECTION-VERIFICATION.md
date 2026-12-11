# BEN-10-03 活动写入或停止未知时的销毁保护验证

## 核准隔离环境功能验收

2026-12-11 在 `server-007` 的 A 线专用 `bento-l2-ben1003-322da37` 联验，运行基线为 `322da37846c9b63907b18b9c53ff3fbdc3441267`。平台与沙盒分别使用独立 K3s v1.34.1+k3s1，集群 UID 分别为 `b2c757e4-ebd8-4697-ad81-a1228ad4294d` 和 `1461bd07-5c0a-40fb-8d40-ad13c62f15b8`。三个合成账号经 Keycloak 26.8.2 的新 realm 登录。门户经受信 HTTPS 及实际 Gateway 连接原生 DSH 0.2.2-rc.5，模型使用固定应答。Agent Sandbox v1.0.10 经 HostPath CSI v1.17.1 分配独立的 1 GiB `ReadWriteOncePod` 卷，绑定策略为 `Immediate`，回收策略为 `Delete`。实际 Server 和持久工作器使用专属 PostgreSQL 17.11。销毁身份仅获准删除目标 PVC。

| 阶段               | 核准环境实测                                                                                                                                                                                                                                        |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 授权与原卷校验     | 成员直接提交销毁返回 `403`，仍经原生 DSH 读回原文件。运营受理退出后，在原 PVC UID 前置条件下临时改变测试卷的所有者标签。错配提交返回 `409`，持久销毁操作数为 0，原 PVC/PV 及 PDF 摘要不变。恢复标签后使用同一确认成功受理。                         |
| 等待原写入权       | 保持原退出的可信回执未发布，恢复合成成员登录资格，并发提交原环境的保存、默认 Workspace 重开和运营销毁。保存返回 `401`，重开返回 `409`，销毁返回 `202`。同键重投、操作回读和处置摘要指向同一销毁操作，显示 `destruction_locked` 和 `write_release`。 |
| 持久工作器重试     | 回执未发布时，退出仍未确认写入权释放。原销毁工作器推进重试时间，删除目标未固定，原 PVC/PV 无删除标记，CSI 后端原文件摘要一致。原卷没有新的写入 Pod。锁定后重开和取回分别返回 `409`。                                                                |
| 原写入权回收与销毁 | 放行本轮观察器后，匹配原 Pod UID、PVC/PV UID 与 CSI 卷句柄的 CRI 停止及 CSI 卸载回执被接受。同一销毁操作随后确认在线删除和 CSI 回收，原 PVC、PV 和后端目录消失。独立对照 Workspace 保持原绑定并经原生 DSH 读回同一 PDF 摘要。                       |

持久操作 `e0bf98df-797c-4197-ac84-bc9a57de07e6` 关联原关闭 `79f28b1b-8e83-4068-a35e-b4c0ec3332e6`、原 Pod `2d1d1a51-8651-4d2d-81e9-7629a383f8eb`、原 PVC `c05e99dd-2dfa-41e3-95e4-7e2e429c6e14` 和原 PV `19684b8e-5804-4be7-a0c2-8c38da57ee02`。北京时间 17:54:49 受理，17:54:53 观察端发布可信回执，17:55:00 服务确认写入权释放，17:55:35 持久操作登记在线删除。浏览器驱动在回执发布后因终态轮询变量未初始化中断。续跑以同一操作 ID 和原卷标识回读终态，重新建立对照浏览器会话后复核原 DSH 绑定和文件。两段证据连接同一持久操作。

复跑沿用 [正常销毁的真实入口与隔离部署](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#ben-a03-原生-dsh-在线销毁复验入口)。与正常销毁轮的差异是，在浏览器完成锁冲突和只读审计之前暂缓原退出回执的发布，同时保持销毁工作器运行。控制范围为本轮观察器，原 Pod 可先由 K3s 停止。证据目录为 `server-007:~/bento-dev/bento-l2/evidence/ben1003-322da37/`。

核准环境功能验收通过。生产 P03 全量仍受阻，待真实故障域、组织授权、目标 CSI 和生产证据验收。容量与备份继续待确认。

## 范围和环境

2026-12-11 开发阶段验证 BEN-10-03，沿用 BEN-A03 的成员申请、运营确认和退出流程。以 `bento-a` 中本证据随附的工作区变更为被测源码，基线为 `229647aebca74f2f9f8c4e3eca0f351e8d887916`，任务分支为 `codex/ben-10-03-destruction-protection`。本轮授权覆盖任务分支、验证、PR 审查和依门禁合并。验收只用本轮独占节点、数据库和用例命名空间。

实际运行组件的镜像或构建标识如下。

| 组件                  | 镜像／文件 SHA-256                                                 |
| --------------------- | ------------------------------------------------------------------ |
| K3s v1.34.1+k3s1      | `3b059d14cceeae99dac1ab6338f374b4810169cb3e8d3ce5dddfcfbd8b98f7ba` |
| Agent Sandbox v1.0.10 | `594f4853913bca2b336d0267fe0978445f1aaa5837ed23797e48e745c8d6b610` |
| HostPath CSI v1.17.1  | `ec6ded2430d4c5c6251e8d3a6ca55c675d6bd1b1ee8c012eab13aaa81be9c967` |
| PostgreSQL 17.11      | `b1699ff5efde205032ba6deda56e180f3570fffc2b9897c86bc08164f99838d1` |
| Node.js 验收镜像      | `cc00a9d32a9c97df34021171caa9b8912a7227a70a0ecc5de1f49684e7b0df26` |
| CRI/CSI 关闭观察器    | `37fdcc7932aac7f7867809b19967007470498f13f7f22d7df1515ffa9d6854f7` |

## 复跑

1. 建立容器名、主机名和节点名均为 `bento-a-ben1003` 的独立 Docker K3s v1.34.1+k3s1 节点，并仅映射本机 API 端口。安装 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。按 [容器化 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载) 设置共享挂载，在 `default` 部署 `csi-hostpathplugin-0`。保留 hostpath、registrar、attacher、provisioner 及对应 RBAC。裁掉 liveness sidecar 时同步移除 hostpath 的对应探针。创建同名 StorageClass，驱动为 `hostpath.csi.k8s.io`，绑定模式为 `Immediate`，回收策略为 `Delete`。确认 CSINode 登记驱动。
2. 用 [验收镜像](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile) 构建并导入 `bento-a-ben1003-fixture:1`。按节点架构构建 [关闭观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)，放入节点容器的 `/tmp/ben1003-fence`。准备独立 PostgreSQL 17 实例及节点专用 kubeconfig，context 为 `default`。
3. 在 `apps/bento-server` 下用本轮连接地址执行 [HTTPS 集成测试](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)。用例创建独立命名空间、DB schema 和仅能删除目标 PVC 的身份。完成后清理本轮独立节点、数据库及临时凭据。

```sh
BENTO_BEN1003_KUBECONFIG="$test_kubeconfig" \
  BENTO_BEN1003_DATABASE_URL="$test_dsn" \
  go test -count=1 -v ./internal/server -run '^TestDestructionWriteReleaseKubernetesHTTPS$'
```

从仓库根目录用 `BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" npm run check` 跑基础检查和 PostgreSQL 回归，其中 `TestDestructionRequestHTTP` 覆盖已确认回收后的正常受理、原操作重投和工作器推进。

## 隔离验证结果

首次暂缓 CRI/CSI 回执的用例通过，用时 64.82 秒。复测改为暂缓 Stop，额外验证原 Pod 在销毁锁定后仍可完成真实写入，并检查 PV 与后端目录消失。复测通过，用时 67.26 秒。根目录 `npm run check` 启用隔离 PostgreSQL 后通过。

HTTP 用例运行实际 Server 路由与 Workspace 工作器，使用签名测试 OIDC 和 Node.js 验收负载。故障注入只暂缓旧 Pod 的 Stop 调用，恢复后执行真实 Kubernetes Stop 与 CRI/CSI 取证。用例预置一条已提取但仍带私有暂存的取回记录，随后由实际取回工作器清除。阶段观察上限为 90 秒，整次用例上限为 4 分钟。见 [需求](../../10-requirements/BENTO-REQUIREMENTS.md) 与 [接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)。

| 步骤                          | 实测结果                                                                                                                                                                                |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 成员申请，运营确认并受理退出  | 成员以原绑定发起申请，运营登记确认。普通成员提交销毁返回 `403`。退出受理后过期确认、实际 PVC 所有者不匹配均返回 `409`，每次回读销毁操作数均为 0。                                       |
| Stop 暂缓，运营提交并重投销毁 | 返回 `202`、原 `Location` 和同一操作 ID。操作、处置摘要和退出回读显示 `destruction_locked`、`write_release`，退出仍待确认。                                                             |
| 原 Pod 仍可写，工作器重试     | 写入原 CSI 卷的文件可从磁盘读回。恢复登录后重开、运营新取回、领取暂存文件各返回 `409`。工作器重试后无已固定删除目标，Provider 删除调用为 0，原 PVC/PV 及内容保留。                      |
| 放行原 Stop 并收取可信回执    | 原动作匹配 CRI 容器与 CSI 卷，退出确认写入权释放，销毁查询清除 `write_release`，锁持续生效。取回暂存仍在时领取被拒，删除调用仍为 0。                                                    |
| 启动取回工作器清除暂存        | PostgreSQL 中私有暂存清空，销毁工作器固定原 PVC/PV UID 与 CSI 句柄并调用 Kubernetes 删除。原 PVC、PV 及 HostPath 数据目录消失，邻居绑定与原文件保持一致。原销毁操作仍唯一，无重开记录。 |

## 目标环境缺口

本节开发阶段使用单节点 HostPath CSI 和测试负载，覆盖销毁锁与实际删除门槛。核准环境结果见上节，生产真实故障域仍待验证。在线处置回执、独立容量计量与备份见 [BEN-10-01 证据](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md)。

## B checkout 浏览器回归

2026-12-11，在 `bento-b` 使用独占 PostgreSQL 17.12、Playwright Chromium Headless 160.0.8195.19、签名测试 OIDC、实际 Bento HTTPS 门户和 Gateway。基线 `a9d81a8f7f113c439b462d2ae439260a1313faf5` 在旧销毁断言处失败，实得 `202`，预期 `409`。候选在新数据库执行同一入口通过。

```sh
BENTO_AUTH_TEST_DATABASE_URL="$test_dsn" \
  BENTO_TEST_PLAYWRIGHT_MODULE="$playwright_core_index" \
  go -C apps/bento-server test -count=1 -v ./internal/server -run '^TestWorkspaceExitBrowser$'
```

浏览器用独立成员开通 Workspace 并提交销毁申请。普通成员提交销毁返回 `403`，模拟原卷绑定变化时运营提交返回 `409`，两次均从处置摘要回读确认无销毁锁。恢复匹配绑定后，写入权未知时返回 `202`，同键重投的 `Location` 和操作 ID 一致，原操作和处置摘要都返回 `destruction_locked`、`onlineDeletion: pending_confirmation` 与 `pendingChecks: ["write_release"]`。退出操作仍待确认且写入权未释放。运营取回返回 `409`，经运营恢复成员、重新登录后重开仍返回 `409`。

实际持久销毁工作器推进了该操作的重试时间，PostgreSQL 回读确认同一操作没有固定删除目标、没有在线删除回执，替身 Provider 的删除调用为零。写入权未知和卷绑定变化由测试夹具产生。真实旧写入端和原卷删除由上节 Kubernetes 卷验证覆盖。见[浏览器脚本](../../../scripts/acceptance/operations-exit.mjs)与[测试入口](../../../apps/bento-server/internal/server/exit_browser_test.go)。
