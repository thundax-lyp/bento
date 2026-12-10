# BEN-03-02 Gateway 连接中断与恢复

验收阶段为 BEN-A04。独立 checkout 为 `/Volumes/storage/workspace/bento`，任务分支与远端 `026f582` 对齐后修改。部署与故障注入限于本线独占的测试入口、Gateway 副本、数据库、Kubernetes 环境和专用成员。使用生产 Gateway、门户、Provider 和原生 DSH Web。

## 数据库与 HTTP 回归

在隔离的 PostgreSQL 上运行：

```sh
BENTO_GATEWAY_TEST_DATABASE_URL='<独立测试数据库 DSN>' \
  go -C apps/bento-server test -race ./internal/gateway -run '^TestGateway(Postgres)?$' -count=1 -v
```

两个 Gateway 实例使用不同连接池。测试并发兑换同一凭据，核对一次 `303` 和一次 `404`，从任一副本使用签发的会话，验证主机隔离、过期、绑定变更和登录撤销。测试后停止专用 PostgreSQL。实际 DSH Web、Pod 和 PVC 取证见下一节。

## 浏览器与 Kubernetes 联验

1. 记录目标配置及镜像提交，确认门户域和环境通配域走同一个 [HTTPS 入口](../../deploy/kubernetes/platform/ingress.yaml) 和 Bento Service，两个 Gateway 都就绪并共享 PostgreSQL。使用 [浏览器和 Kubernetes 取证配置](BEN-A03-EXIT-RUNBOOK.md#运行) 中的原生 DSH 与观察权限，使用本次专用成员。
2. 登录门户，从默认 Workspace 打开 DSH。等到浏览器建立原生 WebSocket（HTTP `101`）并可执行实际操作。记录入口所选 Gateway、Workspace ID、Sandbox/Pod UID、PVC/PV UID。按 Workspace ID 与专用命名空间全量列出实际 Sandbox 和 Pod，作为实例数基线。记录当前关闭操作快照。
3. 在活跃连接上使 Chromium 的该会话进入离线状态，确认已有 WebSocket 实际关闭和 HTTP 不可用。恢复在线，从门户为同一 Workspace 重新授权，观察新票据兑换及新 WebSocket。以入口日志核对新连接命中健康副本，核对 DSH 可继续操作。回读 Workspace、Pod、PVC/PV、实例数和关闭操作，确认与基线一致。
4. 再次在活跃连接上确认代理目标和 Pod UID。终止实际代理该连接的 Bento 副本，观察原 WebSocket 关闭。通过同一 HTTPS 入口重新授权，确认由余下健康副本处理并建立新 WebSocket。再次回读原身份、实际实例数、关闭操作，并确认原生 DSH 可继续操作。
5. 为跨副本验证保留入口的副本归属证据。由 A 签发，分别向 A 和 B 并发提交相同票据，核对只有一次 `303`，再用获得的 Cookie 分别访问 A 和 B。归档状态码和副本归属。证据中移除凭据、Cookie 和带票据的 URL。
6. 记录时间、故障注入方法、恢复耗时、每次重连前后身份与后端实例数、两个 Gateway 的身份和测试结果。归档后清理本线独占的部署资源和测试数据。全量断言在核准目标通过后才提升 Readiness 验收状态。

已建立的流保留同副本主动取消机制。其他副本的存量流主动撤权由 BEN-01-04 跟踪。升级时原进程内票据和 Cookie 需要通过门户重新授权。
