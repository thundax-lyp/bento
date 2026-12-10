# BEN-02-01 首次分配

本线从 `4464143`（#64 合并点，包含 #63）开始，在独立 checkout `/Volumes/storage/workspace/bento-a` 的 `codex/ben-02-01` 分支执行 BEN-A01 的首次分配部分。测试只使用本线隔离的本地资源。核准目标由独立验收记录覆盖。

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

## 真实资源组合证据

| 记录                                                | 已观察行为                                                                                                                                   | 与当前候选的关系                                                                                                                                                                                                               |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [#40](https://github.com/thundax-lyp/bento/pull/40) | 隔离双 K3s、HTTPS Ingress、Keycloak 和原生 DSH，两位成员各自首次分配，PVC/PV/Pod UID 与数据库匹配，浏览器获得 WebSocket 101 并渲染原生回复。 | 验证的服务端为 `2822c14`。后续 #51 改用共享 Gateway 凭据，#57 加入原操作续查，#60 加入 Kubernetes 创建对账，#63 加入四类准备失败投影，#64 补齐平台集群装配。当前 Chromium 复验覆盖新门户、持久操作与 Gateway，使用受控运行时。 |
| [#57](BEN-02-02-OPEN-RUNBOOK.md)                    | 隔离 K3s 中两位成员合计两个 PVC、PV、Sandbox 和 Pod。两次快照核对原 UID 与各自的 RWOP 写入值。                                               | 证据覆盖跨副本重复操作的资产唯一性。#60 改为先读回再创建，#63 加入事件分类。本线进度字段来自既有读回，保留原操作状态与授权条件。                                                                                               |
| [#60](BEN-02-03-CREATE-RUNBOOK.md)                  | 独立读回原 PVC/PV、Sandbox、Pod UID、成功供应事件与实际 RWOP 文件读写。确认前访问被拒，恢复后经 Gateway 进入原 Pod。                         | 真实 Kubernetes 路径补足故障恢复下的归属与挂载证据。#63 新增失败分类，本线复验在原挂载与 DSH 就绪检查期间仍关闭应用入口。                                                                                                      |

现行 Provider 关联原 PVC/PV、Sandbox 和 Pod，再核对 Sandbox 代次、Pod 就绪、启动凭据和 Pod UID。Pod 启动探针检查容器的 `/proc/self/mountinfo`，TCP 就绪探针检查 DSH 监听。Portal 进度来自已观察的 Pod 绑定，服务端继续使用完整就绪条件授权。

Readiness 为「已实现 / 部分验收」。核准目标的真实身份入口、Ingress、CSI 和原生 DSH 仍需在同次首次打开中联验。#60 的剩余远端资源仍由原任务保留清理缺口，须通过核准连接核对资源归属。
