# BEN-09-06 运营授权取回与领取

HTTP、真实 PVC 取回和浏览器领取各有独立取证。各轮按照实际使用的 Provider、凭证与数据范围保留。记录尚未将每轮运行绑定至精确源码提交。

## BEN-A03 授权取回 HTTP 受理与执行状态

2026-12-10，在隔离 PostgreSQL 17.4 上，经 HTTPS 路由与 Bento 会话 Cookie 受理运营工单，返回持久操作 ID 和 `202`，可按 `Location` 回读。相同请求复用原回执，同键更改路径返回 `409`。普通成员、跨来源、过期、未确认释放、错绑及已有销毁操作均被拒。数据库回读验证工单、领取人核验引用、路径、原因、操作者、时间及原退出、释放操作和卷引用，HTTP 回执只含状态字段。

在本机隔离 PostgreSQL 17 和 HTTPS 回归中，用预置会话、退出记录及 Provider 替身验证执行器从持久受理记录恢复，按原卷及路径请求提取，校验私有暂存字节和 SHA-256，回读清理状态和审计。模拟未确认清理时，重启式重投只重试清理。通过实际销毁受理 HTTP 路由锁定后，在途受理被收口，逻辑暂存被清空，取回 Job 未启动。回归还覆盖提取期间操作者撤权后拒绝发布、停用 Runner 时仍清空逻辑暂存。合入 #39 后，同库回归以销毁工作器的实际查询验证暂存存在或 Job 清理待确认时继续等待，两项收口后允许进入删除对账。

在本线隔离 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和 PostgreSQL 17.11 上，[停止验收](../../../apps/bento-server/internal/environment/stop_integration_test.go)调用 [HTTPS 与真实 PVC 联合测试](../../../apps/bento-server/internal/workspace/retrieval_kubernetes_test.go)。先确认旧写入端结束与 CSI 卸载，再以预置运营会话提交测试工单。实际受限 ServiceAccount 的临时 Job 从原 PVC 读出单个授权文件，暂存 SHA-256 为 `f136a9c548b9a4eb792d417f1f51724ee1651693a18055e9da457c7107e03196`。运营查询显示 `extracted` 和 `cleanup: confirmed`，数据库保留原卷、操作者和 Job UID，集群回读无取回 Job 或 Pod。该次使用测试工单及文件，真实取回后继续物理销毁的端到端演练、对外交付和目标环境仍待验。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/retrieval_test.go)

## BEN-A03 运营领取与审计

2026-12-10，在隔离 PostgreSQL 17、HTTPS 和 Bento 运营会话上，使用专属合成二进制文件，验证从原取回记录的私有暂存进入运营领取、附件字节一致、授权时间及传输结果可回读。使用 Provider 替身校验原绑定。覆盖错配工单与领取人核验引用、保留期届满、普通成员、已退出成员、跨来源与真实销毁受理锁拒绝领取。在模拟部分写入中断时，同键并发重投只得到审计入口，Workspace 行锁仍由传输持有。新键可在重新复核后领取。

在 UTC 隔离数据库上执行 `npm run check`、`go -C apps/bento-server test -race ./internal/workspace -run '^TestRetrievalAcceptanceHTTP$' -count=3 -v` 和 `go -C apps/bento-server test ./... -count=1` 均通过。外部交接仍待组织工单证据确认。目标环境的入口、运营角色、核准渠道与对外交付尚待实测。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/retrieval_test.go)

2026-12-10，在独立 PostgreSQL 17 上，通过 Chromium、Bento HTTPS 门户和签名测试 OIDC 完成 BEN-A03 / BEN-09-06 的运营正常路径。复用退出查询核对原卷与保留截止，填写组织工单、已核验领取人引用、单文件相对路径与原因。丢弃已受理回执后刷新页面，同键重试仅产生一条取回操作；回读等待提取、清理确认与可领取状态。浏览器下载测试附件并验证文件名、字节与审计。模拟请求未到服务端与服务端完成传输后响应丢失，两次均复用原领取键，后者仅回读原审计。刷新后外部交接仍显示未确认。普通成员无入口且调用被拒；保留期到期和实际销毁受理后页面关闭授权与领取入口。停止、保留绑定核验与文件提取使用 Provider 替身。实际原 PVC 取回见上节的独立验证，目标门户环境和组织对外交付仍待验。 [浏览器验收](../../../scripts/acceptance/operations-exit.mjs) · [隔离测试入口](../../../apps/bento-server/internal/server/exit_browser_test.go)

## 历史验收记录

历史 Provider 取回使用[Provider 回归入口](BEN-04-01-STOP-REOPEN-VERIFICATION.md#历史验收记录)，另设 `BENTO_RETRIEVAL_TEST_KUBECONFIG` 指向隔离取回身份配置。

2026-12-09，基于 `cd510d2` 的 [Provider 取回测试](../../../apps/bento-server/internal/environment/stop_integration_test.go)在隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 通过。确认原写入端释放后，取回 Job 只读挂载原 PVC/PV，授权文件按字节读回。未确认释放、超期、错卷和越界路径未创建 Job；符号链接未返回内容。成功及符号链接拒绝的 Job 均确认清理，准入策略拒绝可写 Job 和对非取回 Pod 的 exec。验证使用测试文件，仍缺运营授权与退出状态、对外交付及目标环境证据。
