# BEN-03-02 Gateway 连接中断与恢复

验收阶段为 BEN-A04。独立 checkout 为 `/Volumes/storage/workspace/bento`，任务分支与远端 `026f582` 对齐后修改。部署与故障注入限于本线独占的测试入口、Gateway 副本、数据库、Kubernetes 环境和专用成员。使用生产 Gateway、门户、Provider 和原生 DSH Web。

## 数据库与 HTTP 回归

在隔离的 PostgreSQL 上运行：

```sh
BENTO_GATEWAY_TEST_DATABASE_URL='<独立测试数据库 DSN>' \
  go -C apps/bento-server test -race ./internal/gateway -run '^TestGateway(Postgres)?$' -count=1 -v
```

两个 Gateway 实例使用不同连接池。测试并发兑换同一凭据，核对一次 `303` 和一次 `404`，从任一副本使用签发的会话，验证主机隔离、过期、绑定变更和登录撤销。测试后停止专用 PostgreSQL。实际 DSH Web、Pod 和 PVC 取证见下一节。

## 隔离联验结果

2026-12-10 用候选 `c58277fdda992773335ae7d213f8a41391b1f0d1` 在 `bento-l1` 执行。两个独立 Bento Server 进程共用 PostgreSQL 17，单个测试 HTTPS 反向代理给门户域和环境域分流。已登录浏览器使用原生 DSH 0.2.2-rc.5 和 K3s v1.34.1+k3s1 的实际 Pod。专用签名 OIDC 的登录及回调固定到同一副本。测试入口部署在单节点，使用隔离反向代理，核准目标的 Ingress Controller 和跨节点部署仍待验收。

| 操作             | 观察结果                                                                                                                                                              |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 跨副本兑换和复用 | 副本 0 签发，副本 0 和 1 并发兑换得到 `303`、`404`。另一次副本 0 签发、1 兑换返回 `303`，环境 Cookie 在两个副本均可使用。                                             |
| 活跃浏览器断网   | Chromium 进入离线，试验浏览器的代理隧道断开，原 WebSocket 关闭且 HTTP 请求失败。恢复后经同一入口重新授权，WebSocket 从副本 0 切至 1，收到 5 帧，原生页面 HTTP `200`。 |
| 活跃代理退出     | 确认新连接由副本 1 代理后终止该进程，原 WebSocket 关闭。副本 0 签发、兑换并代理新 WebSocket，收到 5 帧，原生页面 HTTP `200`。                                         |

每次故障后回读同一 Workspace、Sandbox、Pod、PVC 和 PV 标识，实际 Sandbox 和 Pod 数始终各为 1，关闭操作数始终为 0。浏览器断网和进程退出分别用 21.648 秒和 20.715 秒完成重授权、连接及身份对比。时间包含测试探针与 Kubernetes 取证。测试启动期间处理了隔离容器首次展开超过 CRI 创建时限的问题，故障注入在原生 DSH 就绪后才开始。

[浏览器与 Kubernetes 取证](evidence/BEN-03-02-2026-12-10.json)。本线远端证据目录中的 `BEN-03-02-c58277f-replay.tar.gz` 包含脚本、集群准备和回放步骤。Readiness 实现为「已实现」，核准目标验收为「受阻」。

## 浏览器与 Kubernetes 联验

1. 记录目标配置及镜像提交，确认门户域和环境通配域走同一个 [HTTPS 入口](../../deploy/kubernetes/platform/ingress.yaml) 和 Bento Service，两个 Gateway 都就绪并共享 PostgreSQL。使用 [浏览器和 Kubernetes 取证配置](BEN-A03-EXIT-RUNBOOK.md#运行) 中的原生 DSH 与观察权限，使用本次专用成员。
2. 登录门户，从默认 Workspace 打开 DSH。等到浏览器建立原生 WebSocket（HTTP `101`）并可执行实际操作。记录入口所选 Gateway、Workspace ID、Sandbox/Pod UID、PVC/PV UID。按 Workspace ID 与专用命名空间全量列出实际 Sandbox 和 Pod，作为实例数基线。记录当前关闭操作快照。
3. 在活跃连接上使 Chromium 的该会话进入离线状态，确认已有 WebSocket 实际关闭和 HTTP 不可用。恢复在线，从门户为同一 Workspace 重新授权，观察新票据兑换及新 WebSocket。以入口日志核对新连接命中健康副本，核对 DSH 可继续操作。回读 Workspace、Pod、PVC/PV、实例数和关闭操作，确认与基线一致。
4. 再次在活跃连接上确认代理目标和 Pod UID。终止实际代理该连接的 Bento 副本，观察原 WebSocket 关闭。通过同一 HTTPS 入口重新授权，确认由余下健康副本处理并建立新 WebSocket。再次回读原身份、实际实例数、关闭操作，并确认原生 DSH 可继续操作。
5. 为跨副本验证保留入口的副本归属证据。由 A 签发，分别向 A 和 B 并发提交相同票据，核对只有一次 `303`，再用获得的 Cookie 分别访问 A 和 B。归档状态码和副本归属。证据中移除凭据、Cookie 和带票据的 URL。
6. 记录时间、故障注入方法、恢复耗时、每次重连前后身份与后端实例数、两个 Gateway 的身份和测试结果。归档后清理本线独占的部署资源和测试数据。全量断言在核准目标通过后才提升 Readiness 验收状态。

本次回放使用同副本主动取消。当前实现及跨副本撤权证据见 [BEN-01-04](BEN-01-04-REVOCATION-RUNBOOK.md)。升级时原进程内票据和 Cookie 需要通过门户重新授权。
