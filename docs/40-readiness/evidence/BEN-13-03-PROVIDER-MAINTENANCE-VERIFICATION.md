# BEN-13-03 Kubernetes 后端维护

P05 开发联验。以 `2847f2f7bb24` 为基线，在 `/Volumes/storage/workspace/bento-b` 的 `codex/ben-13-03-provider-maintenance` 分支执行。被测实现提交为 `0bf9123e7830`。

## 环境与复跑

1. 准备独占 PostgreSQL 17，将隔离连接 URL 通过 `BENTO_WORKSPACE_TEST_DATABASE_URL` 提供给测试。使用 UTC 会话。测试为每次运行创建并清理随机 schema。
2. 准备单节点 K3s v1.34.1+k3s1，节点名为 `bento-b-ben1303`，使用 [仓库 Agent Sandbox v1.0.10 装配](../../../deploy/kubernetes/controller/kustomization.yaml)和 HostPath CSI v1.17.1。注册驱动后创建 `bento-maintenance-csi` StorageClass，采用 `Immediate`、`Delete` 和 `hostpath.csi.k8s.io`。本轮在独占节点容器的挂载命名空间运行 CSI 插件，CSI 注册器、provisioner 和 attacher 在集群内运行。参见 [BEN-02-02 的隔离 CSI 布置](BEN-02-02-OPEN-VERIFICATION.md#实验步骤与复跑入口)。
3. 在独占集群载入以 `bento-b-ben1303-` 开头的测试镜像，包含 `sh`、`awk` 和 `cat`，启动时写入非空测试令牌到 `/run/bento/launch-token` 并监听 TCP 3080。设置 `BENTO_MAINTENANCE_TEST_IMAGE` 和指向该集群的 `BENTO_MAINTENANCE_TEST_KUBECONFIG`。两个 HTTPS 副本使用正常 Workspace API、Gateway 发票接口及该环境的真实 Kubernetes Provider。测试会话及沙盒内应用为夹具。
4. 执行下列命令。Kubernetes 用例创建并清理独占集群内的随机命名空间。阶段性的门禁恢复操作在同一个测试 schema 内执行。

```sh
go -C apps/bento-server test -race -count=1 -v -run '^TestAllocationMaintenanceKubernetesHTTP$' ./internal/workspace
go -C apps/bento-server test -race -count=1 -v -run '^(TestAllocationMaintenanceHTTP|TestRetrievalAcceptanceHTTP)$' ./internal/workspace
node --test scripts/acceptance/ben-02-02-portal.test.mjs
npm run check
```

## 实测结果

| 断言             | 开发联验结果                                                                                                                                                                                                                                 |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 启用后正常开工   | 配置的 Kubernetes Provider 在真实 K3s 上创建 PVC、Sandbox 和 Pod，打开操作确认就绪。                                                                                                                                                         |
| 两副本维护门禁   | 未初始化账号在两个 HTTPS 副本都读到维护状态。打开请求均返回无回执的 `503`。数据库仍为两条已登记 Workspace 和两条打开键，Provider 调用计数未变。上一版本的登记 SQL 也被拒绝，重投已有 Workspace 的 SQL 仍成功。重复执行启动迁移保留维护状态。 |
| 已开放环境和操作 | 打开回执可跨副本查询。同键重投复用原未决操作，完成后才授予环境入口。原开放环境继续签发访问票据并读回原 PVC 中文件，其他成员拿不到票据或操作结果。                                                                                            |
| 取回和领取       | 维护期间，既有授权取回 HTTPS 回归通过，覆盖受理、原回执查询、确认清理、授权领取及拒绝路径。该回归使用取回 Provider 夹具。                                                                                                                    |
| 恢复             | 另一个副本读取恢复后的状态，之前被暂停的成员用同一键正常分配。Kubernetes 核对从一个已开放环境、两个原登记环境到恢复后的三个 PVC、Sandbox 和 Pod。                                                                                            |
| 成员门户         | 16 项门户脚本回归通过，覆盖暂停时关闭打开按钮、从早先页面提交后正确显示维护、恢复后沿用原键。                                                                                                                                                |

仓库 `npm run check` 通过。额外带库全包竞态测试中，已有 `TestAdmissionHTTP/WorkspaceDisposition` 对恢复后 Provider 调用次数的断言失败。使用 Go overlay 回放基线 `2847f2f7bb24` 的原 Workspace 实现复现相同失败，两次 Ensure 对应同一个替换分配键。其余包通过。

Readiness 维持核准目标环境验收受阻。目标双集群、组织维护权限和流程、原生 DSH 运行、现场取回以及 E2B 和 OpenShell 各自的准入留待核准验收。

## 历史验收记录

BEN-13-03 在隔离双 HTTPS 副本、PostgreSQL 和真实 Kubernetes Provider 验证暂停及恢复新分配。暂停期间未登记新 Workspace 或调用 Provider，原启用环境仍可授权访问并读取同卷数据，未决操作及取回回执可查询。核准目标环境的维护流程、组织权限与后端准入仍待 P05 联验。
