# BEN-04-04 释放计算资源后重开

释放与重开分两步核对。先确认旧 Pod 消失且写入端归零，再确认新 Pod 复用原 PVC。相关 PR [#149](https://github.com/thundax-lyp/bento/pull/149)。

**BEN-04-04 通过。** [BEN-A02 核准 MVP 验收](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-核准-mvp-验收)确认释放后原 Pod 已删除、可写 Pod 为零，旧入口失效。新 Pod 挂载原 PVC/PV，文件摘要一致。

## 核准前的验证记录

2026-12-10 记录 BEN-A02 门户释放与重开。变更基线为 `4ee928e`（含 #61）。当前门户和 Provider 复验与历史双集群观测分别记录。

## 版本与验证条件

保存记录的 [PR #65](https://github.com/thundax-lyp/bento/pull/65) 最终候选为 [`100c55074290`](https://github.com/thundax-lyp/bento/commit/100c5507429038c6b0059a366aa6e2807df2763d)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 门户与计算释放

- 默认 Workspace 就绪后，成员可点「释放计算资源」。确认框提示可能中断 DSH，并说明 Workspace 与已保存文件会保留且可重开。取消确认不会提交请求。
- 门户提交原 Workspace 的 `release`，校验回执类型、操作 ID 和查询地址，轮询同一操作。关停期间禁用重开，完成后从 Workspace 摘要回读并显示「Workspace 已释放，原文件保留」。停止继续使用 `stop` 并显示「Workspace 已停止，原文件保留」。两者使用同一 Provider 关停流程及 `closing`、`released` 状态。释放流程保留 Workspace 绑定与原卷。
- [PR #44](https://github.com/thundax-lyp/bento/pull/44) 的 `b84d3dc` 在隔离双 K3s、HTTPS、签名 OIDC、真实 DSH 与 HostPath CSI 上，从 HTTP release 到门户 open 完成联合取证。旧 WebSocket 断开，旧会话与未兑换票据被拒。原 Pod 的 CRI 停止及 CSI 卸载经过独立核对。重开后 Workspace、PVC/PV UID 与原文件 SHA-256 一致，Pod UID 更新，邻居绑定与访问保持。 [历史部署和结果](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-双集群-https-正常路径复测)
- 从 `b84d3dc` 到 `4ee928e`，Kubernetes 的关停、重开 Provider 及节点观察器没有变化。后续版本改变了首次绑定检查、会话撤销、部分重开协调和 PDF 查找。当前版本的本地验证覆盖这些链路的回归。历史 CRI、CSI 和 DSH 读回仍按原部署、原版本引用。

## 本地验证

- 门户脚本与 PDF 扩展和辅助脚本共 25 项通过。真实 Chromium 加载当前门户，以本地 HTTP 替身分别验证释放和停止的确认、取消、回执查询、完成文案和重开控件。
- 在本次实验独立 PostgreSQL 17 配置 `BENTO_WORKSPACE_TEST_DATABASE_URL`，运行 `go -C apps/bento-server test -race -count=3 ./...` 通过。实际 Workspace HTTP handler 分别受理 stop 和 release，回读同一操作，确认关停期间拒绝重开，工作区保留且无应用地址，确认后重开仅发布原卷的新绑定。测试使用 Provider 替身。
- 合入 #63 之前的本次实验候选在独立 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上运行 `go -C apps/bento-server test ./internal/environment -run '^TestKubernetesStopWithLocalCSI$' -count=1 -v`。共享关停 Provider 实际核对旧写入端的 CRI 停止与 CSI 卸载，重开后原 PVC/PV 与文件 SHA-256 一致，Pod UID 和绑定版本更新。该段从 Provider 直接调用，使用实际挂载与容器运行时。 [Provider 集成测试](../../../apps/bento-server/internal/environment/stop_integration_test.go)
- 通用检查使用 `npm run check`。门户与 PDF 回归使用 `node --test scripts/acceptance/ben-02-02-portal.test.mjs scripts/acceptance/ben-a02-pdf.test.mjs deploy/images/dsh/pdf-import/host.test.mjs`。

## 核准目标复跑

使用 [双集群 HTTPS 配置模板](../../../scripts/acceptance/ben-a02-normal-path.example.json) 和当前 [Kubernetes 观察脚本](../../../scripts/acceptance/ben-a02-kubernetes.mjs)，准备专用测试成员、PDF、只读观察身份及独立节点观察器。配置与证据文件放在仓库外，核准目标使用 `isolated: false`。

```sh
node scripts/acceptance/ben-a01.mjs --release-reopen <browser.json> <new-evidence.json>
```

1. 从门户进入 DSH，导入 PDF，记录初次文件 SHA-256、Workspace ID、Pod UID、PVC/PV UID 和 DSH Home 挂载。
2. 在门户确认释放。核对同一 `release` 操作与摘要，检查活跃 WebSocket、未兑换票据和旧会话失效。
3. 重开前核对原 Pod 已不在，原 Pod 对应 CRI 与 CSI 回执有效，原 PVC/PV 仍绑定且无可写引用 Pod，Workspace 摘要状态为 `available`。
4. 从门户重开同一 Workspace，核对原 PVC/PV、唯一可写的新 Pod 和当前数据库绑定。在新 DSH 会话按原路径读回并比对 SHA-256。
5. 核对停止路径时，使用 [BEN-04-01 的独立复跑入口](BEN-04-01-STOP-REOPEN-VERIFICATION.md)。保存证据后回收本次实验资源。

核准目标的 HTTPS、OIDC、入口网络、运行时和 CSI 全链路验收仍待执行。新门户释放入口的完整浏览器与目标环境联合复跑仍待执行。

## 历史验收记录

BEN-04-04 已接入门户释放，复用 #44 隔离双集群的实际计算释放及文件读回证据，并在当前基线复测门户、操作回读及实际 CRI/CSI 关停与原卷重开。核准目标仍待联合验收。
