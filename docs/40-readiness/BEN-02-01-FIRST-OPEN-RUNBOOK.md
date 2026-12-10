# BEN-02-01 首次分配

本线从 `4464143`（#64 合并点，包含 #63）开始，在独立 checkout `/Volumes/storage/workspace/bento-a` 的 `codex/ben-02-01` 分支执行 BEN-A01 的首次分配部分。测试只使用本线隔离的本地资源。交付候选同步了 #65 合并点 `9ce2467`，并复测了合并后的门户。

## 当前代码复跑

准备专属 PostgreSQL 17、Chromium 和 Playwright。测试自行创建并清理 schema、回环 HTTPS 服务、签名 OIDC、测试文件和浏览器上下文。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<专属测试库 DSN，timezone=UTC>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race -count=1 -v -run '^TestPortalOpenPreparationBrowser$' .

go -C apps/bento-server test -count=1 -run '^TestKubernetesInspectStopBindingWithoutDSHReadiness$' ./internal/environment
node --test scripts/acceptance/ben-02-02-portal.test.mjs
```

Chromium 从已准入且无 Workspace 的成员开始。点击收到 `202` 后，原操作归属该成员，控制成员查询返回 `404`。Provider 替身先报告不同卷且 DSH 已就绪，再报告原卷且 DSH 未就绪。两阶段摘要均无应用地址，直接请求入口均返回 `404`。第二阶段在门户显示挂载和 DSH 就绪检查，刷新后显示相同进度。替身确认原卷和 DSH 就绪后，点击继续查询，经 Gateway 完成跳转，读写成员专属测试文件。同一操作返回 `succeeded`，数据库核对每位成员仅有一条持久 Workspace，且归属、卷和写入端与各自分配一致。其余四类准备失败和原操作重试也一同复测。

## 本机真实 Kubernetes 复跑

2026-12-10，基于 `d2cbf4c` 的首次分配实现，在独立 Docker K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和专属 PostgreSQL 上运行 `TestConcurrentDefaultOpenKubernetesHTTP`，140.00 秒通过。两次后端快照均验证两个 PVC、两个 PV、两个 Sandbox、两个 Pod。重复请求前后 UID 与数据库持久绑定一致，各成员只有一个 RWOP 写入端，实际卷内可写入并读回各自标记。该运行时使用监听 TCP 3080 的验收应用。

按 [并发打开 RUNBOOK](BEN-02-02-OPEN-RUNBOOK.md#复跑) 部署隔离节点与 CSI。Docker 嵌套环境无法传播 Pod 中的 CSI 挂载，本线将 HostPath 插件放在 K3s 节点容器的挂载命名空间运行。StatefulSet 保留 attacher、provisioner 与 node-driver-registrar，并按各 sidecar 版本应用上游 RBAC。用同仓库的 [验收应用](../../scripts/acceptance/fixtures/ben-02-03/main.go)构建并导入本线镜像。为复用现有真集群测试，Go overlay 仅将隔离节点断言改成本线节点名称。通过 `kubectl` 包装器执行本线容器内的命令，使用该临时容器自动生成的 kubeconfig。

```sh
BENTO_OPEN_TEST_KUBECONFIG='<本线临时集群 kubeconfig>' \
BENTO_OPEN_TEST_IMAGE='<本线验收镜像，bento-l2-ben0202- 前缀>' \
BENTO_WORKSPACE_TEST_DATABASE_URL='<专属测试库 DSN，timezone=UTC>' \
  go -C apps/bento-server test -v -count=1 -run '^TestConcurrentDefaultOpenKubernetesHTTP$' ./internal/workspace
```

## 真实资源组合证据

| 记录                                                | 已观察行为                                                                                                                                   | 与当前候选的关系                                                                                                                                                                                                               |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [#40](https://github.com/thundax-lyp/bento/pull/40) | 隔离双 K3s、HTTPS Ingress、Keycloak 和原生 DSH，两位成员各自首次分配，PVC/PV/Pod UID 与数据库匹配，浏览器获得 WebSocket 101 并渲染原生回复。 | 验证的服务端为 `2822c14`。后续 #51 改用共享 Gateway 凭据，#57 加入原操作续查，#60 加入 Kubernetes 创建对账，#63 加入四类准备失败投影，#64 补齐平台集群装配。当前 Chromium 复验覆盖新门户、持久操作与 Gateway，使用受控运行时。 |
| [#57](BEN-02-02-OPEN-RUNBOOK.md)                    | 隔离 K3s 中两位成员合计两个 PVC、PV、Sandbox 和 Pod。两次快照核对原 UID 与各自的 RWOP 写入值。                                               | 证据覆盖跨副本重复操作的资产唯一性。#60 改为先读回再创建，#63 加入事件分类。本线进度字段来自既有读回，保留原操作状态与授权条件。                                                                                               |
| [#60](BEN-02-03-CREATE-RUNBOOK.md)                  | 独立读回原 PVC/PV、Sandbox、Pod UID、成功供应事件与实际 RWOP 文件读写。确认前访问被拒，恢复后经 Gateway 进入原 Pod。                         | 真实 Kubernetes 路径补足故障恢复下的归属与挂载证据。#63 新增失败分类，本线复验在原挂载与 DSH 就绪检查期间仍关闭应用入口。                                                                                                      |

现行 Provider 关联原 PVC/PV、Sandbox 和 Pod，再核对 Sandbox 代次、Pod 就绪、启动凭据和 Pod UID。Pod 启动探针检查容器的 `/proc/self/mountinfo`，TCP 就绪探针检查 DSH 监听。Portal 进度来自已观察的 Pod 绑定，服务端继续使用完整就绪条件授权。

## 检查范围

`npm run check`、#65 合并后门户脚本 10 项和首次分配 Chromium 联验通过。扩展 PostgreSQL 与 Chromium 全量 race 运行中，另有三项既有检查失败。将受本线影响的运行代码以 Go overlay 恢复为 `4464143` 后，`TestAdmissionHTTP/WorkspaceDisposition` 仍记录同一替代分配的两次 Ensure，`TestPortalLoginLogoutAcrossReplicasBrowser` 仍在 Workspace 页面等待超时，`TestWorkspaceExitBrowser` 在基线重试时遇到原测试成员绑定冲突。本线单独验证了首次分配 Chromium 用例。关闭浏览器 opt-in 并跳过已复现的 WorkspaceDisposition 子测试时，带专属 PostgreSQL 的全包 race 运行通过。

Readiness 为「已实现 / 部分验收」。核准目标的真实身份入口、Ingress、CSI 和原生 DSH 仍需在同次首次打开中联验。#60 的剩余远端资源仍由原任务保留清理缺口，须通过核准连接核对资源归属。
