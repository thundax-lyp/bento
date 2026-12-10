# BEN-04-02 停止或释放回执丢失

验收阶段为 BEN-A04。起点为独立 checkout `/Volumes/storage/workspace/bento-b` 的 `9ce2467`（PR #65），任务分支为 `codex/ben-04-02`。本次使用本地隔离的节点、卷、数据库与测试连接。

## 关停待确认

- 门户收到回执或重新读取默认 Workspace 后，使用同一关停操作 ID 查询进度。摘要为 `closing` 时显示「正在确认」，禁止重开。读取原操作失败时保留该状态，刷新可继续查询。提交和摘要同时不可读时先禁用进入，刷新确认仍就绪后可按原幂等键重试。完成时回读 Workspace 摘要，再以当前状态决定能否重开。
- 关停受理后撤销 Gateway 路由可用性，断开已有连接并拒绝旧会话、未兑换入口和新入口。沿用持久关停操作、原绑定检查和 Provider 写入权回收证据。只有可信确认后，才允许另一次打开操作使用原卷。
- [PR #44 的隔离双集群验收](CURRENT-READINESS.md#ben-a02-双集群-https-正常路径复测)覆盖正常释放、真实 DSH、WebSocket 和实际 CRI/CSI。本线故障验证沿用同一关停 Provider 及 HostPath 节点观察器。

## 隔离复跑

1. 在独占节点 `bento-ben0402-k3s` 准备 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1。创建 `bento-ben0402` 和 `bento-ben0402-evidence` 命名空间。创建 `bento-ben0402-rwop` StorageClass，provisioner 为 `hostpath.csi.k8s.io`，即时绑定。
2. 编译 [验收应用](../../scripts/acceptance/fixtures/ben-02-03/main.go)和 [节点观察器](../../apps/bento-server/cmd/hostpath-fence/main.go)。使用验收应用的 Dockerfile 构建并导入 `bento-ben0402-fixture:1`，观察器放在节点内 `/tmp/bento-ben0402-fence`。观察器需可查询该节点的 CRI、CSI 日志及原 Sandbox，并可向证据命名空间发布 ConfigMap；Provider 需可读取该回执。
3. 将 `BENTO_CLOSE_TEST_KUBECONFIG` 指向本线隔离 K3s，`BENTO_WORKSPACE_TEST_DATABASE_URL` 指向独立 PostgreSQL 17（时区为 UTC）。使用全新命名空间执行下列检查。回收本线节点、卷、镜像、数据库及临时文件。

```sh
go -C apps/bento-server test -v -count=1 -run '^TestCloseUnknownKubernetesHTTP$' ./internal/workspace
node --test scripts/acceptance/ben-02-02-portal.test.mjs
```

| 注入点                | 验收断言                                                                                                                                                                                                |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 可信回执暂不可用      | 通过正常 stop API 接受关停，真实 CRI 停止、CSI 卸载。暂扣节点观察器回执，独立确认原 PVC 无 Pod 写入端。原操作为 `pending_confirmation`，同键重投指向同一操作，拒绝重开。恢复回执后原操作成功。          |
| Kubernetes API 不可达 | 通过正常 release API 受理后让 Provider 请求得到 HTTP 503。独立查询发现原 Pod 仍是唯一写入端，并可直接在原卷写文件。原操作保持待确认并拒绝重开。恢复 API 后继续原操作，真实 CRI/CSI 证据到达后确认关停。 |
| 两个场景的访问与恢复  | 关停时 Gateway 已有连接断开，原会话、未兑换入口及新入口被拒。确认后实际重开，核对唯一的新 Pod UID、原 PVC/PV UID、原文件 SHA-256，并可重新申请 Gateway 入口。                                           |

门户脚本使用 HTTP 替身复测丢失首次响应、刷新、原操作查询失败和恢复。K3s 联验使用真实 PostgreSQL、Workspace HTTP handler、Gateway、Kubernetes Provider、CRI 和 CSI。测试登录身份和 Gateway 应用响应使用替身。核准环境的完整联合验收仍受阻，需在核准部署上复跑两种故障并记录实际身份、入口、运行时和存储回执。
